package objc

import (
	"fmt"
	"io"
	"strings"
)

// ReportKey returns the JSON field name under LanguageReport.
func (Report) ReportKey() string { return "objc" }

// WriteText formats the Objective-C metadata for inspect text output.
func (r *Report) WriteText(w io.Writer) {
	if w == nil || r == nil {
		return
	}
	fmt.Fprintf(w, "Objective-C: %d classes, %d categories, %d protocols, %d selectors, %d msgSend stubs\n",
		len(r.Classes), len(r.Categories), len(r.Protocols), len(r.Selectors), len(r.MsgSendStubs))
	writeReport(w, r)
}

// ReportNotes returns LanguageReport notes for Objective-C warnings.
func (r *Report) ReportNotes() []string {
	if r == nil || len(r.Warnings) == 0 {
		return nil
	}
	notes := make([]string, 0, len(r.Warnings))
	for _, warning := range r.Warnings {
		notes = append(notes, "objc metadata: "+warning)
	}
	return notes
}

// Report is the compiler-owned Objective-C runtime metadata recovered from
// Mach-O sections. It is attached to core.LanguageReport as a ReportDetail so
// callers read it through the language layer instead of parsing sections.
// Every slice is ordered by name or address to keep JSON and text output
// deterministic.
type Report struct {
	ImageInfo    *ImageInfo    `json:"image_info,omitempty"`
	Classes      []Class       `json:"classes,omitempty"`
	Categories   []Category    `json:"categories,omitempty"`
	Protocols    []Protocol    `json:"protocols,omitempty"`
	Selectors    []Selector    `json:"selectors,omitempty"`
	MsgSendStubs []MsgSendStub `json:"msg_send_stubs,omitempty"`
	ClassRefs    []string      `json:"class_refs,omitempty"`
	Warnings     []string      `json:"warnings,omitempty"`
}

// ImageInfo is the payload of the __objc_imageinfo section.
type ImageInfo struct {
	Version uint32 `json:"version"`
	Flags   uint32 `json:"flags"`
}

// Method is one method list entry. Address is the IMP; protocol
// method lists normally leave it zero. Selector is the method name.
type Method struct {
	Name    string `json:"name"`
	Types   string `json:"types,omitempty"`
	Address uint64 `json:"address,omitempty"`
}

// Property is one property list entry.
type Property struct {
	Name       string `json:"name"`
	Attributes string `json:"attributes,omitempty"`
}

// Ivar is one instance variable record. Offset is the byte offset
// read through ivar_t.offset, and Alignment is the raw alignment field.
type Ivar struct {
	Name      string `json:"name"`
	Type      string `json:"type,omitempty"`
	Offset    uint32 `json:"offset,omitempty"`
	Size      uint32 `json:"size,omitempty"`
	Alignment uint32 `json:"alignment,omitempty"`
}

// Metaclass is the class object paired with an Class.
// Class methods live on the class's ClassMethods field; this value records the
// metaclass address, flags, size and superclass.
type Metaclass struct {
	Name          string `json:"name,omitempty"`
	Address       uint64 `json:"address,omitempty"`
	Superclass    string `json:"superclass,omitempty"`
	Flags         uint32 `json:"flags,omitempty"`
	InstanceStart uint32 `json:"instance_start,omitempty"`
	InstanceSize  uint32 `json:"instance_size,omitempty"`
}

// Class is one class_t and its class_ro_t data.
type Class struct {
	Name              string     `json:"name"`
	Address           uint64     `json:"address,omitempty"`
	Superclass        string     `json:"superclass,omitempty"`
	SuperclassAddress uint64     `json:"superclass_address,omitempty"`
	Flags             uint32     `json:"flags,omitempty"`
	InstanceStart     uint32     `json:"instance_start,omitempty"`
	InstanceSize      uint32     `json:"instance_size,omitempty"`
	Methods           []Method   `json:"methods,omitempty"`
	ClassMethods      []Method   `json:"class_methods,omitempty"`
	Properties        []Property `json:"properties,omitempty"`
	ClassProperties   []Property `json:"class_properties,omitempty"`
	Ivars             []Ivar     `json:"ivars,omitempty"`
	Protocols         []string   `json:"protocols,omitempty"`
	Metaclass         *Metaclass `json:"metaclass,omitempty"`
}

