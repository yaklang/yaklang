package ssabudget

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/utils/memorybudget"
)

const gib = int64(1) << 30

func ruleSet(heavy int64, heavyCount, lightCount int) []RuleCost {
	rules := make([]RuleCost, 0, heavyCount+lightCount)
	for i := 0; i < heavyCount; i++ {
		rules = append(rules, RuleCost{Class: RuleDataflowHeavy, Bytes: heavy})
	}
	for i := 0; i < lightCount; i++ {
		rules = append(rules, RuleCost{Class: RuleDataflowLight, Bytes: 600 << 20})
	}
	return rules
}

func machine12Cores() Machine {
	return Machine{MemoryBytes: 21 * gib, CPUCount: 12}
}

// The golden set reproduces the three 24 GiB guard kills and two successful
// large Java scans from the 2026-12-11 baseline. p90 slot costs are the
// observed "peak RSS / active rules" estimates.
func TestResolveGoldenProjects(t *testing.T) {
	tests := []struct {
		name    string
		ir      int64
		rules   []RuleCost
		wantMin int
		wantMax int
		reason  string
	}{
		{
			// moodle: one PHP XSS rule dominates ten active rules.
			name:    "moodle",
			ir:      3_975_502,
			rules:   ruleSet(12*gib, 1, 9),
			wantMin: 1,
			wantMax: 1,
			reason:  "memory",
		},
		{
			// ambari: IR alone consumes most of the 21 GiB budget.
			name:    "ambari",
			ir:      11_298_591,
			rules:   ruleSet(22*gib/10, 1, 10),
			wantMin: 1,
			wantMax: 1,
			reason:  "memory",
		},
		{
			// dotCMS OOM'd with only two active rules; one is ~12 GiB.
			name:    "dotcms",
			ir:      3_265_495,
			rules:   ruleSet(12*gib, 1, 1),
			wantMin: 1,
			wantMax: 1,
			reason:  "memory",
		},
		{
			// joomla: small enough that the CPU bound wins.
			name:    "joomla",
			ir:      894_428,
			rules:   ruleSet(600<<20, 0, 11),
			wantMin: 11,
			wantMax: 11,
			reason:  "cpu",
		},
		{
			name:    "incubator-kie",
			ir:      3_544_739,
			rules:   ruleSet(19*gib/10, 1, 10),
			wantMin: 4,
			wantMax: 4,
			reason:  "memory",
		},
		{
			name:    "spring-tools",
			ir:      5_381_460,
			rules:   ruleSet(145*gib/100, 1, 10),
			wantMin: 4,
			wantMax: 4,
			reason:  "memory",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Resolve(machine12Cores(), Workload{
				Stage:   StageScan,
				IRCount: tt.ir,
				Rules:   tt.rules,
			})
			require.GreaterOrEqual(t, d.Concurrency, tt.wantMin)
			require.LessOrEqual(t, d.Concurrency, tt.wantMax)
			require.Equal(t, tt.reason, d.Reason)
			require.Equal(t, PolicyVersion, d.PolicyVersion)
			require.Greater(t, d.SlotBytes, int64(0))
		})
	}
}

func TestResolveUnknownMemoryFallsBackToCPU(t *testing.T) {
	d := Resolve(Machine{CPUCount: 12}, Workload{Stage: StageScan, Lines: 1_000_000})
	require.Equal(t, 11, d.Concurrency)
	require.Equal(t, "memory-unknown", d.Reason)
}

func TestResolveCompileMatchesLegacyUsableOverWorkerCost(t *testing.T) {
	// CompileConcurrencyFor(32, 2GiB) historically used 80% of the argument and
	// a 256MiB worker cost, yielding 6.
	d := Resolve(Machine{
		MemoryBytes: memorybudget.UsableFrom(2 * gib),
		CPUCount:    32,
	}, Workload{Stage: StageCompile, SlotCostBytes: 256 << 20})
	require.Equal(t, 6, d.Concurrency)
	require.Equal(t, "memory", d.Reason)
}

func TestResolveCompileIgnoresIRAndGCHeadroom(t *testing.T) {
	withIR := Resolve(Machine{MemoryBytes: 8 * gib, CPUCount: 32}, Workload{
		Stage:         StageCompile,
		IRCount:       100_000_000,
		Lines:         10_000_000,
		SlotCostBytes: 256 << 20,
	})
	withoutIR := Resolve(Machine{MemoryBytes: 8 * gib, CPUCount: 32}, Workload{
		Stage:         StageCompile,
		SlotCostBytes: 256 << 20,
	})
	require.Equal(t, withoutIR.Concurrency, withIR.Concurrency)
	require.Zero(t, withIR.IRBytes)
	require.Zero(t, withIR.Headroom)
}

