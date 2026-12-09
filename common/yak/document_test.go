package yak

import (
	"runtime/debug"
	"testing"

	"github.com/yaklang/yaklang/common/binx"
	"github.com/yaklang/yaklang/common/yak/yaklang"
)

func TestEngineToDocumentHelperWithVerboseInfo(t *testing.T) {
	// The documentation helper reflects over every registered script global and
	// enumerates methods via SafeReflectMethod (document.go). Recover here so
	// any future regression back to raw reflect.Type.Method(i) on pruned types
	// fails this test with a stack trace instead of aborting the test binary.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("EngineToDocumentHelperWithVerboseInfo panicked on reflection-pruned method metadata (see document.go:447): %v\n%s", r, debug.Stack())
		}
	}()
	engine := yaklang.New()
	docs := EngineToDocumentHelperWithVerboseInfo(engine)
	_ = docs
}

func TestDocumentHelperWithVerboseInfo(t *testing.T) {
	t.SkipNow()
	m := map[string]any{
		"BinaryRead": binx.BinaryRead,
	}
	docs := DocumentHelperWithVerboseInfo(m)
	_ = docs
}
