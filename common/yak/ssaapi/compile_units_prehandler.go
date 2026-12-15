package ssaapi

import (
	"runtime/debug"

	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssareducer"
)

// slowPreHandlerFileThreshold is when one file's pre-handler pass is worth
// reporting. Normal files finish in milliseconds; the ones that stall a batch
// run for minutes.
const slowPreHandlerFileThreshold = time.Second

type prehandleBatchEnv struct {
	c                     *Config
	prog                  *ssa.Program
	builder               *ssa.FunctionBuilder
	filesystem            filesys_interface.FileSystem
	fileUnits             map[string]string
	preHandlerFileSet     map[string]struct{}
	handlerFileSet        map[string]struct{}
	preHandlerBuildsFiles bool
	declarationsOnly      bool
	preHandlerProcess     func()
	concurrency           int
	astErrMu              sync.Mutex
	astErr                error
	astParseErrLogged     int
	astParseErrSuppressed bool
	maxAstParseErrLogs    int
	// unitAssign sticks one library to one worker. workerLoad counts files
	// so the next library lands on the least busy worker instead of a hash
	// bucket. Worker 0 stays reserved for units that share the application.
	unitAssign map[string]int
	workerLoad []int

	// An opt-in serial frontend can use its already parsed file bodies
	// to order declarations inside a unit. No AST survives the batch.
	orderer fileBuildOrderer
	pending []pendingFileBuild
}

// unitWorkerCounts is the only serial-versus-parallel decision for one batch.
// Prehandle and body build each get a goroutine count; 1 is the serial run of
// the same code. drainUnscheduled is for frontends that do not schedule their
// own upstream libraries.
func unitWorkerCounts(c *Config, prog *ssa.Program) (prehandleWorkers, buildWorkers int, drainUnscheduled bool) {
	configured := 1
	if c != nil {
		configured = c.GetCompileConcurrency()
	}
	if configured < 1 {
		configured = 1
	}
	prehandleWorkers = 1
	if c != nil {
		if pre, ok := c.LanguageBuilder.(ssa.ConcurrentUnitPreHandler); ok {
			if pre.SupportsConcurrentUnitPreHandler() {
				prehandleWorkers = configured
			}
		} else if prog != nil && prog.ConcurrentUnitBuildEnabled() {
			prehandleWorkers = configured
		}
	}
	buildWorkers = 1
	drainUnscheduled = true
	if c != nil {
		if build, ok := c.LanguageBuilder.(ssa.ConcurrentUnitBuilder); ok && build.SupportsConcurrentUnitBuild() {
			buildWorkers = configured
			drainUnscheduled = false
		}
	}
	return prehandleWorkers, buildWorkers, drainUnscheduled
}

func (env *prehandleBatchEnv) consume(prefetchedFiles <-chan *ssareducer.FileContent) bool {
	if language := env.c.LanguageBuilder; language != nil && env.builder != nil {
		language.InitHandler(env.builder)
	}
	workers := env.concurrency
	if workers < 1 {
		workers = 1
	}
	if orderer, ok := env.c.LanguageBuilder.(fileBuildOrderer); ok && workers == 1 && len(env.handlerFileSet) > 1 && !env.declarationsOnly && !env.c.hasYakEntryFiles() {
		env.orderer = orderer
	}
	size := 8
	if debug.SetMemoryLimit(-1) <= 4<<30 && env.c.GetCompileProjectBytes() > 8<<20 {
		size = 0
	}
	queues := make([]chan *ssareducer.FileContent, workers)
	var wg sync.WaitGroup
	var canceled atomic.Bool
	for i := 0; i < workers; i++ {
		queues[i] = make(chan *ssareducer.FileContent, size)
		wg.Add(1)
		go func(ch <-chan *ssareducer.FileContent) {
			defer wg.Done()
			for fileContent := range ch {
				if env.c.isStop() {
					canceled.Store(true)
					if fileContent != nil {
						fileContent.Release()
					}
					continue
				}
				env.prehandleFile(fileContent)
			}
		}(queues[i])
	}
	for fileContent := range prefetchedFiles {
		if env.c.isStop() {
			canceled.Store(true)
			if fileContent != nil {
				fileContent.Release()
			}
			continue
		}
		key := ""
		if fileContent != nil {
			key = env.fileUnits[fileContent.Path]
		}
		queues[env.unitWorker(key, workers)] <- fileContent
	}
	for _, ch := range queues {
		close(ch)
	}
	wg.Wait()
	if len(env.pending) > 0 {
		if !canceled.Load() {
			env.registerOrderedFiles()
		}
		clear(env.pending)
		env.pending = nil
	}
	return canceled.Load()
}

