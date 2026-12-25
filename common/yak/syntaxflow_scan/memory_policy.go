package syntaxflow_scan

import (
	"math"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memorybudget"
)

// scanMemoryLimitTarget returns the Go soft memory limit (GOMEMLIMIT) for a
// scan stage. 80% of the cgroup/host total leaves the remaining 20% for non-Go
// allocations, page cache and the OS; an explicit YAK_SSA_SCAN_GOMEMLIMIT_MB
// pins the target for reproducible memory experiments.
func scanMemoryLimitTarget(total int64) int64 {
	if total <= 0 {
		return 0
	}
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_SCAN_GOMEMLIMIT_MB")); raw != "" {
		if mb, err := strconv.ParseInt(raw, 10, 64); err == nil && mb > 0 {
			return mb << 20
		}
	}
	return memorybudget.UsableFrom(total)
}

// scanMemoryLimitController shares one process-wide GOMEMLIMIT across
// concurrent scans. debug.SetMemoryLimit is global, so a scan must not restore
// its own previous value while another scan is still running.
type scanMemoryLimitController struct {
	mu      sync.Mutex
	nextID  uint64
	base    int64
	targets map[uint64]int64
	applied int64
	active  bool
}

var scanMemoryLimits = &scanMemoryLimitController{}

func (c *scanMemoryLimitController) acquire(total int64, getLimit func() int64, setLimit func(int64) int64, logf func(string, ...any)) func() {
	if c == nil {
		return func() {}
	}
	target := scanMemoryLimitTarget(total)
	if target <= 0 {
		return func() {}
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	if !c.active {
		c.base = getLimit()
		c.active = true
		c.targets = make(map[uint64]int64)
		c.applied = c.base
	}
	c.targets[id] = target
	desired := c.desiredLocked()
	changed := false
	if desired != c.applied {
		setLimit(desired)
		c.applied = desired
		changed = true
	}
	active := len(c.targets)
	base := c.base
	c.mu.Unlock()
	if changed {
		logf("[ssa-memory] scan GOMEMLIMIT=%s (previous=%s, cgroup/host=%s, active-scans=%d)",
			byteLimitString(desired), byteLimitString(base), byteLimitString(total), active)
	}
	return func() {
		c.mu.Lock()
		if _, ok := c.targets[id]; !ok {
			c.mu.Unlock()
			return
		}
		delete(c.targets, id)
		if len(c.targets) == 0 {
			restored := c.applied != c.base
			if restored {
				setLimit(c.base)
			}
			base := c.base
			c.active = false
			c.targets = nil
			c.applied = 0
			c.base = 0
			c.mu.Unlock()
			if restored {
				logf("[ssa-memory] scan GOMEMLIMIT restored to %s (active-scans=0)",
					byteLimitString(base))
			}
			return
		}
		desired := c.desiredLocked()
		if desired != c.applied {
			setLimit(desired)
			c.applied = desired
			active := len(c.targets)
			c.mu.Unlock()
			logf("[ssa-memory] scan GOMEMLIMIT=%s after releasing one scan (active-scans=%d)",
				byteLimitString(desired), active)
			return
		}
		c.mu.Unlock()
	}
}

func (c *scanMemoryLimitController) desiredLocked() int64 {
	desired := int64(math.MaxInt64)
	for _, target := range c.targets {
		if target > 0 && target < desired {
			desired = target
		}
	}
	if c.isFiniteBase(c.base) && c.base < desired {
		desired = c.base
	}
	return desired
}

func (c *scanMemoryLimitController) isFiniteBase(base int64) bool {
	return base > 0 && base < math.MaxInt64-1
}

func byteLimitString(v int64) string {
	if v <= 0 {
		return "unset"
	}
	if v >= math.MaxInt64-1 {
		return "unlimited"
	}
	return utils.ByteSize(uint64(v))
}

// acquireScanMemoryLimit tightens the process GOMEMLIMIT for the lifetime of
// one scan and returns a release function that restores the previous value once
// no other scan needs a limit. A tighter explicit limit (including the
// GOMEMLIMIT environment variable resolved by the Go runtime) is never relaxed.
func acquireScanMemoryLimit() func() {
	total := memorybudget.Total()
	if total <= 0 {
		return func() {}
	}
	return scanMemoryLimits.acquire(
		total,
		func() int64 { return debug.SetMemoryLimit(-1) },
		func(limit int64) int64 { return debug.SetMemoryLimit(limit) },
		func(format string, args ...any) { log.Infof(format, args...) },
	)
}
