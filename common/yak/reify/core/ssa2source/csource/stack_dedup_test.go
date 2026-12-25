package csource

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
)

func TestLoadRecoveredStackDeduplicatesIdenticalLayouts(t *testing.T) {
	m := &Model{
		Structs:        make(map[string]*StructDef),
		RecoveredStack: make(map[int64][]*RecoveredStackLocal),
	}
	p := &platform{pointerSize: 8}
	layout := []structrecover.Field{
		{Offset: 0, Size: 8, Kind: structrecover.KindInt},
		{Offset: 8, Size: 8, Kind: structrecover.KindInt},
	}
	stack := []*structrecover.StackVar{
		{FuncID: 1, Offset: -0x20, Size: 16, Aggregate: true, Fields: layout},
		{FuncID: 2, Offset: -0x40, Size: 16, Aggregate: true, Fields: layout},
	}
	m.loadRecoveredStack(stack, nil, p)
	if len(m.Structs) != 1 {
		t.Fatalf("structs = %d, want 1: %#v", len(m.Structs), m.Structs)
	}
	first := m.RecoveredStack[1][0]
	second := m.RecoveredStack[2][0]
	if first.Name == "" || first.Name != second.Name {
		t.Fatalf("stack struct names = %q and %q, want one shared name", first.Name, second.Name)
	}
}