// Category is one category_t record. Class is the extended class
// name and Name is the category name.
type Category struct {
	Name            string     `json:"name"`
	Class           string     `json:"class"`
	Address         uint64     `json:"address,omitempty"`
	ClassAddress    uint64     `json:"class_address,omitempty"`
	Methods         []Method   `json:"methods,omitempty"`
	ClassMethods    []Method   `json:"class_methods,omitempty"`
	Properties      []Property `json:"properties,omitempty"`
	ClassProperties []Property `json:"class_properties,omitempty"`
	Protocols       []string   `json:"protocols,omitempty"`
}

// Protocol is one protocol_t record.
type Protocol struct {
	Name                    string     `json:"name"`
	Address                 uint64     `json:"address,omitempty"`
	Protocols               []string   `json:"protocols,omitempty"`
	InstanceMethods         []Method   `json:"instance_methods,omitempty"`
	ClassMethods            []Method   `json:"class_methods,omitempty"`
	OptionalInstanceMethods []Method   `json:"optional_instance_methods,omitempty"`
	OptionalClassMethods    []Method   `json:"optional_class_methods,omitempty"`
	Properties              []Property `json:"properties,omitempty"`
	ClassProperties         []Property `json:"class_properties,omitempty"`
}

// Selector is one selector string referenced by the image. Address
// is the selector string; RefAddress is the __objc_selrefs slot when known.
type Selector struct {
	Name       string `json:"name"`
	Address    uint64 `json:"address,omitempty"`
	RefAddress uint64 `json:"ref_address,omitempty"`
}

// MsgSendStub maps an __objc_stubs entry to its selector.
type MsgSendStub struct {
	Address  uint64 `json:"address"`
	Selector string `json:"selector"`
}

