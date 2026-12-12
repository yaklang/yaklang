package csource

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestCallResultReadsUseDeclaredStorageType(t *testing.T) {
	// A pointer result and a phi share the same integer storage. The return,
	// store and argument renderers must convert this name back to a pointer.
	ptr, word := voidPointerCType(), integerViewType()
	e := &ssaEmitter{
		valueTypes:    map[int64]*CType{1: ptr, 2: ptr, 3: ptr, 4: ptr},
		valueNames:    map[int64]string{1: "v1", 2: "v1", 3: "v3", 4: "v4"},
		aliasIDs:      map[int64]int64{3: 1},
		declNameTypes: map[string]*CType{"v1": word},
	}
	var call ssa.Call
	var merged, alias, other ssa.Phi
	call.SetId(1)
	merged.SetId(2)
	alias.SetId(3)
	other.SetId(4)
	for _, value := range []ssa.Value{&call, &merged, &alias} {
		if got := assignText(ptr, e.exprCType(value), "v1"); got != "(void *)(v1)" {
			t.Errorf("id %d: missing conversion from integer storage: %s", value.GetId(), got)
		}
	}
	if got := e.exprCType(&other); got != ptr {
		t.Fatalf("unplanned value lost recovered pointer type: %v", got)
	}
	if e.valueType(1) != ptr {
		t.Fatal("reading a declaration changed the recovered pointer type")
	}
}
