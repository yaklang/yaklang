package sfvm

import (
	"context"
	"errors"
	"math"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/utils/omap"
)

// ErrRuleWorkLimitExceeded indicates that a rule exhausted its fanout budget.
var ErrRuleWorkLimitExceeded = errors.New("rule work limit exceeded")

func NewConfig(opts ...Option) *Config {
	c := &Config{
		ctx:      context.Background(),
		FailFast: true,
		Mutex:    sync.Mutex{},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

type ResultCapturedCallback func(name string, results Values) error

type Config struct {
	debug                     bool
	StrictMatch               bool
	FailFast                  bool
	initialContextVars        *omap.OrderedMap[string, Values]
	inherited                 *symbolScope
	onResultCapturedCallbacks []ResultCapturedCallback
	ctx                       context.Context
	processCallback           func(idx int, msg string)
	Mutex                     sync.Mutex

	RuntimeOptions []any

	diagnosticsEnabled  bool
	diagnosticsRecorder *diagnostics.Recorder

	// workBudget bounds total fanout work in one rule execution. Heavy rules on
	// large projects drive SF opcode fanout (e.g. <typeName> over tens of
	// thousands of matched values) where each element does MergeAnchor(Clone) +
	// AppendPredecessor; without a structural bound the only limit is the
	// per-rule wall-clock (--rule-timeout, off unless set), so heavy rules hang for
	// hours. The budget is incremented per element in the hot fanout native
	// calls (sf_native_call.go) via EnterWork(); when it exceeds Limit the rule
	// ctx is cancelled (cancel) so the existing ctx-bail path surfaces partial
	// results instead of a hard failure. nil = no budget (legacy behavior).
	workBudget *RuleWorkBudget
}

// RuleWorkBudget charges a rule and its cold includes to the same allowance
// unless a program-wide cacheable include has an explicit independent limit.
//
// The unit is one distinct piece of reachable work per allowance: one dataflow
// node, or one distinct SSA instruction materialized by a program-wide
// enumeration or value fanout (ssaapi keys both with workValueKey). Touching
// the same instruction again in the same allowance is free, so `a*<typeName>`
// costs two units whether or not the search and the fanout are separate
// opcodes.
type RuleWorkBudget struct {
	allowance      *workAllowance
	includes       *includeWorkStats
	caller         *RuleWorkBudget // non-nil only while computing a cold include
	truncated      atomic.Bool     // this subtree contained an incomplete include
	reportAttempts bool
}

type workAllowance struct {
	attempts atomic.Int64
	limit    int64
	cancel   context.CancelFunc
	exceeded atomic.Bool
	seenMu   sync.Mutex
	seen     map[any]struct{}
}

type includeWorkStats struct {
	limit   int64
	visited atomic.Int64
	cold    atomic.Int64
	hits    atomic.Int64
}

// NewRuleWorkBudget preserves the low-level Visited diagnostic, which counts
// attempted entries including rejected calls after exhaustion.
func NewRuleWorkBudget(limit int64, cancel context.CancelFunc) *RuleWorkBudget {
	return &RuleWorkBudget{
		allowance:      &workAllowance{limit: limit, cancel: cancel},
		includes:       &includeWorkStats{},
		reportAttempts: true,
	}
}

// NewScanWorkBudget reports admitted work. A positive includeLimit gives
// each cold, program-wide cacheable include its own allowance. An unlimited
// scan still meters work. Use the full counter range as its effective limit
// because graph walkers skip metering entirely for a disabled allowance.
func NewScanWorkBudget(limit, includeLimit int64, cancel context.CancelFunc) *RuleWorkBudget {
	if limit <= 0 {
		limit = math.MaxInt64
	}
	return &RuleWorkBudget{
		allowance: &workAllowance{limit: limit, cancel: cancel},
		includes:  &includeWorkStats{limit: max(0, includeLimit)},
	}
}

// BeginInclude shares both the remaining allowance and the distinct-work set
// with the caller. An independent include starts with a fresh set and limit.
func (b *RuleWorkBudget) BeginInclude(independent bool, cancel context.CancelFunc) *RuleWorkBudget {
	if b == nil || b.includes == nil {
		return nil
	}
	allowance := b.allowance
	if independent && b.IncludeWorkLimit() > 0 {
		allowance = &workAllowance{limit: b.IncludeWorkLimit(), cancel: cancel}
	}
	b.includes.cold.Add(1)
	return &RuleWorkBudget{allowance: allowance, includes: b.includes, caller: b}
}

// EnterDistinctWork charges a comparable work identity once per allowance.
func (b *RuleWorkBudget) EnterDistinctWork(key any) bool {
	if b.Limit() <= 0 {
		return false
	}
	if b.Exceeded() {
		return true
	}
	// Publish a key only after reserving its unit. A concurrent visit must
	// never see a key whose first visit is about to be rejected.
	a := b.allowance
	a.seenMu.Lock()
	if _, seen := a.seen[key]; seen {
		a.seenMu.Unlock()
		return b.Exceeded()
	}
	attempt := a.attempts.Add(1)
	if attempt <= a.limit {
		if a.seen == nil {
			a.seen = make(map[any]struct{})
		}
		a.seen[key] = struct{}{}
	}
	a.seenMu.Unlock()
	return b.finishEntry(attempt)
}

// EnterWork returns true if the caller must abort before performing this unit.
func (b *RuleWorkBudget) EnterWork() bool {
	if b.Limit() <= 0 {
		return false
	}
	return b.finishEntry(b.allowance.attempts.Add(1))
}

func (b *RuleWorkBudget) finishEntry(attempt int64) bool {
	a := b.allowance
	if attempt > a.limit {
		if b.caller != nil {
			b.MarkIncludeTruncated()
		}
		if a.exceeded.CompareAndSwap(false, true) && a.cancel != nil {
			a.cancel()
		}
		return true
	}
	if b.caller != nil {
		b.includes.visited.Add(1)
	}
	return false
}

func (b *RuleWorkBudget) Exceeded() bool {
	return b != nil && b.allowance != nil && b.allowance.exceeded.Load()
}

// Visited reports work charged to this allowance. For scans it includes all
// admitted cold work in strict mode and excludes independently budgeted work.
// NewRuleWorkBudget retains its historical attempted-entry count.
func (b *RuleWorkBudget) Visited() int64 {
	if b.Limit() <= 0 {
		return 0
	}
	attempts := b.allowance.attempts.Load()
	if b.reportAttempts {
		return attempts
	}
	return min(attempts, b.Limit())
}

func (b *RuleWorkBudget) Limit() int64 {
	if b == nil || b.allowance == nil {
		return 0
	}
	return b.allowance.limit
}

// Remaining returns the number of units still available, or -1 if unlimited.
func (b *RuleWorkBudget) Remaining() int64 {
	if b.Limit() <= 0 || b.Limit() == math.MaxInt64 {
		return -1
	}
	return max(0, b.Limit()-b.Visited())
}

// IncludeWorkLimit is zero when cold includes share the caller's allowance.
func (b *RuleWorkBudget) IncludeWorkLimit() int64 {
	if b == nil || b.includes == nil {
		return 0
	}
	return b.includes.limit
}

// IncludeWorkVisited counts admitted cold work once, including nested libraries.
func (b *RuleWorkBudget) IncludeWorkVisited() int64 {
	if b == nil || b.includes == nil {
		return 0
	}
	return b.includes.visited.Load()
}

func (b *RuleWorkBudget) IncludeColdCount() int64 {
	if b == nil || b.includes == nil {
		return 0
	}
	return b.includes.cold.Load()
}

// IncludeCacheHits counts completed cached results and successful flight
// waiters. In both cases the caller performs zero include graph work.
func (b *RuleWorkBudget) IncludeCacheHits() int64 {
	if b == nil || b.includes == nil {
		return 0
	}
	return b.includes.hits.Load()
}

func (b *RuleWorkBudget) RecordIncludeCacheHit() {
	if b != nil && b.includes != nil {
		b.includes.hits.Add(1)
	}
}

func (b *RuleWorkBudget) IncludeTruncated() bool {
	return b != nil && b.truncated.Load()
}

// MarkIncludeTruncated propagates interruption up the active include chain so
// even a VM that continues the outer rule cannot publish a partial library.
func (b *RuleWorkBudget) MarkIncludeTruncated() {
	for ; b != nil; b = b.caller {
		b.truncated.Store(true)
	}
}

// EnterWork records one unit of fanout work against the config's work budget and
// returns true if the budget has been exceeded (caller should abort). A config
// with no budget never overflows.
func (c *Config) EnterWork() bool {
	if c == nil {
		return false
	}
	return c.workBudget.EnterWork()
}

// GetWorkBudget returns the config's work budget (may be nil).
func (c *Config) GetWorkBudget() *RuleWorkBudget {
	if c == nil {
		return nil
	}
	return c.workBudget
}

// BailCheck combines the per-rule context-cancellation check and the per-rule
// work-budget check into a single call. Returns a non-nil error when the rule
// context is done (deadline/budget cancel) or EnterWork reports the work budget
// exceeded, so hot per-element loops (e.g. <typeName> in sf_native_call.go) can
// bail with one call instead of repeating the select+EnterWork boilerplate.
func (c *Config) BailCheck() error {
	if c == nil {
		return nil
	}
	select {
	case <-c.GetContext().Done():
		return utils.Errorf("context done")
	default:
	}
	if c.EnterWork() {
		return ErrRuleWorkLimitExceeded
	}
	return nil
}

func (c *Config) GetContext() context.Context {
	return c.ctx
}

type Option func(*Config)

// Bindings supplied by a caller are read-only inputs. A nested
// filter sees the nearest binding first, even if it is explicitly empty.
// Do not publish inherited inputs as captures of the nested query.
type symbolScope struct {
	bindings *omap.OrderedMap[string, Values]
	outer    *symbolScope
}

func WithInitialContextVars(o *omap.OrderedMap[string, Values]) Option {
	return func(c *Config) { c.initialContextVars = o; c.inherited = nil }
}

// WithParentSymbols makes the parent frame's results visible in a
// subquery without copying its table or losing an outer scope.
func WithParentSymbols(o *omap.OrderedMap[string, Values]) Option {
	return func(c *Config) {
		if o == nil || c.initialContextVars == o {
			return
		}
		if c.initialContextVars != nil {
			c.inherited = &symbolScope{c.initialContextVars, c.inherited}
		}
		c.initialContextVars = o
	}
}

func (c *Config) lookupSymbol(name string) (Values, bool) {
	if v, ok := c.initialContextVars.Get(name); ok {
		return v, true
	}
	for outer := c.inherited; outer != nil; outer = outer.outer {
		if v, ok := outer.bindings.Get(name); ok {
			return v, true
		}
	}
	return nil, false
}

func WithRuntimeOption(opt any) Option {
	return func(config *Config) {
		config.RuntimeOptions = append(config.RuntimeOptions, opt)
	}
}

func WithProcessCallback(p func(int, string)) Option {
	return func(config *Config) {
		config.processCallback = p
	}
}

func WithFailFast(b ...bool) Option {
	return func(config *Config) {
		if len(b) <= 0 {
			config.FailFast = true
			return
		}
		config.FailFast = b[0]
	}
}

func WithContext(ctx context.Context) Option {
	return func(config *Config) {
		if ctx == nil {
			return
		}
		// Keep the budget published on the context in sync: nested queries
		// replace the context (and then restore it) while sharing the same
		// budget, and searches read the budget from there.
		if config.workBudget != nil {
			// The context already exposes this exact budget (the normal state
			// of a saved context). Re-wrapping it would break the identity
			// restore contract of shared VMs, so keep it as-is.
			if WorkBudgetFromContext(ctx) == config.workBudget {
				config.ctx = ctx
				return
			}
			config.ctx = WithWorkBudgetContext(ctx, config.workBudget)
			return
		}
		// Without a budget, store the context as-is. Shared-VM restore paths
		// save GetContext() and put it back by identity; wrapping every restore
		// in a valueCtx made an unbudgeted query look like it leaked a context
		// (TestSyntaxFlowQueryRestoresSharedVMContext).
		//
		// An incoming context that carries a budget must not leak it into a
		// config that has none (e.g. a sibling query restored after the owner
		// released its budget), so shadow it with an explicit nil.
		if WorkBudgetFromContext(ctx) != nil {
			config.ctx = WithWorkBudgetContext(ctx, nil)
			return
		}
		config.ctx = ctx
	}
}

// WithWorkBudget attaches a per-rule total-work budget to the config. The
// budget is shared across the rule's sub-queries (dataflow include etc.) so it
// bounds cumulative fanout work, not just one opcode. Created in the scan
// runner alongside the rule ctx; cancel should be the rule ctx's CancelFunc so
// overflow cancels the rule and the existing ctx-bail path surfaces partial
// results.
//
// The budget is also published on the config context (see
// WorkBudgetFromContext) because program-wide value searches only receive the
// frame context, not the config. Without that, a single `./name-regex/` search
// could enumerate hundreds of thousands of IR rows without ever charging the
// budget.
func WithWorkBudget(b *RuleWorkBudget) Option {
	return func(config *Config) {
		config.workBudget = b
		if config.ctx != nil {
			config.ctx = WithWorkBudgetContext(config.ctx, b)
		}
	}
}

// workBudgetContextKey is the context key of the per-rule work budget.
type workBudgetContextKey struct{}

// WithWorkBudgetContext publishes b on ctx. It lets value searches that only
// have a context (Program.ExactMatch/RegexpMatch and the IR name lookup they
// drive) charge the rule's budget and honor its cancellation.
func WithWorkBudgetContext(ctx context.Context, b *RuleWorkBudget) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, workBudgetContextKey{}, b)
}

