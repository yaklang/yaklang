package language

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/objc"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/swift"
)

func TestWriteReportDispatchesLanguageSections(t *testing.T) {
	report := &core.LanguageReport{
		Language:   core.LanguageSwift,
		Confidence: core.ConfidenceCertain,
		Runtime:    "Swift runtime",
		Strings:    &core.Strings{Layout: core.StringLayoutCFStringOrNul, Encoding: core.StringEncodingBytes},
		Details: []core.ReportDetail{
			&swift.Report{Types: []swift.Type{{Kind: "class", QualifiedName: "main.Foo", Address: 0x2000}}},
			&objc.Report{Classes: []objc.Class{{Name: "Demo", Address: 0x1000}}},
		},
		Notes: []string{"mixed image"},
	}
	var out bytes.Buffer
	WriteReport(&out, report)
	text := out.String()
	for _, want := range []string{
		"Language: swift (certain)",
		"Compiler: Swift runtime",
		"Strings: cfstring-or-nul (bytes, CFString or NUL-terminated)",
		"Swift: 1 types, 0 protocols, 0 conformances",
		"Class main.Foo (0x2000)",
		"Objective-C: 1 classes, 0 categories, 0 protocols, 0 selectors, 0 msgSend stubs",
		"Class Demo (0x1000)",
		"Language note: mixed image",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("report text missing %q:\n%s", want, text)
		}
	}
}