func (env *prehandleBatchEnv) unitWorker(key string, workers int) int {
	if workers <= 1 {
		return 0
	}
	owner := env.prog.EnsureLibraryForCompileUnit(key)
	if owner == nil || owner == env.prog.GetApplication() {
		return 0
	}
	if workers == 2 {
		return 1
	}
	ownerKey := owner.Name
	if ownerKey == "" {
		ownerKey = key
	}
	if env.unitAssign == nil {
		env.unitAssign = make(map[string]int)
		env.workerLoad = make([]int, workers)
	}
	if worker, ok := env.unitAssign[ownerKey]; ok {
		env.workerLoad[worker]++
		return worker
	}
	best := 1
	for i := 2; i < workers; i++ {
		if env.workerLoad[i] < env.workerLoad[best] {
			best = i
		}
	}
	env.unitAssign[ownerKey] = best
	env.workerLoad[best]++
	return best
}

func (env *prehandleBatchEnv) prehandleFile(fileContent *ssareducer.FileContent) {
	if fileContent == nil {
		return
	}
	defer fileContent.Release()
	// A file that takes minutes in here pins one worker and stalls its whole
	// batch, and the batch log only prints after the batch ends — so the run
	// looks hung with no clue which file did it. Report the culprit by name.
	filePath := fileContent.Path
	fileStarted := time.Now()
	defer func() {
		if elapsed := time.Since(fileStarted); elapsed > slowPreHandlerFileThreshold {
			log.Warnf("[ssa-compile] slow pre-handler file %s took %v", filePath, elapsed)
		}
	}()
	// Progress counts finished files: the heavy work (pre-handler + inline file build) is
	// below, and a file picked up by a worker must not advance the bar before it is done.
	if env.preHandlerProcess != nil {
		defer env.preHandlerProcess()
	}
	unitKey := env.fileUnits[fileContent.Path]
	owner := env.prog.EnsureLibraryForCompileUnit(unitKey)
	if owner == nil {
		owner = env.prog
	}
	owner.BeginCompileUnit(unitKey)
	defer owner.EndCompileUnit()
	// Hold this library's directory slot for the skeleton. An import on
	// another worker must not compile it: that enters this builder
	// (editor, build support, range and class registration). The slot is
	// released with the file, before deferred import linking.
	if env.prog.ConcurrentUnitBuildEnabled() && owner != env.prog && owner.Name != "" {
		app := owner.GetApplication()
		if app == nil {
			app = owner
		}
		releasePackage := app.OccupyDirectoryPackage(owner.Name)
		defer releasePackage()
	}

	if fileContent.Status == ssareducer.FileStatusFsError {
		env.prog.RecordCompileDiagnostic("file", fileContent.Path, fmt.Sprint(fileContent.Err))
		log.Errorf("skip file: %s with fs error: %v", fileContent.Path, fileContent.Err)
		env.prog.ProcessInfof("skip  file: %s with fs error: %v", fileContent.Path, fileContent.Err)
		return
	}
	unsupportedSyntax := fileContent.Status == ssareducer.FileStatusUnsupportedSyntax
	if unsupportedSyntax {
		// Known and deliberately skipped (for example Python 2 source). Keep
		// the diagnostic, but do not count it as a failed parse: strict mode
		// must not fail on vendored legacy files.
		env.prog.RecordCompileDiagnostic("ast", fileContent.Path, fmt.Sprint(fileContent.Err))
	} else if fileContent.Status == ssareducer.FileParseASTError {
		env.prog.RecordCompileDiagnostic("ast", fileContent.Path, fmt.Sprint(fileContent.Err))
		env.astErrMu.Lock()
		if env.astParseErrLogged < env.maxAstParseErrLogs {
			log.Warnf("parse Ast file: %s error: %s", fileContent.Path, fileContent.Err)
			env.astParseErrLogged++
		} else if !env.astParseErrSuppressed {
			env.astParseErrSuppressed = true
			log.Warnf("too many AST parse errors; suppressing further per-file logs (limit=%d)", env.maxAstParseErrLogs)
		}
		env.astErr = utils.Errorf("parse Ast file: %s error: %s", fileContent.Path, fileContent.Err)
		env.astErrMu.Unlock()
	}
	if env.c.GetCompileAstOnly() {
		ssa.ReleaseASTRoot(fileContent.AST)
		return
	}
	editor := env.prog.CreateEditor(fileContent.Content, fileContent.Path, !env.declarationsOnly)
	fileContent.Editor = editor
	fileContent.Content = nil
	if fileContent.Err != nil && !unsupportedSyntax {
		env.prog.ProcessInfof("file %s parse ast error: %v", fileContent.Path, fileContent.Err)
		env.astErrMu.Lock()
		env.astErr = utils.JoinErrors(env.astErr, utils.Errorf("pre-handler parse file %s error: %v", fileContent.Path, fileContent.Err))
		env.astErrMu.Unlock()
	}
	unitBuilder := env.prog.GetOrCreateUnitBuilder(unitKey, env.builder)
	if unitBuilder == nil {
		unitBuilder = env.builder
	}
	if editor != nil && unitBuilder != nil {
		unitBuilder.SetEditor(editor)
	}
	if language := env.c.LanguageBuilder; language != nil {
		func() {
			defer func() {
				if r := recover(); r != nil {
					env.prog.RecordCompileDiagnostic("prehandler", fileContent.Path, fmt.Sprint(r))
					log.Errorf("pre-handler parse [%s] error %v  ", fileContent.Path, r)
					utils.PrintCurrentGoroutineRuntimeStack()
				}
			}()
			err := language.PreHandlerProject(env.filesystem, fileContent.AST, unitBuilder, editor)
			if err != nil {
				var configError *ssa.ProjectConfigError
				if errors.As(err, &configError) {
					log.Warnf("%v", err)
				} else {
					env.prog.RecordCompileDiagnostic("prehandler", fileContent.Path, err.Error())
					log.Errorf("pre-handler parse [%s] error %v", fileContent.Path, err)
				}
			}
		}()
	}
	if env.declarationsOnly || env.preHandlerBuildsFiles {
		ssa.ReleaseASTRoot(fileContent.AST)
		if env.declarationsOnly {
			return
		}
	}
	if _, needBuild := env.preHandlerFileSet[fileContent.Path]; needBuild {
		_, needsCompile := env.handlerFileSet[fileContent.Path]
		switch {
		case needsCompile && fileContent.AST != nil && !env.preHandlerBuildsFiles:
			ast := fileContent.AST
			path := fileContent.Path
			build := func(fileBuilder *ssa.FunctionBuilder) {
				fileBuildStart := time.Now()
				defer func() {
					if d := time.Since(fileBuildStart); d > 100*time.Millisecond {
						log.Debugf("[file build] %s cost %v", path, d)
					}
				}()
				if err := env.c.LanguageBuilder.BuildFromAST(ast, fileBuilder); err != nil {
					log.Errorf("file build [%s] failed: %v", path, err)
				}
			}
			if env.orderer == nil {
				env.prog.RegisterFileBuild(path, editor, unitBuilder, build)
			} else {
				env.pending = append(env.pending, pendingFileBuild{unitKey, ast, func() {
					env.prog.RegisterFileBuild(path, editor, unitBuilder, build)
				}})
			}
		case !needsCompile && fileContent.Editor != nil:
			if env.c.hasYakEntryFiles() {
				// CreateEditor already retained this source. An unexecuted
				// include target must not enter the compiled FileList.
				break
			}
			rootEditor := fileContent.Editor
			owner.RegisterDeferredBuild(ssa.DeferredBuildKindHelper, "extra-file:"+rootEditor.GetUrl(), func() {
				owner.PushEditor(rootEditor)
				owner.PopEditor(true)
			})
		}
	}
	fileContent.AST = nil
}

