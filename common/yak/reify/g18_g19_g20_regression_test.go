package reify_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func recoverAllFunctionsC(t *testing.T, art *core.Artifact) (string, []core.Diagnostic) {
	t.Helper()
	ctx := context.Background()
	parsed, err := asm2lowir.Parse(ctx, art, asm2lowir.WithAll())
	require.NoError(t, err)
	ssaRes, err := lowir2ssa.Convert(ctx, parsed.IR, lowir2ssa.WithMachineModel())
	require.NoError(t, err)
	rendered, err := ssa2source.RenderDetailed(ctx, ssaRes.Program, art, ssaRes.Machine, ssa2source.RenderOptions{})
	require.NoError(t, err)
	diags := append([]core.Diagnostic{}, parsed.Diagnostics...)
	diags = append(diags, ssaRes.Diagnostics...)
	diags = append(diags, rendered.Diagnostics...)
	return rendered.Text, diags
}

func compileAndRunWithASan(t *testing.T, recoveredC string, harnessC string, optFlag string) string {
	t.Helper()
	cc, err := exec.LookPath("clang")
	if err != nil {
		cc, err = exec.LookPath("gcc")
		if err != nil {
			t.Skip("no C compiler available")
		}
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "test.c")
	bin := filepath.Join(dir, "test.exe")
	full := recoveredC + "\n" + harnessC
	require.NoError(t, os.WriteFile(src, []byte(full), 0o644))
	args := []string{optFlag, "-Wno-everything", "-o", bin, src}
	out, err := exec.Command(cc, args...).CombinedOutput()
	require.NoError(t, err, "compile failed:\n%s\n--- C ---\n%s", string(out), full)
	runOut, err := exec.Command(bin).CombinedOutput()
	require.NoError(t, err, "run failed: %s\n--- C ---\n%s", string(runOut), full)
	return strings.TrimSpace(strings.ReplaceAll(string(runOut), "\r\n", "\n"))
}

