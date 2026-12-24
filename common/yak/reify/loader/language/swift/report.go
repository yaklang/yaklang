package swift

import (
	"fmt"
	"io"
	"strings"
)

// ReportKey returns the JSON field name under LanguageReport.
func (Report) ReportKey() string { return "swift" }

// WriteText formats Swift metadata for inspect text output.
func (r *Report) WriteText(w io.Writer) {
	if w == nil || r == nil {
		return
	}
	fmt.Fprintf(w, "Swift: %d types, %d protocols, %d conformances\n",
		len(r.Types), len(r.Protocols), len(r.Conformances))
	writeReport(w, r)
}

// ReportNotes returns LanguageReport notes for Swift warnings.
func (r *Report) ReportNotes() []string {
	if r == nil || len(r.Warnings) == 0 {
		return nil
	}
	notes := make([]string, 0, len(r.Warnings))
	for _, warning := range r.Warnings {
		notes = append(notes, "swift metadata: "+warning)
	}
	return notes
}

// Report is the compiler-owned Swift ABI metadata recovered from Mach-O
// __swift5_* sections. It is attached to core.LanguageReport as a ReportDetail
// so consumers read Swift facts through the language layer.
type Report struct {
	Modules      []string      `json:"modules,omitempty"`
	Types        []Type        `json:"types,omitempty"`
	Protocols    []Protocol    `json:"protocols,omitempty"`
	Conformances []Conformance `json:"conformances,omitempty"`
	Warnings     []string      `json:"warnings,omitempty"`
}

// Type is one nominal type context descriptor (class, struct or enum).
type Type struct {
	Kind          string   `json:"kind"`
	Name          string   `json:"name"`
	QualifiedName string   `json:"qualified_name,omitempty"`
	Module        string   `json:"module,omitempty"`
	Address       uint64   `json:"address,omitempty"`
	Superclass    string   `json:"superclass,omitempty"`
	Fields        []Field  `json:"fields,omitempty"`
	Protocols     []string `json:"protocols,omitempty"`
}

// Field is one field record from a type's field descriptor.
type Field struct {
	Name  string `json:"name"`
	Type  string `json:"type,omitempty"`
	Flags uint32 `json:"flags,omitempty"`
}

// Protocol is one Swift protocol descriptor.
type Protocol struct {
	Name                       string   `json:"name"`
	QualifiedName              string   `json:"qualified_name,omitempty"`
	Module                     string   `json:"module,omitempty"`
	Address                    uint64   `json:"address,omitempty"`
	AssociatedTypes            []string `json:"associated_types,omitempty"`
	NumRequirements            uint32   `json:"num_requirements,omitempty"`
	NumRequirementsInSignature uint32   `json:"num_requirements_in_signature,omitempty"`
}

// Conformance is one protocol conformance record from __swift5_proto.
type Conformance struct {
	Type     string `json:"type"`
	Protocol string `json:"protocol"`
	Address  uint64 `json:"address,omitempty"`
}

func writeReport(w io.Writer, report *Report) {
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