func TestResolveIRFallbackUsesLanguageDensity(t *testing.T) {
	d := Resolve(Machine{MemoryBytes: 8 * gib, CPUCount: 12}, Workload{
		Stage:    StageScan,
		Language: "php",
		Lines:    1_000_000,
		Rules:    ruleSet(34*gib/10, 1, 9),
	})
	// 1M lines × 2.53 IR/line × 1.4 KiB.
	require.InDelta(t, 1_000_000*2.53*float64(IRBytesPerNode), float64(d.IRBytes), 1)
	require.Equal(t, 1, d.Concurrency)
}

func TestResolveExplicitIRBeatsDensity(t *testing.T) {
	explicit := Resolve(Machine{MemoryBytes: 32 * gib, CPUCount: 12}, Workload{
		Stage:   StageScan,
		IRCount: 2_000_000,
		Lines:   1_000_000,
	})
	fallback := Resolve(Machine{MemoryBytes: 32 * gib, CPUCount: 12}, Workload{
		Stage:    StageScan,
		Language: "php",
		Lines:    1_000_000,
	})
	require.Equal(t, int64(2_000_000)*IRBytesPerNode, explicit.IRBytes)
	require.NotEqual(t, explicit.IRBytes, fallback.IRBytes)
}

func TestResolveTaskBound(t *testing.T) {
	d := Resolve(Machine{MemoryBytes: 64 * gib, CPUCount: 12}, Workload{
		Stage:     StageScan,
		Rules:     ruleSet(600<<20, 0, 3),
		TaskCount: 2,
	})
	require.Equal(t, 2, d.Concurrency)
	require.Equal(t, "tasks", d.Reason)
}

func TestResolveIRExceedsBudget(t *testing.T) {
	d := Resolve(Machine{MemoryBytes: 4 * gib, CPUCount: 12}, Workload{
		Stage:   StageScan,
		IRCount: 10_000_000,
		Rules:   ruleSet(600<<20, 0, 11),
	})
	require.Equal(t, 1, d.Concurrency)
	require.Equal(t, "ir-exceeds-budget", d.Reason)
}

func TestResolveMonotonicInMemory(t *testing.T) {
	prev := 0
	for _, mem := range []int64{4, 8, 12, 16, 24, 32, 48} {
		d := Resolve(Machine{MemoryBytes: mem * gib, CPUCount: 12}, Workload{
			Stage:   StageScan,
			IRCount: 3_975_502,
			Rules:   ruleSet(34*gib/10, 1, 9),
		})
		require.GreaterOrEqual(t, d.Concurrency, prev, "memory=%dGiB", mem)
		prev = d.Concurrency
	}
}

func TestResolveMonotonicInIR(t *testing.T) {
	prev := MaxConcurrency + 1
	for _, ir := range []int64{0, 500_000, 1_000_000, 2_000_000, 4_000_000, 8_000_000, 16_000_000} {
		d := Resolve(Machine{MemoryBytes: 21 * gib, CPUCount: 12}, Workload{
			Stage:   StageScan,
			IRCount: ir,
			Rules:   ruleSet(34*gib/10, 1, 9),
		})
		require.LessOrEqual(t, d.Concurrency, prev, "ir=%d", ir)
		prev = d.Concurrency
	}
}

func TestResolveMonotonicInTasks(t *testing.T) {
	prev := 0
	for _, tasks := range []int{1, 2, 4, 8, 16, 100} {
		d := Resolve(Machine{MemoryBytes: 48 * gib, CPUCount: 12}, Workload{
			Stage:     StageScan,
			Rules:     ruleSet(600<<20, 0, 4),
			TaskCount: tasks,
		})
		require.GreaterOrEqual(t, d.Concurrency, prev, "tasks=%d", tasks)
		prev = d.Concurrency
	}
}

func TestResolveCapsAtMaxConcurrency(t *testing.T) {
	d := Resolve(Machine{MemoryBytes: 512 * gib, CPUCount: 128}, Workload{
		Stage:     StageScan,
		Rules:     ruleSet(600<<20, 0, 4),
		TaskCount: 1000,
	})
	require.Equal(t, MaxConcurrency, d.Concurrency)
}

