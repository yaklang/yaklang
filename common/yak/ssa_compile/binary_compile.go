package ssa_compile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yaklang/javajive/classparser"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// The binary frontends cover inputs no source language frontend reads. They are
// registered as their own artifact languages:
//
//   - binary: reify lifts a native executable to LowIR, lowir2ssa builds SSA.
//   - jar:    the archive is decompiled to a temporary Java source tree, and the
//     Java language frontend compiles that tree. The decompiler is a
//     preprocessing step here, not a branch inside java2ssa.
//
// Both produce ordinary SSA programs, so the scan, risk and persistence
// pipelines need no special case.
func init() {
	ssaapi.LanguageBuilderCreater[ssaconfig.BINARY] = []ssaapi.LanguageBuilder{{
		Kind:    ssaapi.LanguageKindBinary,
		Compile: compileNativeBinaries,
		Match:   matchNativeBinary,
	}}
	ssaapi.LanguageBuilderCreater[ssaconfig.JAR] = []ssaapi.LanguageBuilder{{
		Kind:    ssaapi.LanguageKindBinary,
		Compile: compileJavaArchives,
		Match:   matchJavaArchive,
	}}
}

// compileNativeBinaries builds one program per native executable under target.
func compileNativeBinaries(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
	return compileBinaryInputs(ctx, cfg, target, matchNativeBinary, buildNativeBinaryProgram, extra...)
}

// compileJavaArchives builds one program per jar/war/ear archive under target.
func compileJavaArchives(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
	return compileBinaryInputs(ctx, cfg, target, matchJavaArchive, buildJavaArchiveProgram, extra...)
}

// matchJavaArchive claims jar/war/ear inputs. The suffix decides cheaply and
// the zip magic prevents a renamed text file from entering the decompiler.
func matchJavaArchive(ctx context.Context, path string) (bool, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jar", ".war", ".ear":
	default:
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	file, err := os.Open(path)
	if err != nil {
		return false, utils.Wrapf(err, "open Java archive %s", path)
	}
	defer file.Close()
	var magic [4]byte
	if _, err := io.ReadFull(file, magic[:]); err != nil {
		return false, nil
	}
	return bytes.Equal(magic[:], []byte{'P', 'K', 0x03, 0x04}) ||
		bytes.Equal(magic[:], []byte{'P', 'K', 0x05, 0x06}), nil
}

// matchNativeBinary claims files a reify loader recognises by header. A file
// with no native header is not an error: most files in a project are not
// binaries, so detection reports "no match" instead of failing the walk.
func matchNativeBinary(ctx context.Context, path string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, nil
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return false, nil
	}
	if _, err := reify.Check(ctx, path); err != nil {
		log.Debugf("[binary-kind] %s is not a native binary: %v", path, err)
		return false, nil
	}
	return true, nil
}

// preparedJavaArchive is the decompiled source tree of one archive.
//
// Dir and Cleanup are empty when no member produced scannable source.
// Coverage is set in both cases, so a failed archive can still be reported.
type preparedJavaArchive struct {
	Dir      string
	Cleanup  func()
	Coverage ssaconfig.InputCoverage
}

