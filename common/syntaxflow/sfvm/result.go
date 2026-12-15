package sfvm

import (
	"bytes"
	"fmt"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"

	"github.com/yaklang/yaklang/common/yak/yaklib/codec"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

type SFFrameResult struct {
	// base info
	config *Config
	rule   *schema.SyntaxFlowRule
	// additional info
	Description *omap.OrderedMap[string, string]
	CheckParams []string
	Errors      []string
	// value
	SymbolTable      *omap.OrderedMap[string, Values]
	UnNameValue      Values
	AlertSymbolTable *utils.SafeMap[Values]

	// symbolIDCache memoizes symbol-name -> id set for the dataflow fast path.
	// It lives on the result, not on sfCheck: a dataflow opcode creates one
	// sfCheck per source, so a per-check cache re-walked the whole
	// $source/$filter symbol table once per source (52k times on large
	// projects). Every source of one rule execution shares this result.
	//
	// MergeByResultLocked clears it, so a set never outlives the symbol state
	// it was built from.
	symbolIDMu     sync.Mutex
	symbolIDCache  symbolSets[int64]
	symbolKeyCache symbolSets[InstructionKey]
}

// GetOrBuildSymbolIDs returns the cached id set for name, building it with
// build on a miss. An empty result is not cached: an unbound symbol must stay
// observable so a later binding still resolves normally.
func (s *SFFrameResult) GetOrBuildSymbolIDs(name string, build func() map[int64]struct{}) map[int64]struct{} {
	if s == nil || name == "" {
		return nil
	}
	s.symbolIDMu.Lock()
	defer s.symbolIDMu.Unlock()
	return s.symbolIDCache.getOrBuild(name, build)
}

// SymbolInstructionKeys returns the program-scoped instruction IDs bound to name.
// Callers share the read-only set until the frame merges new symbol values.
func (s *SFFrameResult) SymbolInstructionKeys(name string) map[InstructionKey]struct{} {
	if s == nil || s.SymbolTable == nil || name == "" {
		return nil
	}
	s.symbolIDMu.Lock()
	defer s.symbolIDMu.Unlock()
	return s.symbolKeyCache.getOrBuild(name, func() map[InstructionKey]struct{} {
		values, _ := s.SymbolTable.Get(name)
		return instructionKeySet(values)
	})
}

// VisibleSymbolInstructionKeys keeps the recursive filter's short path
// consistent with frame lookup. Only local bindings can be cached by
// the result, since two independent calls can supply different inputs.
func (s *SFFrameResult) VisibleSymbolInstructionKeys(name string, c *Config) map[InstructionKey]struct{} {
	if ids := s.SymbolInstructionKeys(name); len(ids) > 0 || c == nil || s == nil || c.initialContextVars == nil {
		return ids
	}
	if _, ok := s.SymbolTable.Get(name); ok {
		return nil
	}
	values, _ := c.lookupSymbol(name)
	return instructionKeySet(values)
}

func instructionKeySet(values Values) map[InstructionKey]struct{} {
	if len(values) == 0 {
		return nil
	}
	keys := make(map[InstructionKey]struct{}, len(values))
	for _, value := range values {
		if key, ok := InstructionKeyOf(value); ok {
			keys[key] = struct{}{}
		}
	}
	return keys
}

type symbolSets[K comparable] map[string]map[K]struct{}

func (sets *symbolSets[K]) getOrBuild(name string, build func() map[K]struct{}) map[K]struct{} {
	if ids, ok := (*sets)[name]; ok {
		return ids
	}
	ids := build()
	if len(ids) == 0 {
		return nil
	}
	if *sets == nil {
		*sets = make(symbolSets[K], 4)
	}
	(*sets)[name] = ids
	return ids
}

// ClearSymbolIDs drops every cached id set after the symbol table changes.
func (s *SFFrameResult) ClearSymbolIDs() {
	if s == nil {
		return
	}
	s.symbolIDMu.Lock()
	s.symbolIDCache = nil
	s.symbolKeyCache = nil
	s.symbolIDMu.Unlock()
}

func NewSFResult(rule *schema.SyntaxFlowRule, config *Config) *SFFrameResult {
	return &SFFrameResult{
		config:           config,
		rule:             rule,
		Description:      omap.NewEmptyOrderedMap[string, string](),
		CheckParams:      make([]string, 0),
		SymbolTable:      omap.NewEmptyOrderedMap[string, Values](),
		AlertSymbolTable: utils.NewSafeMap[Values](),
	}
}

// DetachedCopy returns a result that keeps only what a finished rule still has
// to answer after its risks were streamed: the alert symbols under their own
// names. It drops the query config, the rule, the full symbol table and the
// unnamed values, so the copy no longer pins the frame, the program or the fed
// values that produced them.
func (s *SFFrameResult) DetachedCopy() *SFFrameResult {
	if s == nil {
		return nil
	}
	alerts := utils.NewSafeMap[Values]()
	names := make(map[string]struct{})
	if s.AlertSymbolTable != nil {
		s.AlertSymbolTable.ForEach(func(name string, vs Values) bool {
			alerts.Set(name, vs)
			names[name] = struct{}{}
			return true
		})
	}
	symbols := omap.NewEmptyOrderedMap[string, Values]()
	if s.SymbolTable != nil {
		s.SymbolTable.ForEach(func(name string, vs Values) bool {
			if _, ok := names[name]; ok {
				symbols.Set(name, vs)
			}
			return true
		})
	}
	return &SFFrameResult{SymbolTable: symbols, AlertSymbolTable: alerts, Errors: append([]string(nil), s.Errors...)}
}

// NewSFFrameResultAccumulator creates an independent merge target from seed.
// Source-mode execution runs one rule in bounded hit batches against the same
// frame; the frame flushes between batches, so the seed cannot be retained as
// the accumulator directly.
func NewSFFrameResultAccumulator(seed *SFFrameResult) *SFFrameResult {
	if seed == nil {
		return nil
	}
	accumulated := NewSFResult(seed.rule, seed.config)
	seed.Description.ForEach(func(key string, value string) bool {
		accumulated.Description.Set(key, value)
		return true
	})
	accumulated.MergeByResult(seed)
	return accumulated
}

func (s *SFFrameResult) GetAlertInfo(name string) (*schema.SyntaxFlowDescInfo, bool) {
	return s.rule.GetAlertInfo(name)
}
func (s *SFFrameResult) GetRule() *schema.SyntaxFlowRule {
	return s.rule
}

func (s *SFFrameResult) MergeByResult(result *SFFrameResult) {
	s.MergeByResultLocked(result)
}

// MergeByResultLocked is MergeByResult for callers that already hold whatever
// serialization protects s/result (e.g. sfCheck.config.Mutex). It does NOT take
// any lock itself.
func (s *SFFrameResult) MergeByResultLocked(result *SFFrameResult) {
	result.SymbolTable.ForEach(func(i string, v Values) bool {
		if value, ok := s.SymbolTable.Get(i); ok {
			s.SymbolTable.Set(i, MergeValues(value, v))
		} else {
			s.SymbolTable.Set(i, v)
		}
		return true
	})
	// The symbol table just changed, so any cached id set may be stale.
	s.ClearSymbolIDs()
	result.AlertSymbolTable.ForEach(func(key string, value Values) bool {
		if existing, ok := s.AlertSymbolTable.Get(key); ok {
			s.AlertSymbolTable.Set(key, MergeValues(existing, value))
		} else {
			s.AlertSymbolTable.Set(key, value)
		}
		return true
	})
	//for k, v := range result.AlertDesc {
	//	s.AlertDesc[k] = v
	//}
	s.CheckParams = append(s.CheckParams, result.CheckParams...)
	s.Errors = append(s.Errors, result.Errors...)
}

// MergeByResultMetaLocked propagates only the cheap metadata (CheckParams,
// Errors) without touching the symbol/alert tables. Used by sfCheck.clearup
// when the child result has no mergeable named symbol (the common case for
// dataflow include=/exclude= sub-rules that bind only $__next__ or nothing),
// so the expensive MergeValues dedup loops are skipped entirely while compile
// errors / check params still surface. Caller MUST hold the config mutex.
func (s *SFFrameResult) MergeByResultMetaLocked(result *SFFrameResult) {
	s.CheckParams = append(s.CheckParams, result.CheckParams...)
	s.Errors = append(s.Errors, result.Errors...)
}

type showConfig struct {
	showCode bool
	showDot  bool
	showAll  bool
}
type ShowOption func(config *showConfig)

func WithShowCode(show ...bool) ShowOption {
	return func(config *showConfig) {
		if len(show) > 0 {
			config.showCode = show[0]
		} else {
			config.showCode = true
		}
	}
}
func WithShowDot(show ...bool) ShowOption {
	return func(config *showConfig) {
		if len(show) > 0 {
			config.showDot = show[0]
		} else {
			config.showDot = true
		}
	}
}
func WithShowAll(show ...bool) ShowOption {
	return func(config *showConfig) {
		if len(show) > 0 {
			config.showAll = show[0]
		} else {
			config.showAll = true
		}
	}
}
func (s *SFFrameResult) Show(opts ...ShowOption) {
	log.Infof(s.String(opts...))
}
func (s *SFFrameResult) String(opts ...ShowOption) string {
	cfg := new(showConfig)
	for _, f := range opts {
		f(cfg)
	}
	buf := bytes.NewBufferString("")
	buf.WriteString(fmt.Sprintf("rule md5 hash: %v\n", codec.Md5(s.rule.Content)))
	buf.WriteString(fmt.Sprintf("rule preview: %v\n", utils.ShrinkString(s.rule.Content, 64)))
	buf.WriteString(fmt.Sprintf("description: %v\n", s.GetDescription()))
	if len(s.Errors) > 0 {
		buf.WriteString("ERROR:\n")
		prefix := "  "
		for idx, e := range s.Errors {
			buf.WriteString(prefix + fmt.Sprint(idx) + ". " + e + "\n")
		}
		return buf.String()
	}
	if s.SymbolTable.Len() > 0 {
		buf.WriteString("Result Vars: \n")
	}
	if cfg.showAll {
		s.SymbolTable.ForEach(func(i string, v Values) bool {
			showValueMap(buf, i, v, cfg)
			return true
		})
	} else {
		if s.AlertSymbolTable.Count() > 0 {
			s.AlertSymbolTable.ForEach(func(key string, value Values) bool {
				if info, b := s.GetAlertInfo(key); b {
					buf.WriteString(fmt.Sprintf("value: %s description: %v\n", key, codec.AnyToString(info.Msg)))
				}
				showValueMap(buf, key, value, cfg)
				return true
			})
		} else if s.SymbolTable.Len() > 0 {
			s.SymbolTable.ForEach(func(i string, v Values) bool {
				showValueMap(buf, i, v, cfg)
				return true
			})
		} else {
			showValueMap(buf, "_", s.UnNameValue, cfg)
		}
	}
	return buf.String()
}

func showValueMap(buf *bytes.Buffer, varName string, value Values, cfg *showConfig) {
	all := value
	if len(all) == 0 {
		return
	}
	prefixVariable := "  "
	// varName := item.Key
	if !strings.HasPrefix(varName, "$") {
		varName = "$" + varName
	}
	buf.WriteString(prefixVariable + varName + ":\n")
	prefixVariableResult := "    "
	for idxRaw, v := range all {
		var idx = fmt.Sprint(int64(idxRaw + 1))
		if raw, ok := v.(interface{ GetId() int64 }); ok {
			idx = fmt.Sprintf("t%v", raw.GetId())
		}
		line := v.String()
		if vv, ok := v.(interface{ SFVMVerboseResultString() string }); ok {
			line = vv.SFVMVerboseResultString()
			buf.WriteString(fmt.Sprintf(prefixVariableResult+"%v: %v\n", idx, line))
		} else {
			buf.WriteString(fmt.Sprintf(prefixVariableResult+"%v: %v\n", idx, utils.ShrinkString(line, 64)))
		}
		rangeIns, ok := v.(interface{ GetRange() *memedit.Range })
		if !ok {
			continue
		}
		ssaRange := rangeIns.GetRange()
		if ssaRange == nil {
			continue
		}
		start, end := ssaRange.GetStart(), ssaRange.GetEnd()
		editor := ssaRange.GetEditor()
		if editor == nil {
			continue
		}
		fileName := editor.GetUrl()
		if fileName == "" {
			var err error
			editor, err = ssadb.GetEditorByHash(editor.GetIrSourceHash())
			if err != nil {
				log.Warn(err)
			}
			if editor != nil {
				fileName = editor.GetFilename()
				if fileName == "" {
					fileName = `[md5:` + editor.GetIrSourceHash() + `]`
				}
			}
		}
		buf.WriteString(fmt.Sprintf(
			prefixVariableResult+"    %v:%v:%v - %v:%v\n",
			fileName, start.GetLine(), start.GetColumn(), end.GetLine(), end.GetColumn(),
		))
		if cfg.showCode {
			showValue, ok := v.(interface{ StringWithSourceCode(msg ...string) string })
			if !ok {
				continue
			}
			buf.WriteString(showValue.StringWithSourceCode())
		}

		if cfg.showDot {
			showDot, ok := v.(interface{ DotGraph() string })
			if !ok {
				continue
			}
			buf.WriteString(showDot.DotGraph())
		}
	}
}

func (s *SFFrameResult) Copy() *SFFrameResult {
	ret := NewSFResult(s.rule, s.config)
	ret.Description = s.Description.Copy()
	ret.CheckParams = append([]string{}, s.CheckParams...)
	ret.Errors = append([]string{}, s.Errors...)
	ret.SymbolTable = s.SymbolTable.Copy()
	ret.AlertSymbolTable = s.AlertSymbolTable
	return ret
}

func (s *SFFrameResult) Name() string {
	checkAndHandler := func(str ...string) string {
		for _, s2 := range str {
			if s2 != "" {
				return s2
			}
		}
		return ""
	}
	return checkAndHandler(s.rule.Title, s.rule.TitleZh, s.rule.Description, utils.ShrinkString(s.String(), 40))
}

func (s *SFFrameResult) GetDescription() string {
	if desc := s.rule.Description; desc != "" {
		return desc
	} else {
		info := map[string]string{
			"title":    s.rule.Title,
			"title_zh": s.rule.TitleZh,
			"desc":     s.rule.Description,
			"type":     string(s.rule.Purpose),
			"level":    string(s.rule.Severity),
			"lang":     string(s.rule.Language),
			"solution": s.rule.Solution,
		}
		return codec.AnyToString(info)
	}
}

func (s *SFFrameResult) ToGRPCModel() *ypb.SyntaxFlowResult {
	if s == nil {
		return nil
	}
	return &ypb.SyntaxFlowResult{
		ResultID:    0,
		TaskID:      "", // TODO: TaskID
		Kind:        "", // TODO: Kind
		ProgramName: "", // TODO: ProgramName

		RuleName:    s.rule.RuleName,
		Title:       s.rule.Title,
		TitleZh:     s.rule.TitleZh,
		Description: s.GetDescription(),
		Severity:    string(s.rule.Severity),
		Purpose:     string(s.rule.Purpose),
		Language:    string(s.rule.Language),
		RuleContent: s.rule.Content,
	}
}
