package ssaapi

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memorybudget"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssabudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssareducer"
)

var (
	ErrContextCancel       error = errors.New("context cancel")
	ErrNoFoundCompiledFile error = errors.New("not found can compiled file")
)

const (
	largeProjectByteCap         = 16 * 1024 * 1024
	antlrCacheCheckSourceBytes  = 8 * 1024 * 1024
	antlrCacheMaxRuntimeBytes   = 32 * 1024 * 1024
	defaultASTMemoryBudgetRatio = 60
	defaultASTMemoryBudgetMax   = int64(16 * 1024 * 1024 * 1024)
	minAutoASTMemoryBudget      = int64(2 * 1024 * 1024 * 1024)
	defaultASTSlotCost          = int64(1024 * 1024 * 1024)
	defaultLargeProjectGC       = 100
	minCompileGCTuneBytes       = 32 * 1024
	minCompileGCUsableMemory    = int64(4 * 1024 * 1024 * 1024)
)

var (
	antlrCacheResetEveryFilesOnce   sync.Once
	antlrCacheResetEveryFilesCached int
	antlrCacheResetEveryBytesOnce   sync.Once
	gomeMemLimitOnce                sync.Once
	largeProjectLogOnce             sync.Once
	antlrCacheResetEveryBytesCached int64
)

// GC percent is process-wide. Overlapping SSA compiles must not restore the
// CLI's pre-compile value until the last compile has finished.
var compileGCScopes struct {
	mu       sync.Mutex
	next     uint64
	baseline int
	current  int
	active   map[uint64]int
}

func beginCompileGCPercent(percent int) (int, func()) {
	compileGCScopes.mu.Lock()
	if compileGCScopes.active == nil {
		compileGCScopes.active = make(map[uint64]int)
	}
	previous := compileGCScopes.current
	if len(compileGCScopes.active) == 0 {
		previous = debug.SetGCPercent(percent)
		compileGCScopes.baseline = previous
		compileGCScopes.current = percent
	} else if percent > compileGCScopes.current {
		debug.SetGCPercent(percent)
		compileGCScopes.current = percent
	}
	compileGCScopes.next++
	id := compileGCScopes.next
	compileGCScopes.active[id] = percent
	compileGCScopes.mu.Unlock()

	var once sync.Once
	return previous, func() {
		once.Do(func() {
			compileGCScopes.mu.Lock()
			delete(compileGCScopes.active, id)
			target := compileGCScopes.baseline
			if len(compileGCScopes.active) != 0 {
				target = 0
				for _, requested := range compileGCScopes.active {
					if requested > target {
						target = requested
					}
				}
			}
			if target != compileGCScopes.current {
				debug.SetGCPercent(target)
				compileGCScopes.current = target
			}
			compileGCScopes.mu.Unlock()
		})
	}
}

func antlrCacheResetEveryFiles() int {
	antlrCacheResetEveryFilesOnce.Do(func() {
		// Resetting on a fixed file count throws away a DFA the worker just
		// paid to learn, and the next files rebuild it from scratch. That
		// dominated allocation on projects below the large-project threshold
		// (37GB of ATN prediction objects on a 13MB tree). The cache is now
		// shared by a compile's workers and only dropped when it grows past
		// the byte budget below. YAK_ANTLR_CACHE_RESET_FILES still forces the
		// old periodic reset.
		antlrCacheResetEveryFilesCached = 0
		if raw := strings.TrimSpace(os.Getenv("YAK_ANTLR_CACHE_RESET_FILES")); raw != "" {
			if v, err := strconv.Atoi(raw); err == nil {
				antlrCacheResetEveryFilesCached = v
			}
		}
		if antlrCacheResetEveryFilesCached <= 0 {
			antlrCacheResetEveryFilesCached = 0
		}
	})
	return antlrCacheResetEveryFilesCached
}

func antlrCacheResetEveryBytes() int64 {
	antlrCacheResetEveryBytesOnce.Do(func() {
		// Check the shared cache after this much source has been parsed.
		antlrCacheResetEveryBytesCached = 64 * 1024 * 1024
		if raw := strings.TrimSpace(os.Getenv("YAK_ANTLR_CACHE_RESET_BYTES")); raw != "" {
			switch strings.ToLower(raw) {
			case "0", "false", "no", "off", "disable", "disabled":
				antlrCacheResetEveryBytesCached = 0
			default:
				if v, err := utils.ToBytes(raw); err == nil {
					antlrCacheResetEveryBytesCached = int64(v)
				} else if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
					antlrCacheResetEveryBytesCached = v
				}
			}
		}
		if antlrCacheResetEveryBytesCached <= 0 {
			antlrCacheResetEveryBytesCached = 0
		}
	})
	return antlrCacheResetEveryBytesCached
}