// prepareJavaArchive decompiles every class member into real .java files under
// one temporary directory and returns that tree.
//
// The Java frontend is not involved here: it receives the same plain source
// tree it would receive for any Java project.
func prepareJavaArchive(ctx context.Context, path string) (*preparedJavaArchive, error) {
	// A jar reader presents class entries as decompiled Java source. It is the
	// same reader the Java frontend uses for an archive code source, but here it
	// is only the preprocessing step: the result is written as real .java files
	// and the Java frontend compiles a plain source tree.
	jarFS, err := javaclassparser.NewJarFSFromLocalWithOptions(path, true)
	if err != nil {
		return nil, utils.Wrapf(err, "open Java archive %s", path)
	}
	jarFS.SetRetainUnprovedSource(true)
	expanded := filesys.NewUnifiedFS(jarFS,
		filesys.WithUnifiedFsExtMap(".class", ".java"),
	)
	parent := consts.GetDefaultYakitBaseTempDir()
	if parent == "" {
		parent = os.TempDir()
	}
	dir, err := os.MkdirTemp(parent, "java-decompile-*")
	if err != nil {
		return nil, utils.Wrapf(err, "create Java decompile directory")
	}
	stats, err := materializeJavaSources(ctx, expanded, jarFS, dir)
	coverage := newArchiveCoverage(path, stats)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, utils.Wrapf(err, "decompile Java archive %s", path)
	}
	if stats.Written == 0 {
		_ = os.RemoveAll(dir)
		// The archive produced no scannable source, but the coverage record is
		// still the only account of why. Return it with the error so a batch
		// scan can report this input instead of silently omitting it.
		return &preparedJavaArchive{Coverage: coverage}, utils.Errorf(
			"Java archive %s produced no Java source (failed: %d, excluded: %d, reasons: %s)",
			path, len(stats.Failures), stats.Excluded, summarizeFailures(stats.Reasons()),
		)
	}
	// A partial archive still scans its successful members; the counts and the
	// reasons travel with the prepared tree so the scan record can say so.
	if coverage.Partial {
		log.Warnf(
			"[binary-kind] decompiled Java archive %s partially: scanned=%d degraded=%d excluded=%d failed=%d reasons=%s",
			path, stats.Written, stats.Degraded, stats.Excluded, len(stats.Failures), summarizeFailures(stats.Reasons()),
		)
	} else {
		log.Infof("[binary-kind] decompiled Java archive %s: java=%d excluded=%d dir=%s", path, stats.Written, stats.Excluded, dir)
	}
	return &preparedJavaArchive{
		Dir:      dir,
		Coverage: coverage,
		Cleanup: func() {
			if err := os.RemoveAll(dir); err != nil {
				log.Warnf("[binary-kind] remove decompiled tree %s: %v", dir, err)
			}
		},
	}, nil
}

// classOutcomeReader is the typed class-entry boundary of an archive. The
// plain filesystem read returns only Source, so a fallback comment would look
// like a successful decompile; keeping the outcome preserves the status and
// diagnostics the coverage record needs.
type classOutcomeReader interface {
	ReadClassOutcome(name string) (javaclassparser.ClassDecompileOutcome, error)
}

// javaMaterializeResult counts what the archive materializer produced.
//
// Written members have real Java source and are scanned, including members
// whose source is degraded (Partial status). Failures produced no source at
// all, so they are not scanned. Excluded members were skipped on purpose and
// do not make the archive partial; degraded members do.
type javaMaterializeResult struct {
	Written  int
	Degraded int
	Excluded int
	Failures []string
	Warnings []string
}

// Reasons returns every reason the archive is not a clean full scan.
func (r javaMaterializeResult) Reasons() []string {
	reasons := make([]string, 0, len(r.Failures)+len(r.Warnings))
	reasons = append(reasons, r.Failures...)
	reasons = append(reasons, r.Warnings...)
	return reasons
}

// materializeJavaSources writes every decompiled class as a .java file. It
// returns how many files were written, how many were degraded, how many members
// were intentionally excluded (module descriptors), and the unexpected failures
// with their reasons. A failed member does not stop the others: the successful
// classes are still written and the reasons are reported as partial coverage.
func materializeJavaSources(ctx context.Context, fsys fi.FileSystem, outcomes classOutcomeReader, dir string) (javaMaterializeResult, error) {
	var result javaMaterializeResult
	err := filesys.Recursive(".",
		filesys.WithFileSystem(fsys),
		filesys.WithContext(ctx),
		filesys.WithFileStat(func(name string, info os.FileInfo) error {
			if info == nil || info.IsDir() {
				return nil
			}
			if !strings.EqualFold(filepath.Ext(name), ".class") && !strings.EqualFold(filepath.Ext(name), ".java") {
				return nil
			}
			if isJavaModuleDescriptor(name) {
				result.Excluded++
				return nil
			}
			outcome, memberName, readErr := readJavaMember(fsys, outcomes, name)
			if readErr != nil {
				result.Failures = append(result.Failures, memberName+": "+readErr.Error())
				return nil
			}
			switch outcome.Status {
			case javaclassparser.ClassDecompileFallback:
				// A fallback is a diagnostic comment, not a class body. Writing
				// it would make the Java frontend count an empty member as a
				// successful scan.
				result.Failures = append(result.Failures, fallbackReason(memberName, outcome))
				return nil
			case javaclassparser.ClassDecompilePartial:
				// The source is usable but some members are stubs. It is
				// scanned, and the archive must still be reported as partial.
				result.Degraded++
				result.Warnings = append(result.Warnings, degradedReason(memberName, outcome))
			}
			source := outcome.Source
			if len(bytes.TrimSpace(source)) == 0 {
				result.Failures = append(result.Failures, memberName+": decompiled to empty source")
				return nil
			}
			rel := strings.TrimSuffix(memberName, filepath.Ext(memberName)) + ".java"
			target, pathErr := safeJoin(dir, rel)
			if pathErr != nil {
				result.Failures = append(result.Failures, memberName+": "+pathErr.Error())
				return nil
			}
			if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr != nil {
				result.Failures = append(result.Failures, memberName+": "+mkErr.Error())
				return nil
			}
			if wErr := os.WriteFile(target, source, 0o644); wErr != nil {
				result.Failures = append(result.Failures, memberName+": "+wErr.Error())
				return nil
			}
			result.Written++
			return nil
		}))
	return result, err
}