func TestResolveGOMEMLIMITNeverIncreasesConcurrency(t *testing.T) {
	base := Machine{MemoryBytes: 21 * gib, CPUCount: 12}
	w := Workload{Stage: StageScan, IRCount: 3_975_502, Rules: ruleSet(34*gib/10, 1, 9)}
	unset := Resolve(base, w)
	require.Equal(t, 2, unset.Concurrency)
	require.Equal(t, int64(21*gib-ProcessBaselineBytes), unset.HeapBudgetBytes)
	require.Equal(t, 2.0, unset.Headroom)

	cases := []struct {
		limit  int64
		want   int
		reason string
	}{
		// A limit below the estimated resident IR cannot buy workers.
		{limit: 1 << 20, want: 1, reason: "gomemlimit-below-ir"},
		{limit: 4 * gib, want: 1, reason: "gomemlimit-below-ir"},
		// Above IR but below the cgroup heap budget: fewer workers, not more.
		{limit: 8 * gib, want: 1, reason: "memory"},
		{limit: 16 * gib, want: 1, reason: "memory"},
		{limit: 20 * gib, want: 2, reason: "memory"},
		// At or above the cgroup heap budget the limit is a no-op.
		{limit: 24 * gib, want: 2, reason: "memory"},
		{limit: 32 * gib, want: 2, reason: "memory"},
	}
	for _, tc := range cases {
		m := base
		m.MemoryLimitBytes = tc.limit
		d := Resolve(m, w)
		require.Equal(t, tc.want, d.Concurrency, "limit=%d", tc.limit)
		require.Equal(t, tc.reason, d.Reason, "limit=%d", tc.limit)
		require.Equal(t, 2.0, d.Headroom, "limit must not relax GC headroom")
		require.LessOrEqual(t, d.Concurrency, unset.Concurrency, "limit=%d", tc.limit)
	}
}

func TestResolveGOMEMLIMITMonotonic(t *testing.T) {
	base := Machine{MemoryBytes: 21 * gib, CPUCount: 12}
	w := Workload{Stage: StageScan, IRCount: 3_975_502, Rules: ruleSet(34*gib/10, 1, 9)}

	prev := 0
	for _, limit := range []int64{1 << 20, 4 * gib, 8 * gib, 12 * gib, 16 * gib, 20 * gib, 24 * gib, 32 * gib} {
		m := base
		m.MemoryLimitBytes = limit
		d := Resolve(m, w)
		require.GreaterOrEqual(t, d.Concurrency, prev, "limit=%d", limit)
		prev = d.Concurrency
	}
	require.LessOrEqual(t, prev, Resolve(base, w).Concurrency,
		"unset must be an upper bound for every finite limit")
}

func TestResolveGOMEMLIMITUsedWhenMemoryUnknown(t *testing.T) {
	d := Resolve(Machine{CPUCount: 12, MemoryLimitBytes: 16 * gib}, Workload{
		Stage:   StageScan,
		IRCount: 3_975_502,
		Rules:   ruleSet(34*gib/10, 1, 9),
	})
	require.Equal(t, int64(16*gib), d.HeapBudgetBytes)
	require.Equal(t, "memory", d.Reason)
	require.Equal(t, 1, d.Concurrency)
}

func TestP90RuleCostRetainsHeavyTail(t *testing.T) {
	// One heavy rule among ten must be the priced slot, not diluted to 0.6 GiB.
	rules := ruleSet(34*gib/10, 1, 9)
	require.Equal(t, int64(34*gib/10), P90RuleCost(rules))

	// One heavy rule among two also wins.
	require.Equal(t, int64(12*gib), P90RuleCost(ruleSet(12*gib, 1, 1)))

	// A long light set stays at the light cost.
	require.Equal(t, int64(600<<20), P90RuleCost(ruleSet(600<<20, 0, 100)))

	// One extreme rule among hundreds must still be the priced slot.
	require.Equal(t, int64(34*gib/10), P90RuleCost(ruleSet(34*gib/10, 1, 300)))

	require.Zero(t, P90RuleCost(nil))
}

func TestCostForRule(t *testing.T) {
	require.Equal(t, RuleDataflowHeavy, CostForRule("检测SQL注入", "ssa").Class)
	require.Equal(t, RuleSource, CostForRule("某规则", "source").Class)
	require.Equal(t, RuleStruct, CostForRule("某规则", "struct").Class)
	require.Equal(t, int64(12*gib), CostForRule("数据流：检测PHP XSS漏洞", "ssa").Bytes)
	require.Equal(t, int64(12*gib), CostForRule("数据流：检测PHP跨站脚本漏洞", "ssa").Bytes)
	require.Equal(t, int64(12*gib), CostForRule("Java Servlet XSS", "ssa").Bytes)
	require.Equal(t, int64(12*gib), CostForRule("数据流：检测Java Servlet跨站脚本漏洞", "ssa").Bytes)
	require.Equal(t, int64(2*gib), CostForRule("检测PHP ThinkPHP SQL注入漏洞", "ssa").Bytes)
	require.Equal(t, RuleUnknown, CostForRule("某规则", "").Class)
}

func TestDensity(t *testing.T) {
	require.Equal(t, 2.59, Density("Java"))
	require.Equal(t, 2.53, Density(" php "))
	require.Equal(t, 3.01, Density("golang"))
	require.Equal(t, 3.94, Density("python"))
	require.Equal(t, defaultDensity, Density("unknown-lang"))
	require.Equal(t, defaultDensity, Density(""))
}
