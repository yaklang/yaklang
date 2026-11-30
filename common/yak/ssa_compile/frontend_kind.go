package ssa_compile

import (
	"bytes"
	"context"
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
	"github.com/yaklang/yaklang/common/yak/syntaxflow_scan"
)

// This file registers the two frontend kinds this build can run.
//
// The source kind is the historical path: every registered language builder,
// selected by language detection. The binary kind covers every non-source
// input. It has two sub-types, and the sub-type never leaves this package:
//
//   - native:        reify lifts the executable to LowIR, lowir2ssa builds SSA.
//   - java-archive:  the archive is decompiled to a temporary Java source tree,
//     and the Java language frontend compiles that tree. The decompiler is a
//     preprocessing step of the registration, not a branch inside java2ssa.
//
// Both binary sub-types produce ordinary SSA programs, so the scan, risk and
// persistence pipelines need no special case. Only ir_programs.frontend_kind
// records that the program came from the binary kind.

const (
	binarySubtypeNative      = "native"
	binarySubtypeJavaArchive = "java-archive"
)

func init() {
	ssaapi.MustRegisterFrontendKind(ssaapi.FrontendKindRegistration{
		Kind:     ssaconfig.FrontendKindBinary,
		Subtype:  binarySubtypeJavaArchive,
		Language: ssaconfig.JAVA,
		Match:    matchJavaArchive,
		Prepare:  prepareJavaArchive,
		Describe: "Java archive decompiled to Java source and compiled by the Java frontend",
	})
	ssaapi.MustRegisterFrontendKind(ssaapi.FrontendKindRegistration{
		Kind:     ssaconfig.FrontendKindBinary,
		Subtype:  binarySubtypeNative,
		Language: ssaconfig.C,
		Match:    matchNativeBinary,
		Describe: "native executable lifted through reify (LowIR -> SSA)",
	})
	syntaxflow_scan.CompileBinaryProject = compileBinaryProject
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

// prepareJavaArchive decompiles every class member into real .java files under
// one temporary directory and returns that tree with the Java frontend selected.
//
// The Java frontend is not involved here: it receives the same plain source
// tree it would receive for any Java project. The decompiler choice therefore
// belongs to this registration, not to the language frontend.
func prepareJavaArchive(ctx context.Context, path string) (*ssaapi.FrontendKindPrepared, error) {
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
	dir, err := os.MkdirTemp(parent, "java-decompile-"+safeTempName(filepath.Base(path))+"-*")
	if err != nil {
		return nil, utils.Wrapf(err, "create Java decompile directory")
	}
	written, skipped, err := materializeJavaSources(ctx, expanded, dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, utils.Wrapf(err, "decompile Java archive %s", path)
	}
	if written == 0 {
		_ = os.RemoveAll(dir)
		return nil, utils.Errorf("Java archive %s produced no Java source (skipped classes: %d)", path, skipped)
	}
	log.Infof("[binary-kind] decompiled Java archive %s: java=%d skipped=%d dir=%s", path, written, skipped, dir)
	return &ssaapi.FrontendKindPrepared{
		Language: ssaconfig.JAVA,
		LocalDir: dir,
		Cleanup: func() {
			if err := os.RemoveAll(dir); err != nil {
				log.Warnf("[binary-kind] remove decompiled tree %s: %v", dir, err)
			}
		},
	}, nil
}

// materializeJavaSources writes every decompiled class as a .java file. It
// returns how many files were written and how many members were skipped
// (synthetic-only classes, module descriptors, unreadable members).
func materializeJavaSources(ctx context.Context, fsys fi.FileSystem, dir string) (written, skipped int, err error) {
	err = filesys.Recursive(".",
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
				skipped++
				return nil
			}
			source, readErr := fsys.ReadFile(name)
			if readErr != nil {
				log.Debugf("[binary-kind] decompile %s: %v", name, readErr)
				skipped++
				return nil
			}
			if len(bytes.TrimSpace(source)) == 0 {
				skipped++
				return nil
			}
			rel := strings.TrimSuffix(name, filepath.Ext(name)) + ".java"
			target, pathErr := safeJoin(dir, rel)
			if pathErr != nil {
				skipped++
				log.Warnf("[binary-kind] skip %s: %v", name, pathErr)
				return nil
			}
			if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr != nil {
				return utils.Wrapf(mkErr, "create %s", filepath.Dir(target))
			}
			if wErr := os.WriteFile(target, source, 0o644); wErr != nil {
				return utils.Wrapf(wErr, "write %s", target)
			}
			written++
			return nil
		}))
	return written, skipped, err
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

func safeTempName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > 48 {
		out = out[:48]
	}
	if out == "" {
		out = "archive"
	}
	return out
}

// compileBinaryProject is the syntaxflow_scan hook: it builds one program per
// binary input of the project. A failing input is reported but does not stop
// the other inputs, and the successfully built programs are returned with the
// joined error so the scan can still use them.
func compileBinaryProject(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*ssaapi.Program, error) {
	if cfg == nil {
		return nil, utils.Error("binary frontend: config is nil")
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, utils.Error("binary frontend requires a local target")
	}
	inputs, err := discoverBinaryInputs(ctx, cfg, target)
	if err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return nil, ssaapi.ErrNoFoundCompiledFile
	}
	log.Infof("[binary-kind] %d input(s) under %s: %s", len(inputs), target, describeBinaryInputs(inputs))

	baseName := strings.TrimSpace(cfg.GetProgramName())
	if baseName == "" {
		baseName = strings.TrimSpace(cfg.GetProjectName())
	}
	if baseName == "" {
		baseName = "binary-project"
	}

	var (
		programs []*ssaapi.Program
		errs     error
	)
	usedNames := make(map[string]struct{}, len(inputs))
	for _, input := range inputs {
		if ctxErr := ctx.Err(); ctxErr != nil {
			errs = utils.JoinErrors(errs, ctxErr)
			break
		}
		name := binaryProgramName(baseName, target, input.Path, usedNames)
		prog, buildErr := buildBinaryProgram(ctx, cfg, input, name, extra...)
		if buildErr != nil {
			wrapped := utils.Wrapf(buildErr, "compile binary input %s (subtype %s)", input.Path, input.Subtype)
			log.Errorf("[binary-kind] %v", wrapped)
			errs = utils.JoinErrors(errs, wrapped)
			continue
		}
		if prog != nil {
			programs = append(programs, prog)
		}
	}
	return programs, errs
}