// readJavaMember reads one member through the typed outcome when the archive
// exposes it. The walk sees virtual .java names. A real .java member wins, as
// it does in the unified archive filesystem; otherwise the virtual name maps
// back to the .class entry the decompiler owns. The returned name is the
// archive member the outcome belongs to, which is what coverage reasons should
// mention.
func readJavaMember(fsys fi.FileSystem, outcomes classOutcomeReader, name string) (javaclassparser.ClassDecompileOutcome, string, error) {
	if outcomes != nil {
		candidates := []string{name}
		if strings.EqualFold(filepath.Ext(name), ".java") {
			candidates = []string{name, strings.TrimSuffix(name, filepath.Ext(name)) + ".class"}
		}
		for _, candidate := range candidates {
			outcome, err := outcomes.ReadClassOutcome(candidate)
			if err == nil {
				return outcome, candidate, nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				return javaclassparser.ClassDecompileOutcome{}, candidate, err
			}
		}
	}
	source, err := fsys.ReadFile(name)
	if err != nil {
		return javaclassparser.ClassDecompileOutcome{}, name, err
	}
	return javaclassparser.ClassDecompileOutcome{Source: source, Status: javaclassparser.ClassDecompileComplete}, name, nil
}

// fallbackReason names the member and the diagnostics that made the decompiler
// return a non-scannable comment.
func fallbackReason(name string, outcome javaclassparser.ClassDecompileOutcome) string {
	detail := diagnosticSummary(outcome)
	if detail == "" {
		detail = "decompiler returned a fallback comment"
	}
	return name + ": " + detail
}

// degradedReason explains why a written member is partial without counting it
// as a failure.
func degradedReason(name string, outcome javaclassparser.ClassDecompileOutcome) string {
	detail := diagnosticSummary(outcome)
	if detail == "" {
		if len(outcome.StubMethods) > 0 {
			detail = fmt.Sprintf("%d stub methods", len(outcome.StubMethods))
		} else {
			detail = "partial decompile"
		}
	}
	return name + ": decompiled partially: " + detail
}

func diagnosticSummary(outcome javaclassparser.ClassDecompileOutcome) string {
	parts := make([]string, 0, len(outcome.Diagnostics))
	for _, diagnostic := range outcome.Diagnostics {
		switch {
		case diagnostic.Code == "":
			parts = append(parts, diagnostic.Message)
		case strings.HasPrefix(diagnostic.Message, diagnostic.Code+":"):
			// Some diagnostics already carry their code in the message.
			parts = append(parts, diagnostic.Message)
		default:
			parts = append(parts, diagnostic.Code+": "+diagnostic.Message)
		}
	}
	return strings.Join(parts, "; ")
}

// newArchiveCoverage builds the structured record for one archive. Excluded
// members are intentional (module descriptors); failed members are unexpected
// read or decompile errors. A failed or degraded member makes the record
// Partial while the successful classes stay in the program. The record names
// the jar frontend that handled the input; the compiled program itself is Java.
func newArchiveCoverage(path string, stats javaMaterializeResult) ssaconfig.InputCoverage {
	return ssaconfig.InputCoverage{
		Input:    path,
		Language: string(ssaconfig.JAR),
		Scanned:  stats.Written,
		Excluded: stats.Excluded,
		Failed:   len(stats.Failures),
		Reasons:  stats.Reasons(),
		Partial:  len(stats.Failures) > 0 || stats.Degraded > 0,
	}
}

// summarizeFailures keeps a log or error line readable when many members fail.
func summarizeFailures(failures []string) string {
	const limit = 3
	if len(failures) <= limit {
		return strings.Join(failures, "; ")
	}
	return strings.Join(failures[:limit], "; ") + fmt.Sprintf("; ... (%d more)", len(failures)-limit)
}

