package ssaapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memorybudget"
)

func init() {
	sfdb.RegisterValid(ValidSyntaxFlowRule)
}

func ValidSyntaxFlowRule(s *schema.SyntaxFlowRule) error {
	if s != nil && s.IsStructMode() {
		// Struct verify lives in sfanalysis (would import-cycle ssaapi).
		s.Verified = true
		return nil
	}
	fs, err := sfdb.BuildFileSystem(s)
	if err != nil {
		return err
	}
	prog, err := ParseProjectWithFS(fs)
	if err != nil {
		return err
	}
	result, err := prog.SyntaxFlowWithError(s.Content)
	if err != nil {
		return err
	}
	if len(result.GetErrors()) > 0 {
		return utils.Errorf(`runtime error: %v`, result.GetErrors())
	}
	s.Verified = true
	return nil
}

func GetSFIncludeCache() *utils.WeightedCache[string, Values] {
	return includeCache
}

// PurgeSFIncludeCache drops all retained include results. The include results
// are pure recomputable caches, so callers may purge them under memory pressure.
func PurgeSFIncludeCache() {
	if includeCache != nil {
		includeCache.Purge()
	}
}

const (
	// includeCacheTTL bounds how long a completed include stays reusable.
	includeCacheTTL = 10 * time.Minute
	// includeCacheMaxEntries stays as a secondary bound in addition to bytes.
	includeCacheMaxEntries = 128
	// includeCacheValueLimit skips caching a single oversized result. A result
	// this large is both expensive to retain and unlikely to be requested again
	// with the exact same input hash; recomputing it is the cheaper trade.
	includeCacheValueLimit = 4096
	// includeCacheValuesElementBytes is a conservative estimate for one *Value
	// and its slice slot retained by an include result. The retained graph can
	// share *Value pointers, so this intentionally bounds the entry count and
	// the result slice without paying for deep pointer-graph traversal.
	includeCacheValuesElementBytes = 1024
)

// includeCacheBudgetBytes derives the include cache budget from the machine's
// cgroup/host memory instead of a fixed constant. Include results are
// recomputable, so capping them costs a recompute under pressure rather than a
// wrong result or an OOM kill.
func includeCacheBudgetBytes() int64 {
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_INCLUDE_CACHE_MB")); raw != "" {
		if mb, err := strconv.ParseInt(raw, 10, 64); err == nil && mb > 0 {
			return mb << 20
		}
	}
	const (
		floor   = int64(32) << 20
		ceiling = int64(512) << 20
	)
	if usable := memorybudget.Usable(); usable > 0 {
		budget := usable / 16
		if budget < floor {
			budget = floor
		}
		if budget > ceiling {
			budget = ceiling
		}
		return budget
	}
	return 256 << 20
}

func includeValuesCacheWeight(values Values) int64 {
	return 256 + int64(len(values))*includeCacheValuesElementBytes
}

// Limit retention of completed includes, which can retain the owning program.
// Unlike the old TTL-only cache, this is bounded by both entry count and an
// approximate byte budget and uses a scan-resistant segmented LRU so a
// one-pass rule cannot flush repeatedly used library results.
var includeCache = utils.NewWeightedCache[string, Values](
	includeCacheTTL, includeCacheBudgetBytes(), includeCacheMaxEntries, includeValuesCacheWeight,
)
var includeProgramGenerations = utils.NewCacheExWithKey[*Program, string](
	utils.WithCacheCapacity(256), utils.WithCacheTTL(10*time.Minute),
)

var errNoIncludeValues = errors.New("no value found")

// Completed results are reusable at any limit. An in-flight owner with at least
// the caller's remaining budget can satisfy the caller once it finishes; a
// caller with a strictly larger remaining budget starts its own flight so it
// never stalls behind a tighter budget that may truncate.
type includeFlightKey struct {
	cacheKey     string
	ruleName     string
	remaining    int64 // -1 for unlimited
	includeLimit int64
}

type includeFlightScope struct {
	cacheKey     string
	includeLimit int64
}

type includeCall struct {
	ruleName  string
	remaining int64 // -1 for unlimited
	done      chan struct{}
	values    Values
	err       error
	retry     bool
	dependsOn map[*includeCall]int // guarded by includeFlightMu
}

