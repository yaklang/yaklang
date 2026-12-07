package ssaapi

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/utils/yakunquote"

	"github.com/samber/lo"

	"github.com/gobwas/glob"

	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

var _ sfvm.ValueOperator = (*Value)(nil)

func (v *Value) IsMap() bool {
	kind := v.GetTypeKind()
	return kind == ssa.MapTypeKind || kind == ssa.ObjectTypeKind
}

func (v *Value) IsEmpty() bool {
	return v == nil
}

func (v *Value) ShouldUseConditionCandidate() bool {
	return false
}

func (v *Value) MergeProvenanceFrom(source sfvm.ValueOperator) {
	if v == nil || utils.IsNil(source) {
		return
	}
	other, ok := source.(*Value)
	if !ok || other == nil {
		return
	}

	if len(other.Predecessors) > 0 && v != other {
		if len(v.Predecessors)+len(other.Predecessors) < 32 {
			for _, pred := range other.Predecessors {
				v.Predecessors = utils.AppendSliceItemWhenNotExists(v.Predecessors, pred)
			}
		} else {
			seen := make(map[*PredecessorValue]struct{}, len(v.Predecessors))
			for _, pred := range v.Predecessors {
				seen[pred] = struct{}{}
			}
			for _, pred := range other.Predecessors {
				if _, exists := seen[pred]; !exists {
					v.Predecessors = append(v.Predecessors, pred)
					seen[pred] = struct{}{}
				}
			}
		}
	}
	if other.EffectOn != nil {
		other.EffectOn.ForEach(func(_ int64, effect *Value) bool {
			effect.RemoveDependOn(other)
			v.AppendEffectOn(effect)
			return true
		})
	}
	if other.DependOn != nil {
		other.DependOn.ForEach(func(_ int64, depend *Value) bool {
			depend.RemoveEffectOn(other)
			v.AppendDependOn(depend)
			return true
		})
	}
}

func (v *Value) GetOpcode() string {
	return v.getOpcode().String()
}

func (v *Value) GetBinaryOperator() string {
	sa := v.GetSSAInst()
	if utils.IsNil(sa) {
		return ""
	}
	if sa.GetOpcode() == ssa.SSAOpcodeBinOp {
		binop, ok := ssa.ToBinOp(sa)
		if !ok {
			return ""
		}
		return string(binop.Op)
	}
	return ""
}

func (v *Value) GetUnaryOperator() string {
	sa := v.GetSSAInst()
	if utils.IsNil(sa) {
		return ""
	}
	if sa.GetOpcode() == ssa.SSAOpcodeUnOp {
		unOp, ok := ssa.ToUnOp(sa)
		if !ok {
			return ""
		}
		return string(unOp.Op)
	}
	return ""
}

func (v *Value) Recursive(f func(operator sfvm.ValueOperator) error) error {
	return f(v)
}

func (v *Value) IsList() bool {
	return v.GetTypeKind() == ssa.SliceTypeKind
}

func (v *Value) GetAnchorBitVector() *utils.BitVector {
	if v == nil || v.anchorBits == nil {
		return nil
	}
	return v.anchorBits
}

// SetAnchorBitVector stores the anchor bitvector WITHOUT a defensive clone.
// The stored pointer is used directly to avoid the per-call allocation that
// dominated GC on large projects (BitVector.Clone was ~15% of allocations from
// Set alone; the anchor-scope merge/restore paths already Clone before calling,
// so Set's second clone was pure waste).
//
// ANCHOR-BITS INVARIANT (load-bearing for COW in sfvm.mergeAnchorBits): anchor
// bits are NEVER mutated in place. Every mutation site clones before Or/Set:
//   - sfvm.mergeAnchorBits 2nd branch: merged := dstBits.Clone() before Or.
//   - sfvm.applyScopedAnchorBits: merged := localBits.Clone() before Or.
//   - sfvm.buildSlotAnchorBitVectors: bits = existed.Clone() or NewBitVector.
//   - sf_cfg_native.go SetAnchorBitVector call sites: op.GetAnchorBitVector().Clone().
//
// Because of this invariant, a SHARED bitvector (e.g. another value's
// GetAnchorBitVector, as stored by mergeAnchorBits' COW first branch) is safe
// to pass here: any future mutation of the recipient's bits goes through a
// clone-first path, so the shared source is never corrupted. New call sites
// that need to mutate bits in place MUST Clone first.
func (v *Value) SetAnchorBitVector(bits *utils.BitVector) {
	if v == nil {
		return
	}
	if bits == nil {
		v.anchorBits = nil
		return
	}
	v.anchorBits = bits
}

