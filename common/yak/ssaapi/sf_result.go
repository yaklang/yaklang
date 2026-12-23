package ssaapi

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"

	"go.uber.org/atomic"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/utils/orderedmap"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

type SyntaxFlowResult struct {
	id       uint
	saveKind ssaconfig.SFResultSaveKind
	TaskID   string
	// resultUUID identifies this result even when it is never persisted. Risks
	// carry it so the scan can tell two in-memory results apart. ResultID
	// stays the database row id and is 0 until that row exists.
	resultUUID string
	// onRisk receives each risk this result builds. When it is set the result
	// does not write the risk row itself.
	onRisk []func(*schema.SSARisk, ...func(*gorm.DB) error)
	// auditHanded records alert slots whose graph was given to onRisk. A later
	// save of the same result must not write that graph again.
	auditHanded map[string]struct{}
	// dbKind is the syntaxflow result kind used when this result is persisted.
	dbKind schema.SyntaxflowResultKind
	// result
	memResult *sfvm.SFFrameResult
	dbResult  *ssadb.AuditResult
	// for create value
	program *Program
	//from db
	rule *schema.SyntaxFlowRule
	// cache
	// symbol caches GetValues results by variable name; unnamed values live
	// under "_". SafeMap keeps concurrent queries for different result
	// variables from racing on the cache (yaklang/yaklang#5690).
	symbol *utils.SafeMap[Values]

	// variable holds the lazily derived variable summary. SafeMap publishes
	// one snapshot built from the memory/DB result so concurrent callers
	// share the same counts and alert names.
	variable *utils.SafeMap[*variableSummary]

	// cacheGeneration is bumped whenever the value cache is reset (detach or
	// struct-scan cleanup). GetValues/GetUnNameValues capture it before reading
	// the snapshot and refuse to publish entries computed from a stale one.
	cacheGeneration atomic.Uint64

	size int // value size
	// message info
	checkMsg []string

	riskMap      map[string]*schema.SSARisk
	riskCountMap map[string]int64
	// riskPositions holds the (rule, file, code range) of every published risk.
	// One source position is one report row: unrolled loops and container-level
	// struct alerts otherwise produce N rows that point at the same code.
	riskPositions map[string]struct{}
	*ssaconfig.Config
}

func createEmptyResult() *SyntaxFlowResult {
	return &SyntaxFlowResult{
		symbol:        utils.NewSafeMap[Values](),
		variable:      utils.NewSafeMap[*variableSummary](),
		riskMap:       make(map[string]*schema.SSARisk),
		riskCountMap:  make(map[string]int64),
		riskPositions: make(map[string]struct{}),
		resultUUID:    uuid.NewString(),
	}
}

// GetResultUUID returns the stable identity of this result. It exists for
// results that are never persisted, so risks of one scan stay distinguishable
// without a database row.
func (r *SyntaxFlowResult) GetResultUUID() string {
	if r == nil {
		return ""
	}
	return r.resultUUID
}

var resultCacheId = atomic.NewInt64(1)

func getResultCacheId() uint {
	return uint(resultCacheId.Inc())
}

const (
	resultCacheTTL      = 10 * time.Minute
	resultCacheCapacity = 32
)

// Each result can retain a full query graph and its source editors. Limit the
// number of results held by each lookup cache as well as their idle lifetime.
var resultCache = utils.NewCacheExWithTTLAndCapacity[string, *SyntaxFlowResult](resultCacheTTL, resultCacheCapacity)

func CreateResultFromCache(kind ssaconfig.SFResultSaveKind, id uint64) *SyntaxFlowResult {
	if kind == ssaconfig.SFResultSaveNone {
		return nil
	}
	name := fmt.Sprintf("%s-%d", kind, id)
	if res, ok := resultCache.Get(name); ok {
		res.saveKind = kind
		return res
	}
	return nil
}

func setResultToCache(kind ssaconfig.SFResultSaveKind, res *SyntaxFlowResult) {
	// resultCache.Set(res.GetResultID(), res)
	if kind == ssaconfig.SFResultSaveNone {
		return
	}
	res.saveKind = kind
	name := fmt.Sprintf("%s-%d", kind, res.GetResultID())
	if name != "" {
		resultCache.Set(name, res)
	}
}

// liveResults provides recent UUID lookups for results that may have no row.
var liveResults = utils.NewCacheExWithTTLAndCapacity[string, *SyntaxFlowResult](resultCacheTTL, resultCacheCapacity)

// activeRiskResults pins each result during synchronous risk delivery. Report
// handlers must be able to resolve its UUID even if other queries evict it.
var activeRiskResults = struct {
	sync.RWMutex
	byUUID map[string]*riskDelivery
}{byUUID: make(map[string]*riskDelivery)}

type riskDelivery struct {
	result *SyntaxFlowResult
	users  int
}

