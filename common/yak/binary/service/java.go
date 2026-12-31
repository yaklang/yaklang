// Package java adapts github.com/yaklang/javajive to the reify schema. It
// orchestrates archive enumeration, Multi-Release/nested JAR resolution,
// Android DEX/APK translation, and class selection; parsing and decompilation
// stay in javajive.
package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/javajive"
	classparser "github.com/yaklang/javajive/classparser"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

const (
	// maxJavaClassBytes caps a single .class file read from disk or decompressed
	// from an archive (16 MiB). Exceeding this returns an explicit error instead
	// of silently truncating.
	maxJavaClassBytes int64 = 16 << 20
	// maxJavaArchiveTotalBytes caps cumulative decompressed bytes across one
	// archive or directory analysis (256 MiB) to stop multi-entry Zip Bombs.
	maxJavaArchiveTotalBytes int64 = 256 << 20
	// maxNestedJarBytes caps a single nested JAR read into memory for resolution.
	maxNestedJarBytes int64 = 256 << 20
	// maxNestedContainerBytes caps total decompressed bytes streamed when
	// indexing deflated nested archives (4 GiB) so large enterprise WARs with
	// hundreds of WEB-INF/lib/*.jar entries never hit a premature ceiling while
	// each individual JAR remains bounded by maxNestedJarBytes and freed after
	// central-directory indexing.
	maxNestedContainerBytes int64 = 4 << 30
	// maxJavaASTDepth sets a safe default AST nesting guard for javajive.
	maxJavaASTDepth = 512
	// maxJavaOutputBytes bounds rendered Java source for a single class.
	maxJavaOutputBytes int64 = 32 << 20
)

// javaOptions controls one Java call.
type javaOptions struct {
	// Class selects one class by binary name (a.b.C) or internal name (a/b/C).
	Class string
	// Source decompiles the selected class.
	Source bool
	// MaxClasses caps the listed classes. 0 keeps the default of 200.
	MaxClasses int
	// MaxMembers caps fields and methods per class. 0 means no cap.
	MaxMembers int
	// JDKVersion selects the JEP 238 Multi-Release JAR target release (e.g. 11, 17).
	// 0 defaults to the highest version present in META-INF/versions/<N>.
	JDKVersion int
}

func (o javaOptions) maxClasses() int {
	if o.MaxClasses < 0 {
		return 0
	}
	if o.MaxClasses == 0 {
		return 200
	}
	return o.MaxClasses
}

// Detect describes a Java/JVM/Android input without fully parsing every class.
func javaDetect(ctx context.Context, path string, o javaOptions) (*schema.Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return schema.New("detect"), err
	}
	started := time.Now()
	report := schema.New("detect")
	report.Backend = schema.BackendJavaJive
	report.Kind = schema.KindJava

	stat, err := os.Stat(path)
	if err != nil {
		return report, err
	}
	switch {
	case stat.IsDir():
		report.Format = "directory"
		classes, jars, err := countDirectory(ctx, path)
		if err != nil {
			return report, err
		}
		report.Stats = &schema.Stats{ClassesTotal: classes, ElapsedMS: time.Since(started).Milliseconds()}
		if jars > 0 {
			report.AddDiagnostic("info", "nested_archives", fmt.Sprintf("%d archive(s) are not expanded by detect", jars))
		}
	case isClassFile(path):
		report.Format = "class"
		budget := maxJavaArchiveTotalBytes
		class, _, err := parseClassFileBounded(path, &budget)
		if err != nil {
			return report, err
		}
		report.Stats = &schema.Stats{ClassesTotal: 1, ElapsedMS: time.Since(started).Milliseconds()}
		report.Java = &schema.JavaResult{Classes: []schema.JavaClass{convertClass(class)}, TotalClasses: 1}
	case isJIMAGE(path):
		report.Format = "jimage"
		if classes, err := fastCountJImageClasses(path); err == nil {
			report.Stats = &schema.Stats{ClassesTotal: classes, ElapsedMS: time.Since(started).Milliseconds()}
			return report, nil
		} else {
			return report, fmt.Errorf("translate jimage %s: %w", path, err)
		}
	case isDEXOrAPK(path):
		report.Format = detectAndroidFormat(path)
		if classes, ok := fastCountAndroidClasses(path, report.Format); ok {
			report.Stats = &schema.Stats{ClassesTotal: classes, ElapsedMS: time.Since(started).Milliseconds()}
			return report, nil
		}
		jarPath, cleanup, err := translateAndroidToTempJar(ctx, path)
		if err != nil {
			return report, err
		}
		defer cleanup()
		classes, err := countArchiveClasses(jarPath, o.JDKVersion)
		if err != nil {
			return report, err
		}
		report.Stats = &schema.Stats{ClassesTotal: classes, ElapsedMS: time.Since(started).Milliseconds()}
	case isJMOD(path):
		report.Format = "jmod"
		classes, err := countArchiveClasses(path, o.JDKVersion)
		if err != nil {
			return report, err
		}
		report.Stats = &schema.Stats{ClassesTotal: classes, ElapsedMS: time.Since(started).Milliseconds()}
	default:
		if strings.HasSuffix(strings.ToLower(path), ".war") {
			report.Format = "war"
		} else {
			report.Format = "jar"
		}
		classes, err := countArchiveClasses(path, o.JDKVersion)
		if err != nil {
			return report, err
		}
		report.Stats = &schema.Stats{ClassesTotal: classes, ElapsedMS: time.Since(started).Milliseconds()}
	}
	return report, nil
}

