package control_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestGuardedFlow(t *testing.T) {
	const prefix = `local function origin()return 7 end
local function observe(x)end
local function demo(flag)
local x=0
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"less", "for i=2,5 do if i<2 then x=origin() end end observe(x)", false},
		{"greater", "for i=1,3 do if i>10 then x=origin() end end observe(x)", false},
		{"equal", "for i=1,4 do if i==7 then x=origin() end end observe(x)", false},
		{"upper edge", "for i=1,4 do if i>=4 then x=origin() end end observe(x)", true},
		{"lower edge", "for i=1,4 do if i<=1 then x=origin() end end observe(x)", true},
		{"step", "for i=5,1,-1 do if i<3 then x=origin() end end observe(x)", true},
		{"shadow", "for i=1,4 do local i=flag if i>7 then x=origin() end end observe(x)", true},
		{"early", "if true then return end observe(origin())", false},
		{"zero", "if 0 then return end observe(origin())", false},
		{"empty string", "if '' then return end observe(origin())", false},
		{"nil", "if nil then return end observe(origin())", true},
		{"unknown", "if flag then return end observe(origin())", true},
		{"fallthrough", "if false then return end observe(origin())", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.LUA, "demo.lua", prefix+tc.body+"\nend\ndemo(condition())", tc.want, flow.Backward, flow.Forward)
		})
	}
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"outside", "for i:=2;i<6;i++ { if i>=6 {x=origin()} };observe(x)", false},
		{"inside", "for i:=2;i<6;i++ { if i==5 {x=origin()} };observe(x)", true},
		{"after loop", "i:=0; for ;i<3;i++{}; if i>2{x=origin()};observe(x)", true},

		{"conditional", "if cond {return};observe(origin())", true},
	} {
		t.Run("go/"+tc.name, func(t *testing.T) {
			code := "package sample\nfunc origin() int{return 1}\nfunc observe(v int){}\nfunc demo(cond bool){x:=0;_=x;" + tc.body + "}"
			flow.CheckQueries(t, ssaconfig.GO, "demo.go", code, tc.want, flow.Backward, flow.Forward)
		})
	}
}

func TestFoldedGuardEliminatesUnreachableCall(t *testing.T) {
	p, err := ssaapi.Parse(`package demo
func origin() int{return 1}
func observe(x int){}
func sample(){ if true{return}; observe(origin()) }`, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithMemory())
	require.NoError(t, err)
	defer p.Close()
	res, err := p.SyntaxFlowWithError("origin() as $unreachable")
	require.NoError(t, err)
	require.Empty(t, res.GetErrors())
	require.False(t, res.IsIncomplete())
	require.Empty(t, res.GetValues("unreachable"))
	require.NotEmpty(t, p.Ref("sample"))
}

func TestCascadeGuardedCalls(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"3", false}, {"7", true}, {"9", false}, {"$1", true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			const before = `origin(){ echo 7; }
observe(){ : "$1"; }
run(){
 local key=`
			const after = `
 local result=1
 if [ "$key" -eq 3 ]; then result=3
 elif [ "$key" -eq 7 ]; then result=$(origin)
 else result=11
 fi
 observe "$result"
}
run "$1"
`
			flow.CheckQueries(t, ssaconfig.BASH, "demo.sh", before+tc.value+after, tc.want, flow.Backward, flow.Forward)
		})
	}
}
