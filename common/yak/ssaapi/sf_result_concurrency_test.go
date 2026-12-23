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

// DetachExecutionGraph may run while another goroutine is still converting
// values from the old frame. A query computed from the detached frame must not
// publish non-alert or unnamed entries back into the cleared cache.
func TestSyntaxFlowResultDetachRejectsStaleValuePublish(t *testing.T) {
	program := NewTmpProgram("detach-race")
	rule := &schema.SyntaxFlowRule{RuleName: "detach-race"}
	alertValue := program.NewConstValue("alert", nil)
	plainValue := program.NewConstValue("plain", nil)
	unNameValue := program.NewConstValue("unnamed", nil)

	res := createEmptyResult()
	res.rule = rule
	res.riskMap["risk-1"] = &schema.SSARisk{Hash: "risk-1"}
	mem := sfvm.NewSFResult(rule, nil)
	mem.SymbolTable.Set("alert", sfvm.Values{alertValue})
	mem.SymbolTable.Set("plain", sfvm.Values{plainValue})
	mem.AlertSymbolTable.Set("alert", sfvm.Values{alertValue})
	mem.UnNameValue = sfvm.Values{unNameValue}
	res.memResult = mem

	// Pause the in-flight query after it has read the old frame and computed
	// its value, then detach before letting it publish.
	computed := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	onValueComputedForTest = func(name string) {
		if name != "plain" {
			return
		}
		once.Do(func() {
			close(computed)
			<-release
		})
	}
	defer func() { onValueComputedForTest = nil }()

	staleDone := make(chan Values, 1)
	go func() {
		staleDone <- res.GetValues("plain")
	}()
	<-computed

	require.True(t, res.DetachExecutionGraph())
	close(release)
	require.Nil(t, <-staleDone, "a stale query must re-read the detached snapshot instead of returning old values")
	onValueComputedForTest = nil

	require.Nil(t, res.GetValues("plain"))
	require.Nil(t, res.GetValues("_"))
	require.Zero(t, res.symbol.Count(), "stale non-alert and unnamed entries must not be cached after detach")
	require.Equal(t, []string{"alert"}, res.GetAlertVariables())
	require.Equal(t, 1, res.GetValueCount("alert"))
	require.Len(t, res.GetValues("alert"), 1)
}
