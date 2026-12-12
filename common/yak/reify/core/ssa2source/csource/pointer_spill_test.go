package csource

import "testing"

func TestPointerSpillStorage(t *testing.T) {
	for _, tc := range []struct {
		name        string
		width       uint16
		extra       int
		read        *CType
		debug, want bool
	}{
		{"saved", 64, 0, voidPointerCType(), false, true},
		{"partial", 32, 0, voidPointerCType(), false, false},
		{"mixed", 64, 0, unsignedType(8), false, false},
		{"address", 64, 1, voidPointerCType(), false, false},
		{"debug", 64, 0, voidPointerCType(), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local := &ssaLocal{Name: "slot_20", Offset: -32, Local: &Local{Type: signedType(8), Size: 8}}
			e := &ssaEmitter{p: &platform{pointerSize: 8}, model: &Model{HasDWARF: tc.debug}, locals: []*ssaLocal{local}}
			info := addressInfo{local: local, base: "frame", disp: -32}
			local.noteSpill(info, 64, voidPointerCType(), true)
			local.noteSpill(info, tc.width, tc.read, false)
			e.planPointerSpills(map[string]*valueNameUse{"slot_20": {writes: 1, pointer: 1, all: 2 + tc.extra}})
			if isVoidPointerCType(local.declarationType()) != tc.want || isVoidPointerCType(e.lvalueType(info, unsignedType(8))) != tc.want || !integerCType(local.Local.Type) {
				t.Fatalf("slot %+v", local)
			}
		})
	}
}
