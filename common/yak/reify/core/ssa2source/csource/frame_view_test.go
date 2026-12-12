package csource

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrameElementBounds(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8}, frameSize: 64, frameStorage: "stack"}
	for _, tc := range []struct {
		disp  int64
		index string
		typ   *CType
		want  string
	}{
		{-64, "", unsignedType(8), "stack.u64[0]"},
		{-8, "", voidPointerCType(), "stack.ptr[7]"},
		{-1, "", unsignedType(1), "stack.bytes[63]"},
		{-6, "", unsignedType(4), ""},
		{-2, "", unsignedType(4), ""},
		{0, "", unsignedType(1), ""},
		{-65, "", unsignedType(1), ""},
		{-8, "i", unsignedType(8), ""},
		{-8, "", signedType(8), ""},
	} {
		info := addressInfo{base: "frame", disp: tc.disp, index: tc.index}
		if got, ok := e.frameElement(info, tc.typ); got != tc.want || ok != (tc.want != "") {
			t.Errorf("%+v: %q, %v", tc, got, ok)
		}
	}
}

func TestFrameViewsShareStorage(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is unavailable")
	}
	e := &ssaEmitter{p: &platform{pointerSize: 8}, frameSize: 80, frameStorage: "stack", frameUsed: true}
	access := func(offset int64, typ *CType) string {
		return e.memoryLvalue(addressInfo{base: "frame", disp: offset}, typ)
	}
	word := access(-24, unsignedType(8))
	half := access(-20, unsignedType(4))
	b := access(-22, unsignedType(1))
	ptr := access(-40, voidPointerCType())
	e.writeFrame(map[string]bool{"frame": true, "stack": true})
	src := fmt.Sprintf(`#include <stdint.h>
#include <string.h>
int main(void) {
%s
    uint64_t expected=0x123456789abcdef0ULL;
    uint32_t replacement=0xffffffffU;
    %s = expected;
    %s = replacement;
    memcpy((uint8_t *)&expected+4,&replacement,4);
    %s = 5;
    ((uint8_t *)&expected)[2]=5;
    if (memcmp(frame-24,&expected,8)) return 1;
    %s = frame - 24;
    memset(frame-24, 0, 8);
    if (%s != 0 || %s != frame - 24) return 2;
    return 0;
}
`, e.out.String(), word, half, b, ptr, word, ptr)
	exe := filepath.Join(t.TempDir(), "frame")
	for _, opt := range []string{"-O0", "-O2"} {
		cmd := exec.Command(clang, "-std=c11", "-Werror", opt, "-x", "c", "-", "-o", exe)
		cmd.Stdin = strings.NewReader(src)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s\n%s", err, out, src)
		}
		if err := exec.Command(exe).Run(); err != nil {
			t.Fatalf("%s: %v\n%s", opt, err, src)
		}
	}
}
