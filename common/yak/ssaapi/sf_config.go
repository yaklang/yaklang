package ssaapi

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	sf "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type pureUntilContextKey struct{}

// WithScanUntilPredicates enables direct predicate evaluation for scan
// queries that have no per-binding capture callbacks. Interactive queries
// can observe even the anonymous result of an until subquery.
func WithScanUntilPredicates(ctx context.Context) context.Context {
	return context.WithValue(ctx, pureUntilContextKey{}, true)
}

// dataflowFilterShapes lists the sub-rule texts fastPathMatch can evaluate
// directly from a symbol id set, in the order resolveFastPath checks them. Any
// other text keeps the full sub-query as the authority (fastPathNone).
var dataflowFilterShapes = []struct {
	kind fastPathKind
	re   *regexp.Regexp
}{
	// `* & $source` / `<self> & $source`: the path intersects the symbol's ids.
	{fastPathInclude, regexp.MustCompile(`^\s*(?:\*|<self>)\s*&\s*\$([A-Za-z_][A-Za-z0-9_]*)\s*$`)},
	// `*<getCallee> & $filter` is monotone: once a path contains a call whose
	// callee is in $filter, adding more path values cannot make the exclude stop
	// matching. That property is what makes branch pruning sound; any other
	// exclude text disables pruning and keeps the full path enumeration.
	{fastPathExcludeCallee, regexp.MustCompile(`^\s*\*\s*<getCallee>\s*&\s*\$([A-Za-z_][A-Za-z0-9_]*)\s*$`)},
}

// fastPathKind is the simple dataflow filter shape resolved once per checkItem.
// fastPathNone means the full sub-query stays authoritative.
type fastPathKind uint8

const (
	fastPathNone fastPathKind = iota
	fastPathInclude
	fastPathExcludeCallee
)

type sfCheck struct {
	contextResult *sf.SFFrameResult
	config        *sf.Config
	vm            *sf.SyntaxFlowVirtualMachine

	matchItem []*checkItem
	untilItem []*checkItem

	// compiledFrames memoizes sub-rule text -> compiled frame within this
	// sfCheck (see compiledFrame). dataflow include=/exclude= sub-rules are
	// recompiled once per sfCheck without this; the same text appears across
	// every rule in a scan, so this avoids the regexp-compile allocation that
	// showed up at ~10GB on large projects.
	compiledFrames map[string]*sf.SFFrame

	// beforeMergeHook runs on a child SFFrameResult before MergeByResult (e.g. dataflow
	// only_reachable post-mode pruning include-rule captures). parent is the accumulated
	// context result before this child merge.
	beforeMergeHook func(parent *sf.SFFrameResult, child *sf.SFFrameResult)

	// originalSnapshot captures the contextResult's named-symbol state at the
	// first AppendItems that adds a real item (before any path/query runs for
	// this check). clearup uses it to decide whether a child result produced NEW
	// named output (merge) or only re-contains inherited parent vars + magic
	// vars (skip — the Opt A 463GB saving). Snapshotting once (not per-path) is
	// what makes the across-path case correct: a key merged by path 1 is NOT in
	// this snapshot, so path 2's re-bind is correctly seen as new and merged.
	//
	// O3: the snapshot is built lazily on the first AppendItems that adds an
	// item, NOT eagerly at CreateCheck. Empty checks (no include/exclude/until/
	// hook sub-rules, e.g. the unconditionally-created untilCheck/hookRunner in
	// DataFlowWithSFConfig) never build a snapshot — they never call check()/
	// clearup, so the eager build was pure waste (43M TakeSymbolSnapshot calls /
	// 42GB on hadoop). Building at first AppendItems is safe because AppendItems
	// always runs before any descent for this check, and the sibling checks
	// (untilCheck/hookRunner) are each given their items before the descent
	// starts, so each captures its own pre-descent parent state.
	originalSnapshot     *sf.SymbolSnapshot
	originalSnapshotOnce sync.Once

	// excludeItems is the exclude-only subset of matchItem. excludePrunable is
	// true only when every exclude uses the monotone `*<getCallee> & $symbol`
	// shape; then a call node whose callee is in that symbol's value set rejects
	// every path through it, so the DFS can drop the branch.
	excludeItems      []*checkItem
	excludePrunable   bool
	excludePruneOnce  sync.Once
	excludePruneIDs   map[sf.InstructionKey]struct{}
	excludePruneReady bool
}