type astBuildWindowDecision struct {
	window           int
	budgetBytes      int64
	slotCostBytes    int64
	manualOverride   bool
	largeProject     bool
	diagnosticsHeavy bool
	budgetSource     string
}

type compileProjectGCDecision struct {
	percent        int
	manualOverride bool
	eligible       bool
	largeProject   bool
	source         string
}

func parseMemoryBudgetEnv(raw string) (int64, bool) {
	normalized := strings.TrimSpace(strings.ToLower(raw))
	switch normalized {
	case "", "auto":
		return 0, false
	case "0", "false", "no", "off", "disable", "disabled":
		return 0, true
	}
	if v, err := utils.ToBytes(raw); err == nil {
		return int64(v), true
	}
	if v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
		return v, true
	}
	return 0, false
}

func systemMemoryTotalBytes() int64 {
	return memorybudget.Total()
}

func autoASTMemoryBudgetBytes() (int64, string) {
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_AST_MEMORY_BUDGET")); raw != "" {
		if budget, ok := parseMemoryBudgetEnv(raw); ok {
			return budget, "env:YAK_SSA_AST_MEMORY_BUDGET"
		}
		log.Warnf("invalid YAK_SSA_AST_MEMORY_BUDGET=%q, falling back to system memory", raw)
	}

	total := systemMemoryTotalBytes()
	if total <= 0 {
		return 0, "unknown"
	}
	budget := total * defaultASTMemoryBudgetRatio / 100
	if budget > defaultASTMemoryBudgetMax {
		budget = defaultASTMemoryBudgetMax
	}
	if budget < minAutoASTMemoryBudget && total >= minAutoASTMemoryBudget {
		budget = minAutoASTMemoryBudget
	}
	return budget, "auto:system-memory"
}

func astSlotCostBytes(language ssaconfig.Language) int64 {
	cost := defaultASTSlotCost
	switch language {
	case ssaconfig.PHP:
		cost = 4 * defaultASTSlotCost
	case ssaconfig.JAVA, ssaconfig.TS, ssaconfig.PYTHON:
		cost = 2 * defaultASTSlotCost
	case ssaconfig.C, ssaconfig.GO:
		cost = defaultASTSlotCost
	}
	if cost < defaultASTSlotCost {
		return defaultASTSlotCost
	}
	return cost
}

func clampASTBuildWindow(window, concurrency int) int {
	if window < 1 {
		window = 1
	}
	if concurrency > 0 && window > concurrency {
		window = concurrency
	}
	return window
}

func (c *Config) resolveASTBuildWindow(concurrency int) astBuildWindowDecision {
	decision := astBuildWindowDecision{
		largeProject: c != nil && c.GetCompileProjectBytes() >= largeProjectByteCap,
	}
	if c == nil {
		return decision
	}
	if strings.TrimSpace(os.Getenv("YAK_SSA_AST_BUILD_WINDOW_FILES")) != "" {
		decision.manualOverride = true
		return decision
	}
	if !decision.largeProject {
		return decision
	}

	decision.diagnosticsHeavy = false // diagnostics monitoring removed
	decision.budgetBytes, decision.budgetSource = autoASTMemoryBudgetBytes()
	if decision.budgetBytes <= 0 {
		return decision
	}

	decision.slotCostBytes = astSlotCostBytes(c.GetLanguage())
	decision.window = ssabudget.Resolve(
		ssabudget.Machine{MemoryBytes: decision.budgetBytes, CPUCount: concurrency + 1},
		ssabudget.Workload{Stage: ssabudget.StageCompile, SlotCostBytes: decision.slotCostBytes},
	).Concurrency
	decision.window = clampASTBuildWindow(decision.window, concurrency)
	return decision
}

func parseGCPercentEnv(raw string) (int, bool) {
	normalized := strings.TrimSpace(strings.ToLower(raw))
	switch normalized {
	case "", "auto":
		return 0, false
	case "0", "false", "no", "off", "disable", "disabled":
		return -1, true
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, false
	}
	return v, true
}

