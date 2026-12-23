// Package dotnetmeta parses ECMA-335 CLI (Common Language Infrastructure)
// metadata: the BSJB root, metadata streams, tables, heaps and signatures.
// It does not decode CIL method bodies or build LowIR. The PE loader, the
// MSIL architecture parser and the .NET language layer share this package so
// each layer can read compiler metadata without depending on a higher layer.
package dotnetmeta

import (
	"fmt"
	"sort"
	"strings"
)

// Image is the CLI metadata view of a .NET assembly or module. Tokens retain
// their ECMA-335 meaning (table << 24 | row). Methods and types are stored in
// token order, which makes token lookup a binary search.
type Image struct {
	Runtime         string        `json:"runtime"`
	RuntimeVersion  string        `json:"runtime_version,omitempty"`
	MetadataVersion string        `json:"metadata_version,omitempty"`
	Flags           uint32        `json:"flags,omitempty"`
	HeaderFlags     []string      `json:"header_flags,omitempty"`
	Streams         []Stream      `json:"streams,omitempty"`
	Assembly        *Assembly     `json:"assembly,omitempty"`
	ModuleName      string        `json:"module_name,omitempty"`
	EntryPointToken uint32        `json:"entry_point_token,omitempty"`
	EntryPoint      string        `json:"entry_point,omitempty"`
	References      []AssemblyRef `json:"references,omitempty"`
	TypeRefs        []TypeRef     `json:"type_refs,omitempty"`
	TypeSpecs       []TypeSpec    `json:"type_specs,omitempty"`
	MemberRefs      []MemberRef   `json:"member_refs,omitempty"`
	MethodSpecs     []MethodSpec  `json:"method_specs,omitempty"`
	Types           []Type        `json:"types,omitempty"`
	Methods         []Method      `json:"methods,omitempty"`

	meta          *metadata
	tables        *tables
	resolution    *session
	methodByRVA   map[uint32]int
	methodByToken map[uint32]int
	qualified     map[uint32]string
	symbolNames   map[uint32]string
}

// Stream is one metadata heap or table stream inside the CLI metadata.
type Stream struct {
	Name   string `json:"name"`
	Offset uint32 `json:"offset"`
	Size   uint32 `json:"size"`
}

// Assembly describes the manifest assembly of the image.
type Assembly struct {
	Name           string `json:"name"`
	Version        string `json:"version,omitempty"`
	Culture        string `json:"culture,omitempty"`
	PublicKeyToken string `json:"public_key_token,omitempty"`
	Flags          uint32 `json:"flags,omitempty"`
}

// AssemblyRef is one AssemblyRef row.
type AssemblyRef struct {
	Token          uint32 `json:"token"`
	Name           string `json:"name"`
	Version        string `json:"version,omitempty"`
	Culture        string `json:"culture,omitempty"`
	PublicKeyToken string `json:"public_key_token,omitempty"`
}