type checkItem struct {
	*sf.RecursiveConfigItem
	// frame is nil for a simple include/exclude that fastPathMatch can always
	// evaluate from symbol ids. Such an item never runs the sub-query/clearup
	// path, so check() treats a nil frame as "no fallback available".
	frame          *sf.SFFrame
	untilPredicate func(*Value) bool
	// fastKind/fastIDs pin the filter shape and the symbol id set on first use.
	// fastPathMatch then runs a switch plus one set lookup instead of
	// re-parsing the rule text and re-resolving the symbol on every path.
	fastOnce sync.Once
	fastKind fastPathKind
	fastIDs  map[sf.InstructionKey]struct{}
	// matchCache memoizes per-node until/hook match results (keyed by SSA
	// node ID) so the same node is not re-queried via a full SF sub-query
	// when it appears in multiple descent paths. CheckUntil is the hot
	// path: 156 sources each with deep descents call CheckUntil per node,
	// and the same node recurs across sources. Without this cache every
	// node visit ran a full QuerySyntaxflow, consuming 24.79% of CPU.
	matchCache sync.Map
}

// resolveFastPath classifies the item text once and pins the bound id set.
// It is lazy so callers that build a checkItem directly (tests) still work,
// and so an unbound symbol keeps the full sub-query as its fallback.
func (item *checkItem) resolveFastPath(r *sfCheck) {
	if item == nil || item.RecursiveConfigItem == nil {
		return
	}
	item.fastOnce.Do(func() {
		if r == nil || r.contextResult == nil {
			return
		}
		for _, shape := range dataflowFilterShapes {
			m := shape.re.FindStringSubmatch(item.Value)
			if len(m) != 2 {
				continue
			}
			if ids := r.contextResult.VisibleSymbolInstructionKeys(m[1], r.config); len(ids) > 0 {
				item.fastKind, item.fastIDs = shape.kind, ids
			}
			return
		}
	})
}

// appendSubRuleFromNativeParam adds one include/exclude/hook/until sub-rule from a native-call param if non-empty.
func appendSubRuleFromNativeParam(check *sfCheck, params *sf.NativeCallActualParams, paramKey string, cfgKey sf.RecursiveConfigKey) {
	if check == nil || params == nil {
		return
	}
	if rule := params.GetString(paramKey); rule != "" {
		check.AppendItems(&sf.RecursiveConfigItem{
			Key:            string(cfgKey),
			Value:          rule,
			SyntaxFlowRule: true,
		})
	}
}

func recursiveCheckKeyLabel(key string) string {
	switch key {
	case sf.RecursiveConfig_Include, sf.RecursiveConfig_Exclude, sf.RecursiveConfig_Until, sf.RecursiveConfig_Hook:
		return string(key)
	default:
		return "unknown"
	}
}

func CreateCheck(
	contextResult *sf.SFFrameResult,
	config *sf.Config,
	configItems ...*sf.RecursiveConfigItem,
) *sfCheck {
	res := &sfCheck{
		contextResult:   contextResult,
		config:          config,
		vm:              sf.NewSyntaxFlowVirtualMachine(),
		matchItem:       make([]*checkItem, 0, len(configItems)),
		excludePrunable: true,
	}
	contextResult.AlertSymbolTable.Delete(sf.RecursiveMagicVariable)
	contextResult.SymbolTable.Delete(sf.RecursiveMagicVariable)
	// Snapshot is built lazily on the first AppendItems that adds a real item
	// (see originalSnapshot field comment); it must reflect the parent state
	// before this check's own descent, which AppendItems precedes.
	res.vm.SetConfig(config)
	res.AppendItems(configItems...)
	return res
}

