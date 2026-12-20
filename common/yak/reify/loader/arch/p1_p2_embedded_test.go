package arch_test

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

var reifyFnRe = regexp.MustCompile(`(?m)^static\s+(?:uint32_t|uint64_t|int32_t|int64_t)\s+(reify_[A-Za-z0-9_]+)\(`)

func firstReifyFuncName(t *testing.T, src string) string {
	t.Helper()
	m := reifyFnRe.FindStringSubmatch(src)
	if len(m) < 2 {
		t.Fatalf("could not find emitted reify_* C function in:\n%s", src)
	}
	return m[1]
}

func compileAndRunC(t *testing.T, name, src string) string {
	t.Helper()
	cc, err := exec.LookPath("clang")
	if err != nil {
		cc, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Skip("no C compiler (clang/gcc) found; skipping L2 execution check")
	}
	dir := t.TempDir()
	cPath := filepath.Join(dir, name+".c")
	exePath := filepath.Join(dir, name)
	if runtime.GOOS == "windows" {
		exePath += ".exe"
	}
	if err := os.WriteFile(cPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-O1", "-Wno-everything", cPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile %s failed: %v\n%s\nSource:\n%s", name, err, string(out), src)
	}
	out, err := exec.Command(exePath).CombinedOutput()
	if err != nil {
		t.Fatalf("run %s failed: %v\n%s", name, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func makeIHex(base uint32, data []byte) string {
	var sb strings.Builder
	hi := uint16(base >> 16)
	if hi != 0 {
		rec := []byte{0x02, 0x00, 0x00, 0x04, byte(hi >> 8), byte(hi)}
		var sum byte
		for _, b := range rec {
			sum += b
		}
		fmt.Fprintf(&sb, ":%02X%02X%02X%02X%02X%02X%02X\n", rec[0], rec[1], rec[2], rec[3], rec[4], rec[5], byte(-sum))
	}
	off := uint16(base & 0xffff)
	for i := 0; i < len(data); i += 16 {
		end := i + 16
		if end > len(data) {
			end = len(data)
		}
		chunk := data[i:end]
		a := off + uint16(i)
		var sum byte
		sum += byte(len(chunk)) + byte(a>>8) + byte(a) + 0x00
		fmt.Fprintf(&sb, ":%02X%04X00", len(chunk), a)
		for _, b := range chunk {
			sum += b
			fmt.Fprintf(&sb, "%02X", b)
		}
		fmt.Fprintf(&sb, "%02X\n", byte(-sum))
	}
	sb.WriteString(":00000001FF\n")
	return sb.String()
}

func makeSRec(base uint32, data []byte) string {
	var sb strings.Builder
	sb.WriteString("S00600004844521B\n")
	for i := 0; i < len(data); i += 16 {
		end := i + 16
		if end > len(data) {
			end = len(data)
		}
		chunk := data[i:end]
		addr := base + uint32(i)
		bc := byte(len(chunk) + 5)
		sum := bc + byte(addr>>24) + byte(addr>>16) + byte(addr>>8) + byte(addr)
		fmt.Fprintf(&sb, "S3%02X%08X", bc, addr)
		for _, b := range chunk {
			sum += b
			fmt.Fprintf(&sb, "%02X", b)
		}
		fmt.Fprintf(&sb, "%02X\n", ^sum)
	}
	addr := base
	sum := byte(5) + byte(addr>>24) + byte(addr>>16) + byte(addr>>8) + byte(addr)
	fmt.Fprintf(&sb, "S705%08X%02X\n", addr, ^sum)
	return sb.String()
}

// buildMinimalELF64 constructs a valid 64-bit little-endian ELF (ET_EXEC or ET_REL) with
// optional .symtab (set strip=true for stripped pair) and optional .rela.text.
func buildMinimalELF64(machine elf.Machine, etype elf.Type, code []byte, baseVA uint64, funcName string, strip bool, relocOff uint64, relocType uint32) []byte {
	shstrtab := []byte("\x00.text\x00.symtab\x00.strtab\x00.shstrtab\x00.rela.text\x00")
	strtab := append([]byte{0}, []byte(funcName)...)
	strtab = append(strtab, 0)
	extOff := uint32(len(strtab))
	strtab = append(strtab, []byte("ext_helper")...)
	strtab = append(strtab, 0)

	textVA := baseVA
	entry := baseVA
	if etype == elf.ET_REL {
		textVA = 0
		entry = 0
	}

	symtab := make([]byte, 24*3)
	binary.LittleEndian.PutUint32(symtab[24+0:], 1)
	symtab[24+4] = byte(elf.ST_INFO(elf.STB_GLOBAL, elf.STT_FUNC))
	binary.LittleEndian.PutUint16(symtab[24+6:], 1)
	binary.LittleEndian.PutUint64(symtab[24+8:], textVA)
	binary.LittleEndian.PutUint64(symtab[24+16:], uint64(len(code)))

	binary.LittleEndian.PutUint32(symtab[48+0:], extOff)
	symtab[48+4] = byte(elf.ST_INFO(elf.STB_GLOBAL, elf.STT_NOTYPE))

	var relaSec []byte
	if !strip && relocType != 0 {
		relaSec = make([]byte, 24)
		binary.LittleEndian.PutUint64(relaSec[0:8], textVA+relocOff)
		binary.LittleEndian.PutUint64(relaSec[8:16], elf.R_INFO(2, relocType))
	}

	var buf bytes.Buffer
	buf.Write(make([]byte, 64))
	pad8 := func() {
		for buf.Len()%8 != 0 {
			buf.WriteByte(0)
		}
	}
	textOff := uint64(buf.Len())
	buf.Write(code)
	pad8()

	var symOff, strOff, relaOff uint64
	if !strip {
		symOff = uint64(buf.Len())
		buf.Write(symtab)
		pad8()
		strOff = uint64(buf.Len())
		buf.Write(strtab)
		pad8()
		if len(relaSec) > 0 {
			relaOff = uint64(buf.Len())
			buf.Write(relaSec)
			pad8()
		}
	}
	shstrOff := uint64(buf.Len())
	buf.Write(shstrtab)
	pad8()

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

	var numSecs, shstrIdx uint16
	writeShdr(0, elf.SHT_NULL, 0, 0, 0, 0, 0, 0, 0)
	writeShdr(1, elf.SHT_PROGBITS, elf.SHF_ALLOC|elf.SHF_EXECINSTR, textVA, textOff, uint64(len(code)), 0, 0, 0)
	if !strip {
		writeShdr(7, elf.SHT_SYMTAB, 0, 0, symOff, uint64(len(symtab)), 3, 1, 24)
		writeShdr(15, elf.SHT_STRTAB, 0, 0, strOff, uint64(len(strtab)), 0, 0, 0)
		writeShdr(23, elf.SHT_STRTAB, 0, 0, shstrOff, uint64(len(shstrtab)), 0, 0, 0)
		shstrIdx = 4
		numSecs = 5
		if len(relaSec) > 0 {
			writeShdr(33, elf.SHT_RELA, 0, 0, relaOff, uint64(len(relaSec)), 2, 1, 24)
			numSecs = 6
		}
	} else {
		writeShdr(23, elf.SHT_STRTAB, 0, 0, shstrOff, uint64(len(shstrtab)), 0, 0, 0)
		shstrIdx = 2
		numSecs = 3
	}

	raw := buf.Bytes()
	copy(raw[0:4], []byte{0x7f, 'E', 'L', 'F'})
	raw[4] = byte(elf.ELFCLASS64)
	raw[5] = byte(elf.ELFDATA2LSB)
	raw[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(raw[16:18], uint16(etype))
	binary.LittleEndian.PutUint16(raw[18:20], uint16(machine))
	binary.LittleEndian.PutUint32(raw[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint64(raw[24:32], entry)
	binary.LittleEndian.PutUint64(raw[40:48], shOff)
	binary.LittleEndian.PutUint16(raw[52:54], 64)
	binary.LittleEndian.PutUint16(raw[58:60], 64)
	binary.LittleEndian.PutUint16(raw[60:62], numSecs)
	binary.LittleEndian.PutUint16(raw[62:64], shstrIdx)
	return raw
}

// buildMinimalELF32 constructs a valid 32-bit ELF (ET_EXEC or ET_REL, LE or BE) with
// optional section flags, optional .symtab (strip=true omits it), and optional .rela.text.
func buildMinimalELF32(machine elf.Machine, etype elf.Type, bigEndian bool, textFlags elf.SectionFlag, code []byte, baseVA uint32, funcName string, strip bool, relocOff uint32, relocType uint32) []byte {
	var bo binary.ByteOrder = binary.LittleEndian
	dataEnc := byte(elf.ELFDATA2LSB)
	if bigEndian {
		bo = binary.BigEndian
		dataEnc = byte(elf.ELFDATA2MSB)
	}
	shstrtab := []byte("\x00.text\x00.symtab\x00.strtab\x00.shstrtab\x00.rela.text\x00")
	strtab := append([]byte{0}, []byte(funcName)...)
	strtab = append(strtab, 0)
	extOff := uint32(len(strtab))
	strtab = append(strtab, []byte("ext_helper")...)
	strtab = append(strtab, 0)

	textVA := baseVA
	entry := baseVA
	if etype == elf.ET_REL {
		textVA = 0
		entry = 0
	}

	symtab := make([]byte, 16*3)
	bo.PutUint32(symtab[16+0:], 1)
	bo.PutUint32(symtab[16+4:], textVA)
	bo.PutUint32(symtab[16+8:], uint32(len(code)))
	symtab[16+12] = byte(elf.ST_INFO(elf.STB_GLOBAL, elf.STT_FUNC))
	bo.PutUint16(symtab[16+14:], 1)

	bo.PutUint32(symtab[32+0:], extOff)
	symtab[32+12] = byte(elf.ST_INFO(elf.STB_GLOBAL, elf.STT_NOTYPE))

	var relaSec []byte
	if !strip && relocType != 0 {
		relaSec = make([]byte, 12)
		bo.PutUint32(relaSec[0:4], textVA+relocOff)
		bo.PutUint32(relaSec[4:8], elf.R_INFO32(2, relocType))
	}

	var buf bytes.Buffer
	buf.Write(make([]byte, 52))
	pad4 := func() {
		for buf.Len()%4 != 0 {
			buf.WriteByte(0)
		}
	}
	textOff := uint32(buf.Len())
	buf.Write(code)
	pad4()

	var symOff, strOff, relaOff uint32
	if !strip {
		symOff = uint32(buf.Len())
		buf.Write(symtab)
		pad4()
		strOff = uint32(buf.Len())
		buf.Write(strtab)
		pad4()
		if len(relaSec) > 0 {
			relaOff = uint32(buf.Len())
			buf.Write(relaSec)
			pad4()
		}
	}
	shstrOff := uint32(buf.Len())
	buf.Write(shstrtab)
	pad4()

	shOff := uint32(buf.Len())
	writeShdr := func(name uint32, typ elf.SectionType, flags elf.SectionFlag, addr, off, size uint32, link, info, entsize uint32) {
		var h [40]byte
		bo.PutUint32(h[0:4], name)
		bo.PutUint32(h[4:8], uint32(typ))
		bo.PutUint32(h[8:12], uint32(flags))
		bo.PutUint32(h[12:16], addr)
		bo.PutUint32(h[16:20], off)
		bo.PutUint32(h[20:24], size)
		bo.PutUint32(h[24:28], link)
		bo.PutUint32(h[28:32], info)
		bo.PutUint32(h[32:36], 4)
		bo.PutUint32(h[36:40], entsize)
		buf.Write(h[:])
	}

	var numSecs, shstrIdx uint16
	writeShdr(0, elf.SHT_NULL, 0, 0, 0, 0, 0, 0, 0)
	writeShdr(1, elf.SHT_PROGBITS, elf.SHF_ALLOC|elf.SHF_EXECINSTR|textFlags, textVA, textOff, uint32(len(code)), 0, 0, 0)
	if !strip {
		writeShdr(7, elf.SHT_SYMTAB, 0, 0, symOff, uint32(len(symtab)), 3, 1, 16)
		writeShdr(15, elf.SHT_STRTAB, 0, 0, strOff, uint32(len(strtab)), 0, 0, 0)
		writeShdr(23, elf.SHT_STRTAB, 0, 0, shstrOff, uint32(len(shstrtab)), 0, 0, 0)
		shstrIdx = 4
		numSecs = 5
		if len(relaSec) > 0 {
			writeShdr(33, elf.SHT_RELA, 0, 0, relaOff, uint32(len(relaSec)), 2, 1, 12)
			numSecs = 6
		}
	} else {
		writeShdr(23, elf.SHT_STRTAB, 0, 0, shstrOff, uint32(len(shstrtab)), 0, 0, 0)
		shstrIdx = 2
		numSecs = 3
	}

	raw := buf.Bytes()
	copy(raw[0:4], []byte{0x7f, 'E', 'L', 'F'})
	raw[4] = byte(elf.ELFCLASS32)
	raw[5] = dataEnc
	raw[6] = byte(elf.EV_CURRENT)
	bo.PutUint16(raw[16:18], uint16(etype))
	bo.PutUint16(raw[18:20], uint16(machine))
	bo.PutUint32(raw[20:24], uint32(elf.EV_CURRENT))
	bo.PutUint32(raw[24:28], entry)
	bo.PutUint32(raw[32:36], shOff)
	bo.PutUint16(raw[40:42], 52)
	bo.PutUint16(raw[46:48], 40)
	bo.PutUint16(raw[48:50], numSecs)
	bo.PutUint16(raw[50:52], shstrIdx)
	return raw
}

// ---------------------------------------------------------------------------
// P1: Xtensa (ESP8266/ESP32/S2/S3) — mixed 16/24-bit, register windows, l32r
// ---------------------------------------------------------------------------

func TestXtensaMixedLengthLiteralPoolAndL2(t *testing.T) {
	// Layout at 0x40000000:
	//   +0x00 (4B): literal pool word = 0x00001234 (4660)
	//   +0x04 (3B): entry a1, 32    -> op0=6, n=3, m=0, s=1, imm12=4 -> w = 0x004136
	//   +0x07 (3B): l32r a4, 0x40000000 -> base=(0x40000007+3)&^3=0x40000008, off=-8 => imm16=0xfffe, t=4, op0=1 -> w = 0xfffe41
	//   +0x0a (2B): add.n a2, a2, a3 -> op0=0xa, t=3, s=2, r=2 -> {0x3a, 0x22}
	//   +0x0c (2B): add.n a2, a2, a4 -> op0=0xa, t=4, s=2, r=2 -> {0x4a, 0x22}
	//   +0x0e (2B): addi.n a2, a2, 5 -> op0=0xb, t=5, s=2, r=2 -> {0x5b, 0x22}
	//   +0x10 (2B): retw.n           -> op0=0xd, t=1, s=0, r=15 -> {0x1d, 0xf0}
	var img bytes.Buffer
	_ = binary.Write(&img, binary.LittleEndian, uint32(0x00001234))
	img.Write([]byte{0x36, 0x41, 0x00}) // entry a1, 32
	img.Write([]byte{0x41, 0xfe, 0xff}) // l32r a4, 0x40000000
	img.Write([]byte{0x3a, 0x22})       // add.n a2, a2, a3
	img.Write([]byte{0x4a, 0x22})       // add.n a2, a2, a4
	img.Write([]byte{0x5b, 0x22})       // addi.n a2, a2, 5
	img.Write([]byte{0x1d, 0xf0})       // retw.n

	dir := t.TempDir()
	binPath := filepath.Join(dir, "esp32_lit.bin")
	if err := os.WriteFile(binPath, img.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	res, err := reify.Lift(ctx, binPath,
		reify.WithFormat("raw"),
		reify.WithArch("esp32"),
		reify.WithBaseAddr(0x40000000),
		reify.WithFunction("0x40000004"),
		reify.WithMode(reify.ModeAll),
	)
	if err != nil {
		t.Fatalf("xtensa lift failed: %v", err)
	}
	defer res.Close()

	if res.Artifact.Target.Architecture != core.ArchXtensa {
		t.Fatalf("got arch %s, want xtensa", res.Artifact.Target.Architecture)
	}
	for _, wantAsm := range []string{"entry a1, 32", "l32r a4, 0x40000000", "add.n a2, a2, a3", "addi.n a2, a2, 5", "retw.n"} {
		if !strings.Contains(res.Assembly, wantAsm) {
			t.Fatalf("xtensa asm missing %q:\n%s", wantAsm, res.Assembly)
		}
	}

	fnName := firstReifyFuncName(t, res.Source)
	driver := res.Source + fmt.Sprintf(`
#include <stdio.h>
int main(void) {
    uint32_t v = %s(10u, 20u); // 10 + 20 + 0x1234 (4660) + 5 = 4695
    printf("%%u\n", v);
    return 0;
}
`, fnName)
	if got := compileAndRunC(t, "xtensa_l2", driver); got != "4695" {
		t.Fatalf("xtensa L2 output=%q, want 4695\nSource:\n%s", got, res.Source)
	}
}

// ---------------------------------------------------------------------------
// P1: TriCore (TC1.6 / TC1.8) — data/address registers & mixed 16/32-bit
// ---------------------------------------------------------------------------

func TestTriCoreDataAddressSplitAndL2(t *testing.T) {
	// Function at 0x80000000:
	//   +0x00 (2B): sub.a a10, 16       -> {0x20, 0x10}
	//   +0x02 (2B): mov d2, d4          -> op1=0x02, lo=2, hi=4 -> {0x02, 0x42}
	//   +0x04 (2B): add d2, d5          -> op1=0x42, lo=2, hi=5 -> {0x42, 0x52}
	//   +0x06 (4B): jeq d4, d5, +6      -> op1=0x5f, s1=4, s2=5, disp15=3 (3*2=+6 -> +0x0c) -> w = 0x0003545f
	//   +0x0a (2B): add d2, 7           -> op1=0xc2, lo=2, hi=7 -> {0xc2, 0x72}
	//   +0x0c (2B): ret                 -> {0x00, 0x90}
	var code bytes.Buffer
	code.Write([]byte{0x20, 0x10})
	code.Write([]byte{0x02, 0x42})
	code.Write([]byte{0x42, 0x52})
	_ = binary.Write(&code, binary.LittleEndian, uint32(0x0003545f))
	code.Write([]byte{0xc2, 0x72})
	code.Write([]byte{0x00, 0x90})

	dir := t.TempDir()
	hexPath := filepath.Join(dir, "tc16_fn.hex")
	if err := os.WriteFile(hexPath, []byte(makeIHex(0x80000000, code.Bytes())), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := reify.Lift(context.Background(), hexPath,
		reify.WithArch("tc16"),
		reify.WithMode(reify.ModeAll),
	)
	if err != nil {
		t.Fatalf("tricore lift failed: %v", err)
	}
	defer res.Close()

	if res.Artifact.Target.Architecture != core.ArchTriCore {
		t.Fatalf("got arch %s, want tricore", res.Artifact.Target.Architecture)
	}
	for _, wantAsm := range []string{"sub.a a10, 16", "mov d2, d4", "jeq d4, d5, 0x8000000c", "ret"} {
		if !strings.Contains(res.Assembly, wantAsm) {
			t.Fatalf("tricore asm missing %q:\n%s", wantAsm, res.Assembly)
		}
	}

	fnName := firstReifyFuncName(t, res.Source)
	driver := res.Source + fmt.Sprintf(`
#include <stdio.h>
int main(void) {
    uint32_t a = %s(10u, 20u); // 10 != 20 -> 10+20+7 = 37
    uint32_t b = %s(10u, 10u); // 10 == 10 -> 10+10   = 20
    printf("%%u %%u\n", a, b);
    return 0;
}
`, fnName, fnName)
	if got := compileAndRunC(t, "tricore_l2", driver); got != "37 20" {
		t.Fatalf("tricore L2 output=%q, want '37 20'\nSource:\n%s", got, res.Source)
	}
}

// ---------------------------------------------------------------------------
// P1: Sunway sw_64 — ELF64 symbolic + stripped pair, relocations, L2
// ---------------------------------------------------------------------------

func TestSW64ELFSymbolicAndStrippedPairL2(t *testing.T) {
	encMem := func(op uint32, ra, rb int, disp16 int16) uint32 {
		return (op << 26) | (uint32(ra&31) << 21) | (uint32(rb&31) << 16) | uint32(uint16(disp16))
	}
	encALU := func(ra, rb int, fn uint32, rc int) uint32 {
		return (0x10 << 26) | (uint32(ra&31) << 21) | (uint32(rb&31) << 16) | ((fn & 0xff) << 5) | uint32(rc&31)
	}
	encBr := func(op uint32, ra int, disp21 int32) uint32 {
		return (op << 26) | (uint32(ra&31) << 21) | (uint32(disp21) & 0x1fffff)
	}

	// sw64_branch(r16, r17):
	//   +0x00: ldi   r30, -16(r30)
	//   +0x04: cmplt r16, r17, r1
	//   +0x08: bne   r1, +2 (to +0x14)
	//   +0x0c: addl  r16, r17, r0
	//   +0x10: br    r31, +1 (to +0x18)
	//   +0x14: subl  r17, r16, r0
	//   +0x18: ldi   r30, 16(r30)
	//   +0x1c: ret   r31, (r26)
	words := []uint32{
		encMem(0x38, 30, 30, -16),
		encALU(16, 17, 0x29, 1),
		encBr(0x31, 1, 2),
		encALU(16, 17, 0x08, 0),
		encBr(0x04, 31, 1),
		encALU(17, 16, 0x09, 0),
		encMem(0x38, 30, 30, 16),
		(0x02 << 26) | (31 << 21) | (26 << 16),
	}
	var code bytes.Buffer
	for _, w := range words {
		_ = binary.Write(&code, binary.LittleEndian, w)
	}

	dir := t.TempDir()
	relPath := filepath.Join(dir, "sw64_rel.o")
	symPath := filepath.Join(dir, "sw64_sym.elf")
	stripPath := filepath.Join(dir, "sw64_stripped.elf")
	if err := os.WriteFile(relPath, buildMinimalELF64(elf.Machine(0x9916), elf.ET_REL, code.Bytes(), 0x120000, "sw64_branch", false, 0x10, 7), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(symPath, buildMinimalELF64(elf.Machine(0x9916), elf.ET_EXEC, code.Bytes(), 0x120000, "sw64_branch", false, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stripPath, buildMinimalELF64(elf.Machine(0x9916), elf.ET_EXEC, code.Bytes(), 0x120000, "sw64_branch", true, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	relRes, err := reify.Lift(ctx, relPath, reify.WithMode(reify.ModeAll), reify.WithFunction("sw64_branch"))
	if err != nil {
		t.Fatalf("sw_64 ET_REL lift failed: %v", err)
	}
	defer relRes.Close()
	foundReloc := false
	for _, r := range relRes.Artifact.Image.Relocations {
		if r.Type == "R_SW_64_BRADDR" {
			foundReloc = true
		}
	}
	if !foundReloc {
		t.Fatalf("expected R_SW_64_BRADDR relocation, got %+v", relRes.Artifact.Image.Relocations)
	}

	symRes, err := reify.Lift(ctx, symPath, reify.WithMode(reify.ModeAll), reify.WithFunction("sw64_branch"))
	if err != nil {
		t.Fatalf("sw_64 symbolic lift failed: %v", err)
	}
	defer symRes.Close()
	if symRes.Artifact.Target.Architecture != core.ArchSW64 || symRes.Artifact.Target.Bits != 64 {
		t.Fatalf("sw_64 target=%+v", symRes.Artifact.Target)
	}

	stripRes, err := reify.Lift(ctx, stripPath, reify.WithMode(reify.ModeAll))
	if err != nil {
		t.Fatalf("sw_64 stripped lift failed: %v", err)
	}
	defer stripRes.Close()
	if len(stripRes.IR.Functions) != 1 || stripRes.IR.Functions[0].Address != 0x120000 {
		t.Fatalf("sw_64 stripped boundary mismatch: %+v", stripRes.IR.Functions)
	}

	driver := symRes.Source + `
#include <stdio.h>
int main(void) {
    uint64_t a = reify_sw64_branch(10ULL, 30ULL); // 10 < 30 -> 30 - 10 = 20
    uint64_t b = reify_sw64_branch(30ULL, 10ULL); // 30 >= 10 -> 30 + 10 = 40
    printf("%llu %llu\n", (unsigned long long)a, (unsigned long long)b);
    return 0;
}
`
	if got := compileAndRunC(t, "sw64_l2", driver); got != "20 40" {
		t.Fatalf("sw_64 L2 output=%q, want '20 40'\nSource:\n%s", got, symRes.Source)
	}
}

// ---------------------------------------------------------------------------
// P1: C-SKY V2 — ELF32 symbolic + stripped pair, relocations, L2
// ---------------------------------------------------------------------------

func TestCSKYELFSymbolicAndStrippedPairL2(t *testing.T) {
	// csky_branch(r0, r1) at 0x10000:
	//   +0x00 (2B): subi16 r14, 16   -> 0x1400 | (4<<2) = 0x1410
	//   +0x02 (2B): cmplt16 r0, r1   -> 0x6801 | (0<<6) | (1<<2) = 0x6805
	//   +0x04 (2B): bf16 +6 (+0x0a)  -> 0x0c00 | 3 = 0x0c03
	//   +0x06 (2B): addu16 r0, r1    -> 0x6000 | (0<<6) | (1<<2) = 0x6004
	//   +0x08 (2B): br16 +4 (+0x0c)  -> 0x0400 | 2 = 0x0402
	//   +0x0a (2B): subu16 r0, r1    -> 0x6002 | (0<<6) | (1<<2) = 0x6006
	//   +0x0c (2B): addi16 r14, 16   -> 0x1401 | (4<<2) = 0x1411
	//   +0x0e (2B): rts16            -> 0x783c
	halfs := []uint16{0x1410, 0x6805, 0x0c03, 0x6004, 0x0402, 0x6006, 0x1411, 0x783c}
	var code bytes.Buffer
	for _, h := range halfs {
		_ = binary.Write(&code, binary.LittleEndian, h)
	}

	dir := t.TempDir()
	relPath := filepath.Join(dir, "csky_rel.o")
	symPath := filepath.Join(dir, "csky_sym.elf")
	stripPath := filepath.Join(dir, "csky_stripped.elf")
	if err := os.WriteFile(relPath, buildMinimalELF32(elf.Machine(252), elf.ET_REL, false, 0, code.Bytes(), 0x10000, "csky_branch", false, 0x08, 26), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(symPath, buildMinimalELF32(elf.Machine(252), elf.ET_EXEC, false, 0, code.Bytes(), 0x10000, "csky_branch", false, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stripPath, buildMinimalELF32(elf.Machine(252), elf.ET_EXEC, false, 0, code.Bytes(), 0x10000, "csky_branch", true, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	relRes, err := reify.Lift(ctx, relPath, reify.WithMode(reify.ModeAll), reify.WithFunction("csky_branch"))
	if err != nil {
		t.Fatalf("csky ET_REL lift failed: %v", err)
	}
	defer relRes.Close()
	foundReloc := false
	for _, r := range relRes.Artifact.Image.Relocations {
		if r.Type == "R_CKCORE_PCREL_JSR_IMM26BY2" {
			foundReloc = true
		}
	}
	if !foundReloc {
		t.Fatalf("expected R_CKCORE_PCREL_JSR_IMM26BY2 relocation, got %+v", relRes.Artifact.Image.Relocations)
	}

	symRes, err := reify.Lift(ctx, symPath, reify.WithMode(reify.ModeAll), reify.WithFunction("csky_branch"))
	if err != nil {
		t.Fatalf("csky symbolic lift failed: %v", err)
	}
	defer symRes.Close()
	if symRes.Artifact.Target.Architecture != core.ArchCSKY {
		t.Fatalf("csky target=%+v", symRes.Artifact.Target)
	}

	stripRes, err := reify.Lift(ctx, stripPath, reify.WithMode(reify.ModeAll))
	if err != nil {
		t.Fatalf("csky stripped lift failed: %v", err)
	}
	defer stripRes.Close()
	if len(stripRes.IR.Functions) != 1 || stripRes.IR.Functions[0].Address != 0x10000 {
		t.Fatalf("csky stripped boundary mismatch: %+v", stripRes.IR.Functions)
	}

	driver := symRes.Source + `
#include <stdio.h>
int main(void) {
    uint32_t a = reify_csky_branch(5u, 12u); // 5 < 12 -> 5 + 12 = 17
    uint32_t b = reify_csky_branch(12u, 5u); // 12 >= 5 -> 12 - 5 = 7
    printf("%u %u\n", a, b);
    return 0;
}
`
	if got := compileAndRunC(t, "csky_l2", driver); got != "17 7" {
		t.Fatalf("csky L2 output=%q, want '17 7'\nSource:\n%s", got, symRes.Source)
	}
}

// ---------------------------------------------------------------------------
// P2: V850/RH850, ARCv2, PowerPC VLE — firmware + variable length + L2
// ---------------------------------------------------------------------------

func TestP2EmbeddedFirmwareAndL2(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	t.Run("V850_RH850_16_32_48bit", func(t *testing.T) {
		// r6, r7 args -> r10 return, jmp [r31]:
		//   +0x00 (2B): mov r6, r10        -> op6=0x00, r1=6, r2=10 -> (10<<11)|6 = 0x5006
		//   +0x02 (2B): add r7, r10        -> op6=0x0e, r1=7, r2=10 -> (10<<11)|(0x0e<<5)|7 = 0x51c7
		//   +0x04 (6B): mov 0x1000, r11    -> h0=0x0620|11=0x062b, imm32=0x00001000
		//   +0x0a (2B): add r11, r10       -> (10<<11)|(0x0e<<5)|11 = 0x51cb
		//   +0x0c (4B): addi 5, r10, r10   -> op6=0x30, r1=10, r2=10 -> h0=(10<<11)|(0x30<<5)|10=0x560a, h1=5
		//   +0x10 (2B): jmp [r31]          -> op6=0x03, r1=31, r2=0 -> (0x03<<5)|31 = 0x007f
		var code bytes.Buffer
		_ = binary.Write(&code, binary.LittleEndian, uint16(0x5006))
		_ = binary.Write(&code, binary.LittleEndian, uint16(0x51c7))
		_ = binary.Write(&code, binary.LittleEndian, uint16(0x062b))
		_ = binary.Write(&code, binary.LittleEndian, uint32(0x00001000))
		_ = binary.Write(&code, binary.LittleEndian, uint16(0x51cb))
		_ = binary.Write(&code, binary.LittleEndian, uint16(0x560a))
		_ = binary.Write(&code, binary.LittleEndian, uint16(5))
		_ = binary.Write(&code, binary.LittleEndian, uint16(0x007f))

		path := filepath.Join(dir, "rh850.hex")
		if err := os.WriteFile(path, []byte(makeIHex(0x1000, code.Bytes())), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := reify.Lift(ctx, path,
			reify.WithArch("rh850"),
			reify.WithMode(reify.ModeAll),
		)
		if err != nil {
			t.Fatalf("v850 lift failed: %v", err)
		}
		defer res.Close()
		if !strings.Contains(res.Assembly, "mov 0x1000, r11") || !strings.Contains(res.Assembly, "addi 5, r10, r10") {
			t.Fatalf("v850 asm unexpected:\n%s", res.Assembly)
		}
		fnName := firstReifyFuncName(t, res.Source)
		driver := res.Source + fmt.Sprintf(`
#include <stdio.h>
int main(void) {
    printf("%%u\n", %s(10u, 20u)); // 10 + 20 + 0x1000 (4096) + 5 = 4131
    return 0;
}
`, fnName)
		if got := compileAndRunC(t, "v850_l2", driver); got != "4131" {
			t.Fatalf("v850 L2 output=%q, want 4131\nSource:\n%s", got, res.Source)
		}
	})

	t.Run("ARCv2_16_32_64bit_LIMM", func(t *testing.T) {
		// r0, r1 args -> r0 return, j_s [blink]:
		//   +0x00 (2B): sub_s r28, r28, 16 -> major=0x18, b=1 (r1), sub=5, u7=4 -> (0x18<<11)|(1<<8)|(5<<5)|4 = 0xc1a4
		//   +0x02 (2B): add_s r0, r0, r1   -> major=0x0c, b=0, c=1, sub=0, a=0 -> (0x0c<<11)|(1<<5) = 0x6020
		//   +0x04 (8B): mov r2, 0x00010000 (32-bit op + 32-bit LIMM):
		//       major=0x04, p=0, sub=0x0a, b=2, c=62 (0x3e), a=0
		//       w = (0x04<<27)|(2<<24)|(0x0a<<16)|(62<<6) = 0x220a0f80
		//       middle-endian: h0=0x220a, h1=0x0f80; LIMM=0x00010000 -> lh0=0x0001, lh1=0x0000
		//   +0x0c (2B): add_s r0, r0, r2   -> (0x0c<<11)|(2<<5) = 0x6040
		//   +0x0e (2B): add_s r28, r28, 16 -> (0x18<<11)|(0<<8)|(5<<5)|4 = 0xc0a4
		//   +0x10 (2B): j_s [blink]        -> 0x7ee0
		var code bytes.Buffer
		for _, h := range []uint16{0xc1a4, 0x6020, 0x220a, 0x0f80, 0x0001, 0x0000, 0x6040, 0xc0a4, 0x7ee0} {
			_ = binary.Write(&code, binary.LittleEndian, h)
		}
		path := filepath.Join(dir, "arcv2.srec")
		if err := os.WriteFile(path, []byte(makeSRec(0x2000, code.Bytes())), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := reify.Lift(ctx, path,
			reify.WithArch("arcv2"),
			reify.WithMode(reify.ModeAll),
		)
		if err != nil {
			t.Fatalf("arcv2 lift failed: %v", err)
		}
		defer res.Close()
		if !strings.Contains(res.Assembly, "mov r2, 0x10000") || !strings.Contains(res.Assembly, "j_s [blink]") {
			t.Fatalf("arcv2 asm unexpected:\n%s", res.Assembly)
		}
		fnName := firstReifyFuncName(t, res.Source)
		driver := res.Source + fmt.Sprintf(`
#include <stdio.h>
int main(void) {
    printf("%%u\n", %s(11u, 22u)); // 11 + 22 + 65536 = 65569
    return 0;
}
`, fnName)
		if got := compileAndRunC(t, "arc_l2", driver); got != "65569" {
			t.Fatalf("arcv2 L2 output=%q, want 65569\nSource:\n%s", got, res.Source)
		}
	})

	t.Run("PowerPC_VLE_ELF_AutoDetect_And_L2", func(t *testing.T) {
		// PPC VLE (big-endian, r3/r4 args -> r3 return, se_blr):
		//   +0x00 (2B): se_add r3, r4     -> 0x0443
		//   +0x02 (4B): e_add16i r3, r3, 100 -> op6=7, rd=3, ra=3, si16=100 -> (7<<26)|(3<<21)|(3<<16)|100 = 0x1c630064
		//   +0x06 (2B): se_cmpi r3, 15    -> 0x2a00 | (15<<4) | 3 = 0x2af3
		//   +0x08 (2B): se_beq +4 (+0x0c) -> 0xe000 | (1<<10) | (2<<8) | 2 = 0xe602
		//   +0x0a (2B): se_addi r3, 1     -> 0x2000 | (0<<4) | 3 = 0x2003
		//   +0x0c (2B): se_blr            -> 0x0004
		var code bytes.Buffer
		_ = binary.Write(&code, binary.BigEndian, uint16(0x0443))
		_ = binary.Write(&code, binary.BigEndian, uint32(0x1c630064))
		_ = binary.Write(&code, binary.BigEndian, uint16(0x2af3))
		_ = binary.Write(&code, binary.BigEndian, uint16(0xe602))
		_ = binary.Write(&code, binary.BigEndian, uint16(0x2003))
		_ = binary.Write(&code, binary.BigEndian, uint16(0x0004))

		const shfPPCVLE = elf.SectionFlag(0x10000000)
		elfBytes := buildMinimalELF32(elf.EM_PPC, elf.ET_EXEC, true, shfPPCVLE, code.Bytes(), 0x4000, "vle_calc", false, 0, 0)
		path := filepath.Join(dir, "ppc_vle.elf")
		if err := os.WriteFile(path, elfBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := reify.Lift(ctx, path, reify.WithMode(reify.ModeAll), reify.WithFunction("vle_calc"))
		if err != nil {
			t.Fatalf("ppc vle lift failed: %v", err)
		}
		defer res.Close()
		if res.Artifact.Target.Architecture != core.ArchPPC || res.Artifact.Target.Mode != "vle" {
			t.Fatalf("expected ppc mode=vle, got %+v", res.Artifact.Target)
		}
		if !strings.Contains(res.Assembly, "e_add16i r3, r3, 100") || !strings.Contains(res.Assembly, "se_blr") {
			t.Fatalf("ppc vle asm unexpected:\n%s", res.Assembly)
		}
		driver := res.Source + `
#include <stdio.h>
int main(void) {
    printf("%u\n", reify_vle_calc(10u, 20u)); // 10 + 20 + 100 + 1 = 131
    return 0;
}
`
		if got := compileAndRunC(t, "ppcvle_l2", driver); got != "131" {
			t.Fatalf("ppc vle L2 output=%q, want 131\nSource:\n%s", got, res.Source)
		}
	})
}

// ---------------------------------------------------------------------------
// P2: Qualcomm Hexagon VLIW DSP — parallel commit, .new forwarding, loop0
// ---------------------------------------------------------------------------

func TestHexagonVLIWParallelSwapDotNewAndLoop0L2(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	withPP := func(w uint32, pp uint32) uint32 {
		return (w &^ (3 << 14)) | ((pp & 3) << 14)
	}
	hexTfr := func(rd, rs int, pp uint32) uint32 {
		return withPP((0x7<<28)|(uint32(rs&31)<<16)|uint32(rd&31), pp)
	}
	hexConst := func(rd int, imm16 int16, pp uint32) uint32 {
		u := uint32(uint16(imm16))
		return withPP((0x7<<28)|(0x8<<24)|(((u>>9)&0x7f)<<16)|((u&0x1ff)<<5)|uint32(rd&31), pp)
	}
	hexAdd := func(rd, rs, rt int, pp uint32) uint32 {
		return withPP((0xf<<28)|(0x3<<24)|(0x0<<21)|(uint32(rs&31)<<16)|(uint32(rt&31)<<8)|uint32(rd&31), pp)
	}
	hexSub := func(rd, lhs, rhs int, pp uint32) uint32 {
		// Qualcomm Hexagon A2_sub computes Rd = sub(Rt, Rs) = Rt - Rs.
		return withPP((0xf<<28)|(0x3<<24)|(0x1<<21)|(uint32(rhs&31)<<16)|(uint32(lhs&31)<<8)|uint32(rd&31), pp)
	}
	hexAddI := func(rd, rs int, imm16 int16, pp uint32) uint32 {
		u := uint32(uint16(imm16))
		return withPP((0xb<<28)|(((u>>9)&0x7f)<<21)|(uint32(rs&31)<<16)|((u&0x1ff)<<5)|uint32(rd&31), pp)
	}
	hexCmpGt := func(pd, rs, rt int, pp uint32) uint32 {
		return withPP((0xf<<28)|(0x2<<24)|(0x2<<21)|(uint32(rs&31)<<16)|(uint32(rt&31)<<8)|uint32(pd&3), pp)
	}
	hexNop := func(pp uint32) uint32 {
		return withPP(0x7f000000, pp)
	}
	hexLoop0Reg := func(rs int, relBytes int32, pp uint32) uint32 {
		off := uint32(relBytes>>2) & 0x7f
		return withPP((0x6<<28)|(0x0<<24)|(uint32(rs&31)<<16)|(off<<3), pp)
	}
	hexIfJump := func(pu int, neg, isNew bool, relBytes int32, pp uint32) uint32 {
		off := uint32(relBytes>>2) & 0x1fff
		var w uint32 = (0x5 << 28) | (0xc << 24) | (((off >> 8) & 0x1f) << 16) | (uint32(pu&3) << 8) | (off & 0xff)
		if neg {
			w |= 1 << 21
		}
		if isNew {
			w |= 1 << 11
		}
		return withPP(w, pp)
	}
	hexJumpr := func(rs int, pp uint32) uint32 {
		return withPP((0x5<<28)|(0x2<<24)|(uint32(rs&31)<<16), pp)
	}

	// Test 1: Parallel swap `{ r0 = r1; r1 = r0 }` MUST NOT clobber r0 before r1 reads it!
	var swapBuf bytes.Buffer
	for _, w := range []uint32{
		hexTfr(0, 1, 1), // slot 0: r0 = r1 (in packet)
		hexTfr(1, 0, 3), // slot 1: r1 = r0 (end of packet)
		hexSub(0, 0, 1, 1),
		hexJumpr(31, 3),
	} {
		_ = binary.Write(&swapBuf, binary.LittleEndian, w)
	}
	swapPath := filepath.Join(dir, "hex_swap.elf")
	if err := os.WriteFile(swapPath, buildMinimalELF32(elf.Machine(164), elf.ET_EXEC, false, 0, swapBuf.Bytes(), 0x8000, "hex_swap_diff", false, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	swapRes, err := reify.Lift(ctx, swapPath, reify.WithMode(reify.ModeAll), reify.WithFunction("hex_swap_diff"))
	if err != nil {
		t.Fatalf("hexagon swap lift failed: %v", err)
	}
	defer swapRes.Close()
	if !strings.Contains(swapRes.Assembly, "{ r0 = r1; r1 = r0 }") {
		t.Fatalf("hexagon packet disasm unexpected:\n%s", swapRes.Assembly)
	}
	swapDriver := swapRes.Source + `
#include <stdio.h>
int main(void) {
    printf("%d\n", (int)reify_hex_swap_diff(10u, 35u)); // parallel swap => 35 - 10 = 25 (sequential would be 0!)
    return 0;
}
`
	if got := compileAndRunC(t, "hexagon_swap_l2", swapDriver); got != "25" {
		t.Fatalf("hexagon parallel swap L2 output=%q, want 25 (sequential bug would produce 0)\nSource:\n%s", got, swapRes.Source)
	}

	// Test 2: Hardware loop0/endloop0 + .new predicate forwarding in same packet!
	//   +0x00 (8B): { r2 = #0; loop0(0x8008, r0) }
	//   +0x08 (8B): { r2 = add(r2, r1); nop }:endloop0
	//   +0x10 (8B): { p0 = cmp.gt(r2, r1); if (p0.new) jump 0x801c }
	//   +0x18 (4B): { r2 = add(r2, #100) }
	//   +0x1c (8B): { r0 = r2; jumpr r31 }
	var loopBuf bytes.Buffer
	for _, w := range []uint32{
		hexConst(2, 0, 1),
		hexLoop0Reg(0, 8, 3),
		hexAdd(2, 2, 1, 2), // word 0 with pp=2 marks :endloop0
		hexNop(3),          // word 1 with pp=3 ends packet
		hexCmpGt(0, 2, 1, 1),
		hexIfJump(0, false, true, 12, 3), // pktAddr=0x8010, +12 => 0x801c
		hexAddI(2, 2, 100, 3),
		hexTfr(0, 2, 1),
		hexJumpr(31, 3),
	} {
		_ = binary.Write(&loopBuf, binary.LittleEndian, w)
	}
	loopPath := filepath.Join(dir, "hex_loop.elf")
	if err := os.WriteFile(loopPath, buildMinimalELF32(elf.Machine(164), elf.ET_EXEC, false, 0, loopBuf.Bytes(), 0x8000, "hex_loop_dotnew", false, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	loopRes, err := reify.Lift(ctx, loopPath, reify.WithMode(reify.ModeAll), reify.WithFunction("hex_loop_dotnew"))
	if err != nil {
		t.Fatalf("hexagon loop0 lift failed: %v", err)
	}
	defer loopRes.Close()
	if !strings.Contains(loopRes.Assembly, ":endloop0") || !strings.Contains(loopRes.Assembly, "p0.new") {
		t.Fatalf("hexagon loop0/.new disasm unexpected:\n%s", loopRes.Assembly)
	}
	loopDriver := loopRes.Source + `
#include <stdio.h>
int main(void) {
    uint32_t a = reify_hex_loop_dotnew(5u, 7u); // 5*7=35 > 7 -> jump taken -> 35
    uint32_t b = reify_hex_loop_dotnew(1u, 7u); // 1*7=7  !> 7 -> +100 -> 107
    printf("%u %u\n", a, b);
    return 0;
}
`
	if got := compileAndRunC(t, "hexagon_loop_l2", loopDriver); got != "35 107" {
		t.Fatalf("hexagon loop0/.new L2 output=%q, want '35 107'\nSource:\n%s", got, loopRes.Source)
	}
}

// ---------------------------------------------------------------------------
// P2: TI TMS320C6x VLIW DSP — p-bit parallel A/B swap, predication, SPLOOP
// ---------------------------------------------------------------------------

func TestTMS320C6xVLIWParallelSwapPredicationAndSPLoopL2(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	c6xCond := func(creg uint32, z bool) uint32 {
		v := (creg & 7) << 29
		if z {
			v |= 1 << 28
		}
		return v
	}
	c6xLUnit := func(creg uint32, z bool, side, xbit, dst, src2, src1 int, op7 uint32, p bool) uint32 {
		w := c6xCond(creg, z) | (uint32(dst&31) << 23) | (uint32(src2&31) << 18) | (uint32(src1&31) << 13) |
			(uint32(xbit&1) << 12) | ((op7 & 0x7f) << 5) | (0x6 << 2) | (uint32(side&1) << 1)
		if p {
			w |= 1
		}
		return w
	}
	c6xRetB3 := func() uint32 {
		// B .S2 B3: side=1, src2=3, (w>>2)&0x7ff == 0x0d8
		return (3 << 18) | (0x0d8 << 2) | (1 << 1)
	}
	c6xSPLOOP := func(cnt uint32) uint32 {
		return ((cnt & 0x1f) << 18) | 0x00003800
	}
	c6xSPKERNEL := func() uint32 {
		return 0x00003820
	}

	// Test 1: Parallel cross-path A/B swap + predicated `[A4]` add!
	//   Packet 1: MV .L1X B4, A4 || MV .L2X A4, B4  (side=0,x=1,dst=4,src2=4,scst5=0,p=1 || side=1,x=1,dst=4,src2=4,scst5=0,p=0)
	//   Packet 2: SUB .L1X A4, B4, A4               (side=0,x=1,dst=4,src1=4,src2=4,op7=0x07,p=0)
	//   Packet 3: [A1] ADD 10, A4, A4               (condReg=A1? Use creg=6 -> A0! First copy A4->A0, then [A0] ADD 10, A4, A4)
	//   Packet 4: B .S2 B3
	var swapBuf bytes.Buffer
	for _, w := range []uint32{
		c6xLUnit(0, false, 0, 1, 4, 4, 0, 0x02, true),   // MV .L1X B4, A4 (p=1)
		c6xLUnit(0, false, 1, 1, 4, 4, 0, 0x02, false),  // MV .L2X A4, B4 (p=0)
		c6xLUnit(0, false, 0, 1, 4, 4, 4, 0x07, false),  // SUB .L1X A4, B4, A4
		c6xLUnit(0, false, 0, 0, 0, 4, 0, 0x02, false),  // MV .L1 A4, A0
		c6xLUnit(6, false, 0, 0, 4, 4, 10, 0x02, false), // [A0] ADD 10, A4, A4
		c6xRetB3(),
	} {
		_ = binary.Write(&swapBuf, binary.LittleEndian, w)
	}
	swapPath := filepath.Join(dir, "c6x_swap.elf")
	if err := os.WriteFile(swapPath, buildMinimalELF32(elf.Machine(140), elf.ET_EXEC, false, 0, swapBuf.Bytes(), 0x9000, "c6x_swap_pred", false, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	swapRes, err := reify.Lift(ctx, swapPath, reify.WithMode(reify.ModeAll), reify.WithFunction("c6x_swap_pred"))
	if err != nil {
		t.Fatalf("c6x swap lift failed: %v", err)
	}
	defer swapRes.Close()
	if !strings.Contains(swapRes.Assembly, "MV B4, A4 || MV A4, B4") || !strings.Contains(swapRes.Assembly, "[A0] ADD 10, A4, A4") {
		t.Fatalf("c6x disasm unexpected:\n%s", swapRes.Assembly)
	}
	swapDriver := swapRes.Source + `
#include <stdio.h>
int main(void) {
    uint32_t a = reify_c6x_swap_pred(10u, 35u); // swap => 35,10; sub => 25; [A0] true => 35
    uint32_t b = reify_c6x_swap_pred(10u, 10u); // swap => 10,10; sub => 0;  [A0] false => 0
    printf("%u %u\n", a, b);
    return 0;
}
`
	if got := compileAndRunC(t, "c6x_swap_l2", swapDriver); got != "35 0" {
		t.Fatalf("c6x parallel swap+pred L2 output=%q, want '35 0'\nSource:\n%s", got, swapRes.Source)
	}

	// Test 2: SPLOOP / SPKERNEL hardware loop
	var spBuf bytes.Buffer
	for _, w := range []uint32{
		c6xSPLOOP(4), // ILC = 4
		c6xLUnit(0, false, 0, 1, 4, 4, 4, 0x03, true), // ADD .L1X A4, B4, A4 (p=1)
		c6xSPKERNEL(), // SPKERNEL (p=0)
		c6xRetB3(),
	} {
		_ = binary.Write(&spBuf, binary.LittleEndian, w)
	}
	spPath := filepath.Join(dir, "c6x_sploop.elf")
	if err := os.WriteFile(spPath, buildMinimalELF32(elf.Machine(140), elf.ET_EXEC, false, 0, spBuf.Bytes(), 0x9000, "c6x_sploop", false, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	spRes, err := reify.Lift(ctx, spPath, reify.WithMode(reify.ModeAll), reify.WithFunction("c6x_sploop"))
	if err != nil {
		t.Fatalf("c6x sploop lift failed: %v", err)
	}
	defer spRes.Close()
	if !strings.Contains(spRes.Assembly, "SPLOOP 4") || !strings.Contains(spRes.Assembly, "SPKERNEL") {
		t.Fatalf("c6x sploop disasm unexpected:\n%s", spRes.Assembly)
	}
	spDriver := spRes.Source + `
#include <stdio.h>
int main(void) {
    printf("%u\n", reify_c6x_sploop(10u, 3u)); // 10 + 4*3 = 22
    return 0;
}
`
	if got := compileAndRunC(t, "c6x_sploop_l2", spDriver); got != "22" {
		t.Fatalf("c6x sploop L2 output=%q, want 22\nSource:\n%s", got, spRes.Source)
	}
}

// ---------------------------------------------------------------------------
// L0: Stability, Diagnostics, Unterminated VLIW Packets & Cancellation
// ---------------------------------------------------------------------------

func TestP1P2L0StabilityAndCancellation(t *testing.T) {
	targets := []core.Target{
		{Architecture: core.ArchXtensa, Bits: 32, ByteOrder: core.LittleEndian},
		{Architecture: core.ArchTriCore, Bits: 32, ByteOrder: core.LittleEndian},
		{Architecture: core.ArchSW64, Bits: 64, ByteOrder: core.LittleEndian},
		{Architecture: core.ArchCSKY, Bits: 32, ByteOrder: core.LittleEndian},
		{Architecture: core.ArchV850, Bits: 32, ByteOrder: core.LittleEndian},
		{Architecture: core.ArchARC, Bits: 32, ByteOrder: core.LittleEndian},
		{Architecture: core.ArchPPC, Bits: 32, ByteOrder: core.BigEndian, Mode: "vle"},
		{Architecture: core.ArchHexagon, Bits: 32, ByteOrder: core.LittleEndian},
		{Architecture: core.ArchTMS320C6x, Bits: 32, ByteOrder: core.LittleEndian},
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	for _, tgt := range targets {
		name := string(tgt.Architecture)
		if tgt.Mode != "" {
			name += "_" + tgt.Mode
		}
		t.Run(name, func(t *testing.T) {
			p, ok := loader.Default.Parser(tgt.Architecture)
			if !ok {
				t.Fatalf("parser %s not registered", tgt.Architecture)
			}
			// 1. Pre-canceled context must abort cleanly with context.Canceled.
			bigBuf := bytes.Repeat([]byte{0x00, 0x00, 0x00, 0x00}, 512)
			rBig, err := core.NewByteReader(name+"-big", bytes.NewReader(bigBuf), int64(len(bigBuf)))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.Parse(canceled, core.ParseRequest{Target: tgt, Address: 0x1000, Reader: rBig}); err == nil {
				t.Fatalf("%s: expected error on canceled context", name)
			}

			// 2. Truncated 1-byte buffer: must never panic.
			rTrunc, err := core.NewByteReader(name+"-trunc", bytes.NewReader([]byte{0x01}), 1)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = p.Parse(context.Background(), core.ParseRequest{Target: tgt, Address: 0x1000, Reader: rTrunc})
			if dis, ok := p.(core.Disassembler); ok {
				_, _ = dis.Disassemble(context.Background(), core.ParseRequest{Target: tgt, Address: 0x1000, Reader: rTrunc})
			}

			// 3. Garbage/unterminated opcodes: must emit diagnostics and never panic.
			garbage := []byte{0xff, 0xff, 0xff, 0x55, 0xfe, 0xfe, 0xfe, 0x55}
			if tgt.Architecture == core.ArchHexagon {
				// pp bits [15:14] == 00 -> unterminated packet!
				garbage = []byte{0x01, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00}
			} else if tgt.Architecture == core.ArchTMS320C6x {
				// p-bit == 1 on all words -> unterminated execute packet!
				garbage = []byte{0x01, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00}
			}
			rGarb, err := core.NewByteReader(name+"-garb", bytes.NewReader(garbage), int64(len(garbage)))
			if err != nil {
				t.Fatal(err)
			}
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: tgt, Address: 0x1000, Reader: rGarb})
			if err != nil {
				t.Fatalf("%s: unexpected fatal error on garbage bytes: %v", name, err)
			}
			if len(res.Diagnostics) == 0 {
				t.Fatalf("%s: expected structured diagnostics on malformed/unterminated input", name)
			}
		})
	}
}
