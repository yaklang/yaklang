package structrecover

import "testing"

func TestStructOfTwoElementArray(t *testing.T) {
	evidence := &objectEvidence{
		object: 1,
		fields: map[int64]*fieldEvidence{
			0: {offset: 0, size: 4, hits: 1, read: true},
			4: {offset: 4, size: 4, hits: 1, read: true},
		},
		arrays: map[int64]*arrayEvidence{
			0: {offset: 0, stride: 4, count: 2, hits: 2},
		},
	}
	layout := evidence.structOf(8, nil)
	if len(layout.Fields) != 1 {
		t.Fatalf("two-element array became %+v", layout.Fields)
	}
	field := layout.Fields[0]
	if field.Kind != KindArray || field.Offset != 0 || field.Size != 4 || field.Count != 2 || field.Stride != 4 {
		t.Fatalf("unexpected array field: %+v", field)
	}
}
