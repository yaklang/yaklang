package test

import (
	"context"
	"os"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
)

// TestRealBinarySample runs one sampled system binary when the caller supplies
// the path and function. The sample is deliberately opt-in: binary versions
// differ across hosts, so it is an audit hook rather than a portable oracle.
// The assertions cover the noise gate, not a particular DWARF layout.
func TestRealBinarySample(t *testing.T) {
	binary := os.Getenv("REIFY_REAL_BINARY")
	function := os.Getenv("REIFY_REAL_FUNCTION")
	if binary == "" || function == "" {
		t.Skip("set REIFY_REAL_BINARY and REIFY_REAL_FUNCTION")
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction(function),
		reify.WithCallees(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		t.Fatal("lift produced no SSA program")
	}
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered.Structs) == 0 {
		t.Fatal("recovered no layouts")
	}
	for _, candidate := range recovered.Structs {
		if candidate != nil && candidate.Size > 1<<20 {
			t.Fatalf("sparse absolute-address view survived: size=%d", candidate.Size)
		}
	}
}