func (c *Config) resolveCompileProjectGCPercent(totalMemory int64) compileProjectGCDecision {
	decision := compileProjectGCDecision{}
	if c == nil || c.GetCompileProjectBytes() < minCompileGCTuneBytes {
		return decision
	}
	decision.largeProject = c.GetCompileProjectBytes() >= largeProjectByteCap
	if _, ok := BuilderCreatorFor(c.GetLanguage()); !ok {
		return decision
	}
	decision.eligible = true
	if raw := strings.TrimSpace(os.Getenv("GOGC")); raw != "" {
		decision.manualOverride = true
		decision.source = "env:GOGC"
		return decision
	}
	if envFlagEnabled(ssaCompileAdaptiveGCEnv) {
		decision.manualOverride = true
		decision.source = "env:YAK_SSA_COMPILE_ADAPTIVE_GC"
		return decision
	}
	if strings.TrimSpace(os.Getenv(ssaCompileGOGCEnv)) != "" {
		decision.manualOverride = true
		decision.source = "env:YAK_SSA_COMPILE_GOGC"
		return decision
	}
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_GC_PERCENT")); raw != "" {
		percent, ok := parseGCPercentEnv(raw)
		if !ok {
			log.Warnf("invalid YAK_SSA_GC_PERCENT=%q, using %d for SSA compilation", raw, defaultLargeProjectGC)
		} else if percent <= 0 {
			decision.manualOverride = true
			decision.source = "env:YAK_SSA_GC_PERCENT"
			return decision
		} else {
			decision.percent = percent
			decision.source = "env:YAK_SSA_GC_PERCENT"
			return decision
		}
	}
	if !decision.largeProject {
		// yak's CLI uses GOGC=8 by default. That keeps memory low but makes
		// ANTLR-heavy compiles spend most CPU time scanning the heap. Restore
		// the ordinary 100% policy only when the configured usable memory
		// budget has room for the measured increase in peak RSS.
		limit, enabled := c.resolveCompileMemoryLimit(totalMemory)
		if !enabled || limit < minCompileGCUsableMemory {
			decision.eligible = false
			return decision
		}
		decision.source = "auto:ssa-compile"
	} else {
		decision.source = "auto:large-project"
	}
	decision.percent = defaultLargeProjectGC
	switch c.GetLanguage() {
	case ssaconfig.C:
		decision.percent = 80
	case ssaconfig.JAVA:
		decision.percent = 40
	case ssaconfig.TS:
		decision.percent = 60
	case ssaconfig.GO:
		// Go projects build the largest live graphs of any front end here: a
		// yaklang scan held 9.2 GiB live while compiling 9.0M instructions. At
		// GOGC=100 that goal sits 9.2 GiB above the live set, so the collector
		// only returns dead objects after another 9 GiB of garbage accumulated.
		// 40 keeps the goal close enough to reclaim between batches without
		// re-marking the live graph continuously.
		decision.percent = 40
	}
	return decision
}

func (c *Config) applyCompileProjectGCPercent() func() {
	decision := c.resolveCompileProjectGCPercent(systemMemoryTotalBytes())
	if !decision.eligible {
		return nil
	}
	if decision.manualOverride {
		log.Infof("[ssa-compile] GC percent controlled by %s", decision.source)
		return nil
	}
	if decision.percent <= 0 {
		return nil
	}
	previous, restore := beginCompileGCPercent(decision.percent)
	log.Infof(
		"[ssa-compile] GC percent=%d (previous=%d source=%s), restore after compile",
		decision.percent,
		previous,
		decision.source,
	)
	return restore
}

// Only frontends with an optional seed need the project size. Preserve the
// existing cache factory for frontends that do not implement this interface.
type projectAntlrCacheProvider interface {
	GetAntlrCacheForProject(sourceBytes int64) *ssa.AntlrCache
}

type antlrASTParseWorker struct {
	projectBytes    int64
	language        ssa.PreHandlerAnalyzer
	languageName    string
	resetEveryFiles int
	resetEveryBytes int64
	cacheMaxBytes   int64
	cacheOnce       sync.Once
	sharedCache     atomic.Pointer[ssa.AntlrCache]
	cacheResetMu    sync.Mutex
	filesSinceCheck int
	bytesSinceCheck int64
}

