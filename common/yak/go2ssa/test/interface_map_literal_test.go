package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// An interface-typed composite literal element still carries a concrete
// expression. yaklib export tables are all `map[string]interface{}{"Name": GoValue}`,
// so dropping the element value erases the exported-name -> Go-function mapping.
func TestInterfaceMapLiteralKeepsFunctionValue(t *testing.T) {
	code := `package main

func Round(n int) int { return n * 2 }

var Table = map[string]interface{}{
	"round": Round,
	"label": "round",
}

func main() {
	println(Table["round"])
	println(Table["label"])
}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO))
	require.NoError(t, err)

	calls := prog.Ref("println").GetUsers()
	require.Len(t, calls, 2)

	fn := calls[0].GetOperand(1)
	t.Logf("function member: opcode=%s name=%q text=%s", fn.GetOpcode(), fn.GetName(), fn.String())
	require.True(t, fn.IsFunction(), "interface-typed map value must keep the function, got %s", fn.String())
	require.Equal(t, "Round", fn.GetName())

	label := calls[1].GetOperand(1)
	t.Logf("string member: opcode=%s text=%s", label.GetOpcode(), label.String())
	require.Equal(t, "round", label.GetConstValue(), "interface-typed map value must keep the constant")
}