// A handler can synchronously build another risk from the same result. Keep
// its UUID available until the last callback using that result returns.
func pinRiskResult(id string, result *SyntaxFlowResult) func() {
	activeRiskResults.Lock()
	entry := activeRiskResults.byUUID[id]
	if entry == nil {
		entry = &riskDelivery{result: result}
		activeRiskResults.byUUID[id] = entry
	}
	entry.users++
	activeRiskResults.Unlock()
	return func() {
		activeRiskResults.Lock()
		defer activeRiskResults.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(activeRiskResults.byUUID, id)
		}
	}
}

func registerLiveResult(res *SyntaxFlowResult) {
	if res == nil || res.resultUUID == "" {
		return
	}
	liveResults.Set(res.resultUUID, res)
}

// CreateResultFromUUID returns the result being delivered to a risk handler or
// a result still in the bounded process cache.
func CreateResultFromUUID(id string) *SyntaxFlowResult {
	if id == "" {
		return nil
	}
	activeRiskResults.RLock()
	entry := activeRiskResults.byUUID[id]
	activeRiskResults.RUnlock()
	if entry != nil {
		return entry.result
	}
	if res, ok := liveResults.Get(id); ok {
		return res
	}
	return nil
}

func createUnregisteredResultFromQuery(res *sfvm.SFFrameResult, config *ssaconfig.Config) *SyntaxFlowResult {
	ret := createEmptyResult()
	ret.setMemoryResult(res)
	ret.rule = res.GetRule()
	ret.Config = config
	ret.saveKind = config.GetSyntaxFlowResultKind()
	return ret
}

func CreateResultFromQuery(res *sfvm.SFFrameResult, config *ssaconfig.Config) *SyntaxFlowResult {
	ret := createUnregisteredResultFromQuery(res, config)
	registerLiveResult(ret)
	return ret
}

func CreateResultWithProg(prog *Program, res *sfvm.SFFrameResult) *SyntaxFlowResult {
	ret := createEmptyResult()
	ret.program = prog
	ret.setMemoryResult(res)
	ret.rule = res.GetRule()
	registerLiveResult(ret)
	return ret
}

func (r *SyntaxFlowResult) setMemoryResult(res *sfvm.SFFrameResult) {
	r.memResult = res
	size := 0
	sortFunc := func(vo sfvm.Values) sfvm.Values {
		// Preserve non-*Value synthetic carriers (e.g. cfg ctx / structured guards),
		// but only sort concrete *Value instances by source location.
		values := make(Values, 0)
		others := make([]sfvm.ValueOperator, 0)
		for _, op := range vo {
			if utils.IsNil(op) || op.IsEmpty() {
				continue
			}
			if v, ok := op.(*Value); ok {
				values = append(values, v)
				continue
			}
			others = append(others, op)
		}
		size += len(values) + len(others)
		sort.Slice(values, func(i, j int) bool {
			// sort by file
			valueI := values[i]
			valueJ := values[j]
			rangeI := valueI.GetRange()
			rangeJ := valueJ.GetRange()
			if rangeI == nil || rangeI.GetEditor() == nil {
				return false // i < j
			}
			if rangeJ == nil || rangeJ.GetEditor() == nil {
				return true // i > j
			}
			fileI := rangeI.GetEditor().GetFilename()
			fileJ := rangeJ.GetEditor().GetFilename()
			if fileI != fileJ {
				return fileI < fileJ // i < j // 文件名小的在前
			}
			offsetI := rangeI.GetStartOffset()
			offsetJ := rangeJ.GetStartOffset()
			if offsetI != offsetJ {
				return offsetI < offsetJ // i < j // 偏移小的在前
			}
			return i < j // all same just by index
		})
		sorted := make([]sfvm.ValueOperator, 0, len(values)+len(others))
		for _, v := range values {
			if v == nil || v.IsEmpty() {
				continue
			}
			sorted = append(sorted, v)
		}
		sorted = append(sorted, others...)
		return sfvm.NewValues(sorted)
	}
	res.SymbolTable = omap.Map(res.SymbolTable, func(s string, vo sfvm.Values) (string, sfvm.Values, error) {
		return s, sortFunc(vo), nil
	})
	res.UnNameValue = sortFunc(res.UnNameValue)
	r.size = size
}

func (r *SyntaxFlowResult) GetSFResult() *sfvm.SFFrameResult {
	if r == nil {
		return nil
	}
	return r.memResult
}

func (r *SyntaxFlowResult) String(opts ...sfvm.ShowOption) string {
	if r == nil || r.memResult == nil {
		return ""
	}
	return r.memResult.String(opts...)
}

func (r *SyntaxFlowResult) Show(opts ...sfvm.ShowOption) {
	if r == nil || r.memResult == nil {
		return
	}
	r.memResult.Show(opts...)
}