func newAntlrASTParseWorker(c *Config) *antlrASTParseWorker {
	if c == nil {
		return &antlrASTParseWorker{}
	}
	resetEveryFiles := antlrCacheResetEveryFiles()
	resetEveryBytes := antlrCacheResetEveryBytes()
	var cacheMaxBytes int64
	if c.GetCompileProjectBytes() >= largeProjectByteCap {
		_, filesOverride := os.LookupEnv("YAK_ANTLR_CACHE_RESET_FILES")
		_, bytesOverride := os.LookupEnv("YAK_ANTLR_CACHE_RESET_BYTES")
		if !filesOverride {
			resetEveryFiles = 0
		}
		if !bytesOverride {
			resetEveryBytes = antlrCacheCheckSourceBytes
		}
		if !filesOverride && !bytesOverride {
			cacheMaxBytes = antlrCacheMaxRuntimeBytes
		}
	}
	return &antlrASTParseWorker{
		language:        c.LanguageBuilder,
		projectBytes:    c.GetCompileProjectBytes(),
		languageName:    string(c.GetLanguage()),
		resetEveryFiles: resetEveryFiles,
		resetEveryBytes: resetEveryBytes,
		cacheMaxBytes:   cacheMaxBytes,
	}
}

func (p *antlrASTParseWorker) newWorkerCache() *ssa.AntlrCache {
	if p == nil || p.language == nil || !ssa.WorkerAntlrCacheEnabled() {
		return nil
	}
	if sized, ok := p.language.(projectAntlrCacheProvider); ok && p.projectBytes > 0 {
		return sized.GetAntlrCacheForProject(p.projectBytes)
	}
	return p.language.GetAntlrCache()
}

func (p *antlrASTParseWorker) loadWorkerCache() *ssa.AntlrCache {
	if cache := p.sharedCache.Load(); cache != nil {
		return cache
	}
	p.cacheOnce.Do(func() { p.sharedCache.Store(p.newWorkerCache()) })
	return p.sharedCache.Load()
}

func (p *antlrASTParseWorker) noteCacheUsage(cache *ssa.AntlrCache, sourceBytes int) {
	p.cacheResetMu.Lock()
	defer p.cacheResetMu.Unlock()
	if p.sharedCache.Load() != cache {
		return
	}
	// The budget applies to this cache generation across all workers.
	p.filesSinceCheck++
	p.bytesSinceCheck += int64(sourceBytes)
	checkFiles := p.resetEveryFiles > 0 && p.filesSinceCheck >= p.resetEveryFiles
	checkBytes := p.resetEveryBytes > 0 && p.bytesSinceCheck >= p.resetEveryBytes
	if !checkFiles && !checkBytes {
		return
	}
	p.filesSinceCheck, p.bytesSinceCheck = 0, 0
	if p.cacheMaxBytes > 0 && cache.ApproxBytes() <= p.cacheMaxBytes {
		return
	}
	// Other workers may still be parsing with this generation.
	p.sharedCache.CompareAndSwap(cache, p.newWorkerCache())
}

func (p *antlrASTParseWorker) parseFileAST(path string, source string) (ssa.FrontAST, error) {
	if p == nil {
		return nil, utils.Errorf("not select language")
	}
	if p.language == nil {
		return nil, utils.Errorf("not select language %s", p.languageName)
	}
	if !p.language.FilterParseAST(path) {
		log.Debugf("skip parse ast file: %s filter by %s", path, p.languageName)
		return nil, nil
	}

	cache := p.loadWorkerCache()
	ast, err := ssa.ParseSourceFile(p.language, path, source, cache)
	if cache == nil || (p.resetEveryFiles <= 0 && p.resetEveryBytes <= 0) {
		return ast, err
	}
	p.noteCacheUsage(cache, len(source))
	if err != nil {
		log.Debugf("parsed file[%s] parse [%s]AST error[%s]", path, p.languageName, err)
	}
	return ast, err
}