func isJavaModuleDescriptor(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	return base == "module-info.class" || base == "module-info.java"
}

// safeJoin refuses a member path that would escape the decompile directory.
func safeJoin(root, rel string) (string, error) {
	cleaned := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", utils.Errorf("archive member %q escapes the output directory", rel)
	}
	return filepath.Join(root, cleaned), nil
}

// compileBinaryInputs walks target, keeps the files match claims, and builds
// one program per input. A failing input is reported but does not stop the
// others, and the built programs are returned with the joined error so the scan
// can still use them.
func compileBinaryInputs(
	ctx context.Context,
	cfg *ssaconfig.Config,
	target string,
	match func(ctx context.Context, path string) (bool, error),
	build func(ctx context.Context, cfg *ssaconfig.Config, path, programName string, extra ...ssaconfig.Option) (*ssaapi.Program, *ssaconfig.InputCoverage, error),
	extra ...ssaconfig.Option,
) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
	if cfg == nil {
		return nil, nil, utils.Error("binary frontend: config is nil")
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, nil, utils.Error("binary frontend requires a local target")
	}
	inputs, err := discoverBinaryInputs(ctx, cfg, target, match)
	if err != nil {
		return nil, nil, err
	}
	if len(inputs) == 0 {
		return nil, nil, ssaapi.ErrNoFoundCompiledFile
	}
	log.Infof("[binary-kind] %d input(s) under %s", len(inputs), target)

	baseName := strings.TrimSpace(cfg.GetProgramName())
	if baseName == "" {
		baseName = strings.TrimSpace(cfg.GetProjectName())
	}
	if baseName == "" {
		baseName = "binary-project"
	}

	var (
		programs  []*ssaapi.Program
		coverages []ssaconfig.InputCoverage
		errs      error
	)
	usedNames := make(map[string]struct{}, len(inputs))
	for _, input := range inputs {
		if ctxErr := ctx.Err(); ctxErr != nil {
			errs = utils.JoinErrors(errs, ctxErr)
			break
		}
		name := binaryProgramName(baseName, target, input, usedNames)
		prog, coverage, buildErr := build(ctx, cfg, input, name, extra...)
		if coverage != nil {
			// Record the input's coverage before handling the error: a failed
			// archive must still name itself in the report, or a directory scan
			// would list only the inputs that happened to succeed.
			coverages = append(coverages, *coverage)
		}
		if buildErr != nil {
			wrapped := utils.Wrapf(buildErr, "compile binary input %s", input)
			log.Errorf("[binary-kind] %v", wrapped)
			errs = utils.JoinErrors(errs, wrapped)
			continue
		}
		if prog != nil {
			programs = append(programs, prog)
		}
	}
	return programs, coverages, errs
}

func discoverBinaryInputs(ctx context.Context, cfg *ssaconfig.Config, target string, match func(ctx context.Context, path string) (bool, error)) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, utils.Wrapf(err, "inspect binary target %s", target)
	}
	if !info.IsDir() {
		matched, matchErr := match(ctx, target)
		if matchErr != nil || !matched {
			return nil, matchErr
		}
		return []string{target}, nil
	}

	exclude := ssaconfig.BuildCompileExcludeFunc(
		cfg.GetCompileExcludeFiles(),
		target,
		!cfg.GetCompileDisableDefaultExcludes(),
	)
	inputs := make([]string, 0)
	err = filesys.Recursive(".",
		filesys.WithFileSystem(filesys.NewRelLocalFs(target)),
		filesys.WithContext(ctx),
		filesys.WithDirStat(func(name string, info os.FileInfo) error {
			if name == "." || info == nil {
				return nil
			}
			if exclude != nil && exclude(name) {
				return filesys.SkipDir
			}
			return nil
		}),
		filesys.WithFileStat(func(name string, info os.FileInfo) error {
			if info == nil || info.IsDir() {
				return nil
			}
			if exclude != nil && exclude(name) {
				return nil
			}
			full := filepath.Join(target, filepath.FromSlash(name))
			matched, matchErr := match(ctx, full)
			if matchErr != nil {
				log.Debugf("[binary-kind] match %s: %v", full, matchErr)
				return nil
			}
			if matched {
				inputs = append(inputs, full)
			}
			return nil
		}),
	)
	if err != nil {
		return nil, utils.Wrapf(err, "walk binary target %s", target)
	}
	return inputs, nil
}

