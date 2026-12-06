package structrecover

import "testing"

func TestSplitByteRunsSplitsPackedRGB(t *testing.T) {
	fields := []Field{
		{Offset: 24, Size: 2, Kind: KindInt},
		{Offset: 26, Size: 1, Kind: KindInt},
		{Offset: 27, Size: 2, Kind: KindInt},
		{Offset: 29, Size: 1, Kind: KindInt},
		{Offset: 30, Size: 2, Kind: KindInt},
		{Offset: 32, Size: 1, Kind: KindInt},
		{Offset: 33, Size: 2, Kind: KindInt},
		{Offset: 35, Size: 1, Kind: KindInt},
	}
	got := splitByteRuns(fields)
	for _, field := range got {
		if field.Size != 1 {
			t.Fatalf("field %d has size %d, want 1: %+v", field.Offset, field.Size, got)
		}
	}
	for offset := int64(24); offset < 36; offset++ {
		found := false
		for _, field := range got {
			if field.Offset == offset {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("byte offset %d missing: %+v", offset, got)
		}
	}
}

func TestSplitByteRunsLeavesPlainFields(t *testing.T) {
	fields := []Field{
		{Offset: 0, Size: 2, Kind: KindInt},
		{Offset: 2, Size: 1, Kind: KindInt},
		{Offset: 8, Size: 8, Kind: KindPointer},
	}
	got := splitByteRuns(fields)
	if len(got) != len(fields) {
		t.Fatalf("plain layout changed: %+v", got)
	}
}
