package dotnetmeta

import "strings"

// typeAttributes renders the common TypeDef flags. The list is stable so a
// textual report and a JSON report describe the same facts in the same order.
func typeAttributes(flags uint32) []string {
	var names []string
	switch flags & 0x7 {
	case 0:
		names = append(names, "internal")
	case 1:
		names = append(names, "public")
	case 2:
		names = append(names, "nested-public")
	case 3:
		names = append(names, "nested-private")
	case 4:
		names = append(names, "nested-family")
	case 5:
		names = append(names, "nested-assembly")
	case 6:
		names = append(names, "nested-famandassem")
	case 7:
		names = append(names, "nested-famorassem")
	}
	if flags&0x20 == 0 {
		names = append(names, "class")
	} else {
		names = append(names, "interface")
	}
	names = appendFlag(names, flags, 0x80, "abstract")
	names = appendFlag(names, flags, 0x100, "sealed")
	names = appendFlag(names, flags, 0x400, "specialname")
	names = appendFlag(names, flags, 0x800, "rtspecialname")
	names = appendFlag(names, flags, 0x1000, "import")
	names = appendFlag(names, flags, 0x2000, "serializable")
	names = appendFlag(names, flags, 0x4000, "windowsruntime")
	names = appendFlag(names, flags, 0x40000, "hassecurity")
	names = appendFlag(names, flags, 0x100000, "beforefieldinit")
	switch flags & 0x18 {
	case 0x08:
		names = append(names, "sequential")
	case 0x10:
		names = append(names, "explicit")
	}
	return names
}

// methodAttributes renders MethodDef flags and the implementation flags that
// change how the body must be read.
func methodAttributes(flags, impl uint16) []string {
	var names []string
	switch flags & 0x7 {
	case 0:
		names = append(names, "privatescope")
	case 1:
		names = append(names, "private")
	case 2:
		names = append(names, "famandassem")
	case 3:
		names = append(names, "assembly")
	case 4:
		names = append(names, "family")
	case 5:
		names = append(names, "famorassem")
	case 6:
		names = append(names, "public")
	}
	names = appendFlag16(names, flags, 0x10, "static")
	names = appendFlag16(names, flags, 0x20, "final")
	names = appendFlag16(names, flags, 0x40, "virtual")
	names = appendFlag16(names, flags, 0x80, "hidebysig")
	names = appendFlag16(names, flags, 0x100, "newslot")
	names = appendFlag16(names, flags, 0x200, "checkaccessonoverride")
	names = appendFlag16(names, flags, 0x400, "abstract")
	names = appendFlag16(names, flags, 0x800, "specialname")
	names = appendFlag16(names, flags, 0x1000, "rtspecialname")
	names = appendFlag16(names, flags, 0x2000, "pinvokeimpl")
	names = appendFlag16(names, flags, 0x4000, "hassecurity")
	names = appendFlag16(names, flags, 0x8000, "requiresecobject")
	switch impl & 0x03 {
	case 1:
		names = append(names, "native")
	case 2:
		names = append(names, "optil")
	case 3:
		names = append(names, "runtime")
	}
	names = appendFlag16(names, impl, 0x04, "unmanaged")
	names = appendFlag16(names, impl, 0x08, "noinlining")
	names = appendFlag16(names, impl, 0x10, "forwardref")
	names = appendFlag16(names, impl, 0x20, "synchronized")
	names = appendFlag16(names, impl, 0x40, "nooptimization")
	names = appendFlag16(names, impl, 0x80, "preservesig")
	names = appendFlag16(names, impl, 0x1000, "internalcall")
	return names
}

// fieldAttributes renders Field flags.
func fieldAttributes(flags uint16) []string {
	var names []string
	switch flags & 0x7 {
	case 0:
		names = append(names, "privatescope")
	case 1:
		names = append(names, "private")
	case 2:
		names = append(names, "famandassem")
	case 3:
		names = append(names, "assembly")
	case 4:
		names = append(names, "family")
	case 5:
		names = append(names, "famorassem")
	case 6:
		names = append(names, "public")
	}
	names = appendFlag16(names, flags, 0x10, "static")
	names = appendFlag16(names, flags, 0x20, "initonly")
	names = appendFlag16(names, flags, 0x40, "literal")
	names = appendFlag16(names, flags, 0x80, "notserialized")
	names = appendFlag16(names, flags, 0x200, "specialname")
	names = appendFlag16(names, flags, 0x400, "rtspecialname")
	names = appendFlag16(names, flags, 0x8000, "hasdefault")
	names = appendFlag16(names, flags, 0x100, "hasfieldrva")
	names = appendFlag16(names, flags, 0x1000, "hasfieldmarshal")
	names = appendFlag16(names, flags, 0x2000, "pinvokeimpl")
	return names
}

// CLIHeaderFlags renders the IMAGE_COR20_HEADER flags.
func CLIHeaderFlags(flags uint32) []string {
	var names []string
	names = appendFlag(names, flags, 0x1, "il-only")
	names = appendFlag(names, flags, 0x2, "32bit-required")
	names = appendFlag(names, flags, 0x4, "il-library")
	names = appendFlag(names, flags, 0x8, "strong-name-signed")
	names = appendFlag(names, flags, 0x10, "native-entrypoint")
	names = appendFlag(names, flags, 0x10000, "track-debug-data")
	return names
}

func appendFlag(names []string, flags uint32, mask uint32, name string) []string {
	if flags&mask != 0 {
		return append(names, name)
	}
	return names
}

func appendFlag16(names []string, flags uint16, mask uint16, name string) []string {
	if flags&mask != 0 {
		return append(names, name)
	}
	return names
}

// joinAttributes is used by tests and text output that needs one line.
func joinAttributes(attributes []string) string { return strings.Join(attributes, " ") }