// Analyze lists classes and, when asked, decompiles one class with full
// archive/directory sibling resolution, context cancellation, and work limits.
func javaAnalyze(ctx context.Context, path string, o javaOptions) (*schema.Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return schema.New("java"), err
	}
	started := time.Now()
	report := schema.New("java")
	report.Backend = schema.BackendJavaJive
	report.Kind = schema.KindJava

	stat, err := os.Stat(path)
	if err != nil {
		return report, err
	}
	report.Input.Size = stat.Size()
	result := &schema.JavaResult{}
	var selectedBytes []byte
	var selectedName string
	var resolver func(internalName string) ([]byte, bool)
	var cleanupArchive func()
	defer func() {
		if cleanupArchive != nil {
			cleanupArchive()
		}
	}()

	budget := maxJavaArchiveTotalBytes
	switch {
	case stat.IsDir():
		report.Format = "directory"
		if err := analyzeDirectory(ctx, path, o, result, &selectedBytes, &selectedName, &budget); err != nil {
			return report, err
		}
		resolver = directoryResolver(path, &budget)
	case isClassFile(path):
		report.Format = "class"
		class, data, err := parseClassFileBounded(path, &budget)
		if err != nil {
			return report, err
		}
		if o.Class != "" && !classMatches(class, o.Class) {
			return report, fmt.Errorf("class %q not found in %s", o.Class, path)
		}
		result.Classes = append(result.Classes, convertClass(class))
		result.TotalClasses = 1
		selectedBytes = data
		selectedName = displayName(class.GetClassName())
		resolver = directoryResolver(filepath.Dir(path), &budget)
	case isJIMAGE(path):
		report.Format = "jimage"
		jarPath, cleanupTemp, err := translateJImageToTempJar(ctx, path)
		if err != nil {
			return report, err
		}
		defer cleanupTemp()
		idx, closer, err := openArchiveIndex(jarPath, o.JDKVersion)
		if err != nil {
			return report, err
		}
		cleanupArchive = closer
		if err := analyzeArchiveIndex(ctx, path, idx, o, report, result, &selectedBytes, &selectedName, &budget); err != nil {
			return report, err
		}
		resolver = idx.resolver(&budget)
	case isDEXOrAPK(path):
		report.Format = detectAndroidFormat(path)
		jarPath, cleanupTemp, err := translateAndroidToTempJar(ctx, path)
		if err != nil {
			return report, err
		}
		defer cleanupTemp()
		idx, closer, err := openArchiveIndex(jarPath, o.JDKVersion)
		if err != nil {
			return report, err
		}
		cleanupArchive = closer
		if err := analyzeArchiveIndex(ctx, path, idx, o, report, result, &selectedBytes, &selectedName, &budget); err != nil {
			return report, err
		}
		resolver = idx.resolver(&budget)
	default:
		jmod := isJMOD(path)
		idx, closer, err := openArchiveIndex(path, o.JDKVersion)
		if err != nil {
			return report, err
		}
		cleanupArchive = closer
		switch {
		case jmod:
			report.Format = "jmod"
		case idx.isWAR || strings.HasSuffix(strings.ToLower(path), ".war"):
			report.Format = "war"
		default:
			report.Format = "jar"
		}
		if err := analyzeArchiveIndex(ctx, path, idx, o, report, result, &selectedBytes, &selectedName, &budget); err != nil {
			return report, err
		}
		resolver = idx.resolver(&budget)
	}

	if o.Source {
		if len(selectedBytes) == 0 {
			return report, fmt.Errorf("--source needs one selected class; pass --class NAME")
		}
		if err := ctx.Err(); err != nil {
			return report, err
		}
		decompiled, err := javajive.DecompileWithOptions(selectedBytes, javajive.DecompileOptions{
			Context:            ctx,
			Resolve:            resolver,
			TargetRelease:      o.JDKVersion,
			InlineInnerClasses: true,
			Limits: javajive.Limits{
				MaxASTDepth:          maxJavaASTDepth,
				MaxOutputBytes:       maxJavaOutputBytes,
				MaxArchiveEntryBytes: maxJavaClassBytes,
				MaxArchiveTotalBytes: maxJavaArchiveTotalBytes,
			},
		})
		if err != nil {
			return report, fmt.Errorf("decompile %s: %w", selectedName, err)
		}
		result.Source = decompiled.Source
		result.SourceClass = selectedName
		for _, diag := range decompiled.Diagnostics {
			if diag.Code == "legacy_source_recovery_disabled" {
				continue
			}
			msg := diag.Message
			if diag.Method != "" {
				msg = diag.Method + ": " + msg
			}
			report.AddDiagnostic("warning", diag.Code, msg)
		}
		if decompiled.Status == "partial" || len(decompiled.StubMethods) > 0 {
			report.Partial = true
		}
	}

	report.Java = result
	report.Stats = &schema.Stats{
		ClassesTotal: result.TotalClasses,
		ElapsedMS:    time.Since(started).Milliseconds(),
	}
	return report, nil
}

// archiveClassEntry represents one deduplicated logical class in a JAR/WAR/JMOD,
// with Multi-Release JAR version selection already applied.
type archiveClassEntry struct {
	logicalName string // internal name without .class, e.g. "com/example/Foo"
	release     int    // 0 for base tree, >0 for META-INF/versions/<N>
	file        *zip.File
}

type nestedClassRef struct {
	jarIdx     int
	innerName  string
	storedFile *zip.File // non-nil for zero-copy zip.Store nested JARs
}

// archiveIndex indexes top-level, Multi-Release, and nested-JAR class entries.
type archiveIndex struct {
	classes           []archiveClassEntry
	byInternal        map[string]archiveClassEntry
	topMetaClassCount int
	nestedJars        []*zip.File
	ra                io.ReaderAt
	jdkVersion        int
	isJMOD            bool
	isWAR             bool

	nestedOnce       sync.Once
	nestedEntries    map[string]nestedClassRef
	nestedNames      []string
	nestedClassCount int
	nestedErr        error

	nestedReadMu    sync.Mutex
	lastDeflatedIdx int
	lastDeflatedZip *zip.Reader
}

func (idx *archiveIndex) totalClasses() int {
	return len(idx.classes) + idx.topMetaClassCount + idx.nestedClassCount
}

