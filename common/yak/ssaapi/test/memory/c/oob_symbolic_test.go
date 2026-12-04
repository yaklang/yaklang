package c

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func TestCOOBSymbolicIndex(t *testing.T) {
	memorytest.ExpectHit(t,
		memorytest.LoadSample(t, "error-symbolic-index-oob.c"), cOOBRule, ssaconfig.C)
	memorytest.ExpectClean(t,
		memorytest.LoadSample(t, "normal-symbolic-index.c"), cOOBRule, ssaconfig.C)
	memorytest.ExpectHit(t,
		memorytest.LoadSample(t, "error-symbolic-param-index-oob.c"), cOOBRule, ssaconfig.C)
	memorytest.ExpectClean(t,
		memorytest.LoadSample(t, "normal-symbolic-param-index.c"), cOOBRule, ssaconfig.C)
}
