package arm

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestThumbSystemControlAndPKHTB(t *testing.T) {
	cases := []struct {
		name string
		code []byte
		want string
		bad  string
	}{
		{"cpsie_f", []byte{0xaf, 0xf3, 0x20, 0x84}, "cpsie.w f", "b "},
		{"dsb_sy", []byte{0xbf, 0xf3, 0x4f, 0x8f}, "dsb", "b "},
		{"isb_sy", []byte{0xbf, 0xf3, 0x6f, 0x8f}, "isb", "b "},
		{"pkhtb_asr32", []byte{0xca, 0xea, 0x21, 0x06}, "pkhtb", "#1"},
	}
	p := Parser{}
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rd, err := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			if err != nil {
				t.Fatal(err)
			}
			rd, err = rd.WithOrder(core.LittleEndian)
			if err != nil {
				t.Fatal(err)
			}
			dis, err := p.Disassemble(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(dis.Lines) == 0 {
				t.Fatal("empty disassembly")
			}
			got := strings.ToLower(dis.Lines[0].Text)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want substring %q", got, tc.want)
			}
			if tc.name == "pkhtb_asr32" && !strings.Contains(got, "#32") {
				t.Fatalf("pkhtb missing #32 shift: %q", got)
			}
			if tc.name != "pkhtb_asr32" && strings.Contains(got, "  b ") {
				t.Fatalf("system-control decoded as branch: %q", got)
			}
		})
	}
}

func TestARMCoprocessorAndLDMUserBank(t *testing.T) {
	p := Parser{}
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "arm"}
	for _, tc := range []struct {
		name string
		code []byte
		want string
	}{
		{"mcreq", []byte{0xf1, 0x02, 0x03, 0x0e}, "mcreq p2, #0, r0, c3, c1, #7"},
		{"ldm_caret", []byte{0x05, 0x40, 0xd0, 0xe8}, "^"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			rd, _ = rd.WithOrder(core.LittleEndian)
			dis, err := p.Disassemble(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			got := strings.ToLower(dis.Lines[0].Text)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestARMSMCAndCPSAndThumb2Extend(t *testing.T) {
	p := Parser{}
	armTarget := core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "arm"}
	for _, tc := range []struct {
		name string
		code []byte
		want string
	}{
		{"smc_15", []byte{0x7f, 0x00, 0x60, 0xe1}, "smc #15"},
		{"smceq_0", []byte{0x70, 0x00, 0x60, 0x01}, "smceq #0"},
		{"cpsie_none", []byte{0x00, 0x00, 0x0a, 0xf1}, "cpsie none, #0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: armTarget, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
					t.Fatalf("unexpected diag: %+v", d)
				}
			}
			got := strings.ToLower(res.Assembly)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	thumbTarget := core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"}
	for _, tc := range []struct {
		name string
		code []byte
		want string
	}{
		{"uxtb16_ror24", []byte{0x3f, 0xfa, 0xb3, 0xf2}, "uxtb16"},
		{"sxtb16", []byte{0x2f, 0xfa, 0x84, 0xf1}, "sxtb16"},
		{"uxtab16", []byte{0x31, 0xfa, 0x84, 0xf0}, "uxtab16"},
		{"sxtab", []byte{0x41, 0xfa, 0x84, 0xf0}, "sxtab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: thumbTarget, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
					t.Fatalf("unexpected diag: %+v", d)
				}
			}
			got := strings.ToLower(res.Assembly)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestARMNEONCoprocAndThumb2DSP(t *testing.T) {
	p := Parser{}
	armTarget := core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "arm"}
	for _, tc := range []struct {
		name string
		code []byte
		want string
	}{
		{"msr_imm", []byte{0x05, 0xf0, 0x28, 0xe3}, "msr"},
		{"mrs_spsr", []byte{0x00, 0x80, 0x4f, 0xe1}, "mrs"},
		{"srsia", []byte{0x00, 0x05, 0xcd, 0xf8}, "srsia"},
		{"rfeia", []byte{0x00, 0x0a, 0x95, 0xf8}, "rfeia"},
		{"ldc", []byte{0x01, 0x4c, 0x90, 0xed}, "ldc"},
		{"stc", []byte{0x01, 0x4c, 0x80, 0xed}, "stc"},
		{"cdp", []byte{0x81, 0x17, 0x11, 0xee}, "cdp"},
		{"cdp2", []byte{0x81, 0x17, 0x11, 0xfe}, "cdp2"},
		{"vmov_64", []byte{0x12, 0x1b, 0x55, 0xec}, "vmov"},
		{"vand", []byte{0x13, 0x41, 0x07, 0xf2}, "vand"},
		{"vld1", []byte{0x0f, 0x27, 0x22, 0xf4}, "vld1"},
		{"vst1", []byte{0x0f, 0x4a, 0x02, 0xf4}, "vst1"},
	} {
		t.Run("arm_"+tc.name, func(t *testing.T) {
			rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: armTarget, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
					t.Fatalf("unexpected diag: %+v", d)
				}
			}
			if !strings.Contains(strings.ToLower(res.Assembly), tc.want) {
				t.Fatalf("got %q, want %q", res.Assembly, tc.want)
			}
		})
	}
	thumbTarget := core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"}
	for _, tc := range []struct {
		name string
		code []byte
		want string
	}{
		{"vld1", []byte{0x24, 0xf9, 0x0f, 0x07}, "vld1"},
		{"vst2", []byte{0x04, 0xf9, 0x0f, 0x08}, "vst2"},
		{"sadd16", []byte{0x94, 0xfa, 0x08, 0xf3}, "sadd16"},
		{"uqadd16", []byte{0x97, 0xfa, 0x59, 0xf4}, "uqadd16"},
		{"ssat", []byte{0x0a, 0xf3, 0x01, 0x08}, "ssat"},
		{"usat16", []byte{0xa7, 0xf3, 0x02, 0x02}, "usat16"},
		{"smlad", []byte{0x23, 0xfb, 0x05, 0x82}, "smlad"},
		{"usad8", []byte{0x76, 0xfb, 0x04, 0xf4}, "usad8"},
		{"crc32b", []byte{0xc1, 0xfa, 0x82, 0xf0}, "crc32b"},
		{"srsia", []byte{0x8d, 0xe9, 0x00, 0xc0}, "srsia"},
	} {
		t.Run("thumb_"+tc.name, func(t *testing.T) {
			rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: thumbTarget, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
					t.Fatalf("unexpected diag: %+v", d)
				}
			}
			if !strings.Contains(strings.ToLower(res.Assembly), tc.want) {
				t.Fatalf("got %q, want %q", res.Assembly, tc.want)
			}
		})
	}
}