func openZipOrJMOD(path string) (*zip.Reader, io.ReaderAt, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, nil, err
	}
	var offset int64
	if info.Size() >= 4 {
		var hdr [4]byte
		if _, err := f.ReadAt(hdr[:], 0); err == nil && hdr[0] == 'J' && hdr[1] == 'M' && hdr[2] == 0x01 && hdr[3] == 0x00 {
			offset = 4
		}
	}
	size := info.Size() - offset
	if size < 0 {
		_ = f.Close()
		return nil, nil, nil, fmt.Errorf("invalid archive %s", path)
	}
	var ra io.ReaderAt = f
	if offset > 0 {
		ra = io.NewSectionReader(f, offset, size)
	}
	zr, err := zip.NewReader(ra, size)
	if err != nil {
		_ = f.Close()
		return nil, nil, nil, err
	}
	return zr, ra, func() { _ = f.Close() }, nil
}

func openArchiveIndex(path string, jdkVersion int) (*archiveIndex, func(), error) {
	jmod := isJMOD(path)
	zr, ra, closer, err := openZipOrJMOD(path)
	if err != nil {
		return nil, nil, err
	}
	idx := &archiveIndex{
		byInternal:      make(map[string]archiveClassEntry),
		ra:              ra,
		jdkVersion:      jdkVersion,
		isJMOD:          jmod,
		lastDeflatedIdx: -1,
	}
	topMetaSeen := make(map[string]int)
	for _, file := range zr.File {
		lower := strings.ToLower(file.Name)
		if strings.HasPrefix(lower, "web-inf/") {
			idx.isWAR = true
		}
		if logical, release, isMeta, ok := parseAnyClassEntryName(file.Name, jmod); ok {
			if jdkVersion > 0 && release > jdkVersion {
				continue
			}
			if isMeta {
				if prev, exists := topMetaSeen[logical]; !exists || release > prev {
					topMetaSeen[logical] = release
				}
				continue
			}
			prev, exists := idx.byInternal[logical]
			// Prefer the highest eligible Multi-Release version (or base when release == 0).
			if !exists || release > prev.release {
				idx.byInternal[logical] = archiveClassEntry{
					logicalName: logical,
					release:     release,
					file:        file,
				}
			}
			continue
		}
		if strings.HasSuffix(lower, ".jar") && !file.FileInfo().IsDir() {
			idx.nestedJars = append(idx.nestedJars, file)
		}
	}
	idx.topMetaClassCount = len(topMetaSeen)
	idx.classes = make([]archiveClassEntry, 0, len(idx.byInternal))
	for _, entry := range idx.byInternal {
		idx.classes = append(idx.classes, entry)
	}
	sort.Slice(idx.classes, func(i, j int) bool {
		return idx.classes[i].logicalName < idx.classes[j].logicalName
	})
	return idx, closer, nil
}

// loadNestedJars indexes nested JAR central directories lazily without
// decompressing inner .class files or pinning deflated nested JAR payloads in
// memory after their central directory has been scanned.
func (idx *archiveIndex) loadNestedJars() {
	idx.nestedOnce.Do(func() {
		idx.nestedEntries = make(map[string]nestedClassRef)
		containerBudget := maxNestedContainerBytes
		var scratch bytes.Buffer
		for jarIdx, jarEntry := range idx.nestedJars {
			var nz *zip.Reader
			var openErr error
			zeroCopy := false
			if jarEntry.Method == zip.Store && idx.ra != nil {
				if jarEntry.UncompressedSize64 > uint64(maxNestedJarBytes) {
					idx.nestedErr = fmt.Errorf("archive entry %s (%d bytes) exceeds maximum entry size %d bytes", jarEntry.Name, jarEntry.UncompressedSize64, maxNestedJarBytes)
					return
				}
				if dataOff, err := jarEntry.DataOffset(); err == nil {
					nz, openErr = zip.NewReader(io.NewSectionReader(idx.ra, dataOff, int64(jarEntry.UncompressedSize64)), int64(jarEntry.UncompressedSize64))
					if openErr != nil {
						if idx.nestedErr == nil {
							idx.nestedErr = fmt.Errorf("open nested archive %s: %w", jarEntry.Name, openErr)
						}
						continue
					}
					zeroCopy = true
				}
			}
			if nz == nil {
				jarBytes, err := readZipEntryIntoBuffer(jarEntry, maxNestedJarBytes, &containerBudget, &scratch)
				if err != nil {
					idx.nestedErr = err
					return
				}
				nz, openErr = zip.NewReader(bytes.NewReader(jarBytes), int64(len(jarBytes)))
				if openErr != nil {
					if idx.nestedErr == nil {
						idx.nestedErr = fmt.Errorf("open nested archive %s: %w", jarEntry.Name, openErr)
					}
					continue
				}
			}
			type nestedMeta struct {
				release int
				isMeta  bool
				file    *zip.File
			}
			picked := make(map[string]nestedMeta, len(nz.File))
			for _, inner := range nz.File {
				logical, release, isMeta, ok := parseAnyClassEntryName(inner.Name, false)
				if !ok {
					continue
				}
				if idx.jdkVersion > 0 && release > idx.jdkVersion {
					continue
				}
				if prev, exists := picked[logical]; !exists || release > prev.release {
					picked[logical] = nestedMeta{release: release, isMeta: isMeta, file: inner}
				}
			}
			idx.nestedClassCount += len(picked)
			for logical, meta := range picked {
				if meta.isMeta {
					continue
				}
				if _, exists := idx.byInternal[logical]; exists {
					continue
				}
				if _, exists := idx.nestedEntries[logical]; exists {
					continue
				}
				ref := nestedClassRef{jarIdx: jarIdx, innerName: meta.file.Name}
				if zeroCopy {
					ref.storedFile = meta.file
				}
				idx.nestedEntries[logical] = ref
			}
		}
		idx.nestedNames = make([]string, 0, len(idx.nestedEntries))
		for logical := range idx.nestedEntries {
			idx.nestedNames = append(idx.nestedNames, logical)
		}
		sort.Strings(idx.nestedNames)
	})
}