// WorkBudgetFromContext returns the budget published by WithWorkBudgetContext,
// or nil when this context carries none.
func WorkBudgetFromContext(ctx context.Context) *RuleWorkBudget {
	if ctx == nil {
		return nil
	}
	b, _ := ctx.Value(workBudgetContextKey{}).(*RuleWorkBudget)
	return b
}

func WithEnableDebug(b ...bool) Option {
	return func(config *Config) {
		if len(b) <= 0 {
			config.debug = true
			return
		}
		config.debug = b[0]
	}
}

func WithStrictMatch(b ...bool) Option {
	return func(config *Config) {
		if len(b) > 0 {
			config.StrictMatch = b[0]
		} else {
			config.StrictMatch = true
		}
	}
}

func WithResultCaptured(c ResultCapturedCallback) Option {
	return func(config *Config) {
		config.onResultCapturedCallbacks = append(config.onResultCapturedCallbacks, c)
	}
}

func WithDiagnostics(enabled bool, recorder ...*diagnostics.Recorder) Option {
	return func(config *Config) {
		config.diagnosticsEnabled = enabled
		if len(recorder) > 0 && recorder[0] != nil {
			config.diagnosticsRecorder = recorder[0]
		} else if enabled && config.diagnosticsRecorder == nil {
			config.diagnosticsRecorder = diagnostics.NewRecorder()
		}
	}
}

