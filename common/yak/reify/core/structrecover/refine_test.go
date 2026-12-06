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

func TestSplitTrailingByteArrayBeforeNextField(t *testing.T) {
	fields := []Field{
		{Offset: 0, Size: 1, Kind: KindInt},
		{Offset: 1, Size: 1, Kind: KindArray, Count: 4, Stride: 1},
		{Offset: 5, Size: 4, Kind: KindInt},
	}
	got := splitTrailingByteArrays(fields)
	for offset := int64(1); offset < 5; offset++ {
		found := false
		for _, field := range got {
			if field.Offset == offset {
				found = true
				if field.Size != 1 || field.Kind != KindInt {
					t.Fatalf("split field at %d is %+v", offset, field)
				}
			}
		}
		if !found {
			t.Fatalf("byte %d missing after split: %+v", offset, got)
		}
	}
}

func TestSplitTrailingByteArrayKeepsCharArray(t *testing.T) {
	fields := []Field{
		{Offset: 0, Size: 1, Kind: KindArray, Count: 4, Stride: 1, Char: true},
		{Offset: 4, Size: 4, Kind: KindInt},
	}
	got := splitTrailingByteArrays(fields)
	if len(got) != 2 || got[0].Kind != KindArray {
		t.Fatalf("char array was split: %+v", got)
	}
}

func TestFoldTwoElementArraysReadOnly(t *testing.T) {
	fields := []Field{
		{Offset: 0, Size: 4, Kind: KindInt, Read: true},
		{Offset: 4, Size: 4, Kind: KindInt, Read: true},
	}
	got := foldTwoElementArrays(fields)
	if len(got) != 1 || got[0].Kind != KindArray || got[0].Count != 2 || got[0].Stride != 4 {
		t.Fatalf("read-only pair was not folded: %+v", got)
	}
}

func TestFoldTwoElementArraysKeepsWritesAndBytes(t *testing.T) {
	written := []Field{
		{Offset: 0, Size: 4, Kind: KindInt, Read: true, Write: true},
		{Offset: 4, Size: 4, Kind: KindInt, Read: true},
	}
	if got := foldTwoElementArrays(written); len(got) != 2 {
		t.Fatalf("written pair was folded: %+v", got)
	}
	bytes := []Field{
		{Offset: 0, Size: 1, Kind: KindUInt, Read: true},
		{Offset: 1, Size: 1, Kind: KindUInt, Read: true},
	}
	if got := foldTwoElementArrays(bytes); len(got) != 2 {
		t.Fatalf("byte pair was folded: %+v", got)
	}
}
