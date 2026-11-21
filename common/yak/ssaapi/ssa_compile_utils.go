package ssaapi

import (
	"context"
	"errors"
	"github.com/yaklang/yaklang/common/utils/memorybudget"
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
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssareducer"
)

var (
	ErrContextCancel       error = errors.New("context cancel")
	ErrNoFoundCompiledFile error = errors.New("not found can compiled file")
)

const (
	antlrWorkerStateKey         = "antlr_worker_state"
	largeProjectByteCap         = 16 * 1024 * 1024
	defaultASTMemoryBudgetRatio = 60
	defaultASTMemoryBudgetMax   = int64(16 * 1024 * 1024 * 1024)
	minAutoASTMemoryBudget      = int64(2 * 1024 * 1024 * 1024)
	defaultASTSlotCost          = int64(1024 * 1024 * 1024)
	// A large compile keeps few live objects and allocates many short-lived
	// ones: the yaklang self-scan held 4.4GiB live while the heap reached
	// 12.5GiB. GOGC=100 let the heap run to twice the live set; 50 keeps the
	// headroom while the memory budget bounds the rest.
	defaultLargeProjectGC    = 50
	minCompileGCTuneBytes    = 256 * 1024
	minCompileGCUsableMemory = int64(4 * 1024 * 1024 * 1024)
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
		// kept for the worker's lifetime and only dropped when it grows past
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
		// Upper bound on how much source one worker parses before its DFA and
		// prediction-context cache are dropped. This caps cache memory without
		// the periodic rebuild the old 8MB default caused.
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
	case ssaconfig.JAVA, ssaconfig.JS, ssaconfig.TS, ssaconfig.PYTHON:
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
	if !decision.largeProject {
		return decision
	}
	if strings.TrimSpace(os.Getenv("YAK_SSA_AST_BUILD_WINDOW_FILES")) != "" {
		decision.manualOverride = true
		return decision
	}

	decision.diagnosticsHeavy = false // diagnostics monitoring removed
	decision.budgetBytes, decision.budgetSource = autoASTMemoryBudgetBytes()
	if decision.budgetBytes <= 0 {
		return decision
	}

	decision.slotCostBytes = astSlotCostBytes(c.GetLanguage())
	decision.window = clampASTBuildWindow(int(decision.budgetBytes/decision.slotCostBytes), concurrency)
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
	create, ok := LanguageBuilderCreater[c.GetLanguage()]
	if !ok || !create().UsesDeferredFileBuild() {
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

type antlrWorkerState struct {
	cache           *ssa.AntlrCache
	filesParsed     int
	bytesSinceReset int64
}

type antlrASTParseWorker struct {
	language          ssa.PreHandlerAnalyzer
	languageName      string
	resetEveryFiles   int
	resetEveryBytes   int64
	filesSinceRelease atomic.Int64
	releaseGate       atomic.Bool
}

func newAntlrASTParseWorker(c *Config) *antlrASTParseWorker {
	if c == nil {
		return &antlrASTParseWorker{}
	}
	resetEveryFiles := antlrCacheResetEveryFiles()
	resetEveryBytes := antlrCacheResetEveryBytes()
	if c.GetCompileProjectBytes() >= largeProjectByteCap {
		// A batch used to keep one DFA for every file. Go's prehandler is
		// serial, so that one worker cache parsed the whole batch and the
		// DFA reached about 1.4GiB (NewATNConfig) on the yaklang self-scan.
		// Reset by bytes instead of by file: the DFA stays warm across a
		// few files, then drops. YAK_ANTLR_CACHE_RESET_FILES / _BYTES still
		// override this.
		if _, ok := os.LookupEnv("YAK_ANTLR_CACHE_RESET_FILES"); !ok {
			resetEveryFiles = 0
		}
		if _, ok := os.LookupEnv("YAK_ANTLR_CACHE_RESET_BYTES"); !ok {
			resetEveryBytes = 8 * 1024 * 1024
		}
	}
	return &antlrASTParseWorker{
		language:        c.LanguageBuilder,
		languageName:    string(c.GetLanguage()),
		resetEveryFiles: resetEveryFiles,
		resetEveryBytes: resetEveryBytes,
	}
}

// parseFileBudget is how many files one worker parses between attempts to
// return idle heap pages. A compile allocates several times its live set in
// parse trees and IR between barriers; without this the resident set follows
// the allocation peak instead of the live set.
const parseFileBudget = 512

func (p *antlrASTParseWorker) initWorker() *utils.SafeMap[any] {
	store := utils.NewSafeMap[any]()
	store.Set(antlrWorkerStateKey, &antlrWorkerState{
		cache: p.newWorkerCache(),
	})
	return store
}

func (p *antlrASTParseWorker) newWorkerCache() *ssa.AntlrCache {
	if p == nil || p.language == nil || !ssa.WorkerAntlrCacheEnabled() {
		return nil
	}
	return p.language.GetAntlrCache()
}

func (p *antlrASTParseWorker) workerState(store *utils.SafeMap[any]) *antlrWorkerState {
	if store == nil {
		return &antlrWorkerState{
			cache: p.newWorkerCache(),
		}
	}

	if raw, ok := store.Get(antlrWorkerStateKey); ok {
		if state, ok := raw.(*antlrWorkerState); ok && state != nil {
			return state
		}
	}

	state := &antlrWorkerState{
		cache: p.newWorkerCache(),
	}
	store.Set(antlrWorkerStateKey, state)
	return state
}

func (p *antlrASTParseWorker) parseFileAST(path string, source string, store *utils.SafeMap[any]) (ssa.FrontAST, error) {
	// One release at a time: the worker struct is shared by every parse
	// goroutine in the batch, and a concurrent FreeOSMemory would only repeat
	// the same stop-the-world pass.
	if p != nil && p.filesSinceRelease.Add(1)%parseFileBudget == 0 {
		if p.releaseGate.CompareAndSwap(false, true) {
			releaseCompileIdleMemory("parse window")
			p.releaseGate.Store(false)
		}
	}
	if p == nil || p.language == nil {
		return nil, utils.Errorf("not select language %s", p.languageName)
	}
	if !p.language.FilterParseAST(path) {
		log.Debugf("skip parse ast file: %s filter by %s", path, p.languageName)
		return nil, nil
	}

	state := p.workerState(store)
	ast, err := p.language.ParseAST(source, state.cache)
	if state.cache == nil || (p.resetEveryFiles <= 0 && p.resetEveryBytes <= 0) {
		return ast, err
	}
	state.filesParsed++
	state.bytesSinceReset += int64(len(source))
	resetByFiles := p.resetEveryFiles > 0 && state.filesParsed%p.resetEveryFiles == 0
	resetByBytes := p.resetEveryBytes > 0 && state.bytesSinceReset >= p.resetEveryBytes
	if resetByFiles || resetByBytes {
		state.cache.ResetRuntimeCaches()
		state.bytesSinceReset = 0
	}
	if err != nil {
		log.Debugf("parsed file[%s] parse [%s]AST error[%s]", path, p.languageName, err)
	}
	return ast, err
}

var (
	antlrCacheReuseOnce   sync.Once
	antlrCacheReuseCached bool
)

// antlrCacheReuseEnabled controls whether the parser caches of one worker slot
// survive the batch boundary. A fresh cache per batch made every batch re-learn
// the grammar: on the yaklang self-scan the ANTLR runtime allocated ~220GB of
// prediction objects, half of the whole run. YAK_ANTLR_CACHE_REUSE=0 restores
// the old behaviour for A/B measurement.
func antlrCacheReuseEnabled() bool {
	antlrCacheReuseOnce.Do(func() {
		antlrCacheReuseCached = strings.TrimSpace(os.Getenv("YAK_ANTLR_CACHE_REUSE")) != "0"
	})
	return antlrCacheReuseCached
}

// ReleaseParseCaches drops the grammar tables the batch's parse workers
// learned. Go's pre-handler is serial, so one worker parses a whole batch and
// its DFA keeps every prediction state the batch produced: on the yaklang
// self-scan 1.6GiB of ATNConfig after four batches, growing with the run. The
// tables are a pure cache, and re-learning them costs about 2% of user time;
// the batch boundary is where the compile already releases everything else.
// It returns how many worker caches were reset.
func (c *Config) ReleaseParseCaches() int {
	if c == nil {
		return 0
	}
	c.parseStoreMu.Lock()
	stores := make([]*utils.SafeMap[any], len(c.parseStores))
	copy(stores, c.parseStores)
	c.parseStoreMu.Unlock()
	released := 0
	for _, store := range stores {
		if store == nil {
			continue
		}
		raw, ok := store.Get(antlrWorkerStateKey)
		if !ok {
			continue
		}
		state, ok := raw.(*antlrWorkerState)
		if !ok || state == nil || state.cache == nil {
			continue
		}
		// Replace the DFA slices and the prediction-context cache in place.
		// Clearing them would leave SetInterpreter with nil slices, and the
		// next AdaptivePredict would index a nil decision table.
		state.cache.ResetRuntimeCaches()
		state.filesParsed = 0
		state.bytesSinceReset = 0
		released++
	}
	return released
}

// parseWorkerStore hands each parse worker of a batch the cache of the same
// worker slot from the previous batch. FilesHandler starts exactly
// `concurrency` workers per batch, and batches run one after another, so a
// worker slot is only ever busy in one goroutine; round-robin over the pool
// therefore never shares a cache between two live parsers.
func (c *Config) parseWorkerStore(parser *antlrASTParseWorker) *utils.SafeMap[any] {
	if !antlrCacheReuseEnabled() {
		return parser.initWorker()
	}
	c.parseStoreMu.Lock()
	defer c.parseStoreMu.Unlock()
	if n := len(c.parseStores); n > 0 {
		i := c.parseStoreNext % n
		c.parseStoreNext++
		return c.parseStores[i]
	}
	store := parser.initWorker()
	c.parseStores = append(c.parseStores, store)
	return store
}

// GetFileHandler parses every file of one batch and streams the ASTs to the
// caller. The parser pool is created here, once per batch: each worker gets its
// own ssa.AntlrCache (see antlrASTParseWorker.initWorker), the cache is reset
// once the worker has parsed antlrCacheResetEveryBytes of source, and the whole
// pool becomes unreachable as soon as the returned channel is drained and this
// function's goroutines exit. No state is kept between batches.
func (c *Config) GetFileHandler(
	filesystem filesys_interface.FileSystem,
	preHandlerFiles []string,
	preHandlerFileSet map[string]struct{},
) <-chan *ssareducer.FileContent {
	parser := newAntlrASTParseWorker(c)
	parse := func(path string, content []byte, store *utils.SafeMap[any]) (ssa.FrontAST, error) {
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

		return parser.parseFileAST(path, utils.UnsafeBytesToString(content), store)
	}
	initWorker := func() *utils.SafeMap[any] {
		return c.parseWorkerStore(parser)
	}
	concurrency := int(c.GetCompileConcurrency())
	astBuildWindow := c.resolveASTBuildWindow(concurrency)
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
				debug.SetMemoryLimit(memLimit)
				log.Infof("[ssa-compile] large project: set GOMEMLIMIT=%s (usable of %s system memory, compile_memory_limit)",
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
		parse, initWorker,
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

// largeProjectFileCountFloor is the file count above which a project is
// treated as large even when the filesystem reports no byte sizes.
//
// A prepared or cached source filesystem answers a walk with virtual entries
// whose size is zero, so HandlerBytes stays 0 and a 100MB project looked small:
// the AST build window stayed unbounded and the ANTLR cache kept the default
// 64MB reset budget instead of the 8MB one. The yaklang self-scan then held
// every parse tree of a batch and ~2.2GB of ATN prediction objects. Counting
// files is immune to that: two thousand source files cannot be a small project.
const (
	largeProjectFileCountFloor = 2000
	assumedSourceFileBytes     = 8192
)

// CompileInputBytes is the byte size of the compile inputs.
//
// The walked size is a lower bound: a prepared or cached source filesystem
// reports a size for some entries and zero for others, so a 100MB project can
// present only a few hundred kilobytes. The file count gives a second lower
// bound, and the larger one decides. Without this a large project kept the
// small-project profile: no AST build window, the 64MB ANTLR reset budget, and
// every parse tree of a batch resident.
func (s *ScanResult) CompileInputBytes() int64 {
	if s == nil {
		return 0
	}
	bytes := s.HandlerBytes
	if s.HandlerTotal >= largeProjectFileCountFloor {
		if estimated := int64(s.HandlerTotal) * assumedSourceFileBytes; estimated > bytes {
			bytes = estimated
		}
	}
	return bytes
}

type ScanResult struct {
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
			if exclude != nil && exclude(fullPath) {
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
				return nil
			}
			if exclude != nil && exclude(path) {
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

	return result, err
}
