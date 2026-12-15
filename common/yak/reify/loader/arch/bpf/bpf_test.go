package bpf_test

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
	elfloader "github.com/yaklang/yaklang/common/yak/reify/loader/fileformat/elf"
)

func bpfInsn(op, dst, src byte, off int16, imm int32) []byte {
	var b [8]byte
	b[0] = op
	b[1] = (src << 4) | (dst & 0xf)
	binary.LittleEndian.PutUint16(b[2:4], uint16(off))
	binary.LittleEndian.PutUint32(b[4:8], uint32(imm))
	return b[:]
}

func bpfLDDW(dst byte, imm64 uint64) []byte {
	var b [16]byte
	b[0] = 0x18
	b[1] = dst & 0xf
	binary.LittleEndian.PutUint32(b[4:8], uint32(imm64))
	binary.LittleEndian.PutUint32(b[12:16], uint32(imm64>>32))
	return b[:]
}

// buildMinimalBPFELF constructs a valid 64-bit little-endian ELF64 image with
// .text, .symtab, .strtab, .shstrtab, and optional .rel.text relocations.
func buildMinimalBPFELF(machine elf.Machine, etype elf.Type, code []byte, funcName string, relocOff uint64, relocType uint32) []byte {
	// Section table:
	// 0: NULL
	// 1: .text (PROGBITS, ALLOC|EXECINSTR)
	// 2: .symtab (SYMTAB)
	// 3: .strtab (STRTAB)
	// 4: .shstrtab (STRTAB)
	// 5: .rel.text (REL, optional)
	shstrtab := []byte("\x00.text\x00.symtab\x00.strtab\x00.shstrtab\x00.rel.text\x00")
	strtab := append([]byte{0}, []byte(funcName)...)
	strtab = append(strtab, 0)
	extNameOff := uint32(len(strtab))
	strtab = append(strtab, []byte("ext_map")...)
	strtab = append(strtab, 0)

	// 3 Elf64_Sym entries (24 bytes each): [0]=NULL, [1]=funcName, [2]=ext_map (UNDEF)
	symtab := make([]byte, 24*3)
	// [1] funcName: GLOBAL FUNC in section 1, value = 0 (ET_REL) or 0x1000 (ET_DYN)
	textVA := uint64(0)
	entry := uint64(0)
	if etype == elf.ET_DYN {
		textVA = 0x1000
		entry = 0x1000
	}
	binary.LittleEndian.PutUint32(symtab[24+0:], 1)                  // st_name
	symtab[24+4] = byte(elf.ST_INFO(elf.STB_GLOBAL, elf.STT_FUNC))   // st_info
	binary.LittleEndian.PutUint16(symtab[24+6:], 1)                  // st_shndx (.text)
	binary.LittleEndian.PutUint64(symtab[24+8:], textVA)             // st_value
	binary.LittleEndian.PutUint64(symtab[24+16:], uint64(len(code))) // st_size
	// [2] ext_map: GLOBAL NOTYPE UNDEF
	binary.LittleEndian.PutUint32(symtab[48+0:], extNameOff)
	symtab[48+4] = byte(elf.ST_INFO(elf.STB_GLOBAL, elf.STT_NOTYPE))

	var relSec []byte
	if relocType != 0 {
		relSec = make([]byte, 16)
		binary.LittleEndian.PutUint64(relSec[0:8], relocOff)
		binary.LittleEndian.PutUint64(relSec[8:16], elf.R_INFO(2, relocType))
	}

	numSecs := uint16(5)
	if len(relSec) > 0 {
		numSecs = 6
	}

	var buf bytes.Buffer
	// Reserve 64-byte ELF64 header
	buf.Write(make([]byte, 64))

	pad8 := func() {
		for buf.Len()%8 != 0 {
			buf.WriteByte(0)
		}
	}

	textOff := uint64(buf.Len())
	buf.Write(code)
	pad8()

	symOff := uint64(buf.Len())
	buf.Write(symtab)
	pad8()

	strOff := uint64(buf.Len())
	buf.Write(strtab)
	pad8()

	shstrOff := uint64(buf.Len())
	buf.Write(shstrtab)
	pad8()

	relOff := uint64(buf.Len())
	if len(relSec) > 0 {
		buf.Write(relSec)
		pad8()
	}

	shOff := uint64(buf.Len())
	writeShdr := func(name uint32, typ elf.SectionType, flags elf.SectionFlag, addr, off, size uint64, link, info uint32, entsize uint64) {
		var h [64]byte
		binary.LittleEndian.PutUint32(h[0:4], name)
		binary.LittleEndian.PutUint32(h[4:8], uint32(typ))
		binary.LittleEndian.PutUint64(h[8:16], uint64(flags))
		binary.LittleEndian.PutUint64(h[16:24], addr)
		binary.LittleEndian.PutUint64(h[24:32], off)
		binary.LittleEndian.PutUint64(h[32:40], size)
		binary.LittleEndian.PutUint32(h[40:44], link)
		binary.LittleEndian.PutUint32(h[44:48], info)
		binary.LittleEndian.PutUint64(h[48:56], 8)
		binary.LittleEndian.PutUint64(h[56:64], entsize)
		buf.Write(h[:])
	}
	// 0: NULL
	writeShdr(0, elf.SHT_NULL, 0, 0, 0, 0, 0, 0, 0)
	// 1: .text
	writeShdr(1, elf.SHT_PROGBITS, elf.SHF_ALLOC|elf.SHF_EXECINSTR, textVA, textOff, uint64(len(code)), 0, 0, 0)
	// 2: .symtab
	writeShdr(7, elf.SHT_SYMTAB, 0, 0, symOff, uint64(len(symtab)), 3, 1, 24)
	// 3: .strtab
	writeShdr(15, elf.SHT_STRTAB, 0, 0, strOff, uint64(len(strtab)), 0, 0, 0)
	// 4: .shstrtab
	writeShdr(23, elf.SHT_STRTAB, 0, 0, shstrOff, uint64(len(shstrtab)), 0, 0, 0)
	// 5: .rel.text
	if len(relSec) > 0 {
		writeShdr(33, elf.SHT_REL, 0, 0, relOff, uint64(len(relSec)), 2, 1, 16)
	}

	out := buf.Bytes()
	copy(out[0:4], []byte{0x7f, 'E', 'L', 'F'})
	out[4] = byte(elf.ELFCLASS64)
	out[5] = byte(elf.ELFDATA2LSB)
	out[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(out[16:18], uint16(etype))
	binary.LittleEndian.PutUint16(out[18:20], uint16(machine))
	binary.LittleEndian.PutUint32(out[20:24], 1)
	binary.LittleEndian.PutUint64(out[24:32], entry)
	binary.LittleEndian.PutUint64(out[40:48], shOff)
	binary.LittleEndian.PutUint16(out[52:54], 64)
	binary.LittleEndian.PutUint16(out[58:60], 64)
	binary.LittleEndian.PutUint16(out[60:62], numSecs)
	binary.LittleEndian.PutUint16(out[62:64], 4)
	return out
}

func TestEBPFAndSBPFDialectSeparationAndEndToEndCExecution(t *testing.T) {
	// Build a real RFC 9669 eBPF function `bpf_compute(r1, r2)`:
	//   *(u64*)(r10 - 8) = r1          ; stxdw [r10-8], r1
	//   r3 = *(u64*)(r10 - 8)          ; ldxdw r3, [r10-8]
	//   r4 = 0x0000000100000005ULL     ; lddw r4, 0x100000005
	//   r3 += r4                       ; add64 r3, r4
	//   if r2 == 0 goto Lzero (+2)     ; jeq r2, 0, +2
	//   r3 /= r2                       ; div64 r3, r2 (unsigned)
	//   ja +1                          ; ja +1
	// Lzero:
	//   r3 /= r2                       ; div64 by 0 -> RFC 9669 yields 0!
	// Ldone:
	//   r0 = r3                        ; mov64 r0, r3
	//   r0 += 10                       ; add64 r0, 10
	//   exit
	var ebpfCode bytes.Buffer
	ebpfCode.Write(bpfInsn(0x7b, 10, 1, -8, 0)) // stxdw [r10-8], r1
	ebpfCode.Write(bpfInsn(0x79, 3, 10, -8, 0)) // ldxdw r3, [r10-8]
	ebpfCode.Write(bpfLDDW(4, 0x0000000100000005))
	ebpfCode.Write(bpfInsn(0x0f, 3, 4, 0, 0)) // add64 r3, r4
	ebpfCode.Write(bpfInsn(0x15, 2, 0, 2, 0)) // jeq r2, 0, +2 -> Lzero
	ebpfCode.Write(bpfInsn(0x3f, 3, 2, 0, 0)) // div64 r3, r2
	ebpfCode.Write(bpfInsn(0x05, 0, 0, 1, 0)) // ja +1 -> Ldone
	// Lzero:
	ebpfCode.Write(bpfInsn(0x3f, 3, 2, 0, 0)) // div64 r3, 0 -> 0 in RFC 9669!
	// Ldone:
	ebpfCode.Write(bpfInsn(0xbf, 0, 3, 0, 0))  // mov64 r0, r3
	ebpfCode.Write(bpfInsn(0x07, 0, 0, 0, 10)) // add64 r0, 10
	ebpfCode.Write(bpfInsn(0x95, 0, 0, 0, 0))  // exit

	ebpfBytes := buildMinimalBPFELF(elf.Machine(247), elf.ET_REL, ebpfCode.Bytes(), "bpf_compute", 16, 1) // R_BPF_64_64

	// Build a Solana sBPF function `entrypoint(r1, r2)` with EM_SBPF=263, ET_DYN,
	// featuring sBPF-only CALLX (0x8d) and Solana Murmur3 syscall hash 0x207559bd.
	var sbpfCode bytes.Buffer
	sbpfCode.Write(bpfInsn(0xbf, 6, 1, 0, 0))          // mov64 r6, r1
	sbpfCode.Write(bpfInsn(0x85, 0, 0, 0, 0x207559bd)) // call sol_syscall_0x207559bd
	sbpfCode.Write(bpfInsn(0x8d, 2, 0, 0, 0))          // callx r2 (sBPF-only!)
	sbpfCode.Write(bpfInsn(0x0f, 0, 6, 0, 0))          // add64 r0, r6
	sbpfCode.Write(bpfInsn(0x95, 0, 0, 0, 0))          // exit

	sbpfBytes := buildMinimalBPFELF(elf.Machine(263), elf.ET_DYN, sbpfCode.Bytes(), "entrypoint", 0, 0)
	sbpfLegacyBytes := buildMinimalBPFELF(elf.Machine(247), elf.ET_DYN, sbpfCode.Bytes(), "entrypoint", 0, 0)

	dir := t.TempDir()
	ebpfPath := filepath.Join(dir, "prog.bpf.o")
	sbpfPath := filepath.Join(dir, "prog.sbpf.so")
	sbpfLegacyPath := filepath.Join(dir, "prog_v1.sbpf.so")
	for p, data := range map[string][]byte{
		ebpfPath:       ebpfBytes,
		sbpfPath:       sbpfBytes,
		sbpfLegacyPath: sbpfLegacyBytes,
	} {
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()

	// 1. Verify eBPF tagging, relocations, disassembly, and pseudo-C lifting.
	eRes, err := reify.Lift(ctx, ebpfPath, reify.WithMode(reify.ModeAll), reify.WithFunction("bpf_compute"))
	if err != nil {
		t.Fatalf("eBPF lift failed: %v", err)
	}
	defer eRes.Close()
	if eRes.Artifact.Target.Architecture != core.ArchBPF || eRes.Artifact.Target.ABI != "ebpf" {
		t.Fatalf("eBPF target=%+v, want arch=bpf abi=ebpf", eRes.Artifact.Target)
	}
	if len(eRes.Artifact.Image.Relocations) != 1 || eRes.Artifact.Image.Relocations[0].Type != "R_BPF_64_64" {
		t.Fatalf("eBPF relocations=%+v, want R_BPF_64_64", eRes.Artifact.Image.Relocations)
	}
	if !strings.Contains(eRes.Assembly, "lddw r4, 0x100000005") {
		t.Fatalf("eBPF asm missing lddw:\n%s", eRes.Assembly)
	}
	if !strings.Contains(eRes.Source, "bpf_compute(") {
		t.Fatalf("eBPF C source missing bpf_compute:\n%s", eRes.Source)
	}

	// 2. Verify sBPF (both EM_SBPF=263 and legacy EM_BPF+ET_DYN) is tagged as
	//    arch=sbpf abi=sbpf and lifts CALLX + sol_syscall_0x207559bd cleanly.
	for _, p := range []string{sbpfPath, sbpfLegacyPath} {
		sRes, err := reify.Lift(ctx, p, reify.WithMode(reify.ModeAll), reify.WithFunction("entrypoint"))
		if err != nil {
			t.Fatalf("sBPF lift %s failed: %v", p, err)
		}
		if sRes.Artifact.Target.Architecture != core.ArchSBPF || sRes.Artifact.Target.ABI != "sbpf" {
			t.Fatalf("sBPF target=%+v, want arch=sbpf abi=sbpf", sRes.Artifact.Target)
		}
		if !strings.Contains(sRes.Assembly, "callx r2") || !strings.Contains(sRes.Assembly, "sol_syscall_0x207559bd") {
			t.Fatalf("sBPF asm missing callx or syscall:\n%s", sRes.Assembly)
		}
		if !strings.Contains(sRes.Source, "sol_syscall_0x207559bd") {
			t.Fatalf("sBPF C source missing sol_syscall_0x207559bd:\n%s", sRes.Source)
		}
		sRes.Close()
	}

	// 3. Verify strict dialect isolation: eBPF MUST reject sBPF callx (0x8d) with
	//    diagnostic ebpf-unsupported-callx rather than silently applying sBPF semantics!
	badEBPF := buildMinimalBPFELF(elf.Machine(247), elf.ET_REL, sbpfCode.Bytes(), "bad_ebpf", 0, 0)
	badPath := filepath.Join(dir, "bad_ebpf.o")
	if err := os.WriteFile(badPath, badEBPF, 0o600); err != nil {
		t.Fatal(err)
	}
	badRes, err := reify.Lift(ctx, badPath, reify.WithMode(reify.ModeLowIR), reify.WithFunction("bad_ebpf"))
	if err != nil {
		t.Fatalf("bad eBPF lift failed: %v", err)
	}
	defer badRes.Close()
	sawCallxDiag := false
	for _, d := range badRes.Diagnostics {
		if d.Code == "ebpf-unsupported-callx" {
			sawCallxDiag = true
		}
	}
	if !sawCallxDiag {
		t.Fatalf("expected ebpf-unsupported-callx diagnostic when eBPF encounters sBPF callx, got %+v", badRes.Diagnostics)
	}

	// 4. L2 Semantic Equivalence: compile the lifted eBPF pseudo-C with Clang
	//    (if available) and verify exact outputs against RFC 9669 semantics,
	//    including wide 64-bit immediate, stack round-trip, and div-by-zero == 0!
	cc, err := exec.LookPath("clang")
	if err != nil {
		cc, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Log("no C compiler found; skipping L2 execution check")
		return
	}
	driver := eRes.Source + `
#include <stdio.h>
int main(void) {
    uint64_t a = reify_bpf_compute(15ULL, 5ULL); // (15 + 0x100000005) / 5 + 10 = 858993463 + 10 = 858993473
    uint64_t b = reify_bpf_compute(15ULL, 0ULL); // div by 0 -> 0 + 10 = 10 (RFC 9669)
    printf("%llu %llu\n", (unsigned long long)a, (unsigned long long)b);
    return 0;
}
`
	cPath := filepath.Join(dir, "bpf_eval.c")
	exePath := filepath.Join(dir, "bpf_eval")
	if runtime.GOOS == "windows" {
		exePath += ".exe"
	}
	if err := os.WriteFile(cPath, []byte(driver), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-O1", "-Wno-everything", cPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile eBPF pseudo-C failed: %v\n%s\nSource:\n%s", err, string(out), eRes.Source)
	}
	runOut, err := exec.Command(exePath).CombinedOutput()
	if err != nil {
		t.Fatalf("run eBPF pseudo-C failed: %v\n%s", err, string(runOut))
	}
	got := strings.TrimSpace(string(runOut))
	want := "858993473 10"
	if got != want {
		t.Fatalf("eBPF L2 output=%q, want %q\nSource:\n%s", got, want, eRes.Source)
	}
}

func TestP1P2ELFMachineRecognition(t *testing.T) {
	cases := []struct {
		machine elf.Machine
		bits    int
		want    core.Architecture
	}{
		{elf.Machine(94), 32, core.ArchXtensa},
		{elf.Machine(44), 32, core.ArchTriCore},
		{elf.Machine(0x9916), 64, core.ArchSW64},
		{elf.Machine(252), 32, core.ArchCSKY},
		{elf.Machine(87), 32, core.ArchV850},
		{elf.Machine(219), 32, core.ArchV850},
		{elf.Machine(195), 32, core.ArchARC},
		{elf.Machine(164), 32, core.ArchHexagon},
		{elf.Machine(140), 32, core.ArchTMS320C6x},
	}
	for _, tc := range cases {
		if got := elfloader.ELFArchitecture(tc.machine, tc.bits); got != tc.want {
			t.Errorf("machine %d (%d-bit): got %s, want %s", tc.machine, tc.bits, got, tc.want)
		}
	}
	// Verify default catalog registers bpf and sbpf parsers.
	if _, ok := loader.Default.Parser(core.ArchBPF); !ok {
		t.Fatal("default catalog missing bpf parser")
	}
	if _, ok := loader.Default.Parser(core.ArchSBPF); !ok {
		t.Fatal("default catalog missing sbpf parser")
	}
}
