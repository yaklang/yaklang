package language

import (
	"fmt"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// reportSection is implemented by a language layer that contributes structured
// metadata beyond the common LanguageReport fields. WriteReport calls every
// registered layer that implements it, so callers do not switch on
// language-specific report fields.
type reportSection interface {
	WriteReportSection(io.Writer, *core.LanguageReport)
}

// WriteReport formats a LanguageReport for inspect text output. The common
// fields are written first, then each language layer formats its own section
// when the report carries that layer's structured data.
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
	for _, layer := range languages {
		if section, ok := layer.(reportSection); ok {
			section.WriteReportSection(w, report)
		}
	}
	for _, note := range report.Notes {
		fmt.Fprintf(w, "Language note: %s\n", note)
	}
}