func (c *sfCheck) Empty() bool {
	return len(c.matchItem) == 0 && len(c.untilItem) == 0
}

func (c *sfCheck) SetBeforeMergeHook(f func(parent *sf.SFFrameResult, child *sf.SFFrameResult)) {
	c.beforeMergeHook = f
}

// ensureOriginalSnapshot builds the parent-symbol snapshot once, on the first
// call that actually adds a sub-rule item. It runs under config.Mutex so the
// snapshot reflects a consistent parent state. Empty checks that never get a
// real item never build a snapshot (O3: 43M wasted TakeSymbolSnapshot calls on
// hadoop came from eagerly snapshoting every CreateCheck, including empty ones).
func (c *sfCheck) ensureOriginalSnapshot() {
	if c == nil || c.contextResult == nil || c.config == nil {
		return
	}
	c.originalSnapshotOnce.Do(func() {
		c.config.Mutex.Lock()
		defer c.config.Mutex.Unlock()
		c.originalSnapshot = sf.TakeSymbolSnapshot(c.contextResult.SymbolTable)
	})
}

func (c *sfCheck) AppendItems(items ...*sf.RecursiveConfigItem) {
	for _, item := range items {
		if item == nil {
			continue
		}
		ci := &checkItem{RecursiveConfigItem: item}
		ci.resolveFastPath(c)
		// Only include/exclude are proven equivalent from symbol ids alone, so
		// only they may skip compiling the sub-rule. until/hook still compile a
		// frame, but fastPathMatch may use the pinned ids when the text is one
		// of the simple shapes.
		fastPathOnly := ci.fastKind != fastPathNone &&
			(item.Key == sf.RecursiveConfig_Include || item.Key == sf.RecursiveConfig_Exclude)
		if !fastPathOnly {
			var err error
			ci.frame, err = c.compiledFrame(item.Value)
			if err != nil {
				keyName := recursiveCheckKeyLabel(item.Key)
				// 暴露编译错误，添加到结果中以便前端可以获取
				errorMsg := utils.Errorf("SyntaxFlow compile error for %s rule [%s]: %v", keyName, item.Value, err).Error()
				log.Errorf(errorMsg)
				if c.contextResult != nil {
					c.contextResult.Errors = append(c.contextResult.Errors, errorMsg)
				}
				continue
			}
			if ctx := c.config.GetContext(); item.Key == sf.RecursiveConfig_Until && ctx != nil && ctx.Value(pureUntilContextKey{}) == true &&
				!c.config.StrictMatch && len(c.config.RuntimeOptions) == 0 {
				ci.untilPredicate = compileUntilPredicate(ci.frame)
			}
		}
		switch item.Key {
		case sf.RecursiveConfig_Include, sf.RecursiveConfig_Exclude:
			c.matchItem = append(c.matchItem, ci)
			if item.Key == sf.RecursiveConfig_Exclude {
				c.excludeItems = append(c.excludeItems, ci)
				if ci.fastKind != fastPathExcludeCallee {
					c.excludePrunable = false
				}
			}
		case sf.RecursiveConfig_Until, sf.RecursiveConfig_Hook:
			c.untilItem = append(c.untilItem, ci)
		}
		// A non-fast item can run check()/clearup(), which needs the parent
		// snapshot. Fast-path-only items never do, so skip the (large) copy.
		if !fastPathOnly {
			c.ensureOriginalSnapshot()
		}
	}
}