type includeStackKey struct{}
type includeOwnerKey struct{}

type includeStack struct {
	parent   *includeStack
	program  *Program
	ruleName string
	// Live profile dependencies and swallowed native errors make the caller
	// unsuitable for reuse.
	skipCache atomic.Bool
}

func includeCycle(names []string) error {
	return fmt.Errorf("%w: syntaxflow include cycle: %s", sfvm.CriticalError, strings.Join(names, " -> "))
}

// Called under includeFlightMu before adding a dependency.
func includeDependencyPath(from, to *includeCall, visited map[*includeCall]bool) []string {
	if from == to {
		return []string{from.ruleName}
	}
	if visited[from] {
		return nil
	}
	visited[from] = true
	for next := range from.dependsOn {
		if path := includeDependencyPath(next, to, visited); path != nil {
			return append([]string{from.ruleName}, path...)
		}
	}
	return nil
}

var (
	includeFlightMu sync.Mutex
	includeFlight   = make(map[includeFlightScope][]*includeCall)
)

func budgetCovers(ownerRemaining, callerRemaining int64) bool {
	if ownerRemaining < 0 {
		return true
	}
	if callerRemaining < 0 {
		return false
	}
	return ownerRemaining >= callerRemaining
}

type taskLocalSyntaxFlowRuleLibrariesKey struct{}

type taskLocalSyntaxFlowRuleLibraries struct {
	rules map[string]*schema.SyntaxFlowRule
	scope string
}

// WithTaskLocalSyntaxFlowRuleLibraries binds immutable library rules to one
// scan context. Native <include(...)> calls in that context never fall back to
// the shared profile database, including when the requested library is absent.
func WithTaskLocalSyntaxFlowRuleLibraries(
	ctx context.Context,
	rules map[string]*schema.SyntaxFlowRule,
) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	cloned := make(map[string]*schema.SyntaxFlowRule, len(rules))
	for name, rule := range rules {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" && rule != nil {
			cloned[trimmed] = rule
		}
	}
	names := make([]string, 0, len(cloned))
	for name := range cloned {
		names = append(names, name)
	}
	sort.Strings(names)
	hasher := sha256.New()
	for _, name := range names {
		_, _ = hasher.Write([]byte(name))
		_, _ = hasher.Write([]byte{0})
		rule := cloned[name]
		_, _ = hasher.Write([]byte(utils.CalcSha256(taskLocalSyntaxFlowRuleCacheHash(rule), rule.Mode, rule.OpCodes)))
		_, _ = hasher.Write([]byte{0})
	}
	return context.WithValue(ctx, taskLocalSyntaxFlowRuleLibrariesKey{}, taskLocalSyntaxFlowRuleLibraries{
		rules: cloned,
		scope: hex.EncodeToString(hasher.Sum(nil)),
	})
}

func resolveSyntaxFlowIncludeRule(
	ctx context.Context,
	ruleName string,
) (*schema.SyntaxFlowRule, bool, error) {
	if ctx != nil {
		if binding, ok := ctx.Value(taskLocalSyntaxFlowRuleLibrariesKey{}).(taskLocalSyntaxFlowRuleLibraries); ok {
			rule, exists := binding.rules[strings.TrimSpace(ruleName)]
			if !exists || rule == nil {
				return nil, true, fmt.Errorf(
					"task-local syntaxflow library %q is not present in the prepared rule snapshot",
					ruleName,
				)
			}
			return rule, true, nil
		}
	}
	rule, err := sfdb.GetLibrary(ruleName)
	if err == nil && rule.Hash != "" && rule.Hash != taskLocalSyntaxFlowRuleCacheHash(rule) {
		// A content-only DB update can leave the saved hash and derived
		// bytecode from the previous version. Compile this copy in memory.
		rule.OpCodes = ""
		rule.ID = 0
	}
	return rule, false, err
}

func taskLocalSyntaxFlowRuleScope(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	binding, _ := ctx.Value(taskLocalSyntaxFlowRuleLibrariesKey{}).(taskLocalSyntaxFlowRuleLibraries)
	return binding.scope
}

