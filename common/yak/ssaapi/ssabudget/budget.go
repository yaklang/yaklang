// Package ssabudget derives the number of concurrent SSA compile or scan
// workers from machine capacity, project size, and rule cost.
//
// It is deliberately a pure scalar resolver: it does not sample runtime memory
// or resize a live worker pool. Callers resolve once when a stage starts and
// pass the result to their existing SizedWaitGroup. Weighted byte admission and
// runtime feedback are separate problems and must not be hidden here.
package ssabudget

import (
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils/memorybudget"
)

// PolicyVersion identifies the constants and formula below. Bump it whenever a
// change makes previously recorded decisions incomparable.
const PolicyVersion = 1

const (
	// IRBytesPerNode is the retained IR cache cost per instruction. The moodle
	// baseline attributed 5.48 GiB to nativeGetIrCodesByIdsContext for 3.98M
	// IR nodes, about 1.4 KiB each.
	IRBytesPerNode int64 = 1400
	// ProcessBaselineBytes covers runtime metadata, goroutine stacks, database
	// buffers, and other non-rule allocations.
	ProcessBaselineBytes int64 = 512 << 20
	// MaxConcurrency keeps a pathologically large memory budget from opening an
	// unbounded number of workers.
	MaxConcurrency = 32
	// defaultDensity is IR nodes per source line when a program cannot report an
	// IR count.
	defaultDensity = 2.6
	// defaultSlotBytes is used when neither the caller nor the rule set provides
	// a per-worker cost.
	defaultSlotBytes int64 = 1 << 30
)

// Rule class costs for the first policy version. They are intentionally coarse:
// telemetry will replace them with measured percentiles, and the resolver only
// needs the order of magnitude to avoid admitting several heavy rules at once.
const (
	SourceRuleBytes        int64 = 64 << 20
	StructRuleBytes        int64 = 64 << 20
	DataflowLightRuleBytes int64 = 512 << 20
	DataflowHeavyRuleBytes int64 = 2 << 30
	UnknownRuleBytes       int64 = 1 << 30
)

// Stage selects the compile or scan specialization of the resolver.
type Stage int

const (
	StageCompile Stage = iota
	StageScan
)

func (s Stage) String() string {
	if s == StageCompile {
		return "compile"
	}
	return "scan"
}

// RuleClass is the coarse cost class of one SyntaxFlow rule.
type RuleClass int

const (
	RuleUnknown RuleClass = iota
	RuleSource
	RuleStruct
	RuleDataflowLight
	RuleDataflowHeavy
)

// RuleCost is one rule's expected peak memory. Bytes, when positive, overrides
// the class default so a measured heavy rule can be priced exactly.
type RuleCost struct {
	Name  string
	Class RuleClass
	Bytes int64
}

// Machine is the capacity available to this process. MemoryBytes is the usable
// cgroup/host budget (already reduced for the OS/cgroup reserve), not raw host
// RAM.
type Machine struct {
	MemoryBytes int64
	CPUCount    int
	GOGC        int
	// MemoryLimitBytes is the current GOMEMLIMIT soft heap limit. Zero means
	// unset. It caps the heap budget; it does not change GC headroom.
	MemoryLimitBytes int64
}

// Workload describes the stage being executed.
type Workload struct {
	Stage    Stage
	Language string
	Lines    int64
	IRCount  int64
	// Rules prices the rule set. Scan uses it for the p90 slot cost.
	Rules []RuleCost
	// SlotCostBytes overrides the per-worker cost. Compile passes its 256 MiB
	// worker cost; scan may pass a measured value.
	SlotCostBytes int64
	// TaskCount bounds concurrency by the number of schedulable units
	// (rules × targets). Zero means len(Rules), then the CPU bound.
	TaskCount int
}

// Decision is the resolved concurrency plus the inputs that explain it.
type Decision struct {
	Concurrency int
	MemoryBytes int64
	// HeapBudgetBytes is the effective budget for live IR + rule working sets
	// after the process baseline and GOMEMLIMIT are applied.
	HeapBudgetBytes  int64
	MemoryLimitBytes int64
	IRCount          int64
	IRBytes          int64
	Lines            int64
	Tasks            int
	RuleBytes        int64
	SlotBytes        int64
	Headroom         float64
	Reason           string
	PolicyVersion    int
}

// Current reports this process's capacity and GC settings. Scan and compile
// call it once per stage; the resolver itself stays deterministic.
func Current() Machine {
	m := Machine{
		MemoryBytes:      memorybudget.Usable(),
		CPUCount:         runtime.GOMAXPROCS(0),
		GOGC:             gcPercentFromEnv(),
		MemoryLimitBytes: debug.SetMemoryLimit(-1),
	}
	// debug.SetMemoryLimit(-1) returns MaxInt64 when no soft limit is set.
	if m.MemoryLimitBytes >= math.MaxInt64-1 {
		m.MemoryLimitBytes = 0
	}
	return m
}

