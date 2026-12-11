package structrecover

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHeuristicNamer(t *testing.T) {
	structs := []*Struct{{Fields: []Field{{Offset: 0}, {Offset: 8}}}}
	if err := (HeuristicNamer{}).Name(context.Background(), structs); err != nil {
		t.Fatal(err)
	}
	if structs[0].Name != "recovered_0x0" || structs[0].Fields[1].Name != "field_0x8_v" {
		t.Fatalf("names = %q %q", structs[0].Name, structs[0].Fields[1].Name)
	}
}

func TestRenderCDeclarations(t *testing.T) {
	structs := []*Struct{
		{
			Name:    "pair",
			Size:    16,
			Members: []int64{5},
			Fields: []Field{
				{Offset: 0, Size: 4, Kind: KindInt, Name: "first"},
				{Offset: 8, Size: 8, Kind: KindPointer, Name: "next"},
			},
		},
		{
			Name:    "items",
			Size:    16,
			Members: []int64{9},
			Fields: []Field{
				{Offset: 0, Size: 4, Kind: KindArray, Stride: 4, Count: 4, Name: "values"},
			},
		},
	}
	source := RenderC(structs)
	for _, want := range []string{
		"struct pair {",
		"int32_t first;",
		"uint8_t pad_4[4];",
		"void *next;",
		"int32_t values[4];",
		"struct items {",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("declarations lack %q:\n%s", want, source)
		}
	}
}

func TestRenderCLinksPointerTargets(t *testing.T) {
	structs := []*Struct{
		{Name: "node", Members: []int64{1}, Fields: []Field{
			{Offset: 0, Size: 4, Kind: KindInt, Name: "value"},
			{Offset: 8, Size: 8, Kind: KindPointer, Name: "next", PointerTo: 2},
		}},
		{Name: "node2", Members: []int64{2}, Fields: []Field{
			{Offset: 0, Size: 4, Kind: KindInt, Name: "value"},
		}},
	}
	source := RenderC(structs)
	if !strings.Contains(source, "struct node2 *next;") {
		t.Fatalf("pointer target not linked:\n%s", source)
	}
}

func TestRenderCUnions(t *testing.T) {
	structs := []*Struct{{
		Name: "u", Members: []int64{1}, Union: true,
		Fields: []Field{
			{Offset: 0, Size: 4, Kind: KindInt},
			{Offset: 0, Size: 8, Kind: KindInt},
		},
	}}
	source := RenderC(structs)
	if !strings.Contains(source, "uint8_t raw_0[8]; /* union: 0:int32_t, 0:int64_t */") {
		t.Fatalf("union span missing:\n%s", source)
	}
}

func TestLLMNamerAppliesNames(t *testing.T) {
	structs := []*Struct{{Size: 8, Fields: []Field{{Offset: 0, Size: 4, Kind: KindInt}, {Offset: 4, Size: 4, Kind: KindInt}}}}
	namer := NewLLMNamer(func(_ context.Context, prompt string) (string, error) {
		if !strings.Contains(prompt, "\"offset\": 4") {
			t.Fatalf("prompt lacks the layout:\n%s", prompt)
		}
		return "```json\n{\"structs\":[{\"index\":0,\"name\":\"point\",\"fields\":[{\"offset\":0,\"name\":\"x\"},{\"offset\":4,\"name\":\"y\"}]}]}\n```", nil
	})
	if err := namer.Name(context.Background(), structs); err != nil {
		t.Fatal(err)
	}
	if structs[0].Name != "point" || structs[0].Fields[0].Name != "x" || structs[0].Fields[1].Name != "y" {
		t.Fatalf("names = %q %q %q", structs[0].Name, structs[0].Fields[0].Name, structs[0].Fields[1].Name)
	}
}

func TestLLMNamerRejectsBadAnswer(t *testing.T) {
	namer := NewLLMNamer(func(context.Context, string) (string, error) { return "not json", nil })
	if err := namer.Name(context.Background(), []*Struct{{}}); err == nil {
		t.Fatal("bad answer accepted")
	}
	namer = NewLLMNamer(func(context.Context, string) (string, error) { return "", errors.New("offline") })
	if err := namer.Name(context.Background(), []*Struct{{}}); err == nil {
		t.Fatal("chat error swallowed")
	}
}

func TestRenderCExactUnionMembers(t *testing.T) {
	layout := &Struct{
		Name: "conflict", Size: 24, Union: true,
		Fields: []Field{
			{Offset: 0, Size: 8, Kind: KindInt},
			{Offset: 16, Size: 4, Kind: KindInt},
		},
		UnionMembers: []Field{{Offset: 0, Size: 4, Kind: KindInt}},
	}
	source := RenderC([]*Struct{layout})
	if !strings.Contains(source, "uint8_t raw_0[8]; /* union: 0:int32_t, 0:int64_t */") {
		t.Fatalf("exact union comment missing:\n%s", source)
	}
	if !strings.Contains(source, "int32_t field_0x10_i32;") {
		t.Fatalf("field after union missing:\n%s", source)
	}
}

func TestUnnamedFieldsKeepLayout(t *testing.T) {
	structs := []*Struct{{
		Name:    "outer",
		Size:    24,
		Members: []int64{7},
		Fields: []Field{
			{Offset: 0, Size: 4, Kind: KindInt},
			{Offset: 4, Size: 8, Kind: KindInt},
			{Offset: 16, Size: 4, Kind: KindInt},
		},
	}}
	if err := (HeuristicNamer{}).Name(context.Background(), structs); err != nil {
		t.Fatal(err)
	}
	for index, want := range []struct {
		name   string
		offset int64
		size   int64
	}{
		{"field_0x0_i32", 0, 4},
		{"field_0x4_i64", 4, 8},
		{"field_0x10_i32", 16, 4},
	} {
		field := structs[0].Fields[index]
		if field.Name != want.name || field.Offset != want.offset || field.Size != want.size {
			t.Fatalf("field[%d] = %+v, want name=%q offset=%d size=%d", index, field, want.name, want.offset, want.size)
		}
	}
	source := RenderC(structs)
	for _, want := range []string{
		"int32_t field_0x0_i32;",
		"int64_t field_0x4_i64;",
		"uint8_t pad_12[4];",
		"int32_t field_0x10_i32;",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("unnamed layout lacks %q:\n%s", want, source)
		}
	}
}
