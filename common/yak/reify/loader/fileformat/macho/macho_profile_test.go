package macho

import (
	"bytes"
	"context"
	"debug/macho"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func buildUniversalFatMachO(t *testing.T, slices ...[]byte) []byte {
	t.Helper()
	type sliceMeta struct {
		cpu    macho.Cpu
		subCPU uint32
		offset uint32
		data   []byte
	}
	var metas []sliceMeta
	curOff := uint32(8 + len(slices)*20)
	curOff = (curOff + 0xfff) &^ 0xfff
	for _, s := range slices {
		cpu := macho.Cpu(binary.LittleEndian.Uint32(s[4:8]))
		sub := binary.LittleEndian.Uint32(s[8:12])
		metas = append(metas, sliceMeta{cpu: cpu, subCPU: sub, offset: curOff, data: s})
		curOff += uint32((len(s) + 0xfff) &^ 0xfff)
	}
	buf := make([]byte, curOff)
	binary.BigEndian.PutUint32(buf[0:4], macho.MagicFat)
	binary.BigEndian.PutUint32(buf[4:8], uint32(len(metas)))
	for i, m := range metas {
		off := 8 + i*20
		binary.BigEndian.PutUint32(buf[off:off+4], uint32(m.cpu))
		binary.BigEndian.PutUint32(buf[off+4:off+8], m.subCPU)
		binary.BigEndian.PutUint32(buf[off+8:off+12], m.offset)
		binary.BigEndian.PutUint32(buf[off+12:off+16], uint32(len(m.data)))
		binary.BigEndian.PutUint32(buf[off+16:off+20], 12)
		copy(buf[m.offset:], m.data)
	}
	return buf
}

func TestFatMachOSelectsRequestedArch(t *testing.T) {
	armSlice := thinFixture(t, macho.CpuArm64, 0)
	x64Slice := thinFixture(t, macho.CpuAmd64, 3)
	fat := buildUniversalFatMachO(t, armSlice, x64Slice)

	reader := newReader(t, fat)
	loader := Loader{}

	// Default prefers arm64
	defArt, err := loader.Load(context.Background(), reader)
	if err != nil {
		t.Fatalf("Load default failed: %v", err)
	}
	if defArt.Target.Architecture != core.ArchARM64 {
		t.Fatalf("default arch = %s, want arm64", defArt.Target.Architecture)
	}

	// Explicit amd64 selects amd64 slice
	x64Art, err := loader.LoadProfile(context.Background(), newReader(t, fat), core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.ArchAMD64},
	})
	if err != nil {
		t.Fatalf("LoadProfile amd64 failed: %v", err)
	}
	if x64Art.Target.Architecture != core.ArchAMD64 {
		t.Fatalf("LoadProfile(amd64) arch = %s, want amd64", x64Art.Target.Architecture)
	}

	chk, err := loader.CheckProfile(newReader(t, fat), core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.ArchAMD64},
	})
	if err != nil {
		t.Fatalf("CheckProfile amd64 failed: %v", err)
	}
	if chk.Target.Architecture != core.ArchAMD64 {
		t.Fatalf("CheckProfile(amd64) arch = %s, want amd64", chk.Target.Architecture)
	}

	// Missing requested slice fails cleanly
	if _, err := loader.LoadProfile(context.Background(), newReader(t, bytes.Clone(fat)), core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.Arch386},
	}); err == nil {
		t.Fatal("expected error for missing i386 slice in fat binary")
	}
}
