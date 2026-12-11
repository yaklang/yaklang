package structrecover

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func loadBudgetFixture(t *testing.T, name string) *ssa.Program {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	var testCase fixture
	require.NoError(t, json.Unmarshal(raw, &testCase))
	ir, err := lowirtext.Parse(joinLines(testCase.LowIR))
	require.NoError(t, err)
	converted, err := lowir2ssa.Convert(context.Background(), ir)
	require.NoError(t, err)
	return converted.Program
}

func TestRecoverDetailedCancellationReturnsAtTheFirstCheckpoint(t *testing.T) {
	program := loadBudgetFixture(t, "cpp-class-views.json")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RecoverDetailed(program, WithContext(ctx))
	require.ErrorIs(t, err, context.Canceled)
}

func TestRecoverDetailedOpBudgetReturnsPartialResult(t *testing.T) {
	program := loadBudgetFixture(t, "cpp-class-views.json")
	result, err := RecoverDetailed(program, WithBudget(Budget{MaxOps: 1}))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.True(t, result.Partial, "a truncated run must say it is partial")
	require.NotEmpty(t, result.Diagnostics)
	require.Equal(t, "structs_op_budget", result.Diagnostics[0].Code)
}

func TestRecoverDetailedObjectBudgetReturnsPartialResult(t *testing.T) {
	program := loadBudgetFixture(t, "cpp-class-views.json")
	result, err := RecoverDetailed(program, WithBudget(Budget{MaxObjects: 1}))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.True(t, result.Partial)
	require.NotEmpty(t, result.Diagnostics)
	require.Equal(t, "structs_object_budget", result.Diagnostics[0].Code)
}