func (v *Value) ExactMatch(ctx context.Context, mod ssadb.MatchMode, want string) (bool, sfvm.Values, error) {
	value := _SearchValue(v, mod, func(s string) bool { return s == want }, sfvm.WithAnalysisContext_Label("search-exact:"+want))
	return len(value) > 0, ToSFVMValues(value), nil
}

func (v *Value) GlobMatch(ctx context.Context, mod ssadb.MatchMode, g string) (bool, sfvm.Values, error) {
	matcher, err := glob.Compile(g)
	if err != nil {
		return false, nil, err
	}
	value := _SearchValue(v, mod, matcher.Match, sfvm.WithAnalysisContext_Label("search-glob:"+g))
	return len(value) > 0, ToSFVMValues(value), nil
}

func (v *Value) RegexpMatch(ctx context.Context, mod ssadb.MatchMode, re string) (bool, sfvm.Values, error) {
	matcher, err := regexp.Compile(re)
	if err != nil {
		return false, nil, err
	}
	value := _SearchValue(v, mod, matcher.MatchString, sfvm.WithAnalysisContext_Label("search-regexp:"+re))
	return len(value) > 0, ToSFVMValues(value), nil
}

func (v *Value) CompareString(items *sfvm.StringComparator) (sfvm.Values, []bool) {
	if v == nil || items == nil {
		return nil, []bool{false}
	}

	names := getValueNames(v)
	names = append(names, yakunquote.TryUnquote(v.String()))
	// The VM shares a comparator across all candidate values. Its regex
	// condition otherwise recompiles the same pattern for every instruction.
	if len(items.Conditions) == 1 && items.Conditions[0] != nil &&
		items.Conditions[0].FilterMode == sfvm.RegexpConditionFilter &&
		(items.MatchMode == sfvm.MatchHave || items.MatchMode == sfvm.MatchHaveAny) {
		re := valueRegexp(items.Conditions[0].Pattern)
		return sfvm.ValuesOf(v), []bool{re != nil && slices.ContainsFunc(names, re.MatchString)}
	}
	return sfvm.ValuesOf(v), []bool{items.Matches(names...)}
}

var valueRegexps = utils.NewCacheEx[*regexp.Regexp](utils.WithCacheCapacity(256))

func valueRegexp(pattern string) *regexp.Regexp {
	if re, ok := valueRegexps.Get(pattern); ok {
		return re
	}
	re, _ := regexp.Compile(pattern)
	valueRegexps.Set(pattern, re)
	return re
}

func (v *Value) CompareConst(comparator *sfvm.ConstComparator) bool {
	if v == nil || comparator == nil {
		return false
	}
	return comparator.Matches(v.String())
}

func (v *Value) CompareOpcode(comparator *sfvm.OpcodeComparator) (sfvm.Values, []bool) {
	if v == nil || comparator == nil {
		return nil, []bool{false}
	}
	// Hoist the per-value op strings once (was inside the check closure, which
	// allocated []string{...} + slices.Contains on EVERY comparator call → N
	// values × K registered binOps = N*K slice allocations, a major GC driver).
	vOpcode := v.getOpcode()
	vBinOp := v.GetBinaryOperator()
	vUnaryOp := v.GetUnaryOperator()
	checkOp := func(opcode ssa.Opcode) bool { return vOpcode == opcode }
	checkBinOrUnaryOp := func(op string) bool { return op == vBinOp || op == vUnaryOp }
	return sfvm.ValuesOf(v), []bool{comparator.AllSatisfy(checkOp, checkBinOrUnaryOp)}
}

