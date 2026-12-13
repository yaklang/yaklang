package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestLibraryPrototypesByTarget(t *testing.T) {
	for _, size := range []int64{4, 8} {
		m := &Model{Externs: make(map[string]*Function)}
		m.loadFallback(&core.LowIR{}, &platform{pointerSize: size})
		for _, name := range []string{"strdup", "strndup", "strchr", "strrchr", "strcasestr"} {
			if f := m.Externs[name]; f == nil || !charPointerType(f.Return) || f.Return.Size != size {
				t.Fatalf("invalid %s return type on %d-byte target", name, size)
			}
		}
		for _, name := range []string{"strcmp", "strncmp", "strcasecmp", "memcmp", "fflush", "setvbuf"} {
			if f := m.Externs[name]; f == nil || !sameCType(f.Return, signedType(4)) {
				t.Fatalf("expected %s to return int", name)
			}
		}
		for _, name := range []string{"fread", "fwrite", "strlcpy"} {
			f := m.Externs[name]
			if f == nil || !sameCType(f.Return, unsignedType(size)) || len(f.Params) < 3 || !sameCType(f.Params[2].Type, unsignedType(size)) {
				t.Fatalf("wrong %s size_t on %d-byte target", name, size)
			}
		}
		for name, i := range map[string]int{"fflush": 0, "setvbuf": 0, "fread": 3, "fwrite": 3} {
			f := m.Externs[name]
			if len(f.Params) <= i || CTypeName(f.Params[i].Type) != "FILE *" || f.Params[i].Type.Size != size {
				t.Fatalf("wrong %s stream on %d-byte target", name, size)
			}
		}
		if !sameCType(m.Externs["memset"].Params[1].Type, signedType(4)) {
			t.Fatal("memset takes int")
		}
	}
}

func TestStringSearchResultAsWord(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:i64 = call @strcasestr, v1, v2 [call]
  0x1003  v4:i64 = add v3, v3
  0x1004  return v4`)
	if !strings.Contains(text, "char *strcasestr(const char *, const char *);") || !strings.Contains(text, "(uintptr_t)(strcasestr(") {
		t.Errorf("unexpected search call:\n%s", text)
	}
}