// binaryProgramName keeps the input name visible while guaranteeing a unique
// program row: the target-relative path is sanitized, and a collision gets a
// numeric suffix.
func binaryProgramName(base, target, input string, used map[string]struct{}) string {
	rel := input
	if trimmed, ok := strings.CutPrefix(input, target+string(filepath.Separator)); ok {
		rel = trimmed
	}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		rel = filepath.Base(target)
	}
	rel = strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel))
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		default:
			return '.'
		}
	}, rel)
	cleaned = strings.Trim(cleaned, ".")
	if cleaned == "" {
		cleaned = "input"
	}
	candidate := base + "-binary-" + cleaned
	if len(candidate) > 160 {
		candidate = candidate[:160]
	}
	if _, ok := used[candidate]; !ok {
		used[candidate] = struct{}{}
		return candidate
	}
	for i := 2; ; i++ {
		next := candidate + "-" + strconv.Itoa(i)
		if _, ok := used[next]; !ok {
			used[next] = struct{}{}
			return next
		}
	}
}

func buildJavaArchiveProgram(ctx context.Context, cfg *ssaconfig.Config, path, programName string, extra ...ssaconfig.Option) (*ssaapi.Program, *ssaconfig.InputCoverage, error) {
	prepared, err := prepareJavaArchive(ctx, path)
	if err != nil {
		var coverage *ssaconfig.InputCoverage
		if prepared != nil {
			// An archive with no scannable source still knows what it covered.
			// The batch caller records that record next to the error.
			coverage = &prepared.Coverage
		}
		return nil, coverage, err
	}
	if prepared.Cleanup != nil {
		defer prepared.Cleanup()
	}

	sourceConfig, err := cloneConfigWithOptions(cfg,
		ssaconfig.WithContext(ctx),
		ssaconfig.WithProjectLanguage(ssaconfig.JAVA),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(prepared.Dir),
		ssaconfig.WithSetProgramName(programName),
	)
	if err != nil {
		return nil, nil, err
	}
	// Compile in process: the decompiled tree is plain Java source and the
	// Java frontend is selected explicitly. The scan's struct options (when the
	// caller runs the struct stage) arrive through extra.
	compiled, err := CompileWithConfig(ctx, sourceConfig, extra...)
	if err != nil {
		return nil, nil, err
	}
	coverage := prepared.Coverage
	return scanReadyProgram(compiled), &coverage, nil
}

// buildNativeBinaryProgram lifts the executable through reify and returns a
// scan-ready program. The lift writes to the database cache unless the scan
// asked for memory mode.
func buildNativeBinaryProgram(ctx context.Context, cfg *ssaconfig.Config, path, programName string, _ ...ssaconfig.Option) (*ssaapi.Program, *ssaconfig.InputCoverage, error) {
	memory := cfg.GetCompileMemory()
	options := []reify.Option{
		reify.WithMode(reify.ModeSSAIR),
		reify.WithProgramName(programName),
	}
	if memory {
		options = append(options, reify.WithProgramCache(ssa.ProgramCacheMemory))
	} else {
		options = append(options, reify.WithProgramCache(ssa.ProgramCacheDBWrite))
	}
	result, err := reify.Lift(ctx, path, options...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		return nil, nil, utils.Errorf("binary lift of %s produced no SSA program", path)
	}
	log.Infof("[binary-kind] lifted %s: functions=%d blocks=%d values=%d program=%s",
		path, result.Functions, result.Blocks, result.Values, programName)
	if memory {
		return ssaapi.NewProgram(result.Program, nil), nil, nil
	}
	if err := result.Program.SaveToDatabase(); err != nil {
		return nil, nil, err
	}
	prog, err := ssaapi.FromDatabase(programName)
	if err != nil {
		return nil, nil, err
	}
	return prog, nil, nil
}

// scanReadyProgram closes the compile-time cache the way the scan pipeline
// does: SSA rules must read a DBRead program. A memory program is returned
// unchanged.
func scanReadyProgram(prog *ssaapi.Program) *ssaapi.Program {
	if prog == nil || prog.Program == nil {
		return prog
	}
	if prog.Program.DatabaseKind == ssa.ProgramCacheMemory {
		return prog
	}
	if strings.TrimSpace(prog.GetProgramName()) == "" {
		return prog
	}
	return ssaapi.ReloadProgramFromDatabase(prog)
}
