package ssaapi

import (
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"

	"go.uber.org/atomic"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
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
	symbol map[string]Values

	// variable
	alertVariable []string
	variable      *orderedmap.OrderedMap // string - int

	size int // value size
	// message info
	checkMsg []string

	unName Values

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
		symbol:        make(map[string]Values),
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

var resultCache = utils.NewTTLCache[*SyntaxFlowResult](10 * time.Minute)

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

// liveResults holds results that may never get a database row. A report export
// only sees the risk row, so it resolves the alert value through ResultUUID.
// The TTL matches the saved-result cache: a scan publishes a risk while the
// producing result is still fresh.
//
// The cache is capacity-bounded: a scan creates one result per rule batch, so
// an unbounded registry pinned millions of result graphs (each with its own
// Value depend/effect maps) for the whole TTL window and drove peak RSS to
// ~25 GiB on core. Report writers receive the result object directly, so only
// recent results must stay resolvable by UUID.
var liveResults = utils.NewTTLCacheWithCapacity[*SyntaxFlowResult](liveResultsCapacity, 10*time.Minute)

const liveResultsCapacity = 8192

func registerLiveResult(res *SyntaxFlowResult) {
	if res == nil || res.resultUUID == "" {
		return
	}
	liveResults.Set(res.resultUUID, res)
}

// CreateResultFromUUID returns an in-process result by its UUID. Database
// results are resolvable this way too while their cache entry is alive.
func CreateResultFromUUID(id string) *SyntaxFlowResult {
	if id == "" {
		return nil
	}
	if res, ok := liveResults.Get(id); ok {
		return res
	}
	return nil
}

func CreateResultFromQuery(res *sfvm.SFFrameResult, config *ssaconfig.Config) *SyntaxFlowResult {
	ret := createEmptyResult()
	ret.setMemoryResult(res)
	ret.rule = res.GetRule()
	ret.Config = config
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
	res.SymbolTable = res.SymbolTable.Map(func(s string, vo sfvm.Values) (string, sfvm.Values, error) {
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

// releaseQueryState drops the per-query graph after risks are delivered.
// alertVariable stays available: scan result callbacks can receive the result
// at the later compile-stage boundary, after this release has run. The names
// are the compact public summary, not the value graph.
func (r *SyntaxFlowResult) releaseQueryState() {
	if r == nil {
		return
	}
	r.memResult = nil
	r.symbol = make(map[string]Values)
	r.unName = nil
	r.variable = nil
	r.checkMsg = nil
}
