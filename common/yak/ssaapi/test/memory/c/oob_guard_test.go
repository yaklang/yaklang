package c

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func TestCOOBConstantGuard(t *testing.T) {
	memorytest.ExpectClean(t,
		memorytest.LoadSample(t, "normal-guarded-oob-unreachable.c"), cOOBRule, ssaconfig.C)
	memorytest.ExpectHit(t,
		memorytest.LoadSample(t, "error-guarded-oob-reachable.c"), cOOBRule, ssaconfig.C)
}
