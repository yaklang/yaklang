// Package symbol defines artifact symbols and the built-in C signature table.
// It has no dependency on the core package, so core types can embed symbols.
package symbol

import (
	"strconv"
	"strings"

	"github.com/ianlancetaylor/demangle"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol/funcdefs"
)

// SymbolKind classifies a named address from a file-format symbol table.
type SymbolKind string

const (
	SymbolFunction SymbolKind = "function"
	SymbolObject   SymbolKind = "object"
	SymbolUnknown  SymbolKind = "unknown"
)

// Symbol source values record which structure supplied a name. An empty source
// means the container's own symbol table.
const (
	SourcePCLNTab      = "pclntab"
	SourceRustDemangle = "rust-demangle"
)

// Convention records which calling convention a function follows. An empty
// value means the language layer's convention, and a language without an
// override keeps the platform convention. A function the language does not own,
// such as a Go .abi0 wrapper or a cgo function, is marked explicitly.
type Convention string

const (
	// ConventionPlatform marks a function that follows the platform ABI even
	// inside an image whose language has its own convention.
	ConventionPlatform Convention = "platform"
)

// Identity is the language-level decomposition of a symbol name. A language
// layer fills it when the encoded name carries more than a display string: a Go
// generic instantiation, a method receiver, a closure chain, or a
// compiler-generated function. Consumers can inspect it without importing a
// language loader.
type Identity struct {
	Package   string   `json:"package,omitempty"`
	Receiver  string   `json:"receiver,omitempty"`
	Function  string   `json:"function,omitempty"`
	Closure   string   `json:"closure,omitempty"`
	Family    string   `json:"family,omitempty"`
	TypeArgs  []string `json:"type_args,omitempty"`
	Generic   bool     `json:"generic,omitempty"`
	Synthetic bool     `json:"synthetic,omitempty"`
}

// Symbol is one named address from a file-format symbol or relocation table.
// Imported symbols may have Address zero when the format only names them.
//
// Name is the name a consumer should display. Mangled keeps the name exactly as
// the image stores it when a language layer rewrote Name: a Rust symbol is
// stored as _RNv... and displayed as crate::func, and a Go generic is stored as
// pkg.F[go.shape.int] and displayed as pkg.F[int]. A lookup accepts either form.
// Source names where the symbol came from: an empty value means the container's
// own symbol table, and "pclntab" means it was recovered from Go metadata.
type Symbol struct {
	Name       string     `json:"name"`
	Mangled    string     `json:"mangled,omitempty"`
	Address    uint64     `json:"address,omitempty"`
	Size       uint64     `json:"size,omitempty"`
	Kind       SymbolKind `json:"kind"`
	Imported   bool       `json:"imported,omitempty"`
	Library    string     `json:"library,omitempty"`
	Source     string     `json:"source,omitempty"`
	Convention Convention `json:"convention,omitempty"`
	Identity   *Identity  `json:"identity,omitempty"`
}

// At returns the symbol at address. An exact address match wins; a symbol with
// a size also matches addresses inside its range.
func At(symbols []Symbol, address uint64) (Symbol, bool) {
	for index := range symbols {
		item := &symbols[index]
		if item.Address == 0 {
			continue
		}
		if item.Address == address {
			return *item, true
		}
	}
	for index := range symbols {
		item := &symbols[index]
		if item.Imported || item.Size == 0 || item.Address == 0 || address < item.Address {
			continue
		}
		if address-item.Address < item.Size {
			return *item, true
		}
	}
	return Symbol{}, false
}

// Definition is one known C function signature.
type Definition = funcdefs.Definition

// Type and Param mirror the C signature types.
type (
	Type  = funcdefs.Type
	Param = funcdefs.Param
	Kind  = funcdefs.Kind
)

// C type kinds exposed through the unified symbol interface.
const (
	Void    = funcdefs.Void
	Int     = funcdefs.Int
	UInt    = funcdefs.UInt
	Size    = funcdefs.Size
	Pointer = funcdefs.Pointer
	String  = funcdefs.String
	Struct  = funcdefs.Struct
	Float   = funcdefs.Float
)