func (v *Value) GetCallActualParams(start int, contain bool) (sfvm.Values, error) {
	call, isCall := ssa.ToCall(v.getValue())
	if !isCall {
		return nil, utils.Errorf("ssa.Value is not a call")
	}

	rets := make(Values, 0)
	addvalue := func(id int64) {
		value, ok := call.GetValueById(id)
		if !ok {
			return
		}
		ret := v.NewValue(value)
		ret.AppendPredecessor(v, sfvm.WithAnalysisContext_Label(
			fmt.Sprintf("actual-args[%d](containRest:%v)", start, contain),
		))
		sfvm.MergeAnchor(v, ret)
		rets = append(rets, ret)
	}
	add := func(param []int64) {
		if len(param) <= start {
			return
		}
		if contain {
			for i := start; i < len(param); i++ {
				value := param[i]
				addvalue(value)
			}
		} else {
			value := param[start]
			addvalue(value)
		}
	}
	add(call.Args)
	if utils.IsNil(rets) {
		return nil, utils.Errorf("ssa.Value no actual params")
	}
	return ToSFVMValues(rets), nil
}

func (v *Value) GetCalled() (sfvm.Values, error) {
	ret := v.GetCalledBy()
	results := ToSFVMValues(ret)
	results.AppendPredecessor(v, sfvm.WithAnalysisContext_Label("call"))
	return results, nil
}

func (v *Value) GetFields() (sfvm.Values, error) {
	if v.IsMap() || v.IsObject() {
		members := lo.Map(v.GetAllMember(), func(item *Value, index int) sfvm.ValueOperator {
			return item
		})
		return sfvm.NewValues(members), nil
	}
	return sfvm.NewEmptyValues(), nil
}

func (v *Value) GetMembersByString(key string) (sfvm.Values, bool) {
	if v.IsMap() || v.IsList() || v.IsObject() {
		for _, m := range v.GetMember(v.NewValue(ssa.NewConst(key))) {
			if m != nil {
				return sfvm.ValuesOf(m), true
			}
		}
		return nil, false
	}
	// return v.GetUsers(), nil
	return nil, false
}

func (v *Value) GetSyntaxFlowUse() (sfvm.Values, error) {
	return ToSFVMValues(v.GetUsers()), nil
}
func (v *Value) GetSyntaxFlowDef() (sfvm.Values, error) {
	return ToSFVMValues(v.GetOperands()), nil
}
func (v *Value) GetSyntaxFlowTopDef(sfResult *sfvm.SFFrameResult, sfConfig *sfvm.Config, config ...*sfvm.RecursiveConfigItem) (sfvm.Values, error) {
	// DataFlowWithSFConfig 返回 Values，需要转换为 sfvm.ValueOperator
	return DataFlowWithSFConfig(sfResult, sfConfig, v, TopDefAnalysis, config...), nil
}

func (v *Value) GetSyntaxFlowBottomUse(sfResult *sfvm.SFFrameResult, sfConfig *sfvm.Config, config ...*sfvm.RecursiveConfigItem) (sfvm.Values, error) {
	// DataFlowWithSFConfig 返回 Values，需要转换为 sfvm.ValueOperator
	return DataFlowWithSFConfig(sfResult, sfConfig, v, BottomUseAnalysis, config...), nil
}

func (v *Value) ListIndex(i int) (sfvm.ValueOperator, error) {
	if i == 0 {
		return v, nil
	}
	if !v.IsList() {
		return nil, utils.Error("ssa.Value is not a list")
	}
	members := v.GetMember(v.NewValue(ssa.NewConst(i)))
	for _, member := range members {
		if member != nil {
			return member, nil
		}
	}
	return nil, utils.Errorf("ssa.Value %v cannot call by slice, like v[%v]", v.String(), i)
}

type predecessorKey struct {
	id   int64
	info sfvm.AnalysisContext
}

