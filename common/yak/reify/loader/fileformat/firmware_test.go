package fileformat_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

func ihexRecord(addr uint16, recType byte, data []byte) string {
	buf := make([]byte, 0, len(data)+5)
	buf = append(buf, byte(len(data)), byte(addr>>8), byte(addr), recType)
	buf = append(buf, data...)
	var sum byte
	for _, b := range buf {
		sum += b
	}
	buf = append(buf, byte(-sum))
	var sb strings.Builder
	sb.WriteByte(':')
	for _, b := range buf {
		fmt.Fprintf(&sb, "%02X", b)
	}
	return sb.String()
}

func buildIntelHEX(base uint32, data []byte, entry *uint32) string {
	var lines []string
	curUpper := ^uint16(0)
	for off := 0; off < len(data); off += 16 {
		addr := base + uint32(off)
		upper := uint16(addr >> 16)
		if upper != curUpper {
			lines = append(lines, ihexRecord(0, 0x04, []byte{byte(upper >> 8), byte(upper)}))
			curUpper = upper
		}
		end := off + 16
		if end > len(data) {
			end = len(data)
		}
		// Never cross a 64 KiB boundary in one record.
		rem := int(0x10000 - (addr & 0xffff))
		if end-off > rem {
			end = off + rem
		}
		lines = append(lines, ihexRecord(uint16(addr&0xffff), 0x00, data[off:end]))
	}
	if entry != nil {
		e := *entry
		lines = append(lines, ihexRecord(0, 0x05, []byte{byte(e >> 24), byte(e >> 16), byte(e >> 8), byte(e)}))
	}
	lines = append(lines, ihexRecord(0, 0x01, nil))
	return strings.Join(lines, "\n") + "\n"
}

func srecLine(recType byte, addr uint32, addrBytes int, data []byte) string {
	count := byte(addrBytes + len(data) + 1)
	buf := make([]byte, 0, 1+addrBytes+len(data)+1)
	buf = append(buf, count)
	for i := addrBytes - 1; i >= 0; i-- {
		buf = append(buf, byte(addr>>(8*i)))
	}
	buf = append(buf, data...)
	var sum byte
	for _, b := range buf {
		sum += b
	}
	buf = append(buf, ^sum)
	var sb strings.Builder
	sb.WriteByte('S')
	sb.WriteByte(recType)
	for _, b := range buf {
		fmt.Fprintf(&sb, "%02X", b)
	}
	return sb.String()
}

func buildSREC(base uint32, data []byte, entry uint32) string {
	var lines []string
	lines = append(lines, srecLine('0', 0, 2, []byte("HDR")))
	dataRecords := uint32(0)
	for off := 0; off < len(data); off += 16 {
		end := off + 16
		if end > len(data) {
			end = len(data)
		}
		lines = append(lines, srecLine('3', base+uint32(off), 4, data[off:end]))
		dataRecords++
	}
	lines = append(lines, srecLine('5', dataRecords, 2, nil))
	lines = append(lines, srecLine('7', entry, 4, nil))
	return strings.Join(lines, "\n") + "\n"
}

// buildTinyCortexMFirmware constructs a realistic Cortex-M flash image at
// flashBase (0x08000000):
//   - 16-entry vector table (64 bytes):
//     [0] initial MSP = 0x20004000
//     [1] Reset_Handler = flashBase+0x40 | 1
//     [2] NMI_Handler = flashBase+0x48 | 1
//     [3] HardFault_Handler = flashBase+0x4C | 1
//     [15] SysTick_Handler = flashBase+0x50 | 1
//   - Real 16-bit Thumb machine code for each handler:
//     Reset_Handler   (0x08000040, 8 bytes): movs r0, #42; adds r0, #1; bx lr; nop
//     NMI_Handler     (0x08000048, 4 bytes): movs r0, #1; bx lr
//     HardFault_Handler (0x0800004C, 4 bytes): movs r0, #2; bx lr
//     SysTick_Handler (0x08000050, 4 bytes): movs r0, #3; bx lr
func buildTinyCortexMFirmware(flashBase uint32) []byte {
	const (
		initialSP    = 0x20004000
		resetOff     = 0x40
		nmiOff       = 0x48
		hardFaultOff = 0x4C
		sysTickOff   = 0x50
		totalSize    = 0x54
	)
	img := make([]byte, totalSize)
	put32 := func(off int, v uint32) {
		binary.LittleEndian.PutUint32(img[off:off+4], v)
	}
	put16 := func(off int, v uint16) {
		binary.LittleEndian.PutUint16(img[off:off+2], v)
	}
	// Vector table
	put32(0*4, initialSP)
	put32(1*4, (flashBase+resetOff)|1)
	put32(2*4, (flashBase+nmiOff)|1)
	put32(3*4, (flashBase+hardFaultOff)|1)
	put32(15*4, (flashBase+sysTickOff)|1)

	// Reset_Handler @ +0x40: movs r0, #42 (0x202A); adds r0, #1 (0x3001); bx lr (0x4770); nop (0xBF00)
	put16(resetOff+0, 0x202A)
	put16(resetOff+2, 0x3001)
	put16(resetOff+4, 0x4770)
	put16(resetOff+6, 0xBF00)

	// NMI_Handler @ +0x48: movs r0, #1 (0x2001); bx lr (0x4770)
	put16(nmiOff+0, 0x2001)
	put16(nmiOff+2, 0x4770)

	// HardFault_Handler @ +0x4C: movs r0, #2 (0x2002); bx lr (0x4770)
	put16(hardFaultOff+0, 0x2002)
	put16(hardFaultOff+2, 0x4770)

	// SysTick_Handler @ +0x50: movs r0, #3 (0x2003); bx lr (0x4770)
	put16(sysTickOff+0, 0x2003)
	put16(sysTickOff+2, 0x4770)

	return img
}