// Lookup returns a known C function signature.
func Lookup(name string) (Definition, bool) { return funcdefs.Lookup(name) }

// All returns every known C function signature.
func All() []Definition { return funcdefs.All() }

// MatchesName reports whether a caller-supplied function name names entry. A
// user types the language spelling, such as a C++ signature, while the image
// keeps the compiler-encoded name, so both spellings are compared after
// demangling and whitespace folding.
func MatchesName(entry Symbol, name string) bool {
	if entry.Name == name || entry.Mangled == name {
		return true
	}
	wanted := nameKey(name)
	if wanted == "" {
		return false
	}
	if nameKey(entry.Name) == wanted || (entry.Mangled != "" && nameKey(entry.Mangled) == wanted) {
		return true
	}
	if entry.Name != "" && looksEncoded(entry.Name) {
		if decoded := demangle.Filter(entry.Name); decoded != "" && nameKey(decoded) == wanted {
			return true
		}
	}
	if entry.Mangled != "" && looksEncoded(entry.Mangled) {
		if decoded := demangle.Filter(entry.Mangled); decoded != "" && nameKey(decoded) == wanted {
			return true
		}
	}
	return false
}

// nameKey folds the whitespace a demangler inserts around parameters, so a
// typed signature and the decoded one compare equal.
func nameKey(name string) string {
	return strings.Join(strings.Fields(name), "")
}

// looksEncoded reports whether a name is a C++ or Rust encoding a demangler can
// decode. A plain C name is left alone, so a focused scan does not pay for
// demangling every symbol of a large image.
func looksEncoded(name string) bool {
	return strings.HasPrefix(name, "_Z") || strings.HasPrefix(name, "__Z") || strings.HasPrefix(name, "_R")
}

// ClassScope returns the class scope of an Itanium C++ mangled method name.
// The final length-prefixed component is the method; the rest is the class.
// A const method and a non-const method of one class return the same scope:
// constness qualifies the member function, not the class. A name that is not a
// nested mangled name has no class scope.
func ClassScope(name string) string {
	prefix, components, rest, ok := splitMangled(name)
	if !ok {
		return ""
	}
	// Constructors and destructors have no name component of their own: the
	// encoding appends C1/C2/C3 or D0/D1/D2 directly after the class. Every
	// parsed component therefore belongs to the class.
	if ctorOrDtor(rest) {
		if len(components) == 0 {
			return ""
		}
	} else if len(components) < 2 {
		return ""
	} else {
		components = components[:len(components)-1]
	}
	var class strings.Builder
	class.WriteString(prefix)
	for _, component := range components {
		class.WriteString(strconv.Itoa(len(component)))
		class.WriteString(component)
	}
	return class.String()
}

// ClassSpelling returns the C++ spelling of a mangled class scope, such as
// "_ZN4node11Environment" to "node::Environment". A scope that does not
// demangle keeps an empty spelling.
func ClassSpelling(scope string) string {
	if scope == "" || !looksEncoded(scope) {
		return ""
	}
	const probe = "reifySpellingProbe"
	decoded := demangle.Filter(scope + strconv.Itoa(len(probe)) + probe + "Ev")
	if decoded == "" {
		return ""
	}
	const marker = "::reifySpellingProbe()"
	index := strings.Index(decoded, marker)
	if index <= 0 {
		return ""
	}
	return nameKey(decoded[:index])
}

// PointerParameter reports the C++ type of one parameter when the parameter is
// a pointer to an object, such as "node::Environment" for a
// "node::Environment *" argument. A free function that takes the object as a
// pointer observes the same class as a method this, and the mangled parameter
// type is the evidence that names it. A reference parameter is not an object
// pointer: the callee cannot rebind it to a subobject.
func PointerParameter(name, paramName string) (string, bool) {
	if name == "" || !strings.HasPrefix(paramName, "arg") || !looksEncoded(name) {
		return "", false
	}
	index, err := strconv.Atoi(strings.TrimPrefix(paramName, "arg"))
	if err != nil || index < 0 {
		return "", false
	}
	decoded := demangle.Filter(name)
	open := strings.Index(decoded, "(")
	close := strings.LastIndex(decoded, ")")
	if open < 0 || close <= open {
		return "", false
	}
	params := splitParameters(decoded[open+1 : close])
	if index >= len(params) {
		return "", false
	}
	param := nameKey(params[index])
	if !strings.HasSuffix(param, "*") {
		return "", false
	}
	param = strings.TrimSuffix(param, "*")
	param = strings.TrimPrefix(param, "const")
	if !classSpelling(param) {
		return "", false
	}
	return param, true
}