func (idx *archiveIndex) readNestedClass(logical string, budget *int64) ([]byte, error) {
	ref, ok := idx.nestedEntries[logical]
	if !ok {
		return nil, fmt.Errorf("nested class %s not indexed", logical)
	}
	if ref.storedFile != nil {
		return readZipEntryBounded(ref.storedFile, maxJavaClassBytes, budget)
	}
	if ref.jarIdx < 0 || ref.jarIdx >= len(idx.nestedJars) {
		return nil, fmt.Errorf("nested class %s archive index out of range", logical)
	}
	idx.nestedReadMu.Lock()
	defer idx.nestedReadMu.Unlock()
	if idx.lastDeflatedIdx != ref.jarIdx || idx.lastDeflatedZip == nil {
		jarBudget := maxNestedJarBytes
		jarBytes, err := readZipEntryBounded(idx.nestedJars[ref.jarIdx], maxNestedJarBytes, &jarBudget)
		if err != nil {
			return nil, err
		}
		nz, err := zip.NewReader(bytes.NewReader(jarBytes), int64(len(jarBytes)))
		if err != nil {
			return nil, fmt.Errorf("open nested archive %s: %w", idx.nestedJars[ref.jarIdx].Name, err)
		}
		idx.lastDeflatedIdx = ref.jarIdx
		idx.lastDeflatedZip = nz
	}
	for _, inner := range idx.lastDeflatedZip.File {
		if inner.Name == ref.innerName {
			return readZipEntryBounded(inner, maxJavaClassBytes, budget)
		}
	}
	return nil, fmt.Errorf("nested class %s entry %s not found", logical, ref.innerName)
}

func (idx *archiveIndex) resolver(budget *int64) func(internalName string) ([]byte, bool) {
	var mu sync.Mutex
	cache := make(map[string][]byte)
	return func(internalName string) ([]byte, bool) {
		key := strings.TrimSuffix(strings.ReplaceAll(internalName, ".", "/"), ".class")
		mu.Lock()
		defer mu.Unlock()
		if data, ok := cache[key]; ok {
			return data, true
		}
		if entry, ok := idx.byInternal[key]; ok {
			data, err := readZipEntryBounded(entry.file, maxJavaClassBytes, budget)
			if err == nil {
				cache[key] = data
				return data, true
			}
			return nil, false
		}
		if len(idx.nestedJars) > 0 {
			idx.loadNestedJars()
			if data, err := idx.readNestedClass(key, budget); err == nil {
				cache[key] = data
				return data, true
			}
		}
		return nil, false
	}
}

func directoryResolver(root string, budget *int64) func(internalName string) ([]byte, bool) {
	var mu sync.Mutex
	return func(internalName string) ([]byte, bool) {
		clean := strings.TrimSuffix(strings.ReplaceAll(internalName, ".", "/"), ".class")
		if clean == "" || strings.Contains(clean, "..") {
			return nil, false
		}
		candidate := filepath.Join(root, filepath.FromSlash(clean)+".class")
		mu.Lock()
		defer mu.Unlock()
		data, err := readBoundedFile(candidate, maxJavaClassBytes, budget)
		if err != nil {
			return nil, false
		}
		return data, true
	}
}

func countArchiveClasses(path string, jdkVersion int) (int, error) {
	idx, closer, err := openArchiveIndex(path, jdkVersion)
	if err != nil {
		return 0, err
	}
	defer closer()
	if len(idx.nestedJars) > 0 {
		idx.loadNestedJars()
		if idx.nestedErr != nil {
			return 0, idx.nestedErr
		}
	}
	return idx.totalClasses(), nil
}