func TestFirmwareSameImageConsistencyAndCortexM(t *testing.T) {
	const flashBase = uint32(0x08000000)
	const wantReset = uint64(flashBase + 0x40)
	rawImg := buildTinyCortexMFirmware(flashBase)
	resetWithThumb := uint32(wantReset | 1)
	ihexText := buildIntelHEX(flashBase, rawImg, &resetWithThumb)
	srecText := buildSREC(flashBase, rawImg, resetWithThumb)

	ctx := context.Background()
	rawArt, err := loader.Default.OpenAs(ctx, "fw.bin", bytes.NewReader(rawImg), int64(len(rawImg)), core.FormatRaw, core.LoadOptions{
		Target: core.TargetOverrides{
			Arch:        core.ArchARM,
			Bits:        32,
			ByteOrder:   core.LittleEndian,
			BaseAddr:    uint64(flashBase),
			HasBaseAddr: true,
		},
	})
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	defer rawArt.Close()

	// Auto-detect Intel HEX (no forced format).
	ihexArt, err := loader.Default.OpenAs(ctx, "fw.hex", bytes.NewReader([]byte(ihexText)), int64(len(ihexText)), core.FormatUnknown, core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
	})
	if err != nil {
		t.Fatalf("open ihex: %v", err)
	}
	defer ihexArt.Close()

	// Auto-detect S-Record (no forced format).
	srecArt, err := loader.Default.OpenAs(ctx, "fw.srec", bytes.NewReader([]byte(srecText)), int64(len(srecText)), core.FormatUnknown, core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
	})
	if err != nil {
		t.Fatalf("open srec: %v", err)
	}
	defer srecArt.Close()

	for _, tc := range []struct {
		name string
		art  *core.Artifact
		fmt  core.Format
	}{
		{"raw", rawArt, core.FormatRaw},
		{"ihex", ihexArt, core.FormatIntelHEX},
		{"srec", srecArt, core.FormatSREC},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.art.Format != tc.fmt {
				t.Fatalf("format=%s, want %s", tc.art.Format, tc.fmt)
			}
			if tc.art.Target.Mode != "thumb" {
				t.Fatalf("target mode=%q, want thumb", tc.art.Target.Mode)
			}
			if tc.art.Image.Entry == nil || *tc.art.Image.Entry != wantReset {
				t.Fatalf("entry=%v, want 0x%x", tc.art.Image.Entry, wantReset)
			}
			// Verify Cortex-M vector table split (.isr_vector + .text).
			if len(tc.art.Image.Sections) != 2 {
				t.Fatalf("sections=%d, want 2 (.isr_vector + .text)", len(tc.art.Image.Sections))
			}
			if tc.art.Image.Sections[0].Name != ".isr_vector" || tc.art.Image.Sections[0].VirtualAddress != uint64(flashBase) || tc.art.Image.Sections[0].FileSize != 0x40 {
				t.Fatalf("unexpected vector section: %+v", tc.art.Image.Sections[0])
			}
			if tc.art.Image.Sections[1].Name != ".text" || tc.art.Image.Sections[1].VirtualAddress != wantReset || tc.art.Image.Sections[1].FileSize != 0x14 {
				t.Fatalf("unexpected code section: %+v", tc.art.Image.Sections[1])
			}
			// Verify __initial_sp and handler symbols.
			spSym, ok := tc.art.Image.SymbolByName("__initial_sp")
			if !ok || spSym.Address != 0x20004000 {
				t.Fatalf("__initial_sp=%+v ok=%v, want 0x20004000", spSym, ok)
			}
			wantHandlers := map[string]uint64{
				"Reset_Handler":     uint64(flashBase + 0x40),
				"NMI_Handler":       uint64(flashBase + 0x48),
				"HardFault_Handler": uint64(flashBase + 0x4C),
				"SysTick_Handler":   uint64(flashBase + 0x50),
			}
			for name, wantAddr := range wantHandlers {
				s, ok := tc.art.Image.SymbolByName(name)
				if !ok || s.Address != wantAddr {
					t.Fatalf("handler %s=%+v ok=%v, want 0x%x", name, s, ok, wantAddr)
				}
			}
			// Verify identical code bytes across all three representations.
			reg, err := tc.art.ExecutableRegionAt(wantReset, 0x14)
			if err != nil {
				t.Fatalf("ExecutableRegionAt: %v", err)
			}
			gotBytes, err := tc.art.Reader.Bytes(reg.Offset, reg.Size)
			if err != nil {
				t.Fatalf("read code bytes: %v", err)
			}
			if !bytes.Equal(gotBytes, rawImg[0x40:]) {
				t.Fatalf("code bytes mismatch: got %x, want %x", gotBytes, rawImg[0x40:])
			}
			// Verify boundary discovery & Thumb disassembly + LowIR lift!
			bounds, _, err := asm2lowir.DiscoverContext(ctx, tc.art, asm2lowir.WithAll())
			if err != nil {
				t.Fatalf("DiscoverContext: %v", err)
			}
			foundBounds := make(map[uint64]string)
			for _, b := range bounds {
				foundBounds[b.Address] = b.Name
			}
			for name, addr := range wantHandlers {
				if foundBounds[addr] != name {
					t.Fatalf("missing boundary for %s @ 0x%x; got %+v", name, addr, foundBounds)
				}
			}
			parsed, err := asm2lowir.Parse(ctx, tc.art, asm2lowir.WithFunction("Reset_Handler"))
			if err != nil {
				t.Fatalf("asm2lowir.Parse(Reset_Handler): %v", err)
			}
			if parsed.IR == nil || len(parsed.IR.Functions) == 0 {
				t.Fatalf("expected lifted LowIR function for Reset_Handler")
			}
		})
	}
}

