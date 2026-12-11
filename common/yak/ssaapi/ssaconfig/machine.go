package ssaconfig

import (
	"os"
	"runtime"
	"strconv"

	"github.com/yaklang/yaklang/common/utils/memorybudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssabudget"
)

// One concurrent compile worker is budgeted this much RAM when deriving the
// default compile_concurrency from the machine. AST parse still has its own
// slot window; this floor only stops a 32-core box with 2GiB from opening 31
// PreHandler / library-body workers.
const compileWorkerMemoryBytes = 256 << 20

// DefaultCPUConcurrency is the CPU-only budget: max(1, GOMAXPROCS-1).
// Scan concurrency defaults to this. Compile concurrency also applies the
// machine memory cap via CompileConcurrencyFor.
func DefaultCPUConcurrency() int {
	c := runtime.GOMAXPROCS(0)
	if c <= 1 {
		return 1
	}
	return c - 1
}

func defaultCompileConcurrency() int {
	if raw := os.Getenv("YAK_SSA_COMPILE_CONCURRENCY"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return n
		}
	}
	return CompileConcurrencyFor(runtime.GOMAXPROCS(0), memorybudget.Total())
}

// CompileConcurrencyFor caps compile workers by CPU and by usable RAM.
// cpuCount is GOMAXPROCS (or an explicit test value). memoryBytes 0 skips
// the memory cap so CPU-only tests stay stable.
func CompileConcurrencyFor(cpuCount int, memoryBytes int64) int {
	machine := ssabudget.Machine{CPUCount: cpuCount}
	if memoryBytes > 0 {
		machine.MemoryBytes = memorybudget.UsableFrom(memoryBytes)
	}
	return ssabudget.Resolve(machine, ssabudget.Workload{
		Stage:         ssabudget.StageCompile,
		SlotCostBytes: compileWorkerMemoryBytes,
	}).Concurrency
}

// DefaultCompileMemoryLimit is 80% of cgroup/host RAM, the same budget
// compile uses for Go's soft memory limit when the caller does not set one.
func DefaultCompileMemoryLimit() int64 {
	return memorybudget.Usable()
}
