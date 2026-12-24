// Package symbol defines artifact symbols and the built-in C signature table.
// It has no dependency on the core package, so core types can embed symbols.
package symbol

import (
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol/funcdefs"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/cpp"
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
	SourceSymtab        = "symtab"
	SourceDynsym        = "dynsym"
	SourceRelocation    = "relocation"
	SourcePLT           = "plt"
	SourceDebuglink     = "debuglink"
	SourcePCLNTab       = "pclntab"
	SourceRustDemangle  = "rust-demangle"
	SourceDotNetMeta    = "dotnet-metadata"
	SourceObjCMetadata  = "objc-metadata"
	SourceSwiftDemangle = "swift-demangle"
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
	Dynamic    bool       `json:"dynamic,omitempty"`
	Library    string     `json:"library,omitempty"`
	Source     string     `json:"source,omitempty"`
	Convention Convention `json:"convention,omitempty"`
	Identity   *Identity  `json:"identity,omitempty"`
	// Container reports that the symbol was already present in the container
	// before a language layer rewrote its name or provenance. It is internal
	// bookkeeping and does not change the inspect JSON shape.
	Container bool `json:"-"`
}

// DemangledName returns the readable form of an encoded C++ symbol. ok is
// false when the name is not an Itanium-encoded C++ name or demangling leaves
// it unchanged, so a caller can keep the original as the display name.
func DemangledName(name string) (string, bool) {
	if name == "" || !cpp.Encoded(name) {
		return "", false
	}
	text := cpp.Demangle(name)
	if text == "" || text == name {
		return "", false
	}
	return text, true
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
	if entry.Name != "" && cpp.Encoded(entry.Name) {
		if decoded := cpp.Demangle(entry.Name); decoded != "" && nameKey(decoded) == wanted {
			return true
		}
	}
	if entry.Mangled != "" && cpp.Encoded(entry.Mangled) {
		if decoded := cpp.Demangle(entry.Mangled); decoded != "" && nameKey(decoded) == wanted {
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

// ClassScope returns the class scope of an Itanium C++ mangled method name.
// The final component is the method; the rest is the class. A const method and
// a non-const method of one class return the same scope: constness qualifies
// the member function, not the class. A name that is not a nested mangled name
// has no class scope.
func ClassScope(name string) string {
	prefix, components, rest, ok := splitMangled(name)
	if !ok || len(components) == 0 {
		return ""
	}
	// Template arguments follow the last component and the method name comes
	// after them, so the parsed prefix encloses the class. Reporting it would
	// name the namespace the template lives in.
	if strings.HasPrefix(rest, "I") {
		return ""
	}
	switch {
	case ctorOrDtor(rest):
		// Constructors and destructors have no name component of their own:
		// the encoding appends C1/C2/C3 or D0/D1/D2 right after the class, so
		// every parsed component belongs to the class.
	case operatorName(rest):
		// An operator name is not length-prefixed; the parsed components end
		// with the class the operator belongs to.
	case len(components) < 2:
		return ""
	default:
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

// operatorName reports whether an encoding remainder starts with an Itanium
// operator name. Operator names are two lowercase letters, while a method name
// is length-prefixed and a constructor or destructor starts with C or D.
func operatorName(rest string) bool {
	return len(rest) > 0 && rest[0] >= 'a' && rest[0] <= 'z'
}

var (
	classSpellingCache sync.Map
	classSpellingCount atomic.Int64
)

const maxClassSpellingCache = 8192

// ClassSpelling returns the C++ spelling of a mangled class scope, such as
// "_ZN4node11Environment" to "node::Environment". A scope that does not
// demangle keeps an empty spelling.
func ClassSpelling(scope string) string {
	if scope == "" || !cpp.Encoded(scope) {
		return ""
	}
	if cached, ok := classSpellingCache.Load(scope); ok {
		return cached.(string)
	}
	const probe = "reifySpellingProbe"
	decoded := cpp.Demangle(scope + strconv.Itoa(len(probe)) + probe + "Ev")
	spelling := ""
	const marker = "::reifySpellingProbe()"
	if index := strings.Index(decoded, marker); index > 0 {
		spelling = nameKey(decoded[:index])
	}
	if classSpellingCount.Load() < maxClassSpellingCache {
		if _, loaded := classSpellingCache.LoadOrStore(scope, spelling); !loaded {
			classSpellingCount.Add(1)
		}
	}
	return spelling
}

// PointerParameter reports the C++ type of one parameter when the parameter is
// a pointer to an object, such as "node::Environment" for a
// "node::Environment *" argument. A free function that takes the object as a
// pointer observes the same class as a method this, and the mangled parameter
// type is the evidence that names it. A reference parameter is not an object
// pointer: the callee cannot rebind it to a subobject.
// PointerParameters returns every class pointer parameter spelling in the first
// maxArgs parameter positions of a mangled C++ name while demangling the symbol
// at most once.
func PointerParameters(name string, maxArgs int) []string {
	if name == "" || maxArgs <= 0 || !cpp.Encoded(name) {
		return nil
	}
	decoded := cpp.Demangle(name)
	open := strings.Index(decoded, "(")
	close := strings.LastIndex(decoded, ")")
	if open < 0 || close <= open {
		return nil
	}
	params := splitParameters(decoded[open+1 : close])
	if len(params) > maxArgs {
		params = params[:maxArgs]
	}
	var out []string
	for _, raw := range params {
		param := nameKey(raw)
		if !strings.HasSuffix(param, "*") {
			continue
		}
		param = strings.TrimSuffix(param, "*")
		param = strings.TrimPrefix(param, "const")
		if classSpelling(param) {
			out = append(out, param)
		}
	}
	return out
}

// PointerParameter reports the class pointer spelling of one argument parameter.
func PointerParameter(name, paramName string) (string, bool) {
	if name == "" || !strings.HasPrefix(paramName, "arg") || !cpp.Encoded(name) {
		return "", false
	}
	parsed, err := strconv.ParseUint(strings.TrimPrefix(paramName, "arg"), 10, 16)
	if err != nil {
		return "", false
	}
	index := int(parsed)
	decoded := cpp.Demangle(name)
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
// A nested name may start with CV-qualifiers and a ref-qualifier; only a
// non-static member function can carry them, so they are consumed here and the
// remaining scope is the same one the unqualified methods use.
func splitMangled(name string) (prefix string, components []string, rest string, ok bool) {
	root := ""
	switch {
	case strings.HasPrefix(name, "__Z"):
		root, name = "__Z", name[len("__Z"):]
	case strings.HasPrefix(name, "_Z"):
		root, name = "_Z", name[len("_Z"):]
	default:
		return "", nil, "", false
	}
	if len(name) == 0 || name[0] != 'N' {
		return "", nil, "", false
	}
	name = name[1:]
	// CV-qualifiers mangle as [r] [V] [K]; a ref-qualifier follows as R or O.
	for len(name) > 0 && strings.ContainsRune("rVK", rune(name[0])) {
		name = name[1:]
	}
	for len(name) > 0 && (name[0] == 'R' || name[0] == 'O') {
		name = name[1:]
	}
	prefix = root + "N"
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

// IsConstOrRefQualifiedMethod reports whether a mangled name carries the
// CV-qualifiers or ref-qualifier of a non-static member function. The Itanium
// ABI writes them right after the nested-name marker, so a free function or a
// static member function can never match. A hit proves the scope is a class.
func IsConstOrRefQualifiedMethod(name string) bool {
	if !cpp.Encoded(name) {
		return false
	}
	body := strings.TrimPrefix(strings.TrimPrefix(name, "__Z"), "_Z")
	if len(body) < 2 || body[0] != 'N' {
		return false
	}
	return strings.ContainsRune("rVKRO", rune(body[1]))
}

// ExplicitParameterCount returns how many parameters the demangled signature
// lists. simpleABI reports whether every parameter occupies exactly one
// integer register: a pointer, a reference or a scalar. A by-value aggregate
// takes two registers, and a floating-point value goes to a vector register,
// so a caller's argument count cannot be compared with the signature.
func ExplicitParameterCount(name string) (count int, simpleABI bool, ok bool) {
	if !cpp.Encoded(name) {
		return 0, false, false
	}
	decoded := cpp.Demangle(name)
	end := strings.LastIndex(decoded, ")")
	if end < 0 {
		return 0, false, false
	}
	start := strings.LastIndex(decoded[:end], "(")
	if start < 0 {
		return 0, false, false
	}
	simpleABI = true
	for _, parameter := range splitParameters(decoded[start+1 : end]) {
		spelled := strings.TrimSpace(parameter)
		if spelled == "" || spelled == "void" {
			continue
		}
		count++
		if !scalarParameter(spelled) {
			simpleABI = false
		}
	}
	return count, simpleABI, true
}

// scalarParameter reports whether a demangled parameter takes one integer
// register. Only builtin scalars and pointers or references qualify; an
// aggregate or a floating-point value follows a different ABI.
func scalarParameter(spelled string) bool {
	if strings.HasSuffix(spelled, "*") || strings.HasSuffix(spelled, "&") {
		return true
	}
	base := strings.TrimSuffix(spelled, " const")
	base = strings.TrimPrefix(base, "const ")
	switch base {
	case "bool", "char", "signed char", "unsigned char", "short", "short int",
		"unsigned short", "unsigned short int", "int", "unsigned int",
		"long", "long int", "unsigned long", "unsigned long int",
		"long long", "long long int", "unsigned long long",
		"unsigned long long int", "__int128", "unsigned __int128",
		"wchar_t", "char16_t", "char32_t", "char8_t", "std::nullptr_t":
		return true
	}
	return false
}

// KnownClassScopes names every mangled scope the binary proves to be a C++
// class. A scope is a class when it owns a constructor or destructor, a
// CV/ref-qualified member function, or a vtable, typeinfo or typeinfo-name
// symbol. A namespace qualifies for none of these, so node::profiler and
// node::crypto stay namespaces even though their functions take class
// pointers.
func KnownClassScopes(symbols []Symbol) map[string]bool {
	classes := make(map[string]bool)
	for index := range symbols {
		name := symbols[index].Mangled
		if name == "" {
			name = symbols[index].Name
		}
		if name == "" {
			continue
		}
		if scope, ok := metadataScope(name); ok {
			if scope != "" {
				classes[scope] = true
			}
			continue
		}
		if !cpp.Encoded(name) {
			continue
		}
		scope := ClassScope(name)
		if scope == "" {
			continue
		}
		if IsCtorOrDtor(name) || IsConstOrRefQualifiedMethod(name) {
			classes[scope] = true
		}
	}
	return classes
}

// metadataScope returns the class scope named by a vtable, typeinfo or
// typeinfo-name symbol. The second result reports whether the name had a
// metadata prefix at all.
func metadataScope(name string) (string, bool) {
	for _, prefix := range []string{"__ZTV", "_ZTV", "__ZTI", "_ZTI", "__ZTS", "_ZTS"} {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		body := name[len(prefix):]
		if body == "" {
			return "", true
		}
		if body[0] == 'N' && strings.HasSuffix(body, "E") {
			scope := "_Z" + strings.TrimSuffix(body, "E")
			if ClassSpelling(scope) != "" {
				return scope, true
			}
			return "", true
		}
		scope := "_ZN" + body
		if ClassSpelling(scope) != "" {
			return scope, true
		}
		return "", true
	}
	return "", false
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
