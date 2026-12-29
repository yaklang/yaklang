package binary

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// The binary frontends cover inputs no source language frontend reads. They are
// registered as their own artifact languages:
//
//   - binary: reify lifts a native executable to LowIR, lowir2ssa builds SSA.
//   - jar:    the Java frontend opens the archive as a code source and
//     decompiles each class while it reads it. No source tree is written.
//
// Both produce ordinary SSA programs, so the scan, risk and persistence
// pipelines need no special case.
func init() {
	ssaapi.RegisterBinaryFrontend(ssaconfig.BINARY, ssaapi.BinaryFrontend{
		Match:   MatchNative,
		Compile: CompileNative,
	})
	ssaapi.RegisterBinaryFrontend(ssaconfig.JAR, ssaapi.BinaryFrontend{
		Match:   MatchJavaArchive,
		Compile: CompileJavaArchive,
	})
}

// The persisted program-name suffix names the frontend that built the
// program. The database key is (base, frontend, input), so the same stem never
// merges a native executable with an archive.
const (
	binaryKindNative = "native"
	binaryKindJar    = "jar"

	// maxBinaryProgramNameLen bounds the persisted program name. The unique
	// suffix is reserved before the human label is truncated.
	maxBinaryProgramNameLen = 160
	// binaryProgramHashLen is short enough for a log line and wide enough that
	// two inputs of one project practically never collide.
	binaryProgramHashLen = 10
)

// CompileNative builds one program per native executable under target.
func CompileNative(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
	return compileBinaryInputs(ctx, cfg, target, binaryKindNative, MatchNative, buildNativeBinaryProgram, extra...)
}

// CompileJavaArchive builds one program per jar/war/ear archive under target.
func CompileJavaArchive(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
	return compileBinaryInputs(ctx, cfg, target, binaryKindJar, MatchJavaArchive, buildJavaArchiveProgram, extra...)
}

// matchJavaArchive claims jar/war/ear inputs. The suffix decides cheaply and
// the zip magic prevents a renamed text file from entering the decompiler.
func MatchJavaArchive(ctx context.Context, path string) (bool, error) {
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
func MatchNative(ctx context.Context, path string) (bool, error) {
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

// compileBinaryInputs walks target, keeps the files match claims, and builds
// one program per input. A failing input is reported but does not stop the
// others, and the built programs are returned with the joined error so the scan
// can still use them.
func compileBinaryInputs(
	ctx context.Context,
	cfg *ssaconfig.Config,
	target string,
	kind string,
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
		name, display := binaryProgramName(baseName, target, input, kind, usedNames)
		log.Infof("[binary-kind] %s input %s program=%s display=%s", kind, input, name, display)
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

// binaryProgramName builds the persisted name and the display label of one
// binary input.
//
// The name is the database key: ir_programs.program_name is unique and a later
// --program scan reloads a program by this exact string, so it must stay unique
// for every (frontend, input) pair. The display label is only for logs; it
// keeps the historical shape base-binary-<path without extension>.
//
// The persisted name appends the frontend type and a digest over the frontend,
// the full untruncated program base and the full target-relative path including
// its extension, separated by NUL bytes. The base participates in the digest
// because two bases may share the whole truncated prefix; the path's extension
// participates because the display label drops it, so app and app.jar would
// otherwise normalize together. The digest is reserved before the label is
// truncated, so truncation can never merge two inputs.
func binaryProgramName(base, target, input, kind string, used map[string]struct{}) (name, display string) {
	rel := input
	if trimmed, ok := strings.CutPrefix(input, target+string(filepath.Separator)); ok {
		rel = trimmed
	}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		rel = filepath.Base(target)
	}
	relWithExt := filepath.ToSlash(rel)
	digest := sha256.Sum256([]byte(kind + "\x00" + base + "\x00" + relWithExt))
	hash := hex.EncodeToString(digest[:])[:binaryProgramHashLen]

	displayRel := strings.TrimSuffix(relWithExt, path.Ext(relWithExt))
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		default:
			return '.'
		}
	}, displayRel)
	cleaned = strings.Trim(cleaned, ".")
	if cleaned == "" {
		cleaned = "input"
	}
	display = base + "-binary-" + cleaned

	// Reserve the unique suffix first; the human label may shrink, the key
	// cannot.
	suffix := "-" + kind + "-" + hash
	budget := maxBinaryProgramNameLen - len(suffix)
	if budget < 1 {
		budget = 1
	}
	if len(display) > budget {
		display = strings.TrimRight(display[:budget], "-.")
	}
	if display == "" {
		display = "binary"
	}
	name = display + suffix

	// A filter over one target cannot produce the same (kind, path) twice. The
	// guard only covers a true digest collision or a caller reusing the map.
	if _, ok := used[name]; !ok {
		used[name] = struct{}{}
		return name, display
	}
	for i := 2; ; i++ {
		next := name + "-" + strconv.Itoa(i)
		if _, ok := used[next]; !ok {
			used[next] = struct{}{}
			return next, display
		}
	}
}