func WithConfig(other *Config) Option {
	return func(self *Config) {
		self.StrictMatch = other.StrictMatch
		self.FailFast = other.FailFast
		self.initialContextVars = other.initialContextVars
		self.inherited = other.inherited
		self.onResultCapturedCallbacks = other.onResultCapturedCallbacks
		self.ctx = other.ctx
		self.processCallback = other.processCallback
		self.diagnosticsEnabled = other.diagnosticsEnabled
		self.diagnosticsRecorder = other.diagnosticsRecorder
		self.workBudget = other.workBudget
	}
}

func (c *Config) Copy() *Config {
	ret := &Config{
		debug:                     c.debug,
		StrictMatch:               c.StrictMatch,
		FailFast:                  c.FailFast,
		initialContextVars:        c.initialContextVars,
		inherited:                 c.inherited,
		onResultCapturedCallbacks: c.onResultCapturedCallbacks,
		ctx:                       c.ctx,
		processCallback:           c.processCallback,
		diagnosticsEnabled:        c.diagnosticsEnabled,
		workBudget:                c.workBudget,
		// diagnosticsRecorder:       c.diagnosticsRecorder,
	}
	if ret.diagnosticsEnabled {
		ret.diagnosticsRecorder = diagnostics.NewRecorder()
	}
	return ret
}
