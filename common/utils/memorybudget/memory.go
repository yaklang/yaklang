// Package memorybudget reports physical memory constrained by the process's
// cgroup. It does not change GC settings or reserve memory.
package memorybudget

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/mem"
)

// PressureThresholds returns warning and critical managed-memory marks for a
// process whose host or cgroup capacity is total, further limited by an
// explicit Go memory limit. A non-positive total falls back to 2GiB/4GiB.
// runtimeLimit at or above MaxInt64 is treated as unset.
func PressureThresholds(total, runtimeLimit int64) (warning, critical int64) {
	// Reserve 20% of host/container RAM for non-Go allocations and other
	// processes; respect a tighter explicit or adaptive Go memory limit.
	budget := total / 5 * 4
	if runtimeLimit > 0 && runtimeLimit < int64(^uint64(0)>>1) && (budget <= 0 || runtimeLimit < budget) {
		budget = runtimeLimit
	}
	if budget <= 0 {
		return 2 << 30, 4 << 30
	}
	return budget / 4 * 3, budget / 10 * 9
}

func Total() int64 {
	var total int64
	if vm, err := mem.VirtualMemory(); err == nil {
		total = int64(vm.Total)
	}
	groups, _ := os.ReadFile("/proc/self/cgroup")
	mounts, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return total
	}
	defer mounts.Close()
	return constrainedTotal(total, string(groups), cgroupMounts(mounts), os.ReadFile)
}

// Keep only candidate mount records. Mount tables can be much larger than
// the cgroup entries, and limits may change between compile batches.
func cgroupMounts(r io.Reader) string {
	reader := bufio.NewReader(r)
	var out strings.Builder
	for {
		line, more, err := reader.ReadLine()
		if err != nil {
			break
		}
		// A long mount (e.g. overlayfs) must not hide later memory controllers.
		if more {
			full := bytes.Clone(line)
			for more {
				line, more, _ = reader.ReadLine()
				full = append(full, line...)
			}
			line = full
		}
		if bytes.Contains(line, []byte("cgroup")) {
			out.Write(line)
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// Usable is 80% of Total: leave 20% for the OS, cgroup neighbors, and non-Go
// allocations. Compile soft limits and pressure warnings share this fraction.
func Usable() int64 {
	return UsableFrom(Total())
}

// WorkingSet reports the best-effort memory currently charged to this
// process's cgroup v2 group: memory.current minus inactive_file (the
// immediately reclaimable page cache). It returns 0 when cgroup v2 usage is
// unavailable, such as on Windows or a v1-only mount; callers must treat 0 as
// unknown rather than as an empty working set.
func WorkingSet() int64 {
	groups, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return 0
	}
	mounts, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return 0
	}
	defer mounts.Close()
	return cgroupWorkingSet(string(groups), cgroupMounts(mounts), os.ReadFile)
}

func cgroupWorkingSet(groups, mounts string, read func(string) ([]byte, error)) int64 {
	for _, group := range strings.Split(groups, "\n") {
		parts := strings.SplitN(group, ":", 3)
		if len(parts) != 3 || parts[1] != "" {
			continue
		}
		groupPath := strings.TrimSpace(parts[2])
		if groupPath == "" {
			continue
		}
		for _, mount := range strings.Split(mounts, "\n") {
			left, right, ok := strings.Cut(mount, " - ")
			fields, fs := strings.Fields(left), strings.Fields(right)
			if !ok || len(fields) < 5 || len(fs) < 3 || fs[0] != "cgroup2" {
				continue
			}
			root, mountpoint := unescapeMount(fields[3]), unescapeMount(fields[4])
			rel, err := filepath.Rel(root, filepath.Clean(groupPath))
			if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
				continue
			}
			dir := filepath.Join(mountpoint, rel)
			currentBytes, err := read(filepath.Join(dir, "memory.current"))
			if err != nil {
				continue
			}
			current, err := strconv.ParseInt(strings.TrimSpace(string(currentBytes)), 10, 64)
			if err != nil || current <= 0 {
				continue
			}
			reclaimable := int64(0)
			if statBytes, err := read(filepath.Join(dir, "memory.stat")); err == nil {
				stat := parseMemoryStat(statBytes)
				if v, ok := stat["inactive_file"]; ok {
					reclaimable = v
				} else {
					reclaimable = stat["file"]
				}
			}
			working := current - reclaimable
			if working < 0 {
				working = 0
			}
			return working
		}
	}
	return 0
}

func parseMemoryStat(data []byte) map[string]int64 {
	out := make(map[string]int64)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		v, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		out[fields[0]] = v
	}
	return out
}

// Available reports the memory the OS can hand to this process without
// swapping, as the kernel reports it. It returns 0 when the platform does not
// expose the metric; callers must treat 0 as unknown, not as exhaustion.
func Available() int64 {
	vm, err := mem.VirtualMemory()
	if err != nil || vm == nil || vm.Available == 0 {
		return 0
	}
	return int64(vm.Available)
}

func UsableFrom(total int64) int64 {
	if total <= 0 {
		return 0
	}
	return total / 5 * 4
}

func constrainedTotal(total int64, groups, mounts string, read func(string) ([]byte, error)) int64 {
	for _, group := range strings.Split(groups, "\n") {
		parts := strings.SplitN(group, ":", 3)
		if len(parts) != 3 {
			continue
		}
		v2 := parts[1] == ""
		if !v2 && !containsController(parts[1], "memory") {
			continue
		}
		for _, mount := range strings.Split(mounts, "\n") {
			left, right, ok := strings.Cut(mount, " - ")
			fields, fs := strings.Fields(left), strings.Fields(right)
			if !ok || len(fields) < 5 || len(fs) < 3 {
				continue
			}
			if v2 && fs[0] != "cgroup2" || !v2 && (fs[0] != "cgroup" || !containsController(fs[2], "memory")) {
				continue
			}
			root, mountpoint := unescapeMount(fields[3]), unescapeMount(fields[4])
			rel, err := filepath.Rel(root, filepath.Clean(parts[2]))
			if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
				continue
			}
			dir := filepath.Join(mountpoint, rel)
			files := []string{"memory.max", "memory.high"}
			if !v2 {
				files = []string{"memory.limit_in_bytes"}
			}
			// Parent cgroups also constrain the process. Stop at the mount root.
			for {
				for _, file := range files {
					data, err := read(filepath.Join(dir, file))
					if err != nil {
						continue
					}
					limit, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
					if err == nil && limit > 0 && (total <= 0 || limit < total) {
						total = limit
					}
				}
				if dir == mountpoint || dir == filepath.Dir(dir) {
					break
				}
				dir = filepath.Dir(dir)
			}
		}
	}
	return total
}

func containsController(list, controller string) bool {
	for _, item := range strings.Split(list, ",") {
		if item == controller {
			return true
		}
	}
	return false
}

func unescapeMount(path string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(path)
}