// TypeRef is one TypeRef row. Scope names the resolution scope in display
// form, such as an assembly or a module.
type TypeRef struct {
	Token     uint32 `json:"token"`
	Scope     string `json:"scope,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	FullName  string `json:"full_name"`
}

// TypeSpec is one TypeSpec row rendered as a type name, such as
// "System.Collections.Generic.List`1<int32>".
type TypeSpec struct {
	Token uint32 `json:"token"`
	Name  string `json:"name"`
}

// MethodSpec is one MethodSpec row rendered with its instantiation.
type MethodSpec struct {
	Token   uint32 `json:"token"`
	Display string `json:"display"`
}

// Type is one TypeDef row. Methods holds indexes into Image.Methods so the
// method table is stored once.
type Type struct {
	Token         uint32   `json:"token"`
	Namespace     string   `json:"namespace,omitempty"`
	Name          string   `json:"name"`
	FullName      string   `json:"full_name"`
	Flags         uint32   `json:"flags,omitempty"`
	Attributes    []string `json:"attributes,omitempty"`
	BaseType      string   `json:"base_type,omitempty"`
	Interfaces    []string `json:"interfaces,omitempty"`
	EnclosingType string   `json:"enclosing_type,omitempty"`
	Methods       []int32  `json:"methods,omitempty"`
	Fields        []Field  `json:"fields,omitempty"`
}

// MemberRef is one MemberRef row. Kind is "method" or "field" from the
// signature calling convention.
type MemberRef struct {
	Token     uint32 `json:"token"`
	Parent    string `json:"parent,omitempty"`
	Name      string `json:"name"`
	Kind      string `json:"kind,omitempty"`
	Signature string `json:"signature,omitempty"`
}

// Field is one Field row that belongs to a type.
type Field struct {
	Token      uint32   `json:"token"`
	Name       string   `json:"name"`
	Flags      uint32   `json:"flags,omitempty"`
	Attributes []string `json:"attributes,omitempty"`
	Type       string   `json:"type,omitempty"`
}

// Method is one MethodDef row. The IL body is decoded by the MSIL parser on
// demand; this model stores only metadata facts.
type Method struct {
	Token         uint32   `json:"token"`
	RVA           uint32   `json:"rva,omitempty"`
	Name          string   `json:"name"`
	DeclaringType int32    `json:"declaring_type,omitempty"`
	ImplFlags     uint16   `json:"impl_flags,omitempty"`
	Flags         uint16   `json:"flags,omitempty"`
	Attributes    []string `json:"attributes,omitempty"`
	Signature     string   `json:"signature,omitempty"`
	ReturnType    string   `json:"return_type,omitempty"`
	Parameters    []string `json:"parameters,omitempty"`
	GenericArity  int      `json:"generic_arity,omitempty"`
}

// IsIL reports whether the method body is CIL. A native or runtime-implemented
// method carries no IL to decode.
func (m *Method) IsIL() bool {
	return m != nil && m.RVA != 0 && m.ImplFlags&0x3 == 0
}

// Summary is the small, metadata-only view used by a header check.
type Summary struct {
	Runtime         string `json:"runtime"`
	RuntimeVersion  string `json:"runtime_version,omitempty"`
	MetadataVersion string `json:"metadata_version,omitempty"`
	Assembly        string `json:"assembly,omitempty"`
	Types           int    `json:"types"`
	Methods         int    `json:"methods"`
	ILMethods       int    `json:"il_methods"`
}

// Summary returns counts without decoding any method body.
func (m *Image) Summary() Summary {
	summary := Summary{}
	if m == nil {
		return summary
	}
	summary.Runtime = m.Runtime
	summary.RuntimeVersion = m.RuntimeVersion
	summary.MetadataVersion = m.MetadataVersion
	if m.Assembly != nil {
		summary.Assembly = m.Assembly.Name
	}
	summary.Types = len(m.Types)
	summary.Methods = len(m.Methods)
	for index := range m.Methods {
		if m.Methods[index].IsIL() {
			summary.ILMethods++
		}
	}
	return summary
}

// MethodByToken returns the method with one metadata token, or nil.
func (m *Image) MethodByToken(token uint32) *Method {
	if m == nil {
		return nil
	}
	if m.methodByToken != nil {
		if index, ok := m.methodByToken[token]; ok && index >= 0 && index < len(m.Methods) {
			return &m.Methods[index]
		}
		return nil
	}
	index := sort.Search(len(m.Methods), func(i int) bool { return m.Methods[i].Token >= token })
	if index < len(m.Methods) && m.Methods[index].Token == token {
		return &m.Methods[index]
	}
	return nil
}

// MethodByRVA returns a method by its body RVA, or nil.
func (m *Image) MethodByRVA(rva uint32) *Method {
	if m == nil || rva == 0 {
		return nil
	}
	if m.methodByRVA != nil {
		if index, ok := m.methodByRVA[rva]; ok && index >= 0 && index < len(m.Methods) {
			return &m.Methods[index]
		}
		return nil
	}
	for index := range m.Methods {
		if m.Methods[index].RVA == rva {
			return &m.Methods[index]
		}
	}
	return nil
}

// TypeByToken returns the type with one metadata token, or nil.
func (m *Image) TypeByToken(token uint32) *Type {
	if m == nil {
		return nil
	}
	index := sort.Search(len(m.Types), func(i int) bool { return m.Types[i].Token >= token })
	if index < len(m.Types) && m.Types[index].Token == token {
		return &m.Types[index]
	}
	return nil
}

// TypeByFullName returns the first type with the given namespace-qualified
// name. A nested type is addressed with its display name, for example
// "System.Environment+SpecialFolder".
func (m *Image) TypeByFullName(name string) *Type {
	if m == nil {
		return nil
	}
	for index := range m.Types {
		if m.Types[index].FullName == name || m.Types[index].Name == name {
			return &m.Types[index]
		}
	}
	return nil
}

// MethodsOfType returns every method whose declaring type has the given full
// name.
func (m *Image) MethodsOfType(name string) []*Method {
	if m == nil {
		return nil
	}
	typeIndex := -1
	for index := range m.Types {
		if m.Types[index].FullName == name || m.Types[index].Name == name {
			typeIndex = index
			break
		}
	}
	if typeIndex < 0 {
		return nil
	}
	methods := make([]*Method, 0, len(m.Types[typeIndex].Methods))
	for _, methodIndex := range m.Types[typeIndex].Methods {
		if int(methodIndex) >= 0 && int(methodIndex) < len(m.Methods) {
			methods = append(methods, &m.Methods[methodIndex])
		}
	}
	return methods
}

// MethodsByName returns methods whose simple name or type-qualified display
// name matches. Overloads share a simple name, so the caller decides which one
// to use from the returned slice.
func (m *Image) MethodsByName(name string) []*Method {
	if m == nil {
		return nil
	}
	var result []*Method
	shortType, shortMember, hasShort := strings.Cut(name, "::")
	for index := range m.Methods {
		method := &m.Methods[index]
		qualified := m.MethodQualifiedName(method)
		typeName := ""
		if method.DeclaringType >= 0 && int(method.DeclaringType) < len(m.Types) {
			typeName = m.Types[method.DeclaringType].FullName
		}
		if method.Name == name || qualified == name {
			result = append(result, method)
			continue
		}
		// A caller usually writes the type name without its namespace, for
		// example "String::Concat". Accept that form when the suffix of the
		// declaring type matches and the member name is exact.
		if hasShort && method.Name == shortMember {
			if typeName == shortType || strings.HasSuffix(typeName, "."+shortType) {
				result = append(result, method)
			}
		}
	}
	return result
}

// MethodQualifiedName returns Type::Method for a metadata method.
func (m *Image) MethodQualifiedName(method *Method) string {
	if m == nil || method == nil {
		return ""
	}
	if m.qualified != nil {
		if name, ok := m.qualified[method.Token]; ok && name != "" {
			return name
		}
	}
	owner := m.moduleOrTypeName(method.DeclaringType)
	if owner == "" {
		return method.Name
	}
	return owner + "::" + method.Name
}

// MethodSymbolName returns the unique display name used in Image.Symbols.
// A qualified name shared by overloads gets an @RVA suffix.
func (m *Image) MethodSymbolName(method *Method) string {
	if m == nil || method == nil {
		return ""
	}
	if m.symbolNames != nil {
		if name, ok := m.symbolNames[method.Token]; ok && name != "" {
			return name
		}
	}
	qualified := m.MethodQualifiedName(method)
	if method.RVA == 0 {
		return qualified
	}
	return fmt.Sprintf("%s@0x%x", qualified, method.RVA)
}

func (m *Image) moduleOrTypeName(typeIndex int32) string {
	if m == nil {
		return ""
	}
	if typeIndex >= 0 && int(typeIndex) < len(m.Types) {
		if name := m.Types[typeIndex].FullName; name != "" {
			return name
		}
	}
	if m.ModuleName != "" {
		return m.ModuleName
	}
	return "<Module>"
}
