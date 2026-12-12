package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestStackPointerKeepsFrameBacking(t *testing.T) {
	var fn ssa.Function
	fn.SetId(1)
	var sp ssa.Parameter
	sp.SetId(2)
	e := &ssaEmitter{
		p:          &platform{pointerSize: 8},
		fn:         &fn,
		frame:      ssamachine.Frame{SP: -0x30},
		names:      make(map[string]int),
		valueTypes: map[int64]*CType{2: voidPointerCType()},
		model: &Model{RecoveredStack: map[int64][]*RecoveredStackLocal{1: {
			{Name: "slot_30", Offset: -0x30, Size: 8, Type: signedType(8)},
			{Name: "slot_28", Offset: -0x28, Size: 8, Type: signedType(8)},
		}}},
	}
	e.collectRecoveredLocals()
	// A successor may push below this address. The address of a promoted
	// scalar has no usable backing storage at negative displacements.
	info := addressInfo{base: "frame", disp: e.frame.SP, local: e.localAt(e.frame.SP)}
	if got, ok := e.addressExpression(&sp, info); !ok || !strings.Contains(got, "frame - 0x30") {
		t.Fatalf("stack pointer must remain in the frame, got %q", got)
	}
	if local := e.localAt(-0x28); local == nil || local.Name != "slot_28" {
		t.Fatal("unrelated scalar did not retain its name")
	}
}
