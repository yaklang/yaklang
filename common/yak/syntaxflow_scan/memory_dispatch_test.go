package syntaxflow_scan

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// pressureRuleTarget is a side-effect-free query target. Rules only record that
// they started; rule-1 holds its work slot until the test releases it.
type pressureRuleTarget struct {
	name string

	mu      sync.Mutex
	started []string

	languageCalls  atomic.Int64
	languageSignal chan int
	rule1Started   chan struct{}
	rule1Release   chan struct{}
	rule1Once      sync.Once
}

func (t *pressureRuleTarget) GetProgramName() string { return t.name }
func (t *pressureRuleTarget) GetLanguage() ssaconfig.Language {
	n := int(t.languageCalls.Add(1))
	select {
	case t.languageSignal <- n:
	default:
	}
	return ssaconfig.General
}
func (t *pressureRuleTarget) IsIncrementalCompile() bool          { return false }
func (t *pressureRuleTarget) IsBaseProgram() bool                 { return false }
func (t *pressureRuleTarget) GetBaseProgramName() string          { return "" }
func (t *pressureRuleTarget) Recompile(...ssaconfig.Option) error { return nil }
func (t *pressureRuleTarget) SyntaxFlowWithError(string, ...ssaapi.QueryOption) (*ssaapi.SyntaxFlowResult, error) {
	return nil, nil
}

func (t *pressureRuleTarget) SyntaxFlowRule(rule *schema.SyntaxFlowRule, _ ...ssaapi.QueryOption) (*ssaapi.SyntaxFlowResult, error) {
	t.mu.Lock()
	t.started = append(t.started, rule.RuleName)
	t.mu.Unlock()
	if rule.RuleName == "rule-1" {
		t.rule1Once.Do(func() { close(t.rule1Started) })
		<-t.rule1Release
	}
	return nil, nil
}

func (t *pressureRuleTarget) startedRules() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.started...)
}

// TestScanMemoryGuardEscalationDoesNotStartWaitingRule pins the scheduler race
// where Escalated() is checked before a blocking SizedWaitGroup.Add(). While the
// single slot is held by rule-1, rule-2 passes the pre-Add check and waits for
// the slot. The guard then escalates and cancels rule-1; when rule-1 exits and
// frees the slot, rule-2 must not start, and rule-3 (still queued) must not
// start either.
func TestScanMemoryGuardEscalationDoesNotStartWaitingRule(t *testing.T) {
	managed := uint64(50)
	now := time.Unix(1000, 0)
	reclaims := 0
	guard := newTestScanMemoryGuard(&managed, &now, &reclaims)
	guard.interval = time.Hour // drive check() explicitly for deterministic timing

	oldFactory := scanMemoryGuardFactory
	scanMemoryGuardFactory = func() *scanMemoryGuard { return guard }
	defer func() { scanMemoryGuardFactory = oldFactory }()

	cfg, err := NewConfig(
		ssaconfig.WithScanConcurrency(1),
		ssaconfig.WithScanIgnoreLanguage(true),
	)
	require.NoError(t, err)
	target := &pressureRuleTarget{
		name:           "pressure-rules",
		languageSignal: make(chan int, 16),
		rule1Started:   make(chan struct{}),
		rule1Release:   make(chan struct{}),
	}
	cfg.QueryTargets = []ssaapi.SyntaxFlowQueryInstance{target}

	rules := []*schema.SyntaxFlowRule{
		{RuleName: "rule-1", Language: ssaconfig.General, Mode: schema.SFR_MODE_SSA},
		{RuleName: "rule-2", Language: ssaconfig.General, Mode: schema.SFR_MODE_SSA},
		{RuleName: "rule-3", Language: ssaconfig.General, Mode: schema.SFR_MODE_SSA},
	}
	ruleCh := make(chan *schema.SyntaxFlowRule, len(rules))
	for _, rule := range rules {
		ruleCh <- rule
	}
	close(ruleCh)

	pm := newProcessMonitor(context.Background(), time.Hour, nil, nil, true)
	m := &scanManager{
		ctx:            context.Background(),
		Config:         cfg,
		ruleChan:       ruleCh,
		processMonitor: pm,
		callback:       NewScanTaskCallbacks(),
		snapshotSaver:  &taskSnapshotSaver{stopped: true},
	}

	scanDone := make(chan error, 1)
	go func() { scanDone <- m.StartQuerySF() }()

	select {
	case <-target.rule1Started:
	case <-time.After(5 * time.Second):
		t.Fatal("rule-1 did not start")
	}

	// rule-1 has called Track and holds the only slot. Scheduler GetLanguage
	// calls are: rule-1 outer skip check, rule-1 Query skip check, then rule-2
	// outer skip check. Once the third call is observed, rule-2 has passed the
	// top-of-loop Escalated check and is committed to swg.Add(), which blocks
	// because the pool is full.
	waitThird := time.After(5 * time.Second)
	for {
		select {
		case n := <-target.languageSignal:
			if n >= 3 {
				goto rule2Waiting
			}
		case <-waitThird:
			t.Fatal("scheduler did not reach rule-2 pre-Add check")
		}
	}

rule2Waiting:
	managed = 250
	guard.check(now)
	guard.check(now.Add(500 * time.Millisecond))
	cancels, _, _ := guard.stats()
	require.Equal(t, 1, cancels, "first active rule should be cancelled")
	guard.check(now.Add(3 * time.Second))
	require.True(t, guard.Escalated(), "guard should escalate while rule-2 waits for a slot")

	// Release rule-1's slot. A scheduler that does not re-check after Add will
	// launch rule-2 here; rule-2 would then register with Track after escalation.
	close(target.rule1Release)

	select {
	case err := <-scanDone:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("scan scheduler did not return")
	}

	require.Equal(t, []string{"rule-1"}, target.startedRules(),
		"rules waiting for or queued behind the slot must not start after escalation")
	require.Equal(t, int64(1), pm.PartialQuery.Load(), "cancelled rule keeps its partial outcome")
	require.Zero(t, pm.SuccessQuery.Load())
}
