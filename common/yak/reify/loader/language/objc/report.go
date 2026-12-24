package objc

import (
	"fmt"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// WriteReportSection formats Objective-C metadata carried by a LanguageReport.
// It is called by language.WriteReport for the selected layer and for mixed
// images that retain Objective-C evidence beside another primary language.
func (ObjectiveC) WriteReportSection(w io.Writer, report *core.LanguageReport) {
	if w == nil || report == nil || report.ObjectiveC == nil {
		return
	}
	metadata := report.ObjectiveC
	fmt.Fprintf(w, "Objective-C: %d classes, %d categories, %d protocols, %d selectors, %d msgSend stubs\n",
		len(metadata.Classes), len(metadata.Categories), len(metadata.Protocols), len(metadata.Selectors), len(metadata.MsgSendStubs))
	writeReport(w, metadata)
}

// writeReport formats the recovered Objective-C metadata in human-readable
// form. A caller that only wants counts reads LanguageReport.ObjectiveC fields.
func writeReport(w io.Writer, report *core.ObjectiveCReport) {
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

func writeObjCMethods(w io.Writer, prefix, owner string, methods []core.ObjectiveCMethod) {
	for _, method := range methods {
		fmt.Fprintf(w, "  %s[%s %s] types=%q address=0x%x\n", prefix, owner, method.Name, method.Types, method.Address)
	}
}
