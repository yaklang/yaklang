package lowir2ssa_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestVecMovsdMovssAndNarrowStore(t *testing.T) {
	linux := core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian}

	// 1. Register-to-register movsd in a v128 context preserves upper 64 bits.
	movsdVec := liftAMD64ToC(t, "vec_merge_sd", []byte{
		0x66, 0x48, 0x0f, 0x6e, 0xc7, // movq xmm0, rdi
		0x66, 0x0f, 0x70, 0xf8, 0x44, // pshufd xmm7, xmm0, 0x44
		0x66, 0x48, 0x0f, 0x6e, 0xc6, // movq xmm0, rsi
		0x66, 0x0f, 0x70, 0xf0, 0x44, // pshufd xmm6, xmm0, 0x44
		0x66, 0x44, 0x0f, 0x6f, 0xff, // movdqa xmm15, xmm7
		0x66, 0x44, 0x0f, 0xd3, 0xfe, // psrlq xmm15, xmm6
		0x66, 0x44, 0x0f, 0x70, 0xce, 0xee, // pshufd xmm9, xmm6, 0xee
		0x66, 0x0f, 0x6f, 0xf7, // movdqa xmm6, xmm7
		0x66, 0x41, 0x0f, 0xd3, 0xf1, // psrlq xmm6, xmm9
		0xf2, 0x41, 0x0f, 0x10, 0xf7, // movsd xmm6, xmm15
		0x66, 0x48, 0x0f, 0x7e, 0xf0, // movq rax, xmm6
		0xc3, // ret
	}, linux, nil)
	if !strings.Contains(movsdVec, "__reify_v128_movsd(") {
		t.Fatalf("expected __reify_v128_movsd in C output:\n%s", movsdVec)
	}

	// 2. Register-to-register movss in a v128 context preserves upper 96 bits.
	movssVec := liftAMD64ToC(t, "vec_merge_ss", []byte{
		0x66, 0x48, 0x0f, 0x6e, 0xc7, // movq xmm0, rdi
		0x66, 0x0f, 0x70, 0xf8, 0x44, // pshufd xmm7, xmm0, 0x44
		0x66, 0x48, 0x0f, 0x6e, 0xc6, // movq xmm0, rsi
		0x66, 0x0f, 0x70, 0xf0, 0x44, // pshufd xmm6, xmm0, 0x44
		0x66, 0x44, 0x0f, 0x6f, 0xff, // movdqa xmm15, xmm7
		0x66, 0x44, 0x0f, 0xd3, 0xfe, // psrlq xmm15, xmm6
		0x66, 0x44, 0x0f, 0x70, 0xce, 0xee, // pshufd xmm9, xmm6, 0xee
		0x66, 0x0f, 0x6f, 0xf7, // movdqa xmm6, xmm7
		0x66, 0x41, 0x0f, 0xd3, 0xf1, // psrlq xmm6, xmm9
		0xf3, 0x41, 0x0f, 0x10, 0xf7, // movss xmm6, xmm15
		0x66, 0x48, 0x0f, 0x7e, 0xf0, // movq rax, xmm6
		0xc3, // ret
	}, linux, nil)
	if !strings.Contains(movssVec, "__reify_v128_movss(") {
		t.Fatalf("expected __reify_v128_movss in C output:\n%s", movssVec)
	}

	// 3. Pure scalar FP movsd does not use v128 merge or fabricate a phantom dst parameter.
	scalarSrc := liftAMD64ToC(t, "scalar_movsd", []byte{
		0xf2, 0x0f, 0x10, 0xc1, // movsd xmm0, xmm1
		0xf2, 0x0f, 0x58, 0xc2, // addsd xmm0, xmm2
		0xc3, // ret
	}, linux, nil)
	if strings.Contains(scalarSrc, "__reify_v128_movsd(") {
		t.Fatalf("unexpected __reify_v128_movsd in scalar FP output:\n%s", scalarSrc)
	}
	if !strings.Contains(scalarSrc, "(p1 + p2)") {
		t.Fatalf("expected (p1 + p2) in scalar FP output:\n%s", scalarSrc)
	}
	scalarDst := liftAMD64ToC(t, "scalar_movsd_dst", []byte{
		0xf2, 0x0f, 0x10, 0xc8, // movsd xmm1, xmm0
		0xf2, 0x0f, 0x58, 0xc9, // addsd xmm1, xmm1
		0xf2, 0x0f, 0x10, 0xc1, // movsd xmm0, xmm1
		0xc3, // ret
	}, linux, nil)
	if strings.Contains(scalarDst, "p1") || strings.Contains(scalarDst, "__reify_v128_movsd(") {
		t.Fatalf("unexpected phantom dst param or v128 merge in scalar FP output:\n%s", scalarDst)
	}

	// 4. Narrow movsd [rdi], xmm0 on a v128 value extracts low 64 bits before storing.
	narrowStore := liftAMD64ToC(t, "vec_store_low64", []byte{
		0x66, 0x48, 0x0f, 0x6e, 0xc6, // movq xmm0, rsi
		0x66, 0x0f, 0x70, 0xc0, 0x44, // pshufd xmm0, xmm0, 0x44
		0xf2, 0x0f, 0x11, 0x07, // movsd qword ptr [rdi], xmm0
		0xc3, // ret
	}, linux, nil)
	if !strings.Contains(narrowStore, "__reify_v128_to_u64(") || strings.Contains(narrowStore, "__reify_v128_store(") {
		t.Fatalf("expected __reify_v128_to_u64 narrow store in C output:\n%s", narrowStore)
	}
}