func cloneConfigWithOptions(base *ssaconfig.Config, options ...ssaconfig.Option) (*ssaconfig.Config, error) {
	if base == nil {
		return nil, utils.Errorf("base config is nil")
	}
	raw, err := base.ToJSONRaw()
	if err != nil {
		return nil, utils.Errorf("marshal config failed: %s", err)
	}
	cfg, err := ssaconfig.NewCLIScanConfig(ssaconfig.WithJsonRawConfig(raw))
	if err != nil {
		return nil, utils.Errorf("clone config failed: %s", err)
	}
	if err := cfg.Update(options...); err != nil {
		return nil, utils.Errorf("apply config options failed: %s", err)
	}
	return cfg, nil
}

func compileWithConfig(ctx context.Context, cfg *ssaconfig.Config, extra ...ssaconfig.Option) (*ssaapi.Program, error) {
	if cfg == nil {
		return nil, utils.Errorf("compile config is nil")
	}
	raw, err := cfg.ToJSONString()
	if err != nil {
		return nil, err
	}
	opts := []ssaconfig.Option{
		ssaconfig.WithConfigJson(raw),
		ssaconfig.WithContext(ctx),
		copyExtraInfo(cfg),
	}
	opts = append(opts, extra...)
	progs, err := ssaapi.ParseProject(opts...)
	if err != nil {
		return nil, err
	}
	if len(progs) == 0 || progs[0] == nil {
		return nil, utils.Errorf("compile result is empty")
	}
	return progs[0], nil
}

func copyExtraInfo(src *ssaconfig.Config) ssaconfig.Option {
	return func(dst *ssaconfig.Config) error {
		if src == nil || dst == nil {
			return nil
		}
		for key, values := range src.ExtraInfo {
			for _, value := range values {
				dst.SetExtraInfo(key, value)
			}
		}
		return nil
	}
}

func buildJavaArchiveProgram(ctx context.Context, cfg *ssaconfig.Config, path, programName string, extra ...ssaconfig.Option) (*ssaapi.Program, *ssaconfig.InputCoverage, error) {
	// The Java frontend opens the archive directly. The collector records each
	// class outcome while the frontend reads it, so no source tree is written.
	coverage := ssaconfig.NewInputCoverageCollector(path, string(ssaconfig.JAR))
	sourceConfig, err := cloneConfigWithOptions(cfg,
		ssaconfig.WithContext(ctx),
		ssaconfig.WithProjectLanguage(ssaconfig.JAVA),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceJar),
		ssaconfig.WithCodeSourceLocalFile(path),
		ssaconfig.WithCodeSourceJarRecursiveParse(true),
		ssaconfig.WithSetProgramName(programName),
		ssaconfig.WithInputCoverageCollector(coverage),
	)
	if err != nil {
		return nil, nil, err
	}
	compiled, err := compileWithConfig(ctx, sourceConfig, extra...)
	record := coverage.Coverage()
	if err == nil && record.Scanned == 0 {
		// An archive with no scannable source is a failed input. The batch
		// caller keeps this coverage record and continues with the rest.
		err = utils.Errorf(
			"Java archive %s produced no Java source (failed: %d, excluded: %d, reasons: %s)",
			path, record.Failed, record.Excluded, strings.Join(record.Reasons, ", "),
		)
	}
	if err != nil {
		return nil, &record, err
	}
	return scanReadyProgram(compiled), &record, nil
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
		return nil, nativeCoverage(path, err), err
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		err := utils.Errorf("binary lift of %s produced no SSA program", path)
		return nil, nativeCoverage(path, err), err
	}
	log.Infof("[binary-kind] lifted %s: functions=%d blocks=%d values=%d program=%s",
		path, result.Functions, result.Blocks, result.Values, programName)
	if memory {
		return ssaapi.NewProgram(result.Program, nil), nativeCoverage(path, nil), nil
	}
	if err := result.Program.SaveToDatabase(); err != nil {
		return nil, nativeCoverage(path, err), err
	}
	prog, err := ssaapi.FromDatabase(programName)
	if err != nil {
		return nil, nativeCoverage(path, err), err
	}
	return prog, nativeCoverage(path, nil), nil
}

// nativeCoverage records one executable: a lifted executable is one scannable
// input, and a lift failure is one failed input with its reason.
func nativeCoverage(path string, err error) *ssaconfig.InputCoverage {
	coverage := &ssaconfig.InputCoverage{
		Input:    path,
		Language: string(ssaconfig.BINARY),
		Scanned:  1,
	}
	if err != nil {
		coverage.Scanned = 0
		coverage.Failed = 1
		coverage.Partial = true
		coverage.Reasons = []string{err.Error()}
	}
	return coverage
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
