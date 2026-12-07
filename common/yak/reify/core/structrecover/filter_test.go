package structrecover

import "testing"

func TestFilterInteriorOnlyViews(t *testing.T) {
	layouts := []*Struct{
		{Size: 8, Fields: []Field{{Offset: 0, Size: 8}}},
		{Size: 16, Fields: []Field{{Offset: 8, Size: 8}}},
		{Size: 16, Fields: []Field{{Offset: 12, Size: 4}, {Offset: 20, Size: 4}}},
		{Size: 32, Fields: []Field{{Offset: 0, Size: 8}, {Offset: 24, Size: 8}}},
		{Size: 1 << 21, Fields: []Field{{Offset: 0, Size: 8}, {Offset: 1 << 20, Size: 8}}},
		{Size: 1 << 21, Fields: []Field{{Offset: 0, Size: 8, Kind: KindArray, Stride: 8, Count: 1 << 18}}},
		{Size: 654, Fields: []Field{{Offset: 0, Size: 1}, {Offset: 1, Size: 1}, {Offset: 646, Size: 1}}},
	}
	filtered := filterInteriorOnly(layouts)
	if len(filtered) != 3 {
		t.Fatalf("got %d layouts, want 3: %+v", len(filtered), filtered)
	}
	if filtered[0].Size != 8 || filtered[1].Size != 32 || filtered[2].Size != 1<<21 {
		t.Fatalf("unexpected retained layouts: %+v", filtered)
	}
}

func TestFilterInteriorOnlyKeepsStackView(t *testing.T) {
	stack := &Struct{Stack: true, Size: 8, Fields: []Field{{Offset: 4, Size: 4}}}
	if got := filterInteriorOnly([]*Struct{stack}); len(got) != 1 {
		t.Fatalf("stack view was dropped")
	}
}

func TestFilterInteriorOnlyKeepsParameterView(t *testing.T) {
	// A pointer parameter can be observed only through fields at 200 and 1552
	// (node::Environment::GetNow). It must stay a real object view even though
	// offset zero was not accessed.
	interior := &Struct{Interior: true, Size: 1560, Fields: []Field{
		{Offset: 200, Size: 8},
		{Offset: 1552, Size: 8},
	}}
	if got := filterInteriorOnly([]*Struct{interior}); len(got) != 1 {
		t.Fatalf("interior parameter view was dropped")
	}
}