func (c *Config) GetFileHandler(
	filesystem filesys_interface.FileSystem,
	preHandlerFiles []string,
	preHandlerFileSet map[string]struct{},
) <-chan *ssareducer.FileContent {
	parser := newAntlrASTParseWorker(c)
	parse := func(path string, content []byte, _ *utils.SafeMap[any]) (ssa.FrontAST, error) {
		start := time.Now()
		defer func() {
			elapsed := time.Since(start)
			if elapsed > slowPreHandlerFileThreshold {
				// The batch log prints only after every file in it is parsed, so one
				// pathologically slow parse leaves the run looking hung with no clue.
				log.Warnf("[ssa-compile] slow ast parse %s took %v size(%s)", path, elapsed, formatFileSize(len(content)))
			}
			log.Debugf("pre-handler cost:%v parse ast: %s; size(%s)", elapsed, path, formatFileSize(len(content)))
		}()

		defer func() {
			if r := recover(); r != nil {
				log.Errorf("pre-handler parse [%s] error %v  ", path, r)
				utils.PrintCurrentGoroutineRuntimeStack()
			}
		}()
		if _, needBuild := preHandlerFileSet[path]; !needBuild {
			// don't need parse ast
			return nil, nil
		}

		return parser.parseFileAST(path, utils.UnsafeBytesToString(content))
	}
	concurrency := int(c.GetCompileConcurrency())
	astBuildWindow := c.resolveASTBuildWindow(concurrency)
	if debug.SetMemoryLimit(-1) <= 4<<30 && c.GetCompileProjectBytes() > 8<<20 && !astBuildWindow.manualOverride {
		astBuildWindow.window = 1
	}
	if astBuildWindow.largeProject {
		// Set Go soft memory limit to help GC be more aggressive on large projects.
		// The limit is set to 80% of system memory to leave room for OS + DB.
		// GOMEMLIMIT is a soft limit — Go will try to keep heap below this and
		// run GC more frequently, avoiding the OOM kill that happens when
		// the heap grows unchecked to 20GB+ on 32GB machines.
		// Use sync.Once to avoid setting/logging 98 times (once per concurrent worker).
		gomeMemLimitOnce.Do(func() {
			totalMem := systemMemoryTotalBytes()
			if memLimit, enabled := c.resolveCompileMemoryLimit(totalMem); enabled {
				// Record the budget through the compile-unit path instead of
				// setting the runtime limit here: limitLocalSQLiteCompileHeap
				// already registered a smaller budget before the project size was
				// known, and a direct SetMemoryLimit would be overwritten by the
				// next unit registration.
				setLargeProjectHeapLimit(memLimit)
				log.Infof("[ssa-compile] large project: GOMEMLIMIT=%s (usable of %s system memory, compile_memory_limit)",
					formatFileSize(int(memLimit)), formatFileSize(int(totalMem)))
			}
		})
		largeProjectLogOnce.Do(func() {
			if astBuildWindow.manualOverride {
				log.Infof(
					"[ssa-compile] large project detected (%s), AST build window controlled by YAK_SSA_AST_BUILD_WINDOW_FILES and ANTLR cache reset files=%d bytes=%s",
					formatFileSize(int(c.GetCompileProjectBytes())),
					parser.resetEveryFiles,
					formatFileSize(int(parser.resetEveryBytes)),
				)
			} else if astBuildWindow.window > 0 {
				log.Infof(
					"[ssa-compile] large project detected (%s), auto AST build window=%d (language=%s diagnostics_heavy=%v budget=%s source=%s slot_cost=%s concurrency=%d), ANTLR cache reset files=%d bytes=%s",
					formatFileSize(int(c.GetCompileProjectBytes())),
					astBuildWindow.window,
					c.GetLanguage(),
					astBuildWindow.diagnosticsHeavy,
					formatFileSize(int(astBuildWindow.budgetBytes)),
					astBuildWindow.budgetSource,
					formatFileSize(int(astBuildWindow.slotCostBytes)),
					concurrency,
					parser.resetEveryFiles,
					formatFileSize(int(parser.resetEveryBytes)),
				)
			} else {
				log.Infof(
					"[ssa-compile] large project detected (%s), AST build window uses compile concurrency=%d (memory budget unavailable), ANTLR cache reset files=%d bytes=%s",
					formatFileSize(int(c.GetCompileProjectBytes())),
					concurrency,
					parser.resetEveryFiles,
					formatFileSize(int(parser.resetEveryBytes)),
				)
			}
		})
	}
	return ssareducer.FilesHandler(
		c.ctx, filesystem, preHandlerFiles,
		parse, nil,
		concurrency,
		astBuildWindow.window,
	)
}