// writeReport formats the recovered Objective-C metadata in human-readable
// form. A caller that only wants counts reads Report fields through
// LanguageReport.Detail("objc").
func writeReport(w io.Writer, report *Report) {
	if w == nil || report == nil {
		return
	}
	if info := report.ImageInfo; info != nil {
		fmt.Fprintf(w, "Objective-C image info: version=%d flags=0x%x\n", info.Version, info.Flags)
	}
	for _, class := range report.Classes {
		fmt.Fprintf(w, "Class %s (0x%x)", class.Name, class.Address)
		if class.Superclass != "" {
			if class.SuperclassAddress != 0 {
				fmt.Fprintf(w, " : %s (0x%x)", class.Superclass, class.SuperclassAddress)
			} else {
				fmt.Fprintf(w, " : %s", class.Superclass)
			}
		}
		fmt.Fprintln(w)
		fmt.Fprintf(w, "  flags=0x%x instance_start=%d instance_size=%d\n", class.Flags, class.InstanceStart, class.InstanceSize)
		if meta := class.Metaclass; meta != nil {
			fmt.Fprintf(w, "  metaclass: %s", meta.Name)
			if meta.Address != 0 {
				fmt.Fprintf(w, " (0x%x)", meta.Address)
			}
			if meta.Superclass != "" {
				fmt.Fprintf(w, " : %s", meta.Superclass)
			}
			fmt.Fprintf(w, " flags=0x%x\n", meta.Flags)
		}
		for _, ivar := range class.Ivars {
			fmt.Fprintf(w, "  ivar %s: %s @ offset=%d size=%d alignment=%d\n",
				ivar.Name, ivar.Type, ivar.Offset, ivar.Size, ivar.Alignment)
		}
		for _, property := range class.Properties {
			fmt.Fprintf(w, "  property %s (%s)\n", property.Name, property.Attributes)
		}
		for _, property := range class.ClassProperties {
			fmt.Fprintf(w, "  class property %s (%s)\n", property.Name, property.Attributes)
		}
		if len(class.Protocols) > 0 {
			fmt.Fprintf(w, "  protocols: %s\n", strings.Join(class.Protocols, ", "))
		}
		for _, method := range class.Methods {
			fmt.Fprintf(w, "  -[%s %s] types=%q address=0x%x\n", class.Name, method.Name, method.Types, method.Address)
		}
		for _, method := range class.ClassMethods {
			fmt.Fprintf(w, "  +[%s %s] types=%q address=0x%x\n", class.Name, method.Name, method.Types, method.Address)
		}
	}
	for _, category := range report.Categories {
		fmt.Fprintf(w, "Category %s on %s (0x%x)", category.Name, category.Class, category.Address)
		if category.ClassAddress != 0 {
			fmt.Fprintf(w, " class=0x%x", category.ClassAddress)
		}
		fmt.Fprintln(w)
		if len(category.Protocols) > 0 {
			fmt.Fprintf(w, "  protocols: %s\n", strings.Join(category.Protocols, ", "))
		}
		for _, property := range category.Properties {
			fmt.Fprintf(w, "  property %s (%s)\n", property.Name, property.Attributes)
		}
		for _, property := range category.ClassProperties {
			fmt.Fprintf(w, "  class property %s (%s)\n", property.Name, property.Attributes)
		}
		for _, method := range category.Methods {
			fmt.Fprintf(w, "  -[%s(%s) %s] types=%q address=0x%x\n",
				category.Class, category.Name, method.Name, method.Types, method.Address)
		}
		for _, method := range category.ClassMethods {
			fmt.Fprintf(w, "  +[%s(%s) %s] types=%q address=0x%x\n",
				category.Class, category.Name, method.Name, method.Types, method.Address)
		}
	}
	for _, protocol := range report.Protocols {
		fmt.Fprintf(w, "Protocol %s (0x%x)\n", protocol.Name, protocol.Address)
		if len(protocol.Protocols) > 0 {
			fmt.Fprintf(w, "  inherits: %s\n", strings.Join(protocol.Protocols, ", "))
		}
		for _, property := range protocol.Properties {
			fmt.Fprintf(w, "  property %s (%s)\n", property.Name, property.Attributes)
		}
		for _, property := range protocol.ClassProperties {
			fmt.Fprintf(w, "  class property %s (%s)\n", property.Name, property.Attributes)
		}
		writeObjCMethods(w, "-", protocol.Name, protocol.InstanceMethods)
		writeObjCMethods(w, "+", protocol.Name, protocol.ClassMethods)
		writeObjCMethods(w, "-?", protocol.Name, protocol.OptionalInstanceMethods)
		writeObjCMethods(w, "+?", protocol.Name, protocol.OptionalClassMethods)
	}
	if len(report.Selectors) > 0 {
		names := make([]string, 0, len(report.Selectors))
		for _, selector := range report.Selectors {
			names = append(names, selector.Name)
		}
		fmt.Fprintf(w, "Selectors (%d): %s\n", len(names), strings.Join(names, ", "))
	}
	for _, stub := range report.MsgSendStubs {
		fmt.Fprintf(w, "msgSend stub 0x%x -> %s\n", stub.Address, stub.Selector)
	}
	if len(report.ClassRefs) > 0 {
		fmt.Fprintf(w, "Referenced classes: %s\n", strings.Join(report.ClassRefs, ", "))
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "Objective-C warning: %s\n", warning)
	}
}

func writeObjCMethods(w io.Writer, prefix, owner string, methods []Method) {
	for _, method := range methods {
		fmt.Fprintf(w, "  %s[%s %s] types=%q address=0x%x\n", prefix, owner, method.Name, method.Types, method.Address)
	}
}