func TestARMv8CryptoFP16AndThumb2NEONData(t *testing.T) {
	p := Parser{}
	armTarget := core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "arm"}
	for _, tc := range []struct {
		name string
		code []byte
		want string
	}{
		{"sb", []byte{0x70, 0xf0, 0x7f, 0xf5}, "sb"},
		{"sevl", []byte{0x05, 0xf0, 0x20, 0xe3}, "sevl"},
		{"crc32w", []byte{0x42, 0x00, 0x41, 0xe1}, "crc32w"},
		{"crc32cb", []byte{0x42, 0x02, 0x01, 0xe1}, "crc32cb"},
		{"vfmal_vec", []byte{0x91, 0x08, 0x20, 0xfc}, "vfmal.f16"},
		{"vfmsl_idx", []byte{0x7a, 0x08, 0x11, 0xfe}, "vfmsl.f16"},
		{"aese", []byte{0x02, 0x03, 0xb0, 0xf3}, "aese.8"},
		{"sha1c", []byte{0x44, 0x0c, 0x02, 0xf2}, "sha1c.32"},
		{"sha256h", []byte{0x44, 0x0c, 0x02, 0xf3}, "sha256h.32"},
		{"vmull_p64", []byte{0xa1, 0x0e, 0xe0, 0xf2}, "vmull.p64"},
	} {
		t.Run("arm_"+tc.name, func(t *testing.T) {
			rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: armTarget, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
					t.Fatalf("unexpected diag: %+v", d)
				}
			}
			if !strings.Contains(strings.ToLower(res.Assembly), tc.want) {
				t.Fatalf("got %q, want %q", res.Assembly, tc.want)
			}
		})
	}
	// DSP / system instructions decoded by armasm must lift without unsupported diagnostics.
	for _, tc := range []struct {
		name string
		code []byte
	}{
		{"dbg", []byte{0xf0, 0xf0, 0x20, 0xe3}},
		{"clrex", []byte{0x1f, 0xf0, 0x7f, 0xf5}},
		{"qadd", []byte{0x51, 0x00, 0x02, 0xe1}},
		{"sadd16", []byte{0x11, 0x0f, 0x12, 0xe6}},
		{"umaal", []byte{0x91, 0x02, 0x43, 0xe0}},
		{"msr_imm", []byte{0x02, 0xf0, 0x29, 0xe3}},
		{"swpb", []byte{0x91, 0x00, 0x42, 0xe1}},
	} {
		t.Run("lift_"+tc.name, func(t *testing.T) {
			rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: armTarget, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
					t.Fatalf("unexpected diag for %s (%s): %+v", tc.name, res.Assembly, d)
				}
			}
		})
	}
	thumbTarget := core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"}
	for _, tc := range []struct {
		name string
		code []byte
		want string
	}{
		{"aesd", []byte{0xb0, 0xff, 0x42, 0x03}, "aesd.8"},
		{"sha1m", []byte{0x22, 0xef, 0x44, 0x0c}, "sha1m.32"},
		{"sha256su1", []byte{0x22, 0xff, 0x44, 0x0c}, "sha256su1.32"},
		{"vmull_p64", []byte{0xe0, 0xef, 0xa1, 0x0e}, "vmull.p64"},
		{"vld1_d1", []byte{0x64, 0xf9, 0x0f, 0x07}, "vld1"},
	} {
		t.Run("thumb_"+tc.name, func(t *testing.T) {
			rd, _ := core.NewByteReader("test", bytes.NewReader(tc.code), int64(len(tc.code)))
			rd, _ = rd.WithOrder(core.LittleEndian)
			res, err := p.Parse(context.Background(), core.ParseRequest{Target: thumbTarget, Address: 0x1000, Reader: rd, WithAssembly: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range res.Diagnostics {
				if d.Code == "decode-error" || d.Code == "unsupported-instruction" {
					t.Fatalf("unexpected diag: %+v", d)
				}
			}
			if !strings.Contains(strings.ToLower(res.Assembly), tc.want) {
				t.Fatalf("got %q, want %q", res.Assembly, tc.want)
			}
		})
	}
}

func TestCortexMVectorTableSeedsFunctions(t *testing.T) {
	t.Run("vector_table_with_code_before_reset", func(t *testing.T) {
		// 16-word vector table (0x40 bytes) at 0x08000000, helper Thumb code at 0x40..0x7f,
		// Reset_Handler at 0x80 calling helper at 0x40, default handler at 0x90.
		buf := make([]byte, 0xa0)
		binary.LittleEndian.PutUint32(buf[0:4], 0x20004000)  // initial SP
		binary.LittleEndian.PutUint32(buf[4:8], 0x08000081)  // Reset_Handler (Thumb)
		binary.LittleEndian.PutUint32(buf[8:12], 0x08000091) // NMI_Handler (Thumb)
		binary.LittleEndian.PutUint32(buf[0x3c:0x40], 0x08000091)
		// Helper at 0x08000040: movs r0, #1; bx lr
		binary.LittleEndian.PutUint16(buf[0x40:0x42], 0x2001)
		binary.LittleEndian.PutUint16(buf[0x42:0x44], 0x4770)
		// Reset at 0x08000080: bl -0x40 (to 0x08000040); b .
		binary.LittleEndian.PutUint16(buf[0x80:0x82], 0xf7ff)
		binary.LittleEndian.PutUint16(buf[0x82:0x84], 0xffde)
		binary.LittleEndian.PutUint16(buf[0x84:0x86], 0xe7fe)
		// Default handler at 0x08000090: b .
		binary.LittleEndian.PutUint16(buf[0x90:0x92], 0xe7fe)

		rd, _ := core.NewByteReader("flash", bytes.NewReader(buf), int64(len(buf)))
		rd, _ = rd.WithOrder(core.LittleEndian)
		hints := core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x08000000, Offset: 0, Size: uint64(len(buf))}},
		}
		res, err := (Parser{}).DiscoverBoundaries(rd, hints, &core.Image{})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Functions) < 2 {
			t.Fatalf("expected >=2 Cortex-M Thumb functions, got %+v", res.Functions)
		}
		foundReset := false
		for _, fn := range res.Functions {
			if fn.Address == 0x08000000 {
				t.Fatalf("vector table base was emitted as a function: %+v", res.Functions)
			}
			if fn.Address == 0x08000080 {
				foundReset = true
			}
		}
		if !foundReset {
			t.Fatalf("Reset_Handler 0x08000080 was not seeded: %+v", res.Functions)
		}
	})

	t.Run("minimal_two_word_vector_table", func(t *testing.T) {
		// Minimal 2-entry vector table (SP + Reset_Handler) followed immediately by Thumb code at 0x08.
		buf := make([]byte, 0x30)
		binary.LittleEndian.PutUint32(buf[0:4], 0x20005000) // initial SP
		binary.LittleEndian.PutUint32(buf[4:8], 0x08000021) // Reset_Handler (Thumb)
		// Thumb code at 0x08000008: movs r0, #1; bx lr
		binary.LittleEndian.PutUint16(buf[0x08:0x0a], 0x2001)
		binary.LittleEndian.PutUint16(buf[0x0a:0x0c], 0x4770)
		// Reset at 0x08000020: bl -0x18 (to 0x08000008); b .
		binary.LittleEndian.PutUint16(buf[0x20:0x22], 0xf7ff)
		binary.LittleEndian.PutUint16(buf[0x22:0x24], 0xfff2)
		binary.LittleEndian.PutUint16(buf[0x24:0x26], 0xe7fe)

		rd, _ := core.NewByteReader("flash", bytes.NewReader(buf), int64(len(buf)))
		rd, _ = rd.WithOrder(core.LittleEndian)
		hints := core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x08000000, Offset: 0, Size: uint64(len(buf))}},
		}
		res, err := (Parser{}).DiscoverBoundaries(rd, hints, &core.Image{})
		if err != nil {
			t.Fatal(err)
		}
		foundReset := false
		for _, fn := range res.Functions {
			if fn.Address == 0x08000000 {
				t.Fatalf("vector table base was emitted as a function: %+v", res.Functions)
			}
			if fn.Address == 0x08000020 {
				foundReset = true
			}
		}
		if !foundReset || len(res.Functions) < 2 {
			t.Fatalf("expected Reset_Handler and helper to be seeded, got %+v", res.Functions)
		}
	})

	t.Run("entry_points_to_vector_table", func(t *testing.T) {
		buf := make([]byte, 0x60)
		binary.LittleEndian.PutUint32(buf[0:4], 0x20005000) // initial SP
		binary.LittleEndian.PutUint32(buf[4:8], 0x08000041) // Reset_Handler (Thumb)
		binary.LittleEndian.PutUint32(buf[8:12], 0x08000051)
		// Reset at 0x08000040: b .
		binary.LittleEndian.PutUint16(buf[0x40:0x42], 0xe7fe)
		// NMI at 0x08000050: b .
		binary.LittleEndian.PutUint16(buf[0x50:0x52], 0xe7fe)

		entry := uint64(0x08000000)
		rd, _ := core.NewByteReader("flash", bytes.NewReader(buf), int64(len(buf)))
		rd, _ = rd.WithOrder(core.LittleEndian)
		hints := core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x08000000, Offset: 0, Size: uint64(len(buf))}},
		}
		res, err := (Parser{}).DiscoverBoundaries(rd, hints, &core.Image{Entry: &entry})
		if err != nil {
			t.Fatal(err)
		}
		foundReset := false
		for _, fn := range res.Functions {
			if fn.Address == 0x08000000 {
				t.Fatalf("vector table base was emitted as ARM entry function: %+v", res.Functions)
			}
			if fn.Address == 0x08000040 && fn.Mode == "thumb" {
				foundReset = true
			}
		}
		if !foundReset {
			t.Fatalf("expected Reset_Handler 0x08000040 in thumb mode, got %+v", res.Functions)
		}
	})
}