func TestFirmwareSparseSegments(t *testing.T) {
	ctx := context.Background()
	// Two non-contiguous regions: 0x08000000 (4 bytes) and 0x08010000 (4 bytes).
	hexLines := []string{
		ihexRecord(0, 0x04, []byte{0x08, 0x00}),
		ihexRecord(0x0000, 0x00, []byte{0x70, 0x47, 0x00, 0xbf}),
		ihexRecord(0, 0x04, []byte{0x08, 0x01}),
		ihexRecord(0x0000, 0x00, []byte{0x2a, 0x20, 0x70, 0x47}),
		ihexRecord(0, 0x05, []byte{0x08, 0x01, 0x00, 0x00}),
		ihexRecord(0, 0x01, nil),
	}
	ihexBytes := []byte(strings.Join(hexLines, "\n") + "\n")
	art, err := loader.Default.OpenAs(ctx, "sparse.hex", bytes.NewReader(ihexBytes), int64(len(ihexBytes)), core.FormatUnknown, core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.ArchARM, Mode: "thumb"},
	})
	if err != nil {
		t.Fatalf("open sparse ihex: %v", err)
	}
	defer art.Close()
	if len(art.Image.Sections) != 2 {
		t.Fatalf("want 2 sparse sections, got %d", len(art.Image.Sections))
	}
	if art.Image.Sections[0].VirtualAddress != 0x08000000 || art.Image.Sections[1].VirtualAddress != 0x08010000 {
		t.Fatalf("unexpected sparse addresses: %+v", art.Image.Sections)
	}
	if art.Image.Entry == nil || *art.Image.Entry != 0x08010000 {
		t.Fatalf("entry=%v, want 0x08010000", art.Image.Entry)
	}
	// Verify no 64 KiB padding was allocated in the backing reader.
	if art.Reader.Size() != 8 {
		t.Fatalf("sparse reader size=%d, want 8", art.Reader.Size())
	}
}