// Recognize the compiler's single filter statement. Captures, nested
// operations and hooks require the VM's result and merge side effects.
func compileUntilPredicate(frame *sf.SFFrame) func(*Value) bool {
	codes := frame.Codes
	shape := [...]sf.SFVMOpCode{sf.OpEnterStatement, sf.OpCheckStackTop,
		sf.OpEnterStatement, sf.OpAnchorScopeStart, sf.OpCompareOpcode, sf.OpCondition,
		sf.OpAnchorScopeEnd, sf.OpExitStatement, sf.OpPop, sf.OpExitStatement}
	if len(codes) != len(shape) {
		return nil
	}
	for i, op := range shape {
		if i == 4 || (i == 8 && codes[i].OpCode == sf.OpUpdateRef && codes[i].UnaryStr == sf.RecursiveMagicVariable) {
			continue
		}
		if codes[i].OpCode != op {
			return nil
		}
	}
	code := codes[4]
	if len(code.Values) != 1 {
		return nil
	}
	switch code.OpCode {
	case sf.OpCompareOpcode:
		opcode, ok := sf.ParseSSAOpcodeFromSyntaxFlowName(code.Values[0])
		if ok {
			return func(v *Value) bool { return v.getOpcode() == opcode }
		}
		if code.Values[0] == "add" || code.Values[0] == "+" {
			return func(v *Value) bool { return v.GetBinaryOperator() == ssa.OpAdd }
		}
	case sf.OpCompareString:
		if len(code.MultiOperator) == 1 && sf.ValidConditionFilter(code.MultiOperator[0]) == sf.ExactConditionFilter {
			comparator := sf.NewStringComparator(sf.ValidStringMatchMode(code.UnaryInt), nil)
			comparator.AddCondition(code.Values[0], sf.ExactConditionFilter)
			return func(v *Value) bool {
				_, mask := v.CompareString(comparator)
				return mask[0]
			}
		}
	}
	return nil
}

// compiledFrame returns a compiled *sf.SFFrame for the given sub-rule text,
// memoized within this sfCheck. dataflow(include=/exclude=) sub-rules are
// appended once per native-call sfCheck but the SAME text (e.g.
// `*?{opcode: call} as $__next__`) is recompiled across every rule in a scan —
// driving regexp compile to ~10GB on large projects. Memoizing per-sfCheck
// (a) dedupes when the same text is appended more than once, and
// (b) bounds the VM's `s.frames` slice (vm.go Compile appends without limit).
// Lifetime is the sfCheck's (one dataflow native call), so no unbounded
// growth and no cross-rule contention.
func (c *sfCheck) compiledFrame(text string) (*sf.SFFrame, error) {
	if c.compiledFrames != nil {
		if f, ok := c.compiledFrames[text]; ok {
			return f, nil
		}
	}
	frame, err := c.vm.Compile(text)
	if err != nil {
		return nil, err
	}
	if c.compiledFrames == nil {
		c.compiledFrames = make(map[string]*sf.SFFrame, 4)
	}
	c.compiledFrames[text] = frame
	return frame, nil
}

func CreateCheckFromNativeCallParam(
	sfResult *sf.SFFrameResult,
	config *sf.Config,
	params *sf.NativeCallActualParams,
) *sfCheck {

	check := CreateCheck(sfResult, config)
	// Order preserved: exclude / include (path match) before hook / until (walk).
	appendSubRuleFromNativeParam(check, params, NativeCall_DataflowParamExclude, sf.RecursiveConfig_Exclude)
	appendSubRuleFromNativeParam(check, params, NativeCall_DataflowParamInclude, sf.RecursiveConfig_Include)
	appendSubRuleFromNativeParam(check, params, NativeCall_DataflowParamHook, sf.RecursiveConfig_Hook)
	appendSubRuleFromNativeParam(check, params, NativeCall_DataflowParamUntil, sf.RecursiveConfig_Until)

	return check
}