func (r *SyntaxFlowResult) Name() string {
	if r == nil {
		return ""
	}

	checkAndHandler := func(str ...string) string {
		for _, s2 := range str {
			if s2 != "" {
				return s2
			}
		}
		return ""
	}
	return checkAndHandler(r.rule.Title, r.rule.TitleZh, r.rule.Description, utils.ShrinkString(r.String(), 40))
}

func (r *SyntaxFlowResult) GetAlertMsg(name string) (string, bool) {
	if info, ok := r.GetAlertInfo(name); ok {
		return info.ShortMessage(), true
	}
	return "", false
}
func (r *SyntaxFlowResult) GetAlertInfo(name string) (*schema.SyntaxFlowDescInfo, bool) {
	return r.rule.GetAlertInfo(name)
}

func (r *SyntaxFlowResult) GetErrors() []string {
	if r == nil {
		return nil
	}
	if r.memResult != nil {
		return r.memResult.Errors
	} else if r.dbResult != nil {
		return r.dbResult.Errors
	}
	return nil
}

func (r *SyntaxFlowResult) GetCheckMsg() []string {
	if r == nil {
		return nil
	}

	if r.memResult != nil {
		msgs := make([]string, 0)
		for _, name := range r.memResult.CheckParams {
			if msg, ok := r.memResult.Description.Get("$" + name); ok {
				msgs = append(msgs, msg)
			}
		}
		return msgs
	} else if r.dbResult != nil {
		return r.dbResult.CheckMsg
	}

	return nil
}

func (r *SyntaxFlowResult) GetProgramName() string {
	if r == nil {
		return ""
	}
	if r.program != nil {
		return r.program.GetProgramName()
	}
	return ""
}

func (r *SyntaxFlowResult) GetProgramLang() ssaconfig.Language {
	if r == nil {
		return ""
	}
	if r.program != nil {
		return r.program.GetLanguage()
	}
	return ""
}

func (r *SyntaxFlowResult) GetFileCount() int {
	if r == nil || r.program == nil {
		return 0
	}
	if overlay := r.program.GetOverlay(); overlay != nil {
		return overlay.GetFileCount()
	}
	if r.program.Program != nil {
		return len(r.program.Program.FileList)
	}
	return 0
}

func (r *SyntaxFlowResult) GetLineCount() int {
	if r == nil {
		return 0
	}
	if r.program != nil {
		return r.program.Program.LineCount
	}
	return 0
}

func (r *SyntaxFlowResult) GetRule() *schema.SyntaxFlowRule {
	return r.rule
}

// DetachExecutionGraph releases the execution graph of a finished rule once its
// risks have already been streamed to the scan through onRisk. It freezes the
// summaries callers read after a scan (variable counts and alert names) and
// then drops the frame, the cached value handles and the risk callback. Without
// this, every result kept its frame, symbol table and fed values alive for the
// rest of the compile: a large project retained about a million of them.
//
// It returns whether the result carries any risk. A risk-free result can be
// dropped: the scan derives rule counts from its own bookkeeping, and the stage
// metrics only sum RiskCount over the kept results.
func (r *SyntaxFlowResult) DetachExecutionGraph() bool {
	if r == nil {
		return false
	}
	// Build the lazily derived summaries while the symbol table is still here.
	r.GetAllVariable()
	r.GetAlertVariables()

	// GetValueCount reports this map and GetValues answers from the detached
	// symbol table, so both must describe the same names. Trim the counts to
	// the alert variables: a caller never sees a count without values.
	if summary := r.getVariableSummary(); summary != nil && summary.variable != nil {
		trimmed := orderedmap.New()
		for _, name := range summary.alertVariable {
			if n, ok := summary.variable.Get(name); ok {
				trimmed.Set(name, n)
			}
		}
		r.storeVariableSummary(&variableSummary{
			variable:      trimmed,
			alertVariable: summary.alertVariable,
		})
	}

	risks := len(r.riskMap)

	// Keep a bare result that still answers GetValues for the alert names; the
	// frame, the rule and the full symbol table are what pinned the memory.
	r.memResult = r.memResult.DetachedCopy()
	// GetValues writes through this cache, so it must stay a usable map.
	r.resetValueCache()
	r.onRisk = nil
	r.auditHanded = nil
	if len(r.riskCountMap) == 0 {
		r.riskCountMap = nil
	}
	if len(r.riskPositions) == 0 {
		r.riskPositions = nil
	}
	return risks > 0
}

func (r *SyntaxFlowResult) IsDatabase() bool {
	if r != nil && r.dbResult != nil {
		return true
	}
	return false
}

func (r *SyntaxFlowResult) GetRiskCountMap() map[string]int64 {
	return r.riskCountMap
}

// IsProgMemoryCompile 判断program是否是内存编译的
func (r *SyntaxFlowResult) IsProgMemoryCompile() bool {
	if r == nil || r.program == nil {
		return false
	}
	return !r.program.HasSavedDB()
}
