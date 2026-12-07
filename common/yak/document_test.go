package yak

import (
	"runtime/debug"
	"testing"

	"github.com/yaklang/yaklang/common/binx"
	"github.com/yaklang/yaklang/common/yak/yaklang"
)

func TestEngineToDocumentHelperWithVerboseInfo(t *testing.T) {
	// The documentation helper reflects over every registered script global and
	// calls reflect.Type.Method(i) (document.go:447). A release build that
	// prunes reflect-only exported methods makes that reflect metadata invalid
	// and panics; recover here so the whole test binary (and the other
	// reflection-pruning anchors) keeps running and reports the exact failure.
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