func (r *sfCheck) CheckMatch(path sf.Values) bool {
	if r.Empty() {
		return true
	}
	ret := true
	r.check(path, r.matchItem, func(key string, match bool) bool {
		switch key {
		case sf.RecursiveConfig_Include:
			if !match {
				// RecursiveConfig_Include: If match, continue; if not, stop.
				ret = false
				return false // stop
			}
		case sf.RecursiveConfig_Exclude:
			if match {
				// RecursiveConfig_Exclude: If match, stop; if not, continue.
				ret = false
				return false // stop
			}
		}
		return true // continue
	})
	return ret
}
func (r *sfCheck) CheckUntil(path sf.Values) bool {
	if r.Empty() {
		return false
	}
	until := false
	r.check(path, r.untilItem, func(key string, match bool) bool {
		switch key {
		case sf.RecursiveConfig_Until:
			if match {
				// RecursiveConfig_Until: If match, stop; if not, continue.
				until = true
				return false // stop
			}
		case sf.RecursiveConfig_Hook:
			// RecursiveConfig_Hook: Always continue.
		}
		return true // continue
	})
	return until
}
func (r *sfCheck) check(
	path sf.Values,
	items []*checkItem,
	fn func(string, bool) bool,
) {
	opt := []QueryOption{
		QueryWithVM(r.vm),
		func(c *queryConfig) { c.opts = append(c.opts, sf.WithParentSymbols(r.contextResult.SymbolTable)) },
		QueryWithValues(path),
	}
	// Propagate the per-rule total-work budget into the sub-query so dataflow
	// include/exclude/hook/until sub-rules share the parent's fanout budget
	// (cumulative across the whole rule, not just the top-level opcodes). The
	// budget is on r.config (the frame's sfvm.Config); nil when no budget is
	// set (QueryWithWorkBudget is a no-op then).
	if budget := r.config.GetWorkBudget(); budget != nil {
		opt = append(opt, QueryWithWorkBudget(budget))
	}
	// The parent named-symbol state was snapshotted once at CreateCheck
	// (r.originalSnapshot); clearup uses it to detect the child's NEW named
	// output. No per-path re-snapshot — re-snapshotting per path is what made
	// Opt A over-skip (a key merged by an earlier path looked "inherited" to a
	// later path, so the later path's re-bind of it was skipped).
	var cacheKey string
	var keyComputed bool
	for _, it := range items {
		if it.untilPredicate != nil && r.beforeMergeHook == nil && len(path) == 1 {
			if r.config.GetContext().Err() != nil {
				return
			}
			if v, ok := path[0].(*Value); ok && v != nil {
				if !fn(it.Key, it.untilPredicate(v)) {
					return
				}
				continue
			}
		}
		if match, ok := r.fastPathMatch(it, path); ok {
			if !fn(it.Key, match) {
				return
			}
			continue
		}
		if it.frame == nil {
			// Fast-path-only item whose symbol disappeared after AppendItems.
			// There is no compiled sub-rule to fall back to; an unbound symbol
			// cannot match, so treat it as a non-match.
			if !fn(it.Key, false) {
				return
			}
			continue
		}
		if !keyComputed {
			cacheKey = extractCheckNodeId(path)
			keyComputed = true
		}
		if cacheKey != "" {
			if cached, ok := it.matchCache.Load(cacheKey); ok {
				if !fn(it.Key, cached.(bool)) {
					return
				}
				continue
			}
		}
		res, err := it.check(path, opt...)
		if err != nil {
			if ctx := r.config.GetContext(); ctx != nil && ctx.Err() != nil {
				return
			}
			log.Errorf("check path value %v fail: %v", path.String(), err)
			continue
		}

		match := isMatch(res)
		r.clearup(res.GetSFResult())
		if cacheKey != "" {
			it.matchCache.Store(cacheKey, match)
		}
		if !fn(it.Key, match) {
			return
		}
	}
}

