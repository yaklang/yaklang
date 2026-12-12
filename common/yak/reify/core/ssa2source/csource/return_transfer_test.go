package csource

import (
	"slices"
	"testing"
)

func TestReturningEdgeCopy(t *testing.T) {
	word := unsignedType(8)
	e := &ssaEmitter{declNameTypes: map[string]*CType{"v1": word, "v2": unsignedType(4), "v3": voidPointerCType()}}
	for _, tc := range []struct {
		last, jump, want string
	}{
		{"v1 = fetch(v1);", "return v1;", "return fetch(v1);"},
		{"v1 = v4;", "return v1;", "return v4;"},
		{"v2 = v4;", "return v2;", ""},
		{"v3 = v4;", "return v3;", ""},
		{"v1 = v4;", "return v4;", ""},
	} {
		copies := []string{"v4 = old_value();", tc.last}
		got := e.returnTransfer(copies, tc.jump, word)
		want := tc.jump
		if tc.want != "" {
			want = tc.want
			copies = copies[:1]
		}
		if !slices.Equal(got.copies, copies) || got.jump != want {
			t.Errorf("%s %s: %+v", tc.last, tc.jump, got)
		}
	}
}

func TestMaskedReturnConstant(t *testing.T) {
	word := unsignedType(8)
	e := &ssaEmitter{
		p:             &platform{pointerSize: 8},
		declNameTypes: map[string]*CType{"v1": word, "v2": unsignedType(4), "v3": voidPointerCType()},
	}
	for _, tc := range []struct {
		last, jump, want string
	}{
		{"v1 = 0x101ULL;", "return (v1 & 0xffULL);", "return 0x1ULL;"},
		{"v1 = 0x120000ULL;", "return (v1 & 0xffffULL);", "return 0x0ULL;"},
		{"v3 = (void *)(0x12345678ffffffffULL);", "return ((uint64_t)(v3) & 0xffffffffULL);", "return 0xffffffffULL;"},
		{"v2 = 0x101ULL;", "return (v2 & 0xffULL);", ""},
		{"v1 = 0x101ULL;", "return (v2 & 0xffULL);", ""},
		{"v1 = 0x101ULL;", "return (v1 & mask());", ""},
		{"v1 = 0x101ULL;", "return (v1 & 0xffULL) + 1;", ""},
		{"v3 = (void *)(f());", "return ((uint64_t)(v3) & 0xffffffffULL);", ""},
		{"v3 = (void *)(0x101ULL) + 1;", "return ((uint64_t)(v3) & 0xffULL);", ""},
	} {
		got := e.returnTransfer([]string{tc.last}, tc.jump, word)
		if tc.want != "" {
			if len(got.copies) != 0 || got.jump != tc.want {
				t.Errorf("want %q, got %+v", tc.want, got)
			}
		} else if !slices.Equal(got.copies, []string{tc.last}) || got.jump != tc.jump {
			t.Errorf("changed %s %s into %+v", tc.last, tc.jump, got)
		}
	}
	e.p.pointerSize = 4
	got := e.returnTransfer([]string{"v3 = (void *)(0x101ULL);"}, "return ((uint64_t)(v3) & 0xffULL);", word)
	if len(got.copies) != 1 {
		t.Fatalf("removed narrow pointer conversion: %+v", got)
	}
}
