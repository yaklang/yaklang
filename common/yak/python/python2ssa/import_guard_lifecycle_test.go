package python2ssa

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestImportGuardParallelIsolation(t *testing.T) {
	a, b := new(ssa.Program), new(ssa.Program)
	if pyBeginImportBuild(nil, "mod") || pyBeginImportBuild(a, "") {
		t.Fatal("invalid build admitted")
	}
	if !pyBeginImportBuild(a, "other") || !pyBeginImportBuild(b, "mod") {
		t.Fatal("initial build rejected")
	}
	var admitted atomic.Int32
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			if pyBeginImportBuild(a, "mod") {
				admitted.Add(1)
			}
		}()
	}
	close(gate)
	wg.Wait()
	if admitted.Load() != 1 {
		t.Fatalf("got %d builders for one file", admitted.Load())
	}
	pyEndImportBuild(a, "mod")
	if pyBeginImportBuild(a, "other") || pyBeginImportBuild(b, "mod") {
		t.Fatal("releasing one file also released a sibling")
	}
	if !pyBeginImportBuild(a, "mod") {
		t.Fatal("completed file could not be retried")
	}
	pyEndImportBuild(a, "mod")
	pyEndImportBuild(a, "other")
	pyEndImportBuild(b, "mod")
	pyBusyImportBuilds.Lock()
	defer pyBusyImportBuilds.Unlock()
	for key := range pyBusyImportBuilds.active {
		if key.app == a || key.app == b {
			t.Fatal("finished project retained")
		}
	}
}
