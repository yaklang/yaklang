package ssaapi

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
)

// Callers such as yakit query several result variables of one SyntaxFlowResult
// in parallel. The lazy value, variable and alert caches must be safe for
// concurrent readers.
func TestSyntaxFlowResultConcurrentValueCaches(t *testing.T) {
	const (
		rounds = 30
		names  = 16
	)
	program := NewTmpProgram("race")
	for round := 0; round < rounds; round++ {
		res := createEmptyResult()
		mem := sfvm.NewSFResult(&schema.SyntaxFlowRule{RuleName: "race"}, nil)
		for i := 0; i < names; i++ {
			name := fmt.Sprintf("var_%d", i)
			value := program.NewConstValue(name, nil)
			mem.SymbolTable.Set(name, sfvm.Values{value})
			if i%2 == 0 {
				mem.AlertSymbolTable.Set(name, sfvm.Values{value})
			}
		}
		res.memResult = mem

		var wg sync.WaitGroup
		for i := 0; i < names; i++ {
			name := fmt.Sprintf("var_%d", i)
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = res.GetValues(name)
			}()
		}
		wg.Add(4)
		go func() { defer wg.Done(); _ = res.GetVariableNum() }()
		go func() { defer wg.Done(); _ = res.GetAlertVariables() }()
		go func() { defer wg.Done(); _ = res.GetUnNameValues() }()
		go func() { defer wg.Done(); _ = res.GetValueCount("var_0") }()
		wg.Wait()

		require.Equal(t, names, res.GetVariableNum())
		require.Len(t, res.GetAlertVariables(), names/2)
		require.Len(t, res.GetValues("var_0"), 1)
	}
}