func TestFirmwareValidationErrors(t *testing.T) {
	ctx := context.Background()

	// 1. Raw binary is never auto-detected without explicit format.
	rawData := []byte{0x90, 0xc3}
	if _, err := loader.Default.OpenAs(ctx, "blob.bin", bytes.NewReader(rawData), int64(len(rawData)), core.FormatUnknown); err == nil {
		t.Fatalf("expected raw binary without forced format to fail auto-detect")
	}

	// 2. Raw binary with forced format but missing --arch returns actionable error.
	if _, err := loader.Default.OpenAs(ctx, "blob.bin", bytes.NewReader(rawData), int64(len(rawData)), core.FormatRaw); err == nil || !strings.Contains(err.Error(), "--arch") {
		t.Fatalf("expected missing --arch error, got %v", err)
	}

	// 3. Conflicting --arch and --bits returns actionable error.
	if _, err := loader.Default.OpenAs(ctx, "blob.bin", bytes.NewReader(rawData), int64(len(rawData)), core.FormatRaw, core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.ArchARM, Bits: 64},
	}); err == nil || !strings.Contains(err.Error(), "conflicting") {
		t.Fatalf("expected conflicting --bits error, got %v", err)
	}

	// 4. Raw binary address overflow on 32-bit target.
	if _, err := loader.Default.OpenAs(ctx, "blob.bin", bytes.NewReader(rawData), int64(len(rawData)), core.FormatRaw, core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.ArchARM, Bits: 32, BaseAddr: 0xffffffff, HasBaseAddr: true},
	}); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("expected address overflow error, got %v", err)
	}

	// 5. Intel HEX bad checksum.
	badHex := []byte(":020000001234AA\n:00000001FF\n")
	if _, err := loader.Default.OpenAs(ctx, "bad.hex", bytes.NewReader(badHex), int64(len(badHex)), core.FormatIntelHEX); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected ihex checksum error, got %v", err)
	}

	// 6. Intel HEX truncated (missing EOF).
	truncHex := []byte(ihexRecord(0x0000, 0x00, []byte{0x90, 0xc3}) + "\n")
	if _, err := loader.Default.OpenAs(ctx, "trunc.hex", bytes.NewReader(truncHex), int64(len(truncHex)), core.FormatIntelHEX); err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("expected ihex truncated error, got %v", err)
	}

	// 7. Intel HEX overlapping segment.
	overlapHex := []byte(strings.Join([]string{
		ihexRecord(0x0000, 0x00, []byte{1, 2, 3, 4}),
		ihexRecord(0x0002, 0x00, []byte{5, 6}),
		ihexRecord(0x0000, 0x01, nil),
	}, "\n") + "\n")
	if _, err := loader.Default.OpenAs(ctx, "overlap.hex", bytes.NewReader(overlapHex), int64(len(overlapHex)), core.FormatIntelHEX); err == nil || !strings.Contains(err.Error(), "overlapping") {
		t.Fatalf("expected ihex overlap error, got %v", err)
	}

	// 8. Intel HEX 16-bit record offset overflow.
	overflowHex := []byte(strings.Join([]string{
		ihexRecord(0xFFFE, 0x00, []byte{1, 2, 3, 4}),
		ihexRecord(0x0000, 0x01, nil),
	}, "\n") + "\n")
	if _, err := loader.Default.OpenAs(ctx, "overflow.hex", bytes.NewReader(overflowHex), int64(len(overflowHex)), core.FormatIntelHEX); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("expected ihex offset overflow error, got %v", err)
	}

	// 9. S-Record bad checksum.
	badSrec := []byte("S10500001234AA\nS9030000FC\n")
	if _, err := loader.Default.OpenAs(ctx, "bad.srec", bytes.NewReader(badSrec), int64(len(badSrec)), core.FormatSREC); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected srec checksum error, got %v", err)
	}

	// 10. S-Record record count mismatch (S5 says 2, only 1 data record).
	badCountSrec := []byte(strings.Join([]string{
		srecLine('1', 0x1000, 2, []byte{0x90, 0xc3}),
		srecLine('5', 2, 2, nil),
		srecLine('9', 0x1000, 2, nil),
	}, "\n") + "\n")
	if _, err := loader.Default.OpenAs(ctx, "badcount.srec", bytes.NewReader(badCountSrec), int64(len(badCountSrec)), core.FormatSREC); err == nil || !strings.Contains(err.Error(), "count mismatch") {
		t.Fatalf("expected srec count mismatch error, got %v", err)
	}

	// 11. S-Record overlapping segment.
	overlapSrec := []byte(strings.Join([]string{
		srecLine('1', 0x1000, 2, []byte{1, 2, 3, 4}),
		srecLine('1', 0x1003, 2, []byte{5, 6}),
		srecLine('9', 0x1000, 2, nil),
	}, "\n") + "\n")
	if _, err := loader.Default.OpenAs(ctx, "overlap.srec", bytes.NewReader(overlapSrec), int64(len(overlapSrec)), core.FormatSREC); err == nil || !strings.Contains(err.Error(), "overlapping") {
		t.Fatalf("expected srec overlap error, got %v", err)
	}

	// 12. S-Record missing termination record.
	truncSrec := []byte(srecLine('1', 0x1000, 2, []byte{0x90, 0xc3}) + "\n")
	if _, err := loader.Default.OpenAs(ctx, "trunc.srec", bytes.NewReader(truncSrec), int64(len(truncSrec)), core.FormatSREC); err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("expected srec truncated error, got %v", err)
	}
}
