package memorybudget

import (
	"os"
	"strings"
	"testing"
)

func BenchmarkMemoryBudgetTotal(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Total()
	}
}

func TestCgroupMountsPreserveLimits(t *testing.T) {
	const v1 = "1 0 0:1 /slice /mem\\040cg rw - cgroup cgroup rw,memory"
	const v2 = "2 0 0:2 / /unified rw - cgroup2 cgroup rw"
	long := strings.Repeat("x", 128<<10)
	mounts := "3 0 0:3 / /other rw - tmpfs tmpfs rw," + long + "\n" +
		v1 + "\n4 0 0:4 / /other rw - ext4 disk rw\n" +
		strings.Replace(v2, " rw -", " rw "+long+" -", 1)
	filtered := cgroupMounts(strings.NewReader(mounts))
	if strings.Contains(filtered, "/other") {
		t.Fatal("retained unrelated mounts")
	}
	read := func(path string) ([]byte, error) {
		switch path {
		case "/mem cg/job/memory.limit_in_bytes":
			return []byte("512"), nil
		case "/unified/user/memory.high":
			return []byte("256"), nil
		}
		return nil, os.ErrNotExist
	}
	for groups, want := range map[string]int64{"1:memory:/slice/job": 512, "0::/user/job": 256, "1:memory:/slice/job\n0::/user/job": 256} {
		if got := constrainedTotal(8192, groups, filtered, read); got != want {
			t.Errorf("%s: got %d, want %d", groups, got, want)
		}
	}
}
