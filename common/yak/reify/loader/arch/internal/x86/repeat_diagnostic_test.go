package x86

import (
	"bytes"
	"context"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func liftRepeat(t *testing.T, src string) *core.ParseResult {
	t.Helper()
	code, err := hex.DecodeString(src + "c3")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := core.NewByteReader("repeat", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	result, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchAMD64, OS: core.OSLinux, Bits: 64},
		Address: 0x4000, Reader: reader,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestREPWriteDiagnostic(t *testing.T) {
	for _, code := range []string{
		"f3a4", "f366a5", "f3a5", "f348a5",
		"f3aa", "f366ab", "f3ab", "f348ab",
	} {
		r := liftRepeat(t, "90"+code)
		if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "x86-rep-unmodeled" ||
			!strings.Contains(r.Diagnostics[0].Message, "0x4001") {
			t.Fatalf("%s: %v", code, r.Diagnostics)
		}
	}
	for _, code := range []string{"48a5", "48ab", "f390"} {
		if r := liftRepeat(t, code); len(r.Diagnostics) != 0 {
			t.Fatalf("%s: %v", code, r.Diagnostics)
		}
	}
}

func TestTruncatedREPDiagnosticKeepsPartial(t *testing.T) {
	d := diagnostics{profile: Profile64()}
	for i := 0; i < maxDiagnostics; i++ {
		d.add("note", "earlier instruction")
	}
	d.report(core.Diagnostic{Code: "x86-rep-unmodeled", Partial: true})
	items := d.finish()
	if last := items[len(items)-1]; last.Code != "diagnostics-truncated" || !last.Partial {
		t.Fatalf("lost partial marker: %+v", last)
	}
}