func analyzeArchiveIndex(ctx context.Context, path string, idx *archiveIndex, o javaOptions, report *schema.Report, result *schema.JavaResult, selectedBytes *[]byte, selectedName *string, budget *int64) error {
	if len(idx.classes) == 0 && len(idx.nestedJars) == 0 {
		return fmt.Errorf("%s contains no .class entries", path)
	}

	if o.Class != "" {
		if err := selectArchiveClass(ctx, path, idx, o.Class, report, result, selectedBytes, selectedName, budget); err != nil {
			return err
		}
		if len(idx.nestedJars) > 0 {
			idx.loadNestedJars()
			if idx.nestedErr != nil && report != nil {
				report.Partial = true
				report.AddDiagnostic("warning", "archive_budget_exceeded", idx.nestedErr.Error())
			}
		}
		result.TotalClasses = idx.totalClasses()
		return nil
	}

	if len(idx.nestedJars) > 0 {
		idx.loadNestedJars()
		if idx.nestedErr != nil {
			if len(idx.classes)+len(idx.nestedNames) == 0 {
				return idx.nestedErr
			}
			if report != nil {
				report.Partial = true
				report.AddDiagnostic("warning", "archive_budget_exceeded", idx.nestedErr.Error())
			}
		}
	}
	result.TotalClasses = idx.totalClasses()
	if result.TotalClasses == 0 {
		return fmt.Errorf("%s contains no .class entries", path)
	}

	const maxSkippedDiagnostics = 10
	limit := o.maxClasses()
	autoSelect := o.Source && len(*selectedBytes) == 0 && len(idx.nestedJars) == 0 &&
		((result.TotalClasses == 1 && len(idx.classes) == 1) ||
			(report != nil && report.Format == "dex" && len(idx.classes) > 0))
	autoTarget := ""
	if autoSelect {
		autoTarget = idx.classes[0].logicalName
		for _, entry := range idx.classes {
			if !strings.Contains(entry.logicalName, "$") {
				autoTarget = entry.logicalName
				break
			}
		}
	}
	skipped := 0
	var firstSkipErr error
	for _, entry := range idx.classes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if limit > 0 && len(result.Classes) >= limit {
			break
		}
		data, err := readZipEntryBounded(entry.file, maxJavaClassBytes, budget)
		if err != nil {
			return fmt.Errorf("read %s: %w", entry.file.Name, err)
		}
		if autoSelect && entry.logicalName == autoTarget && len(*selectedBytes) == 0 {
			*selectedBytes = data
			*selectedName = displayName(entry.logicalName)
		}
		class, err := parseClassBytes(data)
		if err != nil {
			skipped++
			if firstSkipErr == nil {
				firstSkipErr = fmt.Errorf("parse %s: %w", entry.file.Name, err)
			}
			if report != nil {
				report.Partial = true
				if skipped <= maxSkippedDiagnostics {
					report.AddDiagnostic("warning", "java_class_parse_skipped",
						fmt.Sprintf("skipped %s: %v", entry.file.Name, err))
				}
			}
			continue
		}
		result.Classes = append(result.Classes, convertClass(class))
	}
	for _, logical := range idx.nestedNames {
		if err := ctx.Err(); err != nil {
			return err
		}
		if limit > 0 && len(result.Classes) >= limit {
			break
		}
		data, err := idx.readNestedClass(logical, budget)
		if err != nil {
			return fmt.Errorf("read nested %s: %w", logical, err)
		}
		class, err := parseClassBytes(data)
		if err != nil {
			skipped++
			if firstSkipErr == nil {
				firstSkipErr = fmt.Errorf("parse nested %s: %w", logical, err)
			}
			if report != nil {
				report.Partial = true
				if skipped <= maxSkippedDiagnostics {
					report.AddDiagnostic("warning", "java_class_parse_skipped",
						fmt.Sprintf("skipped nested %s: %v", logical, err))
				}
			}
			continue
		}
		result.Classes = append(result.Classes, convertClass(class))
	}
	if skipped > maxSkippedDiagnostics && report != nil {
		report.AddDiagnostic("warning", "java_class_parse_skipped_summary",
			fmt.Sprintf("skipped %d additional malformed .class entries (%d total skipped)", skipped-maxSkippedDiagnostics, skipped))
	}
	if len(result.Classes) == 0 && firstSkipErr != nil {
		return firstSkipErr
	}
	return nil
}

func selectArchiveClass(ctx context.Context, path string, idx *archiveIndex, want string, report *schema.Report, result *schema.JavaResult, selectedBytes *[]byte, selectedName *string, budget *int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	wantNorm := normalizeClass(want)
	var exact *archiveClassEntry
	var suffixMatches []archiveClassEntry
	for i := range idx.classes {
		entry := idx.classes[i]
		got := normalizeClass(entry.logicalName)
		if got == wantNorm {
			exact = &idx.classes[i]
			break
		}
		if strings.HasSuffix(got, "."+wantNorm) {
			suffixMatches = append(suffixMatches, entry)
		}
	}
	if exact != nil {
		data, err := readZipEntryBounded(exact.file, maxJavaClassBytes, budget)
		if err != nil {
			return fmt.Errorf("read %s: %w", exact.file.Name, err)
		}
		class, err := parseClassBytes(data)
		if err != nil {
			return fmt.Errorf("parse %s: %w", exact.file.Name, err)
		}
		result.Classes = append(result.Classes, convertClass(class))
		*selectedBytes = data
		*selectedName = displayName(class.GetClassName())
		return nil
	}
	var nestedExact string
	var nestedSuffix []string
	if len(idx.nestedJars) > 0 {
		idx.loadNestedJars()
		for _, logical := range idx.nestedNames {
			got := normalizeClass(logical)
			if got == wantNorm {
				nestedExact = logical
				break
			}
			if strings.HasSuffix(got, "."+wantNorm) {
				nestedSuffix = append(nestedSuffix, logical)
			}
		}
		if idx.nestedErr != nil && nestedExact == "" && len(suffixMatches)+len(nestedSuffix) == 0 {
			return idx.nestedErr
		}
	}
	if nestedExact != "" {
		data, err := idx.readNestedClass(nestedExact, budget)
		if err != nil {
			return fmt.Errorf("read %s: %w", nestedExact, err)
		}
		class, err := parseClassBytes(data)
		if err != nil {
			return fmt.Errorf("parse %s: %w", nestedExact, err)
		}
		result.Classes = append(result.Classes, convertClass(class))
		*selectedBytes = data
		*selectedName = displayName(class.GetClassName())
		return nil
	}
	// Standard Servlet / Spring Boot ClassLoader precedence: when a short class
	// name uniquely matches a top-level application class (BOOT-INF/classes/,
	// WEB-INF/classes/, or root archive), select it over shadowed dependency
	// classes in nested lib/*.jar archives instead of failing as ambiguous.
	if len(suffixMatches) == 1 {
		chosen := suffixMatches[0]
		if len(nestedSuffix) > 0 && report != nil {
			shadowed := make([]string, 0, min(len(nestedSuffix), 5))
			for i := 0; i < len(nestedSuffix) && i < 5; i++ {
				shadowed = append(shadowed, normalizeClass(nestedSuffix[i]))
			}
			report.AddDiagnostic("info", "class_shadowed_dependency",
				fmt.Sprintf("selected top-level application class %s over %d shadowed dependency class(es) (%s)",
					normalizeClass(chosen.logicalName), len(nestedSuffix), strings.Join(shadowed, ", ")))
		}
		data, err := readZipEntryBounded(chosen.file, maxJavaClassBytes, budget)
		if err != nil {
			return fmt.Errorf("read %s: %w", chosen.file.Name, err)
		}
		class, err := parseClassBytes(data)
		if err != nil {
			return fmt.Errorf("parse %s: %w", chosen.file.Name, err)
		}
		result.Classes = append(result.Classes, convertClass(class))
		*selectedBytes = data
		*selectedName = displayName(class.GetClassName())
		return nil
	}
	if len(suffixMatches) > 1 {
		names := make([]string, 0, min(len(suffixMatches), 5))
		for _, m := range suffixMatches {
			if len(names) < 5 {
				names = append(names, normalizeClass(m.logicalName))
			}
		}
		return fmt.Errorf("ambiguous class %q matches %d classes (%s); pass a fully qualified name", want, len(suffixMatches), strings.Join(names, ", "))
	}
	if len(nestedSuffix) > 1 {
		names := make([]string, 0, min(len(nestedSuffix), 5))
		for _, logical := range nestedSuffix {
			if len(names) < 5 {
				names = append(names, normalizeClass(logical))
			}
		}
		return fmt.Errorf("ambiguous class %q matches %d classes (%s); pass a fully qualified name", want, len(nestedSuffix), strings.Join(names, ", "))
	}
	if len(nestedSuffix) == 1 {
		chosenLogical := nestedSuffix[0]
		data, err := idx.readNestedClass(chosenLogical, budget)
		if err != nil {
			return fmt.Errorf("read %s: %w", chosenLogical, err)
		}
		class, err := parseClassBytes(data)
		if err != nil {
			return fmt.Errorf("parse %s: %w", chosenLogical, err)
		}
		result.Classes = append(result.Classes, convertClass(class))
		*selectedBytes = data
		*selectedName = displayName(class.GetClassName())
		return nil
	}
	return fmt.Errorf("class %q not found in %s", want, path)
}

