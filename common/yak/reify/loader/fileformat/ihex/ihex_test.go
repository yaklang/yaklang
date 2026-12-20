package ihex

import (
	"bytes"
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestLoad8086ExtendedSegmentAddress(t *testing.T) {
	// Type 02 extended segment 0x1000 -> base 0x10000 (20-bit segmented 8086 space).
	data := ":020000021000EC\n:0200000090CBA3\n:00000001FF\n"
	reader, err := core.NewByteReader("seg8086.hex", bytes.NewReader([]byte(data)), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := Loader{}.LoadProfile(context.Background(), reader, core.LoadOptions{
		Target: core.TargetOverrides{Arch: core.Arch8086, Bits: 16},
	})
	if err != nil {
		t.Fatalf("LoadProfile 8086 Type 02 failed: %v", err)
	}
	if artifact.Target.Architecture != core.Arch8086 || artifact.Target.Bits != 16 {
		t.Fatalf("target = %+v, want 8086/16", artifact.Target)
	}
	if len(artifact.Image.Sections) != 1 {
		t.Fatalf("sections = %d, want 1", len(artifact.Image.Sections))
	}
	sec := artifact.Image.Sections[0]
	if sec.VirtualAddress != 0x10000 || sec.MemorySize != 2 {
		t.Fatalf("section = va:0x%x size:%d, want va:0x10000 size:2", sec.VirtualAddress, sec.MemorySize)
	}
}
