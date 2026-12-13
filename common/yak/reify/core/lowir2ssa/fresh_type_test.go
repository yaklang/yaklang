package lowir2ssa

import (
	"context"
	"fmt"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestIntegerTypesRemainLocalToConversion(t *testing.T) {
	a := converter{types: make(map[core.ValueType]ssa.Type)}
	b := converter{types: make(map[core.ValueType]ssa.Type)}
	for _, width := range []uint16{1, 7, 8, 16, 32, 63, 64, 65, 128, 65535} {
		vt := integerType(width)
		typ := a.typeFor(vt)
		if typ.String() != fmt.Sprintf("i%d", width) || typ != a.typeFor(vt) || typ == b.typeFor(vt) {
			t.Fatalf("unexpected type identity for width %d", width)
		}
	}
	if a.typeFor(integerType(0)).GetTypeKind() != ssa.AnyTypeKind {
		t.Fatal("zero width should retain the unknown type")
	}
	if typ := a.typeFor(core.ValueType{Kind: core.TypePointer, Bits: 64}); typ.String() != "ptr64" {
		t.Fatalf("pointer reused an integer type: %v", typ)
	}
}

func TestFreshConstantsAndReadsKeepMachineTypes(t *testing.T) {
	ir, err := lowirtext.Parse(x86Header + `function typed @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i16 = load v1 [read_memory]
  0x1002  v3:i16 = constant 0x18
  0x1003  v4:ptr64 = read_register %rsi
  0x1004  store v4, v3 [write_memory]
  0x1005  return v2`)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Convert(context.Background(), ir, WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Program.Cache.CloseWithoutSave()
	var read, stored ssa.Value
	for _, effects := range r.Machine.Effects {
		for _, e := range effects {
			switch e.Kind {
			case ssamachine.Load:
				read = e.Result
			case ssamachine.Store:
				stored = e.Value
			}
		}
	}
	if read == nil || stored == nil || read.GetType().String() != "i16" || read.GetType() != stored.GetType() || read.GetType().GetId() <= 0 {
		t.Fatalf("missing or inconsistent machine types: read=%v stored=%v", read, stored)
	}
}