func analyzeDirectory(ctx context.Context, root string, o javaOptions, result *schema.JavaResult, selectedBytes *[]byte, selectedName *string, budget *int64) error {
	limit := o.maxClasses()
	wantNorm := normalizeClass(o.Class)
	type dirMatch struct {
		name  string
		class *javajive.ClassObject
		data  []byte
		exact bool
	}
	var matches []dirMatch
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == ".git" || name == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		name := strings.ToLower(entry.Name())
		if !strings.HasSuffix(name, ".class") && !strings.HasSuffix(name, ".jar") {
			return nil
		}
		if o.Class == "" && limit > 0 && len(result.Classes) >= limit {
			return fs.SkipAll
		}
		if strings.HasSuffix(name, ".jar") {
			return nil
		}
		data, readErr := readBoundedFile(path, maxJavaClassBytes, budget)
		if readErr != nil {
			if strings.Contains(readErr.Error(), "exceeds") {
				return readErr
			}
			return nil
		}
		class, parseErr := parseClassBytes(data)
		if parseErr != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if class.GetClassName() == "" {
			class.SetSourceFileName(filepath.Base(rel))
		}
		if o.Class != "" {
			got := normalizeClass(class.GetClassName())
			if got == wantNorm {
				matches = append(matches, dirMatch{name: got, class: class, data: data, exact: true})
			} else if strings.HasSuffix(got, "."+wantNorm) {
				matches = append(matches, dirMatch{name: got, class: class, data: data})
			}
			return nil
		}
		result.TotalClasses++
		result.Classes = append(result.Classes, convertClass(class))
		return nil
	})
	if err != nil {
		return err
	}
	if o.Class != "" {
		if len(matches) == 0 {
			return fmt.Errorf("class %q not found under %s", o.Class, root)
		}
		var chosen *dirMatch
		for i := range matches {
			if matches[i].exact {
				chosen = &matches[i]
				break
			}
		}
		if chosen == nil {
			if len(matches) > 1 {
				sort.Slice(matches, func(i, j int) bool { return matches[i].name < matches[j].name })
				names := make([]string, 0, min(len(matches), 5))
				for i := 0; i < len(matches) && i < 5; i++ {
					names = append(names, matches[i].name)
				}
				return fmt.Errorf("ambiguous class %q matches %d classes (%s); pass a fully qualified name", o.Class, len(matches), strings.Join(names, ", "))
			}
			chosen = &matches[0]
		}
		result.TotalClasses = 1
		result.Classes = append(result.Classes, convertClass(chosen.class))
		*selectedBytes = chosen.data
		*selectedName = displayName(chosen.class.GetClassName())
	}
	return nil
}

func countDirectory(ctx context.Context, root string) (classes, jars int, err error) {
	entries := 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		entries++
		if entries > 5000 {
			return fs.SkipAll
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		name := strings.ToLower(entry.Name())
		switch {
		case strings.HasSuffix(name, ".class"):
			classes++
		case strings.HasSuffix(name, ".jar"), strings.HasSuffix(name, ".war"):
			jars++
		}
		return nil
	})
	return classes, jars, err
}

