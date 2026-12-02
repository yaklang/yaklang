package ssaapi

import (
	"context"
	"time"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/utils/memedit"

	//js2ssa "github.com/yaklang/yaklang/common/yak/JS2ssa"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssa4analyze"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssareducer"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

func (c *Config) isStop() bool {
	if c == nil || c.ctx == nil {
		return false
	}
	select {
	case <-c.ctx.Done():
		return true
	default:
		return false
	}
}

func (c *Config) parseFile() (ret *Program, err error) {
	var prog *ssa.Program
	// 添加defer清理逻辑，确保编译失败或panic时清理已保存的数据
	defer func() {
		if r := recover(); r != nil {
			err = utils.Errorf("compile panic: %v", r)
			log.Errorf("compile panic: %v", r)
			utils.PrintCurrentGoroutineRuntimeStack()
			// panic时清理已保存的Program数据
			if prog != nil && prog.Name != "" && prog.DatabaseKind != ssa.ProgramCacheMemory {
				log.Infof("cleaning up program data due to panic: %s", prog.Name)
				ssadb.DeleteProgram(ssadb.GetDB(), prog.Name)
			}
		} else if err != nil {
			// 编译出错时清理已保存的Program数据
			if prog != nil && prog.Name != "" && prog.DatabaseKind != ssa.ProgramCacheMemory {
				log.Infof("cleaning up program data due to error: %s", prog.Name)
				ssadb.DeleteProgram(ssadb.GetDB(), prog.Name)
			}
		}
	}()

	if c.SSACompile != nil && c.SSACompile.StopOnCliCheck && c.originEditor != nil {
		if err := c.truncateCodeBeforeCliCheck(); err != nil {
			log.Warnf("failed to truncate code before cli.check(): %v", err)
		}
	}

	prog, err = c.parseSimple(c.originEditor)
	if err != nil {
		return nil, err
	}
	c.originEditor.SetProgramName(prog.GetProgramName())
	prog.SaveEditor(c.originEditor)
	prog.Finish()
	wait := func() {}
	if prog.DatabaseKind != ssa.ProgramCacheMemory {
		// prog.ProcessInfof("[SSA/persist] program %s saving program metadata (ir_program)", prog.Name)
		// metaStart := time.Now()
		wait = prog.UpdateToDatabase()
		// prog.ProcessInfof("[SSA/persist] program %s program metadata saved, cost %v", prog.Name, time.Since(metaStart))
	}
	accounting := prog.Cache.GetFlushAccounting()
	total := int(accounting.RemainingDirty)
	persisted := int(accounting.AlreadyPersisted)
	totalExpected := int(accounting.InstructionsTotal)
	if prog.DatabaseKind != ssa.ProgramCacheMemory {
		prog.ProcessInfof("[SSA/persist] program %s flushing IR cache (remaining=%d persisted=%d total=%d) to database",
			prog.Name, total, persisted, totalExpected)
	} else {
		prog.ProcessInfof("[SSA/persist] program %s finishing cache instruction(len:%d) (memory only, not saved)", prog.Name, total)
	}
	if err := prog.Cache.SaveToDatabase(irSaveProgressCallback(prog, totalExpected, persisted, 0.0, 1.0, nil)); err != nil {
		return nil, utils.Errorf("persist IR to database failed: %w", err)
	}
	wait()
	p := NewProgram(prog, c)
	SaveConfig(c, p)
	return p, nil
}

// truncateCodeBeforeCliCheck 查找第一个 cli.check() 并截取到该位置之前的代码
func (c *Config) truncateCodeBeforeCliCheck() error {
	if c.originEditor == nil {
		return nil
	}

	var cliCheckOffset int = -1
	_, found := c.originEditor.FindStringRangeIndexFirst(0, "cli.check", func(r *memedit.Range) {
		cliCheckOffset = r.GetStartOffset()
	})

	if !found || cliCheckOffset == -1 {
		return nil
	}

	codeBeforeCliCheck := c.originEditor.GetSourceCode(0, cliCheckOffset)

	newEditor := memedit.NewMemEditor(codeBeforeCliCheck)
	newEditor.SetProgramName(c.originEditor.GetProgramName())
	newEditor.SetUrl(c.originEditor.GetUrl())
	newEditor.SetFolderPath(c.originEditor.GetFolderPath())

	c.originEditor = newEditor

	return nil
}

func (c *Config) feed(prog *ssa.Program, code *memedit.MemEditor) error {
	return utils.Errorf("not implemented")
	// builder := prog.GetAndCreateFunctionBuilder(string(ssa.MainFunctionName), string(ssa.MainFunctionName))
	// if err := prog.Build("", code, builder); err != nil {
	// 	return err
	// }
	// builder.Finish()
	// ssa4analyze.RunAnalyzer(prog)
	// return nil
}

func (c *Config) parseSimple(r *memedit.MemEditor) (ret *ssa.Program, err error) {
	// 确保 diagnostics 包被识别为已使用
	var _ *diagnostics.Recorder
	defer func() {
		if r := recover(); r != nil {
			ret = nil
			err = utils.Errorf("parse error with panic : %v", r)
			log.Errorf("parse error with panic : %v", err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	// path is empty, use language or YakLang as default
	if c.LanguageBuilder == nil {
		if create, ok := BuilderCreatorFor(ssaconfig.Yak); ok {
			c.LanguageBuilder = create()
		}
		log.Debugf("use default language [%s] for empty path", ssaconfig.Yak)
	}

	prog, builder, err := c.init(c.fs, 1)
	prog.SetPreHandler(true)
	c.LanguageBuilder.InitHandler(builder)
	// builder.SetRangeInit(r)
	if err != nil {
		return nil, err
	}

	// AST 解析阶段
	astStart := time.Now()
	ast, err := ssa.ParseSourceFile(c.LanguageBuilder, r.GetUrl(), r.GetSourceCode(), nil)
	astDuration := time.Since(astStart)
	log.Debugf("[ssa] AST parse cost: %v", astDuration)
	defer c.LanguageBuilder.Clearup()
	if err != nil {
		if !c.ignoreSyntaxErr {
			return nil, utils.Errorf("parse file error: %w", err)
		}
		// A partial tree is useful to clients that opted in to recovery,
		// but it should not look like a clean compile.
		prog.RecordCompileDiagnostic("ast", r.GetUrl(), err.Error())
	}
	preHandlerBuildsFiles := c.LanguageBuilder != nil && c.LanguageBuilder.UsesDeferredFileBuild()
	c.LanguageBuilder.PreHandlerFile(ast, r, builder)
	if preHandlerBuildsFiles {
		ssa.ReleaseASTRoot(ast)
		ast = nil
	}

	// Build 阶段
	prog.SetPreHandler(false)
	buildStart := time.Now()
	if preHandlerBuildsFiles {
		prog.RunDeferredBuilds()
	} else {
		if err := prog.Build(ast, r, builder); err != nil {
			return nil, err
		}
	}
	builder.Finish()
	ssa4analyze.RunAnalyzer(prog)
	buildDuration := time.Since(buildStart)
	log.Debugf("[ssa] Build cost: %v", buildDuration)

	return prog, nil
}

var SkippedError = ssareducer.SkippedError

func (c *Config) checkLanguagePreHandler(path string) error {
	return c.checkLanguageEx(path, func(builder ssa.Builder) bool {
		return builder.FilterPreHandlerFile(path)
	})
}

func (c *Config) checkLanguage(path string) error {
	return c.checkLanguageEx(path, func(builder ssa.Builder) bool {
		return builder.FilterFile(path)
	})
}

func (c *Config) checkLanguageEx(path string, handler func(ssa.Builder) bool) error {

	processBuilders := func(builders ...ssa.Builder) (ssa.Builder, error) {
		for _, instance := range builders {
			if handler(instance) {
				return instance, nil
			}
		}
		return nil, utils.Wrapf(ssareducer.SkippedError, "file[%s] is not supported by any language builder, skip this file", path)
	}

	// TODO: whether to use the same programName for all program ?? when call ParseProject
	// programName += "-" + path
	var err error
	languageBuilder := c.LanguageBuilder
	if languageBuilder != nil {
		languageBuilder, err = processBuilders(languageBuilder)
	} else {
		log.Warn("no language builder specified, try to use all language builders, but it may cause some error and extra file analyzing disabled")
		for _, frontend := range LanguageFrontends(LanguageKindSource) {
			languageBuilder, err = processBuilders(frontend.Builder())
			if err == nil {
				break
			}
		}
	}
	if err != nil {
		return err
	}
	c.LanguageBuilder = languageBuilder
	return nil
}

// A project may have source files which cannot be identified from
// their suffix alone. Give only the selected frontend the source tree
// and the same directory/file exclusions used by the compile scan.
type projectFileClassifier interface {
	ConfigureProjectFiles(context.Context, fi.FileSystem, string, func(string) bool)
}

// swapLanguageFs gives the frontend the filesystem it will read.
//
// Expansion of archives belongs to the frontend; the incremental sequence
// forbids it (disableArchiveExpansion) because its diff needs a stable walk
// identity for every entry. When the caller turned jar parsing off, an archive
// is an opaque binary the frontend cannot read, so it is removed from the tree
// afterwards: the walk and the frontend both see a tree without archives.
func (c *Config) swapLanguageFs(fs fi.FileSystem) fi.FileSystem {
	if c == nil || c.LanguageBuilder == nil {
		return fs
	}
	if filter, ok := c.LanguageBuilder.(projectFileClassifier); ok {
		filter.ConfigureProjectFiles(c.GetContext(), fs, c.programPath, c.excludeMatcher)
	}
	expandArchive := !c.disableArchiveExpansion && c.GetCodeSourceJarRecursiveParse()
	fs = c.LanguageBuilder.WrapWithPreprocessedFS(fs, expandArchive)
	if !c.disableArchiveExpansion && !c.GetCodeSourceJarRecursiveParse() {
		fs = hideArchiveFiles(fs)
	}
	return fs
}

// wrapPreparedSources puts the prepared view in front of fs, so the scan, the
// unit planning and the AST build all read the same produced sources instead of
// producing them again. It is a no-op when the frontend has no preparation
// step or the tree needed none.
func (c *Config) wrapPreparedSources(fs fi.FileSystem) fi.FileSystem {
	if c == nil || c.preparedSources == nil {
		return fs
	}
	return c.preparedSources.Wrap(fs)
}

// ensureLanguageBuilder maps an already decided language onto its frontend.
// Which language a project is in is decided once, by the project inspector
// ("SSA 项目探测"); this method only looks up the frontend for that decision and
// never guesses a language of its own.
func (c *Config) ensureLanguageBuilder() {
	if c == nil || c.LanguageBuilder != nil {
		return
	}
	language := c.GetLanguage()
	if language == "" {
		return
	}
	if create, ok := BuilderCreatorFor(language); ok && create != nil {
		c.LanguageBuilder = create()
	}
}