// Resolve returns the concurrency for one stage. It is total: any zero or
// negative input degrades to the CPU-only or single-worker bound instead of
// producing an unbounded or zero value.
func Resolve(m Machine, w Workload) Decision {
	cpu := m.CPUCount
	if cpu <= 0 {
		cpu = runtime.GOMAXPROCS(0)
	}
	if cpu <= 0 {
		cpu = 1
	}
	cpuBound := cpu - 1
	if cpuBound < 1 {
		cpuBound = 1
	}
	if cpuBound > MaxConcurrency {
		cpuBound = MaxConcurrency
	}

	d := Decision{
		Concurrency:      cpuBound,
		MemoryBytes:      m.MemoryBytes,
		MemoryLimitBytes: m.MemoryLimitBytes,
		Lines:            w.Lines,
		PolicyVersion:    PolicyVersion,
		Reason:           "cpu",
	}

	if w.Stage == StageCompile {
		// Compile keeps the historical usable/worker-cost behaviour: no IR or
		// process baseline term and no GC headroom multiplier.
		slot := w.SlotCostBytes
		if slot <= 0 {
			slot = defaultSlotBytes
		}
		d.SlotBytes = slot
		d.HeapBudgetBytes = m.MemoryBytes
		if m.MemoryBytes > 0 {
			if n := int(m.MemoryBytes / slot); n < d.Concurrency {
				d.Concurrency = n
				d.Reason = "memory"
			}
		}
		if d.Concurrency < 1 {
			d.Concurrency = 1
		}
		if d.Concurrency > MaxConcurrency {
			d.Concurrency = MaxConcurrency
		}
		return d
	}

	ir := w.IRCount
	if ir <= 0 && w.Lines > 0 {
		ir = int64(float64(w.Lines) * Density(w.Language))
	}
	d.IRCount = ir
	d.IRBytes = ir * IRBytesPerNode
	d.RuleBytes = SumRuleCosts(w.Rules)

	slot := w.SlotCostBytes
	if slot <= 0 {
		slot = P90RuleCost(w.Rules)
	}
	if slot <= 0 {
		slot = defaultSlotBytes
	}
	d.SlotBytes = slot
	d.Headroom = headroom(m)

	// GOMEMLIMIT is a Go heap soft limit, not an RSS cap. Treat it as an
	// upper bound on the heap budget: a tighter limit must never increase the
	// worker count by reducing GC headroom.
	heapBudget := int64(0)
	hasMemory := false
	switch {
	case m.MemoryBytes > 0:
		heapBudget = m.MemoryBytes - ProcessBaselineBytes
		if heapBudget < 0 {
			heapBudget = 0
		}
		hasMemory = true
	case m.MemoryLimitBytes > 0:
		// The cgroup/host budget is unknown, but the Go soft limit still
		// gives a usable heap budget.
		heapBudget = m.MemoryLimitBytes
		hasMemory = true
	}
	if m.MemoryLimitBytes > 0 && m.MemoryLimitBytes < heapBudget {
		heapBudget = m.MemoryLimitBytes
	}
	d.HeapBudgetBytes = heapBudget

	if !hasMemory {
		// CPU-only fallback. Keep the decision explicit so a caller can tell an
		// unknown machine from a small one.
		d.Reason = "memory-unknown"
	} else {
		avail := heapBudget - d.IRBytes
		if avail <= 0 {
			d.Concurrency = 1
			if m.MemoryLimitBytes > 0 && d.IRBytes >= m.MemoryLimitBytes {
				// The soft limit cannot even hold the estimated resident IR;
				// report the limit rather than the cgroup budget.
				d.Reason = "gomemlimit-below-ir"
			} else {
				d.Reason = "ir-exceeds-budget"
			}
		} else {
			n := int(float64(avail) / (d.Headroom * float64(slot)))
			if n < 1 {
				n = 1
			}
			if n < d.Concurrency {
				d.Concurrency = n
				d.Reason = "memory"
			}
		}
	}

	tasks := w.TaskCount
	if tasks <= 0 {
		tasks = len(w.Rules)
	}
	d.Tasks = tasks
	if tasks > 0 && d.Concurrency > tasks {
		d.Concurrency = tasks
		d.Reason = "tasks"
	}

	if d.Concurrency < 1 {
		d.Concurrency = 1
	}
	if d.Concurrency > MaxConcurrency {
		d.Concurrency = MaxConcurrency
	}
	return d
}

// Density returns the measured median IR nodes per source line for language.
// Unknown languages use the cross-language median instead of zero.
func Density(language string) float64 {
	key := strings.ToLower(strings.TrimSpace(language))
	switch key {
	case "java":
		return 2.59
	case "php":
		return 2.53
	case "golang", "go":
		return 3.01
	case "python", "py":
		return 3.94
	case "c":
		return 2.94
	case "csharp", "c#":
		return 1.74
	case "cpp", "c++":
		return 0.62
	case "scala":
		return 1.11
	case "rust":
		return 1.23
	case "typescript", "ts", "javascript", "js":
		// TypeScript v8 measured 0.03 IR/line because compilation was
		// incomplete (AST-only). Use the Java/PHP band instead of that anomaly.
		return 2.5
	default:
		return defaultDensity
	}
}