type predecessorIndex struct {
	mu        sync.Mutex
	head      *PredecessorValue
	length    int
	positions map[predecessorKey]int
}

// Scans typically revisit a handful of high fan-in nodes. Bound both the
// number of indexed nodes and the number of positions per node. Expiration
// releases the graphs even when no subsequent rule touches the cache.
//
// A 2s TTL evicted the index between calls on the same hot node, and each miss
// refilled a full map: on dotCMS/core this single site allocated 183.8GB, 43.6%
// of the whole run, and drove the GC. Keep the index long enough to survive a
// rule's descent, and reuse its buckets instead of reallocating them.
const predecessorIndexLimit = 8192

// Below this many edges a linear scan costs less than a map. Most nodes have a
// few dozen predecessors, and building a map for each of them was the single
// largest allocator in a large scan: syncEdges reached 27.9GB of 55GB in seven
// minutes because every 32-edge node got a fresh bucket array.
const predecessorIndexMinEdges = 256

var predecessorIndexes = utils.NewCacheExWithKey[*Value, *predecessorIndex](
	utils.WithCacheCapacity(256),
	utils.WithCacheTTL(45*time.Second),
)

func (idx *predecessorIndex) syncEdges(edges []*PredecessorValue) {
	rebuild := idx.positions == nil || idx.head != edges[0] || idx.length > len(edges)
	if rebuild {
		if idx.positions == nil {
			size := min(len(edges), predecessorIndexLimit)
			idx.positions = make(map[predecessorKey]int, size)
		} else {
			// The list shrank or was replaced. clear() keeps the bucket array,
			// so a refill reuses the allocation instead of allocating a new map.
			clear(idx.positions)
		}
		idx.head = edges[0]
		idx.length = 0
	}
	for ; idx.length < min(len(edges), predecessorIndexLimit); idx.length++ {
		p := edges[idx.length]
		if p != nil && p.Node != nil {
			idx.positions[predecessorKey{p.Node.GetId(), p.Info}] = idx.length
		}
	}
}

func (v *Value) AppendPredecessor(operator sfvm.ValueOperator, opts ...sfvm.AnalysisContextOption) error {
	result, ok := operator.(*Value)
	if !ok {
		return nil
	}
	// Build the analysis context as a stack value (no heap allocation); it is
	// inlined into the PredecessorValue below. The old code did
	// `ctx := sfvm.NewDefaultAnalysisContext()` (a heap alloc) on every call,
	// which was the #1 allocator and drove GC to ~66% of CPU on large projects.
	ctx := sfvm.AnalysisContext{Step: -1, Label: ""}
	for _, opt := range opts {
		opt(&ctx)
	}
	matches := func(pred *PredecessorValue) bool {
		return pred != nil && pred.Node != nil && pred.Info == ctx && ValueCompare(pred.Node, result)
	}
	edges := v.Predecessors
	if len(edges) >= predecessorIndexMinEdges && result != nil {
		idx, _ := predecessorIndexes.GetOrLoad(v, func() (*predecessorIndex, error) { return &predecessorIndex{}, nil })
		idx.mu.Lock()
		defer idx.mu.Unlock()
		idx.syncEdges(edges)
		if pos, ok := idx.positions[predecessorKey{result.GetId(), ctx}]; ok && matches(edges[pos]) {
			return nil
		}
		// Small lists historically also deduplicated pointer/reference aliases.
		// On large lists scan only the overflow beyond the bounded exact index.
		if len(edges) > 256 {
			edges = edges[idx.length:]
		}
	}
	for _, pred := range edges {
		if matches(pred) {
			return nil
		}
	}
	v.Predecessors = append(v.Predecessors, &PredecessorValue{Node: result, Info: ctx})
	return nil
}

func (v *Value) FileFilter(path string, match string, rule map[string]string, rule2 []string) (sfvm.Values, error) {
	return v.ParentProgram.FileFilter(path, match, rule, rule2)
}

func (v *Value) NewConst(i any, rng ...*memedit.Range) sfvm.ValueOperator {
	return v.NewConstValue(i, rng...)
}
