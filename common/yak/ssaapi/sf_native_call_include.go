package ssaapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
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

func GetSFIncludeCache() *utils.Cache[Values] {
	return includeCache
}

var includeCache = utils.NewTTLCache[Values]()

// Completed results are reusable at any limit. An in-flight owner with at least
// the caller's remaining budget can satisfy the caller once it finishes; a
// caller with a strictly larger remaining budget starts its own flight so it
// never stalls behind a tighter budget that may truncate.
type includeFlightKey struct {
	cacheKey     string
	remaining    int64 // -1 for unlimited
	includeLimit int64
}

type includeFlightScope struct {
	cacheKey     string
	includeLimit int64
}

type includeCall struct {
	remaining int64 // -1 for unlimited
	done      chan struct{}
	values    Values
	err       error
	retry     bool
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
		_, _ = hasher.Write([]byte(taskLocalSyntaxFlowRuleCacheHash(cloned[name])))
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
func includeFlightValues(ctx context.Context, key includeFlightKey, budget *sfvm.RuleWorkBudget, compute func() (Values, error)) (Values, error) {
	scope := includeFlightScope{cacheKey: key.cacheKey, includeLimit: key.includeLimit}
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
		if existing == nil {
			call := &includeCall{remaining: key.remaining, done: make(chan struct{})}
			includeFlight[scope] = append(includeFlight[scope], call)
			includeFlightMu.Unlock()
			call.run(ctx, scope, key, budget, compute)
			return call.values, call.err
		}
		includeFlightMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("include waiting canceled: %w", context.Cause(ctx))
		case <-existing.done:
			if existing.retry {
				continue
			}
			if existing.err == nil {
				budget.RecordIncludeCacheHit()
			}
			return existing.values, existing.err
		}
	}
}

func (c *includeCall) run(ctx context.Context, scope includeFlightScope, key includeFlightKey, budget *sfvm.RuleWorkBudget, compute func() (Values, error)) {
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
	c.values, c.err = compute()
	if cause := context.Cause(ctx); cause != nil {
		c.err = cause
		c.retry = true
	} else if errors.Is(c.err, sfvm.ErrRuleWorkLimitExceeded) {
		c.retry = true
	}
	if c.err == nil {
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

	rule, taskLocal, err := resolveSyntaxFlowIncludeRule(frame.GetConfig().GetContext(), ruleName)
	if err != nil {
		log.Warnf("get syntaxflow rule library %v error: %v", ruleName, err)
		return false, nil, err
	}
	cacheKey := ruleName
	if taskLocal {
		cacheKey = taskLocalSyntaxFlowRuleScope(frame.GetConfig().GetContext()) + ":" + ruleName + ":" + taskLocalSyntaxFlowRuleCacheHash(rule)
	}
	bound := structBoundFromConfig(frame.GetConfig())
	if bound != nil {
		cacheKey = cacheKey + ":struct:" + bound.key
	}
	resultKey, cacheable := includeCacheKey(parent, cacheKey, inputs)

	// A non-cacheable include (temp input values, or a program without a hash)
	// is computed directly; otherwise identical concurrent misses share one
	// computation through includeFlight.
	config := frame.GetConfig()
	ctx := config.GetContext()
	if ctx == nil {
		ctx = context.Background()
	}
	budget := config.GetWorkBudget()
	scopedToUnit := bound != nil && rule.IsStructMode()
	independent := cacheable && len(inputs) == 0 && !scopedToUnit && budget.IncludeWorkLimit() > 0
	remaining := budget.Remaining()
	if independent {
		remaining = budget.IncludeWorkLimit()
	}
	flightKey := includeFlightKey{cacheKey: resultKey, remaining: remaining, includeLimit: budget.IncludeWorkLimit()}

	compute := func() (Values, error) {
		includeCtx := ctx
		var cancelBudget context.CancelFunc
		if independent {
			child, cancel := context.WithCancelCause(ctx)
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
		if len(gotValues) == 0 {
			return nil, utils.Errorf("no value found")
		}
		return gotValues, nil
	}

	if !cacheable {
		gotValues, err := compute()
		if err != nil {
			return false, nil, err
		}
		return true, CreateIncludeValue(gotValues), nil
	}

	gotValues, err := includeFlightValues(ctx, flightKey, budget, compute)
	if err != nil {
		return false, nil, err
	}
	return true, CreateIncludeValue(gotValues), nil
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
	hash = utils.CalcSha256(hash + ruleName)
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
	hash, shouldCache = includeCacheKey(program, ruleName, inputValues)
	if !shouldCache {
		return "", nil, false
	}
	if ret, ok := includeCache.Get(hash); ok {
		value = CreateIncludeValue(ret)
	}
	return hash, value, true
}
