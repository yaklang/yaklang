package swift

import (
	"fmt"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// WriteReportSection formats Swift metadata carried by a LanguageReport. It is
// called by language.WriteReport, keeping language-specific presentation out
// of the command and the root API.
func (Swift) WriteReportSection(w io.Writer, report *core.LanguageReport) {
	if w == nil || report == nil || report.Swift == nil {
		return
	}
	metadata := report.Swift
	fmt.Fprintf(w, "Swift: %d types, %d protocols, %d conformances\n",
		len(metadata.Types), len(metadata.Protocols), len(metadata.Conformances))
	writeReport(w, metadata)
}

func writeReport(w io.Writer, report *core.SwiftReport) {
	if w == nil || report == nil {
		return
	}
	if len(report.Modules) > 0 {
		fmt.Fprintf(w, "Swift modules: %s\n", strings.Join(report.Modules, ", "))
	}
	for _, item := range report.Types {
		kind := item.Kind
		if kind != "" {
			kind = strings.ToUpper(kind[:1]) + kind[1:]
		}
		fmt.Fprintf(w, "%s %s (0x%x)", kind, item.QualifiedName, item.Address)
		if item.Module != "" {
			fmt.Fprintf(w, " module=%s", item.Module)
		}
		if item.Superclass != "" {
			fmt.Fprintf(w, " superclass=%s", item.Superclass)
		}
		fmt.Fprintln(w)
		for _, field := range item.Fields {
			fmt.Fprintf(w, "  field %s: %s\n", field.Name, field.Type)
		}
		if len(item.Protocols) > 0 {
			fmt.Fprintf(w, "  protocols: %s\n", strings.Join(item.Protocols, ", "))
		}
	}
	for _, item := range report.Protocols {
		fmt.Fprintf(w, "Protocol %s (0x%x)", item.QualifiedName, item.Address)
		if item.NumRequirements > 0 || item.NumRequirementsInSignature > 0 {
			fmt.Fprintf(w, " requirements=%d signature=%d", item.NumRequirements, item.NumRequirementsInSignature)
		}
		fmt.Fprintln(w)
		if len(item.AssociatedTypes) > 0 {
			fmt.Fprintf(w, "  associated types: %s\n", strings.Join(item.AssociatedTypes, ", "))
		}
	}
	if len(report.Conformances) > 0 {
		fmt.Fprintf(w, "Swift conformances: %d\n", len(report.Conformances))
		for _, item := range report.Conformances {
			if item.Address != 0 {
				fmt.Fprintf(w, "  %s : %s (0x%x)\n", item.Type, item.Protocol, item.Address)
			} else {
				fmt.Fprintf(w, "  %s : %s\n", item.Type, item.Protocol)
			}
		}
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "Swift warning: %s\n", warning)
	}
}