func readBoundedFile(path string, maxEntryBytes int64, remaining *int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > maxEntryBytes {
		return nil, fmt.Errorf("class file %s (%d bytes) exceeds maximum entry size %d bytes", path, info.Size(), maxEntryBytes)
	}
	capBytes := maxEntryBytes
	if remaining != nil {
		if *remaining <= 0 {
			return nil, fmt.Errorf("cumulative class read budget (%d bytes) exceeded", maxJavaArchiveTotalBytes)
		}
		if *remaining < capBytes {
			capBytes = *remaining
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, capBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxEntryBytes {
		return nil, fmt.Errorf("class file %s exceeds maximum entry size %d bytes", path, maxEntryBytes)
	}
	if remaining != nil {
		if int64(len(data)) > *remaining {
			return nil, fmt.Errorf("cumulative class read budget (%d bytes) exceeded", maxJavaArchiveTotalBytes)
		}
		*remaining -= int64(len(data))
	}
	return data, nil
}

func parseClassFileBounded(path string, budget *int64) (*javajive.ClassObject, []byte, error) {
	data, err := readBoundedFile(path, maxJavaClassBytes, budget)
	if err != nil {
		return nil, nil, err
	}
	class, err := parseClassBytes(data)
	if err != nil {
		return nil, nil, err
	}
	return class, data, nil
}

func parseClassBytes(data []byte) (*javajive.ClassObject, error) {
	class, err := javajive.ParseClass(data)
	if err != nil {
		return nil, err
	}
	// Parse fills the raw constant-pool indexes. The public helper resolves
	// names, descriptors and access flags; the decompiler calls it internally,
	// so listing must call it too.
	classparser.AddVerboseAndType(class, class)
	return class, nil
}

func readZipEntryBounded(entry *zip.File, maxEntryBytes int64, remaining *int64) ([]byte, error) {
	if entry.UncompressedSize64 > uint64(maxEntryBytes) {
		return nil, fmt.Errorf("archive entry %s (%d bytes) exceeds maximum entry size %d bytes", entry.Name, entry.UncompressedSize64, maxEntryBytes)
	}
	capBytes := maxEntryBytes
	if remaining != nil {
		if *remaining <= 0 {
			return nil, fmt.Errorf("archive cumulative decompression budget (%d bytes) exceeded at %s", maxJavaArchiveTotalBytes, entry.Name)
		}
		if *remaining < capBytes {
			capBytes = *remaining
		}
	}
	file, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, capBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxEntryBytes {
		return nil, fmt.Errorf("archive entry %s exceeds maximum entry size %d bytes", entry.Name, maxEntryBytes)
	}
	if remaining != nil {
		if int64(len(data)) > *remaining {
			return nil, fmt.Errorf("archive cumulative decompression budget (%d bytes) exceeded at %s", maxJavaArchiveTotalBytes, entry.Name)
		}
		*remaining -= int64(len(data))
	}
	return data, nil
}

func readZipEntryIntoBuffer(entry *zip.File, maxEntryBytes int64, remaining *int64, buf *bytes.Buffer) ([]byte, error) {
	if entry.UncompressedSize64 > uint64(maxEntryBytes) {
		return nil, fmt.Errorf("archive entry %s (%d bytes) exceeds maximum entry size %d bytes", entry.Name, entry.UncompressedSize64, maxEntryBytes)
	}
	capBytes := maxEntryBytes
	if remaining != nil {
		if *remaining <= 0 {
			return nil, fmt.Errorf("archive cumulative decompression budget (%d bytes) exceeded at %s", maxNestedContainerBytes, entry.Name)
		}
		if *remaining < capBytes {
			capBytes = *remaining
		}
	}
	file, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	buf.Reset()
	if entry.UncompressedSize64 > 0 && entry.UncompressedSize64 <= uint64(capBytes) {
		buf.Grow(int(entry.UncompressedSize64))
	}
	n, err := io.Copy(buf, io.LimitReader(file, capBytes+1))
	if err != nil {
		return nil, err
	}
	if n > maxEntryBytes {
		return nil, fmt.Errorf("archive entry %s exceeds maximum entry size %d bytes", entry.Name, maxEntryBytes)
	}
	if remaining != nil {
		if n > *remaining {
			return nil, fmt.Errorf("archive cumulative decompression budget (%d bytes) exceeded at %s", maxNestedContainerBytes, entry.Name)
		}
		*remaining -= n
	}
	return buf.Bytes(), nil
}

// parseAnyClassEntryName parses any .class entry path including synthetic
// descriptors (module-info.class, package-info.class), reporting isMeta=true
// for those descriptors so callers can count all .class entries accurately
// while filtering them out of normal class listings.
func parseAnyClassEntryName(name string, stripJMODPrefix bool) (logical string, release int, isMeta bool, ok bool) {
	clean := strings.TrimPrefix(strings.ReplaceAll(name, "\\", "/"), "/")
	lower := strings.ToLower(clean)
	if !strings.HasSuffix(lower, ".class") {
		return "", 0, false, false
	}
	switch {
	case strings.HasPrefix(lower, "meta-inf/versions/"):
		rest := clean[len("META-INF/versions/"):]
		slash := strings.IndexByte(rest, '/')
		if slash <= 0 {
			return "", 0, false, false
		}
		ver, err := strconv.Atoi(rest[:slash])
		if err != nil || ver <= 0 {
			return "", 0, false, false
		}
		release = ver
		clean = rest[slash+1:]
	case strings.HasPrefix(lower, "boot-inf/classes/"):
		clean = clean[len("BOOT-INF/classes/"):]
	case strings.HasPrefix(lower, "web-inf/classes/"):
		clean = clean[len("WEB-INF/classes/"):]
	case stripJMODPrefix && strings.HasPrefix(lower, "classes/"):
		clean = clean[len("classes/"):]
	}
	logical = strings.TrimSuffix(clean, ".class")
	base := strings.TrimSuffix(filepath.Base(strings.ToLower(clean)), ".class")
	if base == "" || logical == "" {
		return "", 0, false, false
	}
	isMeta = base == "module-info" || base == "package-info"
	return logical, release, isMeta, true
}

// parseClassEntryName extracts the logical internal class name and MR-JAR
// release number from a ZIP entry path. Handles standard JARs, Multi-Release
// JARs (META-INF/versions/<N>/...), Spring Boot/WAR trees (BOOT-INF/classes/,
// WEB-INF/classes/), and JMOD archives (classes/...).
func parseClassEntryName(name string, stripJMODPrefix bool) (logical string, release int, ok bool) {
	logical, release, isMeta, ok := parseAnyClassEntryName(name, stripJMODPrefix)
	if !ok || isMeta {
		return "", 0, false
	}
	return logical, release, true
}

func isClassFile(path string) bool {
	if strings.HasSuffix(strings.ToLower(path), ".class") {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [8]byte
	if _, err := f.ReadAt(hdr[:], 0); err != nil {
		return false
	}
	return hdr[0] == 0xca && hdr[1] == 0xfe && hdr[2] == 0xba && hdr[3] == 0xbe
}

func isJMOD(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [6]byte
	if _, err := f.ReadAt(hdr[:], 0); err != nil {
		return false
	}
	return hdr[0] == 'J' && hdr[1] == 'M' && hdr[2] == 0x01 && hdr[3] == 0x00 && hdr[4] == 'P' && hdr[5] == 'K'
}

func isJIMAGE(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [4]byte
	if _, err := f.ReadAt(hdr[:], 0); err != nil {
		return false
	}
	return (hdr[0] == 0xca && hdr[1] == 0xfe && hdr[2] == 0xda && hdr[3] == 0xda) ||
		(hdr[0] == 0xda && hdr[1] == 0xda && hdr[2] == 0xfe && hdr[3] == 0xca)
}

func translateJImageToTempJar(ctx context.Context, path string) (string, func(), error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	tempDir, err := os.MkdirTemp("", "reify-jimage-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tempDir) }
	jarPath := filepath.Join(tempDir, "modules.jar")
	if err := javajive.JImageToJar(path, jarPath); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("translate jimage %s: %w", path, err)
	}
	return jarPath, cleanup, nil
}

func isDEXOrAPK(path string) bool {
	kind, err := javajive.ClassifyInputFile(path)
	if err != nil {
		return false
	}
	return javajive.IsAndroidContainer(kind)
}

func detectAndroidFormat(path string) string {
	kind, err := javajive.ClassifyInputFile(path)
	if err != nil {
		return "apk"
	}
	if kind == javajive.ContainerDEX {
		return "dex"
	}
	return "apk"
}

func fastCountDEXHeader(r io.Reader) (int, bool) {
	var hdr [0x64]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, false
	}
	if hdr[0] != 'd' || hdr[1] != 'e' || hdr[2] != 'x' || hdr[3] != '\n' || hdr[7] != 0 {
		return 0, false
	}
	return int(binary.LittleEndian.Uint32(hdr[0x60:0x64])), true
}

func fastCountAndroidClasses(path, format string) (int, bool) {
	if format == "dex" {
		f, err := os.Open(path)
		if err != nil {
			return 0, false
		}
		defer f.Close()
		return fastCountDEXHeader(f)
	}
	if format != "apk" {
		return 0, false
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return 0, false
	}
	defer zr.Close()
	total := 0
	found := 0
	for _, zf := range zr.File {
		lower := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(zf.Name, "\\", "/"), "/"))
		if strings.Contains(lower, "/") || !strings.HasPrefix(lower, "classes") || !strings.HasSuffix(lower, ".dex") {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return 0, false
		}
		n, ok := fastCountDEXHeader(rc)
		_ = rc.Close()
		if !ok {
			return 0, false
		}
		total += n
		found++
	}
	return total, found > 0
}