func taskLocalSyntaxFlowRuleCacheHash(rule *schema.SyntaxFlowRule) string {
	if rule == nil {
		return ""
	}
	// SyntaxFlowRule.CalcHash mutates rule.Hash. Task-local rules preserve the
	// published content_hash as execution metadata, so cache identity must be
	// calculated without overwriting that value.
	return utils.CalcSha256(rule.RuleId, rule.RuleName, rule.Content, rule.Tag)
}

// slowIncludeDuration is the wall-clock threshold after which a single lib
// include sub-query is logged. It diagnoses rules stuck in include without
// rule-perf profiling (e.g. 9 rules stuck 200-350s on include java-servlet-param).
const slowIncludeDuration = 30 * time.Second

// The owner runs synchronously so its frame and counters are final when the
// query returns. Waiters can leave independently or retry an interrupted owner.
func includeFlightValues(ctx context.Context, key includeFlightKey, budget *sfvm.RuleWorkBudget, compute func(context.Context) (Values, error)) (Values, error) {
	scope := includeFlightScope{cacheKey: key.cacheKey, includeLimit: key.includeLimit}
	owner, _ := ctx.Value(includeOwnerKey{}).(*includeCall)
	for {
		if err := context.Cause(ctx); err != nil {
			return nil, fmt.Errorf("include waiting canceled: %w", err)
		}
		if values, ok := includeCache.Get(key.cacheKey); ok {
			budget.RecordIncludeCacheHit()
			return values, nil
		}
		includeFlightMu.Lock()
		if values, ok := includeCache.Get(key.cacheKey); ok {
			includeFlightMu.Unlock()
			budget.RecordIncludeCacheHit()
			return values, nil
		}
		var existing *includeCall
		for _, active := range includeFlight[scope] {
			if budgetCovers(active.remaining, key.remaining) {
				existing = active
				break
			}
		}
		own := existing == nil
		if own {
			existing = &includeCall{ruleName: key.ruleName, remaining: key.remaining, done: make(chan struct{})}
			includeFlight[scope] = append(includeFlight[scope], existing)
		}
		if owner != nil {
			if !own {
				if path := includeDependencyPath(existing, owner, make(map[*includeCall]bool)); path != nil {
					includeFlightMu.Unlock()
					return nil, includeCycle(append([]string{owner.ruleName}, path...))
				}
			}
			if owner.dependsOn == nil {
				owner.dependsOn = make(map[*includeCall]int)
			}
			owner.dependsOn[existing]++
		}
		includeFlightMu.Unlock()
		var waitErr error
		if own {
			existing.run(context.WithValue(ctx, includeOwnerKey{}, existing), scope, key, budget, compute)
		} else {
			select {
			case <-ctx.Done():
				waitErr = fmt.Errorf("include waiting canceled: %w", context.Cause(ctx))
			case <-existing.done:
			}
		}
		if owner != nil {
			includeFlightMu.Lock()
			owner.dependsOn[existing]--
			if owner.dependsOn[existing] == 0 {
				delete(owner.dependsOn, existing)
			}
			includeFlightMu.Unlock()
		}
		if waitErr != nil {
			return nil, waitErr
		}
		if !own && existing.retry {
			continue
		}
		if !own && existing.err == nil {
			budget.RecordIncludeCacheHit()
		}
		return existing.values, existing.err
	}
}

func (c *includeCall) run(ctx context.Context, scope includeFlightScope, key includeFlightKey, budget *sfvm.RuleWorkBudget, compute func(context.Context) (Values, error)) {
	defer func() {
		if r := recover(); r != nil {
			c.err = fmt.Errorf("include panic: %v", r)
		}
		includeFlightMu.Lock()
		active := includeFlight[scope]
		for i, item := range active {
			if item == c {
				active = append(active[:i], active[i+1:]...)
				break
			}
		}
		if len(active) == 0 {
			delete(includeFlight, scope)
		} else {
			includeFlight[scope] = active
		}
		includeFlightMu.Unlock()
		close(c.done)
	}()
	// Another owner may have published a result since the first lookup.
	if values, ok := includeCache.Get(key.cacheKey); ok {
		budget.RecordIncludeCacheHit()
		c.values = values
		return
	}
	c.values, c.err = compute(ctx)
	if cause := context.Cause(ctx); cause != nil {
		c.err = cause
		c.retry = true
	} else if errors.Is(c.err, sfvm.ErrRuleWorkLimitExceeded) {
		c.retry = true
	}
	stack, _ := ctx.Value(includeStackKey{}).(*includeStack)
	if c.err == nil && (stack == nil || !stack.skipCache.Load()) && len(c.values) <= includeCacheValueLimit {
		includeCache.Set(key.cacheKey, c.values)
	}
}