// classSpelling reports whether a demangled type names a C++ class. A builtin
// pointer (void*, int*) and a function or lambda type (parentheses, braces,
// templates) are not objects a class layout can name.
func classSpelling(name string) bool {
	if name == "" || strings.ContainsAny(name, "*(){}[]<>&, ") {
		return false
	}
	if strings.Contains(name, "::") {
		return true
	}
	first := name[0]
	return first >= 'A' && first <= 'Z'
}

// ParameterCount returns the number of explicit parameters in a demangled
// signature. A method's implicit this is not in the list, so a LowIR parameter
// count equal to this value means the function is free: arg0 is the first
// explicit parameter, not a this. A count one higher means arg0 is this.
func ParameterCount(name string) int {
	if name == "" || !looksEncoded(name) {
		return 0
	}
	decoded := demangle.Filter(name)
	open := strings.Index(decoded, "(")
	close := strings.LastIndex(decoded, ")")
	if open < 0 || close <= open {
		return 0
	}
	list := strings.TrimSpace(decoded[open+1 : close])
	if list == "" || list == "void" {
		return 0
	}
	return len(splitParameters(list))
}

// splitParameters splits a demangled parameter list on the commas that are not
// nested inside template arguments or parentheses.
func splitParameters(list string) []string {
	var params []string
	depth := 0
	start := 0
	for index, r := range list {
		switch r {
		case '<', '(', '[':
			depth++
		case '>', ')', ']':
			depth--
		case ',':
			if depth == 0 {
				params = append(params, list[start:index])
				start = index + 1
			}
		}
	}
	params = append(params, list[start:])
	return params
}

// IsCtorOrDtor reports whether a mangled name is a constructor or destructor.
// The encoding marks them with C1/C2/C3 or D0/D1/D2 where a method name would
// be length-prefixed.
func IsCtorOrDtor(name string) bool {
	_, _, rest, ok := splitMangled(name)
	return ok && ctorOrDtor(rest)
}

// splitMangled parses an Itanium nested name into its prefix, length-prefixed
// components and the encoding remainder (a method name or a ctor/dtor marker).
func splitMangled(name string) (prefix string, components []string, rest string, ok bool) {
	switch {
	case strings.HasPrefix(name, "_ZNK"): // const method
		prefix, name = "_ZN", name[len("_ZNK"):]
	case strings.HasPrefix(name, "__ZNK"):
		prefix, name = "__ZN", name[len("__ZNK"):]
	case strings.HasPrefix(name, "_ZN"):
		prefix, name = "_ZN", name[len("_ZN"):]
	case strings.HasPrefix(name, "__ZN"):
		prefix, name = "__ZN", name[len("__ZN"):]
	default:
		return "", nil, "", false
	}
	for len(name) > 0 && name[0] >= '0' && name[0] <= '9' {
		length := 0
		for len(name) > 0 && name[0] >= '0' && name[0] <= '9' {
			length = length*10 + int(name[0]-'0')
			name = name[1:]
		}
		if length <= 0 || length > len(name) {
			return "", nil, "", false
		}
		components = append(components, name[:length])
		name = name[length:]
	}
	return prefix, components, name, true
}

// ctorOrDtor reports whether an encoding remainder starts with a constructor
// or destructor marker. A method name is length-prefixed, so the marker can
// only appear at this position.
func ctorOrDtor(rest string) bool {
	if len(rest) < 2 {
		return false
	}
	switch rest[0] {
	case 'C':
		return rest[1] >= '1' && rest[1] <= '3'
	case 'D':
		return rest[1] >= '0' && rest[1] <= '2'
	}
	return false
}