func TestG18SetjmpLongjmpNoreturnSecondReturnAndVarargs(t *testing.T) {
	// Addresses:
	//   0x401000: trigger(rdi=env, esi=val) -> calls longjmp(env, val) [noreturn]
	//   0x401040: run_setjmp(edi=x) ->
	//       push rbp; mov rbp, rsp; push rbx; sub rsp, 0x108
	//       mov ebx, edi                     ; save x in callee-saved rbx
	//       mov dword [rbp-0x10], 0          ; stage = 0
	//       lea rdi, [rbp-0x100]             ; &env
	//       call _setjmp                     ; r = _setjmp(&env)
	//       test eax, eax
	//       jnz .second_ret
	//       mov dword [rbp-0x10], 7          ; stage = 7
	//       lea esi, [rbx+10]                ; val = x + 10
	//       lea rdi, [rbp-0x100]             ; &env
	//       call trigger                     ; noreturn via longjmp!
	//       .byte 0xff, 0xff                 ; unreachable junk after longjmp/noreturn? no, trigger returns syntactically
	//   .second_ret:
	//       mov esi, eax                     ; arg1 = r (42)
	//       mov edx, dword [rbp-0x10]        ; arg2 = stage (7)
	//       mov ecx, ebx                     ; arg3 = x (32)
	//       lea rdi, [rip+fmt]               ; arg0 = "r=%d stage=%d x=%d\n"
	//       xor eax, eax                     ; variadic!
	//       call printf
	//       mov eax, dword [rbp-0x10]
	//       add eax, ebx                     ; stage + x = 39
	//       add rsp, 0x108; pop rbx; pop rbp; ret
	//   0x401200: _setjmp (imported stub)
	//   0x401210: longjmp (imported stub)
	//   0x401220: printf (imported stub)
	//   0x402000: .rodata "r=%d stage=%d x=%d\n\0"

	const (
		addrTrigger = 0x401000
		addrRun     = 0x401040
		addrSetjmp  = 0x401200
		addrLongjmp = 0x401210
		addrPrintf  = 0x401220
		addrFmt     = 0x402000
	)
	emitCall := func(buf *bytes.Buffer, base uint64, target uint64) {
		pc := base + uint64(buf.Len())
		buf.WriteByte(0xe8)
		_ = binary.Write(buf, binary.LittleEndian, int32(target-(pc+5)))
	}

	var trig bytes.Buffer
	// Forward rdi (env) and esi (val) directly to longjmp without touching rdi!
	emitCall(&trig, addrTrigger, addrLongjmp)
	trig.Write([]byte{0x0f, 0x0b}) // ud2 after noreturn

	var run bytes.Buffer
	run.Write([]byte{
		0x55,             // push rbp
		0x48, 0x89, 0xe5, // mov rbp, rsp
		0x53,                                     // push rbx
		0x48, 0x81, 0xec, 0x08, 0x01, 0x00, 0x00, // sub rsp, 0x108
		0x89, 0xfb, // mov ebx, edi
		0xc7, 0x45, 0xf0, 0x00, 0x00, 0x00, 0x00, // mov dword [rbp-0x10], 0
		0x48, 0x8d, 0xbd, 0x00, 0xff, 0xff, 0xff, // lea rdi, [rbp-0x100]
	})
	emitCall(&run, addrRun, addrSetjmp)
	run.Write([]byte{0x85, 0xc0}) // test eax, eax
	jnzOff := run.Len()
	run.Write([]byte{0x75, 0x00}) // jnz .second_ret (patched below)
	// First return path (r == 0):
	run.Write([]byte{
		0xc7, 0x45, 0xf0, 0x07, 0x00, 0x00, 0x00, // mov dword [rbp-0x10], 7
		0x8d, 0x73, 0x0a, // lea esi, [rbx+10]
		0x48, 0x8d, 0xbd, 0x00, 0xff, 0xff, 0xff, // lea rdi, [rbp-0x100]
	})
	emitCall(&run, addrRun, addrTrigger)
	// .second_ret:
	secondRetOff := run.Len()
	runBytes := run.Bytes()
	runBytes[jnzOff+1] = byte(secondRetOff - (jnzOff + 2))
	run.Write([]byte{
		0x89, 0xc6, // mov esi, eax (r)
		0x8b, 0x55, 0xf0, // mov edx, dword [rbp-0x10] (stage)
		0x89, 0xd9, // mov ecx, ebx (x)
	})
	// lea rdi, [rip + (addrFmt - nextPC)]
	leaPC := addrRun + uint64(run.Len())
	run.Write([]byte{0x48, 0x8d, 0x3d})
	_ = binary.Write(&run, binary.LittleEndian, int32(addrFmt-(leaPC+7)))
	run.Write([]byte{0x31, 0xc0}) // xor eax, eax (variadic)
	emitCall(&run, addrRun, addrPrintf)
	run.Write([]byte{
		0x8b, 0x45, 0xf0, // mov eax, dword [rbp-0x10]
		0x01, 0xd8, // add eax, ebx
		0x48, 0x81, 0xc4, 0x08, 0x01, 0x00, 0x00, // add rsp, 0x108
		0x5b, // pop rbx
		0x5d, // pop rbp
		0xc3, // ret
	})

	text := make([]byte, 0x240)
	copy(text[0x00:], trig.Bytes())
	copy(text[0x40:], run.Bytes())
	text[0x200] = 0xc3
	text[0x210] = 0xc3
	text[0x220] = 0xc3
	rodata := append([]byte("r=%d stage=%d x=%d\n"), 0)

	art := buildSyntheticAMD64Artifact(
		t,
		[]synthSection{
			{name: ".text", vaddr: 0x401000, exec: true, data: text},
			{name: ".rodata", vaddr: 0x402000, data: rodata},
		},
		[]symbol.Symbol{
			{Name: "trigger", Address: addrTrigger, Size: uint64(trig.Len()), Kind: symbol.SymbolFunction},
			{Name: "run_setjmp", Address: addrRun, Size: uint64(run.Len()), Kind: symbol.SymbolFunction},
			{Name: "_setjmp", Address: addrSetjmp, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "longjmp", Address: addrLongjmp, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "printf", Address: addrPrintf, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
		},
	)

	recoveredC, _ := recoverAllFunctionsC(t, art)
	require.Contains(t, recoveredC, "setjmp")
	require.Contains(t, recoveredC, "__reify_longjmp")

	got := compileAndRunWithASan(t, recoveredC, `
int main(void) {
    uint64_t ret = reify_run_setjmp(32);
    printf("ret=%llu\n", (unsigned long long)ret);
    return 0;
}
`, "-O2")
	require.Equal(t, "r=42 stage=7 x=32\nret=39", got)
}

func TestG19CppExceptionTableThrowRethrowRAIIAndDiagnostic(t *testing.T) {
	// Build a complete Itanium C++ ABI scenario with real .eh_frame + .gcc_except_table:
	//   - inner_throw(): allocates int(77) via __cxa_allocate_exception(4), calls __cxa_throw(obj, &_ZTIi, NULL)
	//   - raii_scope(): calls inner_throw() covered by nested cleanup landing pads:
	//       lp_B: calls puts("~B"), jumps to lp_A
	//       lp_A: calls puts("~A"), calls _Unwind_Resume(exc)
	//   - mid_catch(): calls raii_scope() covered by catch(int) [filter=1 -> &_ZTIi]:
	//       lp_mid: calls __cxa_begin_catch(exc), loads *obj, calls printf("mid=%d\n", val), calls __cxa_rethrow()
	//   - outer_catch(): calls mid_catch() covered by catch(...) [filter=1 -> NULL]:
	//       lp_outer: calls __cxa_begin_catch(exc), calls puts("outer"), calls __cxa_end_catch(), returns 99
	const (
		baseText   = uint64(0x401000)
		addrInner  = uint64(0x401000)
		addrRAII   = uint64(0x401040)
		addrMid    = uint64(0x4010c0)
		addrOuter  = uint64(0x401140)
		addrAlloc  = uint64(0x401200)
		addrThrow  = uint64(0x401210)
		addrRethr  = uint64(0x401220)
		addrBegin  = uint64(0x401230)
		addrEnd    = uint64(0x401240)
		addrResume = uint64(0x401250)
		addrPuts   = uint64(0x401260)
		addrPrintf = uint64(0x401270)

		baseRodata = uint64(0x402000)
		addrStrB   = uint64(0x402000) // "~B\0"
		addrStrA   = uint64(0x402010) // "~A\0"
		addrStrMid = uint64(0x402020) // "mid=%d\n\0"
		addrStrOut = uint64(0x402030) // "outer\0"
		addrZTIi   = uint64(0x402040) // 16-byte dummy _ZTIi

		baseLSDA = uint64(0x403000)
		baseEH   = uint64(0x404000)
	)
	emitCall := func(buf *bytes.Buffer, base uint64, target uint64) uint64 {
		pc := base + uint64(buf.Len())
		buf.WriteByte(0xe8)
		_ = binary.Write(buf, binary.LittleEndian, int32(target-(pc+5)))
		return pc
	}
	emitLeaRDI := func(buf *bytes.Buffer, base uint64, target uint64) {
		pc := base + uint64(buf.Len())
		buf.Write([]byte{0x48, 0x8d, 0x3d})
		_ = binary.Write(buf, binary.LittleEndian, int32(target-(pc+7)))
	}
	emitLeaRSI := func(buf *bytes.Buffer, base uint64, target uint64) {
		pc := base + uint64(buf.Len())
		buf.Write([]byte{0x48, 0x8d, 0x35})
		_ = binary.Write(buf, binary.LittleEndian, int32(target-(pc+7)))
	}

	// 1. inner_throw()
	var fnInner bytes.Buffer
	fnInner.Write([]byte{0xbf, 0x04, 0x00, 0x00, 0x00}) // mov edi, 4
	emitCall(&fnInner, addrInner, addrAlloc)
	fnInner.Write([]byte{
		0xc7, 0x00, 0x4d, 0x00, 0x00, 0x00, // mov dword [rax], 77
		0x48, 0x89, 0xc7, // mov rdi, rax
	})
	emitLeaRSI(&fnInner, addrInner, addrZTIi)
	fnInner.Write([]byte{0x31, 0xd2}) // xor edx, edx (dtor = NULL)
	emitCall(&fnInner, addrInner, addrThrow)

	// 2. raii_scope()
	var fnRAII bytes.Buffer
	fnRAII.Write([]byte{0x53}) // push rbx
	raiiCallAddr := emitCall(&fnRAII, addrRAII, addrInner)
	fnRAII.Write([]byte{0x31, 0xc0, 0x5b, 0xc3}) // xor eax, eax; pop rbx; ret
	// Landing pad lp_B (cleanup for B -> falls through to cleanup for A -> _Unwind_Resume):
	raiiLP := addrRAII + uint64(fnRAII.Len())
	fnRAII.Write([]byte{0x48, 0x89, 0xc3}) // mov rbx, rax (save exc)
	emitLeaRDI(&fnRAII, addrRAII, addrStrB)
	emitCall(&fnRAII, addrRAII, addrPuts)
	emitLeaRDI(&fnRAII, addrRAII, addrStrA)
	emitCall(&fnRAII, addrRAII, addrPuts)
	fnRAII.Write([]byte{0x48, 0x89, 0xdf}) // mov rdi, rbx (exc)
	emitCall(&fnRAII, addrRAII, addrResume)

	// 3. mid_catch()
	var fnMid bytes.Buffer
	fnMid.Write([]byte{0x53}) // push rbx
	midCallAddr := emitCall(&fnMid, addrMid, addrRAII)
	fnMid.Write([]byte{0x31, 0xc0, 0x5b, 0xc3}) // xor eax, eax; pop rbx; ret
	// Landing pad lp_mid (catch(int) -> printf -> __cxa_rethrow):
	midLP := addrMid + uint64(fnMid.Len())
	fnMid.Write([]byte{0x48, 0x89, 0xc7}) // mov rdi, rax (exc)
	emitCall(&fnMid, addrMid, addrBegin)
	fnMid.Write([]byte{0x8b, 0x30}) // mov esi, dword [rax] (77)
	emitLeaRDI(&fnMid, addrMid, addrStrMid)
	fnMid.Write([]byte{0x31, 0xc0}) // xor eax, eax (variadic)
	emitCall(&fnMid, addrMid, addrPrintf)
	emitCall(&fnMid, addrMid, addrRethr)

	// 4. outer_catch()
	var fnOuter bytes.Buffer
	fnOuter.Write([]byte{0x53}) // push rbx
	outerCallAddr := emitCall(&fnOuter, addrOuter, addrMid)
	fnOuter.Write([]byte{0x31, 0xc0, 0x5b, 0xc3}) // xor eax, eax; pop rbx; ret
	// Landing pad lp_outer (catch(...) -> puts("outer") -> __cxa_end_catch -> return 99):
	outerLP := addrOuter + uint64(fnOuter.Len())
	fnOuter.Write([]byte{0x48, 0x89, 0xc7}) // mov rdi, rax (exc)
	emitCall(&fnOuter, addrOuter, addrBegin)
	emitLeaRDI(&fnOuter, addrOuter, addrStrOut)
	emitCall(&fnOuter, addrOuter, addrPuts)
	emitCall(&fnOuter, addrOuter, addrEnd)
	fnOuter.Write([]byte{0xb8, 0x63, 0x00, 0x00, 0x00, 0x5b, 0xc3}) // mov eax, 99; pop rbx; ret

	// Assemble .gcc_except_table LSDAs:
	buildLSDA := func(funcAddr, callAddr, lpAddr uint64, hasCatch bool, typeAddr uint64) []byte {
		var b bytes.Buffer
		b.WriteByte(0xff) // LPStart = funcAddr
		if !hasCatch {
			b.WriteByte(0xff) // no TType table
			b.WriteByte(0x03) // csEnc = udata4
			b.WriteByte(13)   // csLen = 4+4+4+1 = 13
			_ = binary.Write(&b, binary.LittleEndian, uint32(callAddr-funcAddr))
			_ = binary.Write(&b, binary.LittleEndian, uint32(5))
			_ = binary.Write(&b, binary.LittleEndian, uint32(lpAddr-funcAddr))
			b.WriteByte(0) // action = 0 (cleanup!)
			return b.Bytes()
		}
		// TType encoding = udata8 (0x04), 1 entry (8 bytes), action table = 2 bytes (filter=1, next=0).
		b.WriteByte(0x04) // ttypeEnc = udata8
		// Bytes between after-ttypeOffset and end-of-ttype = 1 (csEnc) + 1 (csLen) + 13 (cs) + 2 (action) + 8 (1 udata8) = 25.
		b.WriteByte(25)
		b.WriteByte(0x03) // csEnc = udata4
		b.WriteByte(13)   // csLen
		_ = binary.Write(&b, binary.LittleEndian, uint32(callAddr-funcAddr))
		_ = binary.Write(&b, binary.LittleEndian, uint32(5))
		_ = binary.Write(&b, binary.LittleEndian, uint32(lpAddr-funcAddr))
		b.WriteByte(1) // action offset 1 (1-based into action table)
		b.WriteByte(1) // filter = 1 (SLEB128)
		b.WriteByte(0) // next = 0 (SLEB128)
		_ = binary.Write(&b, binary.LittleEndian, typeAddr)
		return b.Bytes()
	}

	var lsdaSec bytes.Buffer
	lsdaRAIIAddr := baseLSDA + uint64(lsdaSec.Len())
	lsdaSec.Write(buildLSDA(addrRAII, raiiCallAddr, raiiLP, false, 0))
	lsdaMidAddr := baseLSDA + uint64(lsdaSec.Len())
	lsdaSec.Write(buildLSDA(addrMid, midCallAddr, midLP, true, addrZTIi))
	lsdaOuterAddr := baseLSDA + uint64(lsdaSec.Len())
	lsdaSec.Write(buildLSDA(addrOuter, outerCallAddr, outerLP, true, 0))

	// Assemble .eh_frame (1 CIE with "zLR" + 3 FDEs with udata8 location/range/LSDA):
	var eh bytes.Buffer
	// CIE: length(4), id=0(4), version=1(1), aug="zLR\0"(4), codeAlign=1(1), dataAlign=-8(1), retReg=16(1),
	//      augLen=2(1), lsdaEnc=0x04(udata8), fdeEnc=0x04(udata8)
	var cieBody bytes.Buffer
	_ = binary.Write(&cieBody, binary.LittleEndian, uint32(0)) // CIE id
	cieBody.WriteByte(1)                                       // version
	cieBody.WriteString("zLR\x00")
	cieBody.WriteByte(1)    // code align
	cieBody.WriteByte(0x78) // data align -8 (SLEB)
	cieBody.WriteByte(16)   // ret reg
	cieBody.WriteByte(2)    // aug data len
	cieBody.WriteByte(0x04) // L: udata8
	cieBody.WriteByte(0x04) // R: udata8
	_ = binary.Write(&eh, binary.LittleEndian, uint32(cieBody.Len()))
	eh.Write(cieBody.Bytes())

	appendFDE := func(funcAddr, funcSize, lsdaAddr uint64) {
		fdeIDPos := uint32(eh.Len() + 4)
		var fdeBody bytes.Buffer
		_ = binary.Write(&fdeBody, binary.LittleEndian, fdeIDPos) // CIE pointer relative to id field -> offset 0
		_ = binary.Write(&fdeBody, binary.LittleEndian, funcAddr)
		_ = binary.Write(&fdeBody, binary.LittleEndian, funcSize)
		fdeBody.WriteByte(8) // augLen = 8 bytes (udata8 LSDA)
		_ = binary.Write(&fdeBody, binary.LittleEndian, lsdaAddr)
		_ = binary.Write(&eh, binary.LittleEndian, uint32(fdeBody.Len()))
		eh.Write(fdeBody.Bytes())
	}
	appendFDE(addrRAII, uint64(fnRAII.Len()), lsdaRAIIAddr)
	appendFDE(addrMid, uint64(fnMid.Len()), lsdaMidAddr)
	appendFDE(addrOuter, uint64(fnOuter.Len()), lsdaOuterAddr)
	_ = binary.Write(&eh, binary.LittleEndian, uint32(0)) // terminator

	text := make([]byte, 0x290)
	copy(text[0x00:], fnInner.Bytes())
	copy(text[0x40:], fnRAII.Bytes())
	copy(text[0xc0:], fnMid.Bytes())
	copy(text[0x140:], fnOuter.Bytes())
	for _, stubOff := range []int{0x200, 0x210, 0x220, 0x230, 0x240, 0x250, 0x260, 0x270} {
		text[stubOff] = 0xc3
	}

	rodata := make([]byte, 0x60)
	copy(rodata[0x00:], "~B\x00")
	copy(rodata[0x10:], "~A\x00")
	copy(rodata[0x20:], "mid=%d\n\x00")
	copy(rodata[0x30:], "outer\x00")
	binary.LittleEndian.PutUint64(rodata[0x40:], 0x11223344)

	art := buildSyntheticAMD64Artifact(
		t,
		[]synthSection{
			{name: ".text", vaddr: baseText, exec: true, data: text},
			{name: ".rodata", vaddr: baseRodata, data: rodata},
			{name: ".gcc_except_table", vaddr: baseLSDA, data: lsdaSec.Bytes()},
			{name: ".eh_frame", vaddr: baseEH, data: eh.Bytes()},
		},
		[]symbol.Symbol{
			{Name: "inner_throw", Address: addrInner, Size: uint64(fnInner.Len()), Kind: symbol.SymbolFunction},
			{Name: "raii_scope", Address: addrRAII, Size: uint64(fnRAII.Len()), Kind: symbol.SymbolFunction},
			{Name: "mid_catch", Address: addrMid, Size: uint64(fnMid.Len()), Kind: symbol.SymbolFunction},
			{Name: "outer_catch", Address: addrOuter, Size: uint64(fnOuter.Len()), Kind: symbol.SymbolFunction},
			{Name: "__cxa_allocate_exception", Address: addrAlloc, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "__cxa_throw", Address: addrThrow, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "__cxa_rethrow", Address: addrRethr, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "__cxa_begin_catch", Address: addrBegin, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "__cxa_end_catch", Address: addrEnd, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "_Unwind_Resume", Address: addrResume, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "puts", Address: addrPuts, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "printf", Address: addrPrintf, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
			{Name: "_ZTIi", Address: addrZTIi, Size: 16, Kind: symbol.SymbolObject},
		},
	)

	recoveredC, _ := recoverAllFunctionsC(t, art)
	require.Contains(t, recoveredC, "__reify_eh_push_frame")
	require.Contains(t, recoveredC, "__reify_cxa_throw")
	require.Contains(t, recoveredC, "__reify_cxa_rethrow")

	got := compileAndRunWithASan(t, recoveredC, `
int main(void) {
    uint64_t r = reify_outer_catch();
    printf("ret=%llu\n", (unsigned long long)r);
    return 0;
}
`, "-O1")
	require.Equal(t, "~B\n~A\nmid=77\nouter\nret=99", got)

	// Part B: Missing .eh_frame LSDA must emit an explicit structured diagnostic.
	var noEHCode bytes.Buffer
	emitCall(&noEHCode, 0x401000, 0x401020)
	noEHCode.WriteByte(0xc3)
	noEHText := make([]byte, 0x30)
	copy(noEHText[0:], noEHCode.Bytes())
	noEHText[0x20] = 0xc3
	artNoEH := buildSyntheticAMD64Artifact(
		t,
		[]synthSection{{name: ".text", vaddr: 0x401000, exec: true, data: noEHText}},
		[]symbol.Symbol{
			{Name: "orphan_handler", Address: 0x401000, Size: uint64(noEHCode.Len()), Kind: symbol.SymbolFunction},
			{Name: "__cxa_begin_catch", Address: 0x401020, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
		},
	)
	_, diags := recoverAllFunctionsC(t, artNoEH)
	foundDiag := false
	for _, d := range diags {
		if d.Code == "eh-table-unrecoverable" {
			foundDiag = true
			break
		}
	}
	require.True(t, foundDiag, "expected eh-table-unrecoverable diagnostic, got: %+v", diags)
}

func TestG20ContiguousStackStoreCoalescingAndConstBranchSimplification(t *testing.T) {
	// Function:
	//   - Zeroes 16 stack bytes [rbp-0x20 .. rbp-0x11] via 4 x mov dword [rbp-off], 0
	//   - Writes "HelloReify!\0" (12 bytes) byte-by-byte at [rbp-0x10 .. rbp-0x05]
	//   - Evaluates opaque constant branch: eax = (edi * (edi + 1)) & 1; if (eax != 0) return 999;
	//   - Calls puts(&buf) and returns sum of first 2 bytes ('H' + 'e' = 173).
	const (
		addrFn   = uint64(0x401000)
		addrPuts = uint64(0x401100)
	)
	var fn bytes.Buffer
	fn.Write([]byte{
		0x55,             // push rbp
		0x48, 0x89, 0xe5, // mov rbp, rsp
		0x48, 0x83, 0xec, 0x30, // sub rsp, 0x30
	})
	// 4 contiguous zero dword stores at [rbp-0x20], [rbp-0x1c], [rbp-0x18], [rbp-0x14]:
	for _, disp := range []byte{0xe0, 0xe4, 0xe8, 0xec} {
		fn.Write([]byte{0xc7, 0x45, disp, 0x00, 0x00, 0x00, 0x00})
	}
	// 12 contiguous byte stores "HelloReify!\0" at [rbp-0x10 .. rbp-0x05]:
	msg := "HelloReify!\x00"
	for i := 0; i < len(msg); i++ {
		disp := byte(0xf0 + i)
		fn.Write([]byte{0xc6, 0x45, disp, msg[i]})
	}
	// Opaque always-false predicate: ((edi * (edi + 1)) & 1) != 0 -> return 999
	fn.Write([]byte{
		0x8d, 0x47, 0x01, // lea eax, [rdi+1]
		0x0f, 0xaf, 0xc7, // imul eax, edi
		0x83, 0xe0, 0x01, // and eax, 1
		0x85, 0xc0, // test eax, eax
		0x74, 0x07, // jz +7 (skip dead branch)
		0xb8, 0xe7, 0x03, 0x00, 0x00, // mov eax, 999
		0xc9, // leave
		0xc3, // ret
	})
	// Live path: puts(rbp-0x10); return buf[0] + buf[1] + zero[0]
	fn.Write([]byte{0x48, 0x8d, 0x7d, 0xf0}) // lea rdi, [rbp-0x10]
	pc := addrFn + uint64(fn.Len())
	fn.WriteByte(0xe8)
	_ = binary.Write(&fn, binary.LittleEndian, int32(addrPuts-(pc+5)))
	fn.Write([]byte{
		0x0f, 0xb6, 0x45, 0xf0, // movzx eax, byte [rbp-0x10] ('H' = 72)
		0x0f, 0xb6, 0x55, 0xf1, // movzx edx, byte [rbp-0x0f] ('e' = 101)
		0x01, 0xd0, // add eax, edx
		0x03, 0x45, 0xe0, // add eax, dword [rbp-0x20] (0)
		0xc9, // leave
		0xc3, // ret
	})

	text := make([]byte, 0x120)
	copy(text[0:], fn.Bytes())
	text[0x100] = 0xc3

	art := buildSyntheticAMD64Artifact(
		t,
		[]synthSection{{name: ".text", vaddr: addrFn, exec: true, data: text}},
		[]symbol.Symbol{
			{Name: "g20_demo", Address: addrFn, Size: uint64(fn.Len()), Kind: symbol.SymbolFunction},
			{Name: "puts", Address: addrPuts, Size: 1, Kind: symbol.SymbolFunction, Imported: true},
		},
	)

	recoveredC := recoverFunctionC(t, art, "g20_demo")
	// Verify readability improvements:
	require.Contains(t, recoveredC, "memset(", "contiguous zero stack writes should coalesce into memset:\n%s", recoveredC)
	require.Contains(t, recoveredC, `memcpy(`, "contiguous string stack writes should coalesce into memcpy:\n%s", recoveredC)
	require.Contains(t, recoveredC, `HelloReify!`, "coalesced string bytes should be readable:\n%s", recoveredC)
	require.NotContains(t, recoveredC, "if (", "provably constant opaque predicate branch should be simplified away:\n%s", recoveredC)
	require.NotContains(t, recoveredC, "0x3e7", "dead branch returning 999 should be eliminated:\n%s", recoveredC)

	got := compileAndRunWithASan(t, recoveredC, `
int main(void) {
    uint64_t r = reify_g20_demo(12345);
    printf("sum=%llu\n", (unsigned long long)r);
    return 0;
}
`, "-O1")
	require.Equal(t, "HelloReify!\nsum=173", got)
}