// P90RuleCost returns the 90th-percentile slot cost of the rule set. Using p90
// rather than the mean keeps a handful of light rules from diluting a heavy one.
func P90RuleCost(rules []RuleCost) int64 {
	if len(rules) == 0 {
		return 0
	}
	costs := make([]int64, 0, len(rules))
	for _, r := range rules {
		c := r.Bytes
		if c <= 0 {
			c = classBytes(r.Class)
		}
		if c <= 0 {
			c = UnknownRuleBytes
		}
		costs = append(costs, c)
	}
	sort.Slice(costs, func(i, j int) bool { return costs[i] < costs[j] })
	// Use a conservative nearest-rank p90. The (n+1) form makes one heavy rule
	// in a ten-rule set the selected slot instead of being averaged away by
	// nine source rules, which is exactly the moodle/dotCMS failure mode.
	idx := int(math.Ceil(0.9*float64(len(costs)+1))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(costs) {
		idx = len(costs) - 1
	}
	p90 := costs[idx]
	// A single rule far above the 90th percentile must not disappear behind a
	// long tail of source rules (one 12 GiB rule among hundreds of 64 MiB rules).
	// Treat more-than-4x as a distinct heavy tail and price the max instead.
	if maxCost := costs[len(costs)-1]; maxCost > p90*4 {
		return maxCost
	}
	return p90
}

// SumRuleCosts is the total nominal rule bytes of the set. It is reported for
// diagnosis; admission is bounded by the p90 slot, not by this sum.
func SumRuleCosts(rules []RuleCost) int64 {
	var sum int64
	for _, r := range rules {
		c := r.Bytes
		if c <= 0 {
			c = classBytes(r.Class)
		}
		if c <= 0 {
			c = UnknownRuleBytes
		}
		sum += c
	}
	return sum
}

// CostForRule classifies one rule without loading its content or opcodes.
// The name catalog is deliberately small; it only distinguishes rule families
// whose observed cost is far above the class default.
func CostForRule(name, mode string) RuleCost {
	lowerName := strings.ToLower(name)
	lowerMode := strings.ToLower(strings.TrimSpace(mode))

	class := RuleUnknown
	switch {
	case strings.Contains(lowerMode, "source"):
		class = RuleSource
	case strings.Contains(lowerMode, "struct"):
		class = RuleStruct
	case strings.Contains(lowerMode, "ssa"), strings.Contains(lowerMode, "dataflow"):
		class = RuleDataflowHeavy
	case strings.Contains(lowerName, "数据流"), strings.Contains(lowerName, "dataflow"):
		class = RuleDataflowHeavy
	}

	cost := RuleCost{Name: name, Class: class}
	// Builtin titles are localized, so the family match must accept both the
	// English CWE name (xss) and the Chinese title (跨站脚本). Matching only the
	// English token silently priced the two heaviest rules as generic dataflow
	// and admitted one extra worker on moodle/dotCMS.
	isXSS := strings.Contains(lowerName, "xss") || strings.Contains(lowerName, "跨站脚本")
	switch {
	case strings.Contains(lowerName, "java") && strings.Contains(lowerName, "servlet") && isXSS:
		cost.Bytes = 12 << 30
	case strings.Contains(lowerName, "php") && isXSS:
		// moodle (1.48M PHP lines) still exceeded a 24 GiB cgroup with two
		// concurrent PHP XSS/dataflow rules. Price the include-heavy family at
		// the same ceiling as Java Servlet XSS instead of the older 3.4 GiB
		// estimate, which admitted the second worker.
		cost.Bytes = 12 << 30
	case strings.Contains(lowerName, "ambari"):
		cost.Bytes = 22 << 30 / 10 // 2.2 GiB
	case strings.Contains(lowerName, "thinkphp") && strings.Contains(lowerName, "sql"):
		cost.Bytes = 2 << 30
	case strings.Contains(lowerName, "python") && strings.Contains(lowerName, "sql"):
		cost.Bytes = 3 << 30 / 2 // 1.5 GiB
	case strings.Contains(lowerName, "路径遍历"), strings.Contains(lowerName, "path traversal"):
		cost.Bytes = 3 << 30 / 2 // 1.5 GiB
	}
	return cost
}

func classBytes(class RuleClass) int64 {
	switch class {
	case RuleSource:
		return SourceRuleBytes
	case RuleStruct:
		return StructRuleBytes
	case RuleDataflowLight:
		return DataflowLightRuleBytes
	case RuleDataflowHeavy:
		return DataflowHeavyRuleBytes
	default:
		return UnknownRuleBytes
	}
}

func headroom(m Machine) float64 {
	// GOMEMLIMIT is handled by capping the heap budget in Resolve. Reducing
	// this multiplier when a limit is set would increase concurrency, which is
	// the opposite of what a tighter limit should do.
	if m.GOGC > 0 {
		h := 1 + float64(m.GOGC)/100
		if h < 1.15 {
			return 1.15
		}
		if h > 2 {
			return 2
		}
		return h
	}
	return 2
}

func gcPercentFromEnv() int {
	raw := strings.TrimSpace(os.Getenv("GOGC"))
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