// Only the provider of a forward edge across a batch boundary needs
// a declaration pass. A cycle of n units often has just one such edge.
// Schedule each provider before its first caller, once per project.
func splitCycleDeclarations(builder ssa.Builder, plan *UnitPlan, batches []compileUnitExecutionBatch) map[int][]*CompileUnit {
	if len(batches) < 2 || !predeclaresSplitCycles(builder) {
		return nil
	}
	var location map[string]int
	for i, batch := range batches {
		if i > 0 && batches[i-1].endSCC == batch.startSCC {
			location = make(map[string]int, len(plan.Units))
			break
		}
	}
	if location == nil {
		return nil
	}
	for i, batch := range batches {
		for _, key := range batch.unitKeys {
			location[key] = i
		}
	}
	first := make(map[string]int)
	for _, e := range plan.Edges {
		caller, ok := location[e.From]
		if !ok || location[e.To] <= caller {
			continue
		}
		if old, ok := first[e.To]; !ok || old > caller {
			first[e.To] = caller
		}
	}
	out := make(map[int][]*CompileUnit)
	for _, batch := range batches {
		for _, u := range batch.units {
			if i, ok := first[u.Key]; ok {
				out[i] = append(out[i], u)
			}
		}
	}
	return out
}

// An opted-in frontend has an idempotent, declaration-only pre-handler.
// The normal pass still owns diagnostics, file registration and builds.
// Drop each lookahead AST immediately to preserve the build window.
func (env *prehandleBatchEnv) predeclareSplitCycle(units []*CompileUnit) bool {
	if len(units) == 0 || env.preHandlerBuildsFiles || env.c.GetCompileAstOnly() {
		return false
	}
	var paths []string
	lookup := &prehandleBatchEnv{
		c:                env.c,
		prog:             env.prog,
		builder:          env.builder,
		filesystem:       env.filesystem,
		fileUnits:        make(map[string]string),
		declarationsOnly: true,
	}
	for _, u := range units {
		for _, path := range u.Files {
			if _, ok := env.preHandlerFileSet[path]; !ok {
				continue
			}
			lookup.fileUnits[path] = u.Key
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return false
	}
	for file := range env.c.GetFileHandler(env.filesystem, paths, env.preHandlerFileSet) {
		if file == nil {
			continue
		}
		if env.c.isStop() || file.Err != nil || file.AST == nil {
			ssa.ReleaseASTRoot(file.AST)
			file.Release()
			continue
		}
		lookup.prehandleFile(file)
	}
	return env.c.isStop()
}

type fileBuildOrderer interface {
	// FileBuildOrder returns the input indices in build order.
	// A nil result preserves the normal file order.
	FileBuildOrder([]ssa.FrontAST) []int
}

type pendingFileBuild struct {
	unitKey  string
	ast      ssa.FrontAST
	register func()
}

// Parsing delivers each unit contiguously, in dependency order. Reorder
// only file bodies within one unit, never includes, entries or other units.
func (env *prehandleBatchEnv) registerOrderedFiles() {
	for pending := env.pending; len(pending) > 0; {
		unit := pending[0].unitKey
		n := 1
		for n < len(pending) && pending[n].unitKey == unit {
			n++
		}
		files := pending[:n]
		pending = pending[n:]
		var order []int
		if n > 1 {
			trees := make([]ssa.FrontAST, n)
			for i, f := range files {
				trees[i] = f.ast
			}
			order = env.orderer.FileBuildOrder(trees)
		}
		env.prog.BeginCompileUnit(unit)
		for _, i := range order {
			if i >= 0 && i < n && files[i].register != nil {
				files[i].register()
				files[i].register = nil
			}
		}
		for _, file := range files {
			if file.register != nil {
				file.register()
			}
		}
		env.prog.EndCompileUnit()
	}
}
