package structrecover

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func TestClassBasesPEIATAndStructuralFallback(t *testing.T) {
	// Build a minimal .rdata image containing _ZTI4Both (__vmi_class_type_info)
	// with two bases: _ZTI4Left at offset 0 and _ZTI5Right at offset 16.
	const (
		rdataVA    = uint64(0x140003000)
		ztiBothVA  = uint64(0x140003158)
		ztiLeftVA  = uint64(0x140003198)
		ztiRightVA = uint64(0x1400031b0)
		iatSlotVA  = uint64(0x1400039a0)
	)
	raw := make([]byte, 0x200)
	off := int(ztiBothVA - rdataVA)
	binary.LittleEndian.PutUint64(raw[off+0:], iatSlotVA)  // vtable -> PE IAT slot
	binary.LittleEndian.PutUint64(raw[off+8:], 0)          // __type_name
	binary.LittleEndian.PutUint32(raw[off+16:], 0)         // __flags
	binary.LittleEndian.PutUint32(raw[off+20:], 2)         // __base_count = 2
	binary.LittleEndian.PutUint64(raw[off+24:], ztiLeftVA) // base[0].__base_type
	binary.LittleEndian.PutUint64(raw[off+32:], 0x0002)    // base[0]: offset=0, public
	binary.LittleEndian.PutUint64(raw[off+40:], ztiRightVA)
	binary.LittleEndian.PutUint64(raw[off+48:], 0x1002) // base[1]: offset=16, public

	makeArtifact := func(withIAT bool) *core.Artifact {
		img := &core.Image{
			Sections: []core.Section{{
				Name:           ".rdata",
				VirtualAddress: rdataVA,
				FileOffset:     0,
				FileSize:       uint64(len(raw)),
				MemorySize:     uint64(len(raw)),
			}},
			Symbols: []symbol.Symbol{
				{Name: "_ZTI4Both", Mangled: "_ZTI4Both", Address: ztiBothVA},
				{Name: "_ZTI4Left", Mangled: "_ZTI4Left", Address: ztiLeftVA},
				{Name: "_ZTI5Right", Mangled: "_ZTI5Right", Address: ztiRightVA},
			},
		}
		if withIAT {
			img.IATSlots = map[uint64]string{
				iatSlotVA: "_ZTVN10__cxxabiv121__vmi_class_type_infoE",
			}
		}
		reader, err := core.NewByteReader("test.rdata", bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatalf("NewByteReader failed: %v", err)
		}
		return &core.Artifact{
			Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
			Image:  img,
			Reader: reader,
		}
	}

	for _, withIAT := range []bool{true, false} {
		bases := ClassBases(makeArtifact(withIAT), "_ZN4Both")
		if len(bases) != 2 {
			t.Fatalf("withIAT=%v: ClassBases len = %d, want 2 (%+v)", withIAT, len(bases), bases)
		}
		if bases[0].Class != "_ZN4Left" || bases[0].Offset != 0 {
			t.Fatalf("withIAT=%v: base[0] = %+v, want _ZN4Left@0", withIAT, bases[0])
		}
		if bases[1].Class != "_ZN5Right" || bases[1].Offset != 16 {
			t.Fatalf("withIAT=%v: base[1] = %+v, want _ZN5Right@16", withIAT, bases[1])
		}
	}
}