type binaryInput struct {
	Path    string
	Subtype string
}

func discoverBinaryInputs(ctx context.Context, cfg *ssaconfig.Config, target string) ([]binaryInput, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, utils.Wrapf(err, "inspect binary target %s", target)
	}
	if !info.IsDir() {
		reg, err := ssaapi.MatchBinaryInput(ctx, target)
		if err != nil {
			return nil, err
		}
		if reg == nil {
			return nil, nil
		}
		return []binaryInput{{Path: target, Subtype: reg.Subtype}}, nil
	}

	exclude := ssaconfig.BuildCompileExcludeFunc(
		cfg.GetCompileExcludeFiles(),
		target,
		!cfg.GetCompileDisableDefaultExcludes(),
	)
	inputs := make([]binaryInput, 0)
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
			reg, matchErr := ssaapi.MatchBinaryInput(ctx, full)
			if matchErr != nil {
				log.Debugf("[binary-kind] match %s: %v", full, matchErr)
				return nil
			}
			if reg != nil {
				inputs = append(inputs, binaryInput{Path: full, Subtype: reg.Subtype})
			}
			return nil
		}),
	)
	if err != nil {
		return nil, utils.Wrapf(err, "walk binary target %s", target)
	}
	return inputs, nil
}

func describeBinaryInputs(inputs []binaryInput) string {
	parts := make([]string, 0, len(inputs))
	for _, input := range inputs {
		if len(parts) == 8 {
			parts = append(parts, "...")
			break
		}
		parts = append(parts, input.Subtype+":"+filepath.Base(input.Path))
	}
	return strings.Join(parts, ", ")
}

// binaryProgramName keeps the input name visible while guaranteeing a unique
// program row: the target-relative path is sanitized, and a collision gets a
// numeric suffix.
func binaryProgramName(base, target, input string, used map[string]struct{}) string {
	rel := input
	if absTarget, err := filepath.Abs(target); err == nil {
		if absInput, err := filepath.Abs(input); err == nil {
			if r, err := filepath.Rel(absTarget, absInput); err == nil && !strings.HasPrefix(r, "..") {
				rel = r
			}
		}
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

// buildBinaryProgram dispatches one input to its sub-type builder.
func buildBinaryProgram(ctx context.Context, cfg *ssaconfig.Config, input binaryInput, programName string, extra ...ssaconfig.Option) (*ssaapi.Program, error) {
	switch input.Subtype {
	case binarySubtypeJavaArchive:
		return buildJavaArchiveProgram(ctx, cfg, input.Path, programName, extra...)
	case binarySubtypeNative:
		return buildNativeBinaryProgram(ctx, cfg, input.Path, programName)
	default:
		return nil, utils.Errorf("binary frontend has no builder for subtype %q", input.Subtype)
	}
}

// buildJavaArchiveProgram decompiles the archive, compiles the resulting Java
// tree with the Java language frontend, and returns a scan-ready program.
func buildJavaArchiveProgram(ctx context.Context, cfg *ssaconfig.Config, path, programName string, extra ...ssaconfig.Option) (*ssaapi.Program, error) {
	prepared, err := prepareJavaArchive(ctx, path)
	if err != nil {
		return nil, err
	}
	if prepared.Cleanup != nil {
		defer prepared.Cleanup()
	}

	sourceConfig, err := cloneConfigWithOptions(cfg,
		ssaconfig.WithContext(ctx),
		ssaconfig.WithFrontendKind(ssaconfig.FrontendKindBinary),
		ssaconfig.WithProjectLanguage(ssaconfig.JAVA),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(prepared.LocalDir),
		ssaconfig.WithSetProgramName(programName),
	)
	if err != nil {
		return nil, err
	}
	// Compile in process: the decompiled tree is plain Java source and the
	// Java frontend is selected explicitly. The scan's struct options (when the
	// caller runs the struct stage) arrive through extra.
	compiled, err := CompileWithConfig(ctx, sourceConfig, extra...)
	if err != nil {
		return nil, err
	}
	return scanReadyProgram(compiled), nil
}

// buildNativeBinaryProgram lifts the executable through reify and returns a
// scan-ready program. The lift writes to the database cache unless the scan
// asked for memory mode.
func buildNativeBinaryProgram(ctx context.Context, cfg *ssaconfig.Config, path, programName string) (*ssaapi.Program, error) {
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
		return nil, err
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		return nil, utils.Errorf("binary lift of %s produced no SSA program", path)
	}
	result.Program.FrontendKind = ssaconfig.FrontendKindBinary
	log.Infof("[binary-kind] lifted %s: functions=%d blocks=%d values=%d program=%s",
		path, result.Functions, result.Blocks, result.Values, programName)
	if memory {
		return ssaapi.NewProgram(result.Program, nil), nil
	}
	if err := result.Program.SaveToDatabase(); err != nil {
		return nil, err
	}
	return ssaapi.FromDatabase(programName)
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