// fastPathMatch short-circuits the most common dataflow include/exclude
// sub-rules (`* & $source`, `<self> & $source`, and their $sink variants) by
// checking path-node ids against the already-bound symbol set. This avoids a
// full SyntaxFlow sub-query per enumerated path, which dominated the heavy
// log-forging / path-traversal rules. Returns ok=false for anything it cannot
// prove equivalent, so semantics always fall back to the full query.
func (r *sfCheck) fastPathMatch(item *checkItem, path sf.Values) (bool, bool) {
	if r == nil || item == nil {
		atomic.AddInt64(&fastPathMatchCounter.fallback, 1)
		return false, false
	}
	item.resolveFastPath(r)
	switch item.fastKind {
	case fastPathInclude:
		atomic.AddInt64(&fastPathMatchCounter.hit, 1)
		return pathContainsAnyID(path, item.fastIDs), true
	case fastPathExcludeCallee:
		atomic.AddInt64(&fastPathMatchCounter.hit, 1)
		return pathCalleeMatchesAnyID(path, item.fastIDs), true
	}

	atomic.AddInt64(&fastPathMatchCounter.fallback, 1)
	if os.Getenv("YAK_SSA_FAST_MATCH_DEBUG") != "" && atomic.AddInt64(&fastPathFallbackLogCount, 1) <= 20 {
		log.Infof("fast-path fallback text: %q", item.Value)
	}
	return false, false
}

func pathContainsAnyID(path sf.Values, ids map[sf.InstructionKey]struct{}) bool {
	for _, op := range path {
		if key, ok := sf.InstructionKeyOf(op); ok {
			if _, ok := ids[key]; ok {
				return true
			}
		}
	}
	return false
}

func pathCalleeMatchesAnyID(path sf.Values, ids map[sf.InstructionKey]struct{}) bool {
	for _, op := range path {
		if utils.IsNil(op) {
			continue
		}
		value, ok := op.(*Value)
		if !ok || !value.IsCall() {
			continue
		}
		key, ok := sf.InstructionKeyOf(value.GetCallee())
		if !ok {
			continue
		}
		if _, ok := ids[key]; ok {
			return true
		}
	}
	return false
}

// FastIncludeInstructionKeys returns the instruction-key sets of include items
// that can be evaluated by membership in a bound symbol (`* & $symbol` or
// `<self> & $symbol`). Path filtering uses them as a reachability precheck:
// if none of an include's target ids can even be reached from a value through
// its DependOn/EffectOn edges, no simple path from that value can satisfy the
// include, so the exponential path walk can be skipped without changing the
// match set. Non-fast includes are left to the full path check.
func (r *sfCheck) FastIncludeInstructionKeys() []map[sf.InstructionKey]struct{} {
	if r == nil {
		return nil
	}
	var sets []map[sf.InstructionKey]struct{}
	for _, item := range r.matchItem {
		if item == nil || item.RecursiveConfigItem == nil || item.Key != string(sf.RecursiveConfig_Include) {
			continue
		}
		item.resolveFastPath(r)
		if item.fastKind != fastPathInclude || len(item.fastIDs) == 0 {
			continue
		}
		sets = append(sets, item.fastIDs)
	}
	return sets
}

// ExcludePrunable reports whether every exclude sub-rule is the monotone
// `*<getCallee> & $symbol` shape, so a single call node can reject a branch.
func (r *sfCheck) ExcludePrunable() bool {
	return r != nil && r.excludePrunable && len(r.excludeItems) > 0
}

// CheckExcludeNode reports whether node alone is enough to reject every path
// containing it: the node is a call whose callee id is bound to an exclude
// filter symbol. Because the exclude pattern is monotone, extending the path
// cannot make it stop matching, so the caller may prune the entire subtree.
func (r *sfCheck) CheckExcludeNode(node *Value) bool {
	if r == nil || !r.ExcludePrunable() || node == nil || !node.IsCall() {
		return false
	}
	if !r.prepareExcludePruneIDs() {
		return false
	}
	key, ok := sf.InstructionKeyOf(node.GetCallee())
	if !ok {
		return false
	}
	_, ok = r.excludePruneIDs[key]
	return ok
}

