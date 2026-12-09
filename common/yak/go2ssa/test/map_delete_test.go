package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Go's builtin delete(m, k) removes the entry. A deleted key must not stay
// readable through the map's member set: rules that inspect map members would
// otherwise report a value the program dropped before use.
func TestMapDeleteRemovesMember(t *testing.T) {
	code := `package main

func main() {
	table := map[string]interface{}{
		"keep": "kept",
		"drop": "dropped",
	}
	delete(table, "drop")
	println(table["keep"])
}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO))
	require.NoError(t, err)

	var keys []string
	for _, object := range prog.Ref("table") {
		for _, pair := range object.GetMembers() {
			if text, ok := pair[0].GetConstValue().(string); ok {
				keys = append(keys, text)
			}
		}
	}
	require.Contains(t, keys, "keep")
	require.NotContains(t, keys, "drop")
}
