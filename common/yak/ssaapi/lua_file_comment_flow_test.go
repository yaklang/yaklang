package ssaapi_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestLuaFileCommentFlow(t *testing.T) {
	const head = `local function origin() return 42 end
local function observe(a) end
local x=origin()
`
	for _, tc := range []struct {
		name, prefix, body string
		want               bool
	}{
		{"single", "# script\n", "--[ x=4\nobserve(x)", true},
		{"short", "#说明\n", "--[= x=4\nobserve(x)", true},
		{"long", "", "--[[ ignored ]] x=4\nobserve(x)", false},
		{"level", "", "--[==[ ]] ]==] x=4\nobserve(x)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkObservedQueries(t, ssaconfig.LUA, "sample.lua", tc.prefix+head+tc.body, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}
