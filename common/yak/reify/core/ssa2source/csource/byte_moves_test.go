package csource

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestVectorSnapshotPreservesBytesAndOrder(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function snapshot @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i128 = intrinsic @x86.movdqu, %xmm0, v1 [read_memory, write_register, unknown]
  0x1002  v3:i128 = intrinsic @x86.movaps, %xmm1, %xmm0 [read_register, write_register, unknown]
  0x1003  v4:i128 = read_register %xmm2
  0x1003  v5:i128 = read_register %xmm2
  0x1003  v6:i128 = xor v4, v5
  0x1003  write_register %xmm2, v6
  0x1004  intrinsic @x86.movups, v1, %xmm2
  0x1005  v7:i64 = constant 0x8
  0x1005  v8:ptr64 = add v1, v7
  0x1005  intrinsic @x86.movups, v8, %xmm0
  0x1006  v9:i128 = intrinsic @x86.movdqu, %xmm0, v1
  0x1007  v10:i64 = constant 0x20
  0x1007  v11:ptr64 = add v1, v10
  0x1007  intrinsic @x86.movups, v11, %xmm0
  0x1008  v12:i64 = constant 0x30
  0x1008  v13:ptr64 = add v1, v12
  0x1008  intrinsic @x86.movdqu, v13, %xmm1
  0x1009  return
`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(text, "memcpy(") != 5 || strings.Count(text, "memset(") != 1 {
		t.Fatalf("missing snapshot, copy or zero fill:\n%s", text)
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is unavailable")
	}
	// Compare every byte, including untouched guards. The second read of
	// the source sees eight zero bytes and eight bytes of the first copy.
	const driver = `
int main(void) {
    _Alignas(16) uint8_t bytes[80], expected[80], first[16];
    for (int seed = 0; seed < 256; ++seed) {
        for (int j = 0; j < 80; ++j) bytes[j] = expected[j] = seed + j * 37;
        memcpy(first, expected, 16);
        memset(expected, 0, 16);
        memcpy(expected + 8, first, 16);
        memcpy(expected + 32, expected, 16);
        memcpy(expected + 48, first, 16);
        reify_snapshot((void *)bytes);
        if (memcmp(bytes, expected, sizeof bytes)) return 1;
    }
    return 0;
}
`
	dir := t.TempDir()
	source, binary := filepath.Join(dir, "snapshot.c"), filepath.Join(dir, "snapshot")
	if err := os.WriteFile(source, []byte(text+driver), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang, "-O2", "-o", binary, source).CombinedOutput(); err != nil {
		t.Fatalf("compile: %v\n%s\n%s", err, out, text)
	}
	if out, err := exec.Command(binary).CombinedOutput(); err != nil {
		t.Fatalf("copy order or contents differ: %v\n%s\n%s", err, out, text)
	}
}

func TestVectorAbsoluteDisplacement(t *testing.T) {
	e := &ssaEmitter{}
	for _, tc := range []struct {
		disp int64
		want string
	}{
		{0x30, "((void *)(uintptr_t)0x8030ULL)"},
		{-0x20, "((void *)(uintptr_t)0x7fe0ULL)"},
	} {
		info := addressInfo{isAbsolute: true, absolute: 0x8000, disp: tc.disp}
		if got := e.byteMoveAddress(info, 16); got != tc.want {
			t.Fatalf("offset %d: got %q, want %q", tc.disp, got, tc.want)
		}
	}
}
