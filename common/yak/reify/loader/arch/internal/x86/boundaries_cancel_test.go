package x86

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestDiscoverBoundariesRespectsContextCancel(t *testing.T) {
	// 2 MiB of synthetic prologues (push rbp; mov rbp, rsp; ret; int3...)
	unit := []byte{0x55, 0x48, 0x89, 0xe5, 0xc3, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc}
	code := bytes.Repeat(unit, (2<<20)/len(unit))
	reader, err := core.NewByteReader("cancel.bin", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(len(code))}},
		Context:      canceled,
	}
	start := time.Now()
	_, err = discoverBoundaries(Profile64(), reader, hints, &core.Image{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("cancelled discoverBoundaries took %v", elapsed)
	}
}