func fastCountJImageClasses(path string) (int, error) {
	reader, err := javajive.OpenJImageFile(path)
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	seen := make(map[string]struct{}, len(reader.Entries()))
	for _, entry := range reader.Entries() {
		if entry.Directory || !strings.EqualFold(entry.Extension, "class") {
			continue
		}
		if entry.Base == "module-info" && entry.Parent == "" {
			continue
		}
		name := entry.Base + ".class"
		if entry.Parent != "" {
			name = entry.Parent + "/" + name
		}
		if logical, _, ok := parseClassEntryName(name, false); ok {
			seen[logical] = struct{}{}
		}
	}
	return len(seen), nil
}

func translateAndroidToTempJar(ctx context.Context, path string) (string, func(), error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	tempDir, err := os.MkdirTemp("", "reify-dex-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tempDir) }
	jarPath := filepath.Join(tempDir, "classes.jar")
	if _, err := javajive.DexFileToJarWithOptions(path, jarPath, javajive.DexConvertOptions{
		Policy: javajive.DexFailureRecover,
	}); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("translate android/dex %s: %w", path, err)
	}
	return jarPath, cleanup, nil
}

func normalizeClass(name string) string {
	return strings.ReplaceAll(strings.TrimSuffix(name, ".class"), "/", ".")
}

func displayName(internal string) string {
	return normalizeClass(internal)
}

func classMatches(class *javajive.ClassObject, want string) bool {
	got := normalizeClass(class.GetClassName())
	want = normalizeClass(want)
	return got == want || got == want+".class" || strings.HasSuffix(got, "."+want)
}

func convertClass(class *javajive.ClassObject) schema.JavaClass {
	if class == nil {
		return schema.JavaClass{}
	}
	return schema.JavaClass{
		ID:           "class:" + class.GetClassName(),
		Name:         displayName(class.GetClassName()),
		InternalName: class.GetClassName(),
		Super:        displayName(class.GetSupperClassName()),
		Interfaces:   interfaceNames(class),
		AccessFlags:  append([]string(nil), class.AccessFlagsVerbose...),
		Major:        int(class.MajorVersion),
		Minor:        int(class.MinorVersion),
		Fields:       convertMembers(class.Fields),
		Methods:      convertMembers(class.Methods),
		FieldCount:   len(class.Fields),
		MethodCount:  len(class.Methods),
		SourceFile:   sourceFile(class),
	}
}

func interfaceNames(class *javajive.ClassObject) []string {
	names := class.GetInterfacesName()
	if len(names) == 0 {
		return nil
	}
	result := make([]string, 0, len(names))
	for _, name := range names {
		result = append(result, displayName(name))
	}
	return result
}

func convertMembers(members []*classparser.MemberInfo) []schema.JavaMember {
	if len(members) == 0 {
		return nil
	}
	result := make([]schema.JavaMember, 0, len(members))
	for _, member := range members {
		result = append(result, schema.JavaMember{
			Name:        member.NameIndexVerbose,
			Descriptor:  member.DescriptorIndexVerbose,
			Type:        member.Type,
			AccessFlags: append([]string(nil), member.AccessFlagsVerbose...),
		})
	}
	return result
}

func sourceFile(class *javajive.ClassObject) string {
	for _, attribute := range class.Attributes {
		if source, ok := attribute.(*classparser.SourceFileAttribute); ok {
			return source.SourceFileIndexVerbose
		}
	}
	return ""
}
