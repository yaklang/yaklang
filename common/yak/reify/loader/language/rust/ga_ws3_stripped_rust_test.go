package rust

import (
	"bytes"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestWS3StrippedRustRodataDetection(t *testing.T) {
	rodata := []byte("hello\x00library/std/src/panicking.rs\x00")
	r, err := core.NewByteReader("stripped-rust", bytes.NewReader(rodata), int64(len(rodata)))
	if err != nil {
		t.Fatal(err)
	}
	a := artifact(t, core.Section{Name: ".rodata", FileOffset: 0, FileSize: uint64(len(rodata))})
	a.Reader = r
	rep := (Rust{}).Detect(a)
	if rep == nil || rep.Language != core.LanguageRust {
		t.Fatalf("expected stripped Rust detection from .rodata, got %+v", rep)
	}

	// Presence of an embedded JS runtime section (.bun) suppresses stripped Rust fallback.
	aBun := artifact(t,
		core.Section{Name: ".rodata", FileOffset: 0, FileSize: uint64(len(rodata))},
		core.Section{Name: ".bun", FileOffset: 0, FileSize: 16},
	)
	aBun.Reader = r
	if rep := (Rust{}).Detect(aBun); rep != nil {
		t.Fatalf("expected .bun host not to trigger stripped Rust fallback, got %+v", rep)
	}
}
