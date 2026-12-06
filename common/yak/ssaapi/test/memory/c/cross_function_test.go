package c

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func TestCCrossFunctionOOB(t *testing.T) {
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-cross-function-oob.c"), cOOBRule, ssaconfig.C)
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-cross-function-oob.c"), cOOBRule, ssaconfig.C)
}
