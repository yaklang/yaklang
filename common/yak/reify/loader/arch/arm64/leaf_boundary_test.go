package arm64

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestDiscoverBoundariesRecoversUnreferencedLeaf(t *testing.T) {
	// 0x10000: ret (ends previous function)
	// 0x10004: mov w8, #7; madd w0, w0, w0, w8; ret (unreferenced leaf, no prologue)
	code := make([]byte, 0x20)
	binary.LittleEndian.PutUint32(code[0x00:], 0xd65f03c0) // ret
	binary.LittleEndian.PutUint32(code[0x04:], 0x528000e8) // mov w8, #7
	binary.LittleEndian.PutUint32(code[0x08:], 0x1b002000) // madd w0, w0, w0, w8
	binary.LittleEndian.PutUint32(code[0x0c:], 0xd65f03c0) // ret

	reader, err := core.NewByteReader("arm64-leaf", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x10000)
	image := &core.Image{Entry: &entry}
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x10000, Offset: 0, Size: uint64(len(code))}},
	}
	res, err := (Parser{}).DiscoverBoundariesWithContext(context.Background(), reader, hints, image)
	if err != nil {
		t.Fatal(err)
	}
	foundLeaf := false
	for _, fn := range res.Functions {
		if fn.Address == 0x10004 {
			foundLeaf = true
		}
	}
	if !foundLeaf {
		t.Fatalf("missing leaf boundary 0x10004 in %+v", res.Functions)
	}
}

func TestDiscoverBoundariesNearMaxUint64DoesNotWrap(t *testing.T) {
	code := make([]byte, 0x10)
	binary.LittleEndian.PutUint32(code[0x00:], 0xd65f03c0) // ret
	reader, err := core.NewByteReader("arm64-high", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	entry := ^uint64(0) - 0x0f
	image := &core.Image{Entry: &entry}
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: ^uint64(0) - 0x0f, Offset: 0, Size: 0x10}},
	}
	if _, err := (Parser{}).DiscoverBoundariesWithContext(context.Background(), reader, hints, image); err != nil {
		t.Fatal(err)
	}
}