// prepareExcludePruneIDs resolves the exclude filter symbol(s) once. It is only
// reached when ExcludePrunable() is true, so every exclude item was classified
// as fastPathExcludeCallee and already has a non-empty pinned id set. A single
// exclude reuses that shared set directly; several excludes are unioned.
func (r *sfCheck) prepareExcludePruneIDs() bool {
	r.excludePruneOnce.Do(func() {
		if len(r.excludeItems) == 1 {
			r.excludePruneIDs = r.excludeItems[0].fastIDs
			r.excludePruneReady = len(r.excludePruneIDs) > 0
			return
		}
		ids := make(map[sf.InstructionKey]struct{})
		for _, item := range r.excludeItems {
			for id := range item.fastIDs {
				ids[id] = struct{}{}
			}
		}
		if len(ids) == 0 {
			return
		}
		r.excludePruneIDs = ids
		r.excludePruneReady = true
	})
	return r.excludePruneReady
}

// extractCheckNodeId keys the full ordered path. Nodes without stable instruction
// identity must be evaluated directly whenever the path is queried.
func extractCheckNodeId(path sf.Values) string {
	var key []byte
	for _, node := range path {
		id, ok := sf.InstructionKeyOf(node)
		if !ok {
			return ""
		}
		key = strconv.AppendQuote(key, id.Program)
		key = append(key, ':')
		key = strconv.AppendInt(key, id.ID, 10)
		key = append(key, ',')
	}
	return string(key)
}

func (item *checkItem) check(value sf.Values, opt ...QueryOption) (*SyntaxFlowResult, error) {
	if item.frame == nil {
		return nil, utils.Errorf("syntaxflow frame is nil")
	}

	var res *SyntaxFlowResult
	var err error
	opt = append(opt, QueryWithFrame(item.frame))
	res, err = QuerySyntaxflow(opt...)
	if err != nil {
		return nil, utils.Errorf("syntaxflow rule exec fail: %v", err)
	}
	return res, nil
}

func (r *sfCheck) clearup(sfres *sf.SFFrameResult) {
	if sfres == nil {
		return
	}
	r.sanitizeChildResult(sfres)
	r.runBeforeMergeHook(sfres)
	// CheckMatch/CheckUntil only consume isMatch(res) (a bool); the merge into
	// the shared contextResult is a side effect. Child queries inherit the parent
	// SymbolTable (WithParentSymbols), so the child result re-contains every
	// parent var; merging re-runs MergeValues on those inherited keys once per
	// path × per source — the #1 alloc driver on large projects (MergeValues
	// ~463GB / 27% of alloc_space).
	//
	// Skip the symbol/alert merge when the child produced no NEW named output:
	// no new named key, AND no new value (by dedupKey) for an existing key.
	// r.originalSnapshot was taken ONCE at CreateCheck (before any path), so a
	// key/value merged by an earlier path is NOT in the snapshot — a later path's
	// re-bind of it is correctly seen as NEW and merged (this is the Opt A
	// over-skip fix; the per-path re-snapshot treated earlier paths' merges as
	// "inherited" and skipped later paths' re-binds, losing them). A child that
	// only re-contains inherited parent vars (unchanged) + magic ($__) vars has
	// no new named output → skip (the 463GB saving). Errors/CheckParams always
	// propagate.
	r.config.Mutex.Lock()
	mergeable := r.originalSnapshot.HasNewNamedValue(sfres)
	if mergeable {
		clearupMergeSkipCounter.addMerge()
		r.contextResult.MergeByResultLocked(sfres)
	} else {
		clearupMergeSkipCounter.addSkip()
		r.contextResult.MergeByResultMetaLocked(sfres)
	}
	r.config.Mutex.Unlock()
}