func nativeCallInclude(v sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (success bool, value sfvm.Values, err error) {
	parent, err := fetchProgram(v)
	if err != nil {
		return false, nil, err
	}

	var inputs Values
	v.Recursive(func(operator sfvm.ValueOperator) error {
		val, ok := operator.(*Value)
		if ok {
			inputs = append(inputs, val)
		}
		return nil
	})

	var ruleName string
	if ret := params.GetString("name", "rule", "rulename"); ret != "" {
		ruleName = ret
	} else if ret := params.GetString("0"); ret != "" {
		ruleName = ret
	}
	if ruleName == "" {
		return false, nil, utils.Error("no rule name found")
	}

	config := frame.GetConfig()
	ctx := config.GetContext()
	if ctx == nil {
		ctx = context.Background()
	}
	if taskLocalSyntaxFlowRuleScope(ctx) != "" {
		ruleName = strings.TrimSpace(ruleName)
	}
	stack, _ := ctx.Value(includeStackKey{}).(*includeStack)
	defer func() {
		if err != nil && !errors.Is(err, errNoIncludeValues) {
			for active := stack; active != nil; active = active.parent {
				active.skipCache.Store(true)
			}
		}
	}()
	for active := stack; active != nil; active = active.parent {
		if active.program == parent && active.ruleName == ruleName {
			cycle := []string{ruleName}
			for node := stack; node != active; node = node.parent {
				cycle = append([]string{node.ruleName}, cycle...)
			}
			return false, nil, includeCycle(append([]string{ruleName}, cycle...))
		}
	}
	ctx = context.WithValue(ctx, includeStackKey{}, &includeStack{parent: stack, program: parent, ruleName: ruleName})
	rule, taskLocal, err := resolveSyntaxFlowIncludeRule(ctx, ruleName)
	if !taskLocal {
		for active := stack; active != nil; active = active.parent {
			active.skipCache.Store(true)
		}
	}
	if err != nil {
		log.Warnf("get syntaxflow rule library %v error: %v", ruleName, err)
		return false, nil, err
	}
	bound := structBoundFromConfig(config)
	cacheKey := includeRuleIdentity(ctx, ruleName, rule, config.StrictMatch, bound)
	resultKey, cacheable := includeCacheKey(parent, cacheKey, inputs)

	// A non-cacheable include (temp input values, or a program without a hash)
	// is computed directly; otherwise identical concurrent misses share one
	// computation through includeFlight.
	budget := config.GetWorkBudget()
	scopedToUnit := bound != nil && rule.IsStructMode()
	independent := cacheable && len(inputs) == 0 && !scopedToUnit && budget.IncludeWorkLimit() > 0
	remaining := budget.Remaining()
	if independent {
		remaining = budget.IncludeWorkLimit()
	}
	flightKey := includeFlightKey{cacheKey: resultKey, ruleName: ruleName, remaining: remaining, includeLimit: budget.IncludeWorkLimit()}

	compute := func(includeCtx context.Context) (Values, error) {
		var cancelBudget context.CancelFunc
		if independent {
			child, cancel := context.WithCancelCause(includeCtx)
			defer cancel(nil)
			includeCtx = child
			cancelBudget = func() { cancel(sfvm.ErrRuleWorkLimitExceeded) }
		}
		includeBudget := budget.BeginInclude(independent, cancelBudget)
		var queryValue sfvm.Values
		if len(inputs) == 0 {
			queryValue = sfvm.ValuesOf(parent)
		} else {
			queryValue = ToSFVMValues(inputs)
		}
		opts := []QueryOption{
			QueryWithSFConfig(config),
			QueryWithContext(includeCtx),
			QueryWithWorkBudget(includeBudget),
			QueryWithInitInputValues(queryValue),
			QueryWithRule(rule),
		}
		// A struct library still needs the owning program: QueryWithStruct only
		// records the unit bound, and the value it would synthesize is the struct
		// target. Without the program the query has no value and the include
		// returns "no value found", so a struct rule including a struct library
		// would silently report nothing. Supply both.
		if scopedToUnit {
			opts = append(opts, QueryWithProgram(parent), QueryWithStruct(bound.compileUnit()))
		} else {
			opts = append(opts, QueryWithProgram(parent))
		}
		start := time.Now()
		result, err := QuerySyntaxflow(opts...)
		if took := time.Since(start); took > slowIncludeDuration {
			log.Warnf("syntaxflow include %q on program %s took %s", ruleName, parent.GetProgramName(), took)
		}
		if cause := context.Cause(includeCtx); cause != nil {
			includeBudget.MarkIncludeTruncated()
			return nil, cause
		}
		if includeBudget.Exceeded() || includeBudget.IncludeTruncated() {
			return nil, sfvm.ErrRuleWorkLimitExceeded
		}
		if err != nil {
			return nil, err
		}
		if errs := result.GetErrors(); len(errs) > 0 {
			return nil, fmt.Errorf("include %q: %s", ruleName, strings.Join(errs, "; "))
		}
		var gotValues Values
		for _, name := range result.GetAlertVariables() {
			vs := result.GetValues(name)
			gotValues = append(gotValues, vs...)
		}
		return gotValues, nil
	}

	var gotValues Values
	if !cacheable {
		gotValues, err = compute(ctx)
	} else {
		gotValues, err = includeFlightValues(ctx, flightKey, budget, compute)
	}
	if err != nil {
		return false, nil, err
	}
	if len(gotValues) == 0 {
		return false, nil, errNoIncludeValues
	}
	return true, CreateIncludeValue(gotValues), nil
}

func includeRuleIdentity(ctx context.Context, ruleName string, rule *schema.SyntaxFlowRule, strict bool, bound *structBound) string {
	var unitKey string
	if bound != nil {
		unitKey = bound.key
	}
	scope := taskLocalSyntaxFlowRuleScope(ctx)
	if scope == "" && rule != nil {
		scope = utils.CalcSha256(taskLocalSyntaxFlowRuleCacheHash(rule), rule.Mode, rule.OpCodes)
	}
	return utils.CalcSha256(ruleName, scope, strict, unitKey)
}

// includeCacheKey derives the cache / flight identity of one include. ok is
// false when the result must not be cached or deduped: input values contain
// temp values, or the program has no hash.
func includeCacheKey(program *Program, ruleName string, inputValues Values) (string, bool) {
	// Hash() is unavailable only for a program with neither a stored IR record
	// nor a name; such results are neither cached nor deduped.
	hash, ok := program.Hash()
	if !ok {
		return "", false
	}
	generation, _ := includeProgramGenerations.GetOrLoad(program, func() (string, error) {
		return uuid.NewString(), nil
	})
	hash = utils.CalcSha256(hash, generation, ruleName)
	if inputValues != nil && len(inputValues) > 0 {
		valueHash, ok := inputValues.Hash()
		if !ok {
			return "", false
		}
		hash = utils.CalcSha256(hash, valueHash)
	}
	return hash, true
}

func CreateIncludeValue(vs Values) sfvm.Values {
	var list []sfvm.ValueOperator
	for _, got := range vs {
		val := got.NewValue(got.getValue())
		val.AppendPredecessor(got, sfvm.WithAnalysisContext_Label("include"))
		list = append(list, val)
	}
	return sfvm.NewValues(list)
}

// GetIncludeCacheValue reports the include cache identity for (program, lib
// rule) and any cached value. Kept for tests that assert cache-key derivation;
// production include lookups go through includeFlight.
func GetIncludeCacheValue(program *Program, ruleName string, inputValues Values) (hash string, value sfvm.Values, shouldCache bool) {
	ctx := context.Background()
	rule, _, _ := resolveSyntaxFlowIncludeRule(ctx, ruleName)
	hash, shouldCache = includeCacheKey(program, includeRuleIdentity(ctx, ruleName, rule, false, nil), inputValues)
	if !shouldCache {
		return "", nil, false
	}
	if ret, ok := includeCache.Get(hash); ok {
		value = CreateIncludeValue(ret)
	}
	return hash, value, true
}