func formatFileSize(size int) string {
	if size < 1024 {
		return strconv.Itoa(size) + "B"
	}
	sizeKB := float64(size) / 1024.0
	if sizeKB < 1024 {
		return strconv.FormatFloat(sizeKB, 'f', 2, 64) + "KB"
	}
	sizeMB := sizeKB / 1024.0
	if sizeMB < 1024 {
		return strconv.FormatFloat(sizeMB, 'f', 2, 64) + "MB"
	}
	sizeGB := sizeMB / 1024.0
	return strconv.FormatFloat(sizeGB, 'f', 2, 64) + "GB"
}

// Size formats bytes into a human-readable string.
// Kept for backward compatibility across packages/tests.
func Size(size int) string {
	return formatFileSize(size)
}

type ScanResult struct {
	Inputs          ssa.CompileInputs
	HandlerFiles    []string
	PreHandlerFiles []string
	// PreHandlerFileSet is the set form of PreHandlerFiles; consumers use it to
	// decide whether a file's AST needs to be built (needBuild).
	PreHandlerFileSet map[string]struct{}
	Folders           [][]string
	HandlerTotal      int
	PreHandlerTotal   int
	// HandlerBytes is the total source byte size of files that enter the compile
	// stage. It is used to choose adaptive IR cache defaults for small vs large
	// projects; it is not persisted as part of user-facing project metadata.
	HandlerBytes int64
}

type ScanConfig struct {
	ProgramName     string
	ProgramPath     string
	FileSystem      filesys_interface.FileSystem
	ExcludeFunc     func(string) bool
	CheckLanguage   func(string) error
	CheckPreHandler func(string) error
	Context         context.Context
}

// skipCompileDir reports whether a directory is pruned (SkipDir) during a
// compile walk: it matched a compile exclude pattern. Shared by
// ScanProjectFiles and the incremental diff walks so a diff sees exactly the
// directory tree a full compile scans.
func skipCompileDir(exclude ssaconfig.CompileExcludeFunc, path string) bool {
	return exclude != nil && exclude(path)
}

// skipCompileFile reports whether a file never enters compilation: empty
// files and exclude-pattern matches are ignored by the compile scan. Shared
// by ScanProjectFiles and the incremental diff walks so a diff never reports
// such files as added/modified.
func skipCompileFile(exclude ssaconfig.CompileExcludeFunc, path string, info fs.FileInfo) bool {
	if info.Size() == 0 {
		return true
	}
	return exclude != nil && exclude(path)
}

// ScanProjectFiles scans the project directory and returns the files to be processed.
// Entry files select frontend roots, not scan inputs; retain non-entry files
// for preprocessing and source lookup.
func ScanProjectFiles(cfg ScanConfig) (*ScanResult, error) {
	result := &ScanResult{
		HandlerFiles:      make([]string, 0),
		PreHandlerFiles:   make([]string, 0),
		PreHandlerFileSet: make(map[string]struct{}),
		Folders:           make([][]string, 0),
	}
	exclude := cfg.ExcludeFunc

	err := filesys.Recursive(cfg.ProgramPath,
		filesys.WithFileSystem(cfg.FileSystem),
		filesys.WithContext(cfg.Context),
		filesys.WithDirStat(func(fullPath string, fi fs.FileInfo) error {
			if skipCompileDir(exclude, fullPath) {
				result.Inputs.ExcludedDirs++
				return filesys.SkipDir
			}

			folders := []string{cfg.ProgramName}
			sep := string(cfg.FileSystem.GetSeparators())
			folders = append(folders,
				strings.Split(fullPath, sep)...,
			)
			result.Folders = append(result.Folders, folders)
			return nil
		}),
		filesys.WithFileStat(func(path string, fi fs.FileInfo) error {
			if fi.Size() == 0 {
				result.Inputs.EmptyFiles++
				return nil
			}
			if exclude != nil && exclude(path) {
				result.Inputs.ExcludedFiles++
				return nil
			}
			if cfg.CheckLanguage != nil && cfg.CheckLanguage(path) == nil {
				result.HandlerTotal++
				result.HandlerBytes += fi.Size()
				result.HandlerFiles = append(result.HandlerFiles, path)
			}
			if cfg.CheckPreHandler != nil && cfg.CheckPreHandler(path) == nil {
				result.PreHandlerTotal++
				result.PreHandlerFiles = append(result.PreHandlerFiles, path)
				result.PreHandlerFileSet[path] = struct{}{}
			}
			return nil
		}),
	)

	result.Inputs.SourceFiles = result.HandlerTotal
	result.Inputs.PlannedFiles = result.HandlerTotal
	return result, err
}