// clearupMergeSkipCounter is a test-only counter for how many clearup calls
// skipped vs performed the symbol merge. Production code never reads it; the
// atomic ops are the only cost (one per clearup, negligible vs the merge work).
// Tests read it to assert Opt A actually skips the useless merges deterministically
// (alloc-profile-based assertions are too noisy on small synthetic inputs).
var clearupMergeSkipCounter mergeSkipCounter

// fastPathMatchCounter counts fast-path hits vs fallbacks so tests and the
// scan summary can prove the simple include/exclude short-circuit is active.
type fastPathMatchStats struct {
	hit      int64
	fallback int64
}

var fastPathMatchCounter fastPathMatchStats
var fastPathFallbackLogCount int64

// FastPathMatchStats returns the process-wide fast-path hit/fallback counts.
// Exposed for tests and optional scan-summary telemetry.
func FastPathMatchStats() (hits, fallbacks int64) {
	return atomic.LoadInt64(&fastPathMatchCounter.hit),
		atomic.LoadInt64(&fastPathMatchCounter.fallback)
}

type mergeSkipCounter struct {
	skip  int64
	merge int64
}

func (m *mergeSkipCounter) addSkip()  { atomic.AddInt64(&m.skip, 1) }
func (m *mergeSkipCounter) addMerge() { atomic.AddInt64(&m.merge, 1) }

// ResetClearupMergeCounters zeros the test-only counters. Returns previous values.
func ResetClearupMergeCounters() (skip, merge int64) {
	prevSkip := atomic.SwapInt64(&clearupMergeSkipCounter.skip, 0)
	prevMerge := atomic.SwapInt64(&clearupMergeSkipCounter.merge, 0)
	return prevSkip, prevMerge
}

// ClearupMergeCounters returns the current test-only (skip, merge) counts.
func ClearupMergeCounters() (skip, merge int64) {
	return atomic.LoadInt64(&clearupMergeSkipCounter.skip), atomic.LoadInt64(&clearupMergeSkipCounter.merge)
}

func (r *sfCheck) sanitizeChildResult(sfres *sf.SFFrameResult) {
	r.config.Mutex.Lock()
	sfres.AlertSymbolTable.Delete(sf.RecursiveMagicVariable)
	sfres.SymbolTable.Delete(sf.RecursiveMagicVariable)
	r.config.Mutex.Unlock()
}

func (r *sfCheck) runBeforeMergeHook(sfres *sf.SFFrameResult) {
	if r.beforeMergeHook == nil {
		return
	}
	// Run hook outside config lock:
	// hook logic may trigger CFG/reachability helpers that re-enter VM/config paths and
	// attempt to lock the same mutex again. Holding the lock here can deadlock (non-reentrant mutex).
	r.beforeMergeHook(r.contextResult, sfres)
}

func (r *sfCheck) mergeChildResult(sfres *sf.SFFrameResult) {
	r.config.Mutex.Lock()
	r.contextResult.MergeByResultLocked(sfres)
	r.config.Mutex.Unlock()
}

func isMatch(result *SyntaxFlowResult) bool {
	if result == nil {
		return false
	}

	effectiveVarNum := 0
	matchedSingle := false
	if vars := result.GetAllVariable(); vars != nil {
		vars.ForEach(func(key string, value any) {
			// Ignore VM internal temporary symbols when deciding include/exclude/until match.
			if strings.HasPrefix(key, "__") && key != sf.RecursiveMagicVariable {
				return
			}
			effectiveVarNum++
			if num, ok := value.(int); ok && num != 0 {
				matchedSingle = true
			}
		})
	}

	if effectiveVarNum == 0 {
		// check un-name value
		if len(result.GetUnNameValues()) != 0 {
			return true
		}
	} else if effectiveVarNum == 1 {
		return matchedSingle
	} else {
		// multiple variable, check magic variable
		if len(result.GetValues(sf.RecursiveMagicVariable)) != 0 {
			return true
		}
	}
	return false
}
