package language

import (
	"fmt"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// WriteReport formats a LanguageReport for inspect text output. The common
// fields are written first, then each language-owned detail writes its own
// section. Callers never switch on concrete language report types.
func WriteReport(w io.Writer, report *core.LanguageReport) {
	if report == nil || w == nil {
		return
	}
	fmt.Fprintf(w, "Language: %s (%s)\n", report.Language, report.Confidence)
	if report.Runtime != "" {
		fmt.Fprintf(w, "Compiler: %s\n", report.Runtime)
	}
	for _, evidence := range report.Evidence {
		fmt.Fprintf(w, "Evidence [%s]: %s\n", evidence.Source, evidence.Detail)
	}
	if abi := report.ABI; abi != nil {
		parts := []string{fmt.Sprintf("%d argument registers", len(abi.Registers.Arguments))}
		if abi.Registers.Return != "" {
			parts = append(parts, "return "+abi.Registers.Return)
		}
		if abi.NoCalleeSave {
			parts = append(parts, "no callee-saved")
		}
		fmt.Fprintf(w, "ABI: language override (%s)\n", strings.Join(parts, ", "))
	}
	if model := report.Strings; model != nil {
		termination := "length-delimited"
		switch model.Layout {
		case core.StringLayoutNulTerminated:
			termination = "nul-terminated"
		case core.StringLayoutCFStringOrNul:
			termination = "CFString or NUL-terminated"
		}
		fmt.Fprintf(w, "Strings: %s (%s, %s)\n", model.Layout, model.Encoding, termination)
	}
	for _, detail := range report.Details {
		if detail != nil {
			detail.WriteText(w)
		}
	}
	for _, note := range report.Notes {
		fmt.Fprintf(w, "Language note: %s\n", note)
	}
}
