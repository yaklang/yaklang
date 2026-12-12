package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestStoreToArrayMemberUsesMachineWidth(t *testing.T) {
	elem := &CType{Kind: TypeInt, Bits: 32, Size: 4, Signed: true}
	array := &CType{Kind: TypeArray, Elem: elem, Len: 3, Size: 12}
	row := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "row", Size: 12}, Size: 8}
	var addr, value ssa.Parameter
	addr.SetId(1)
	value.SetId(2)
	for _, tc := range []struct {
		width uint16
		want  string
	}{
		{32, "p0->values[0] = p1;"},
		{16, ", 2);"},
		{64, ", 8);"},
		{96, ", 12);"},
	} {
		e := ssaEmitter{
			p:             &platform{pointerSize: 8},
			activeExpr:    map[int64]int{},
			params:        []*Local{{Name: "p0", Type: row}, {Name: "p1", Type: elem}},
			paramNames:    map[int64]string{1: "p0", 2: "p1"},
			paramCType:    map[int64]*CType{1: row, 2: elem},
			declNameTypes: map[string]*CType{"p0": row, "p1": elem},
			model: &Model{
				Recovered: map[int64]*CType{1: row},
				Structs:   map[string]*StructDef{"row": {Name: "row", Size: 12, Fields: []Field{{Name: "values", Type: array, Size: 12}}}},
			},
		}
		e.effect(&ssamachine.Effect{Kind: ssamachine.Store, Width: tc.width, Address: &addr, Value: &value})
		if got := strings.TrimSpace(e.body.String()); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%d-bit write: %s", tc.width, got)
		}
	}
}
