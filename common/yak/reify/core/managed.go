package core

import (
	"sort"
	"strings"
)

// ManagedImage is the CLI (Common Language Infrastructure) view of an image.
// A native PE container stores IL bytecode where an ordinary PE stores machine
// code, so the bytes must be parsed with the metadata and IL rules instead of
// the instruction set named by the PE machine field. The types here are
// format-neutral descriptions of that content: a loader fills the metadata
// tables and a bytecode decoder fills a method body on demand.
//
// Tokens retain their ECMA-335 meaning (table << 24 | row). Methods and types
// are stored in token order, which makes token lookup a binary search.
type ManagedImage struct {
	Runtime         string           `json:"runtime"`
	RuntimeVersion  string           `json:"runtime_version,omitempty"`
	MetadataVersion string           `json:"metadata_version,omitempty"`
	Flags           uint32           `json:"flags,omitempty"`
	HeaderFlags     []string         `json:"header_flags,omitempty"`
	Streams         []ManagedStream  `json:"streams,omitempty"`
	Assembly        *ManagedAssembly `json:"assembly,omitempty"`
	ModuleName      string           `json:"module_name,omitempty"`
	// MetadataRVA and MetadataSize locate the BSJB root in the container, so a
	// decoder can read the heaps again without the loader keeping a second copy.
	MetadataRVA  uint32 `json:"metadata_rva,omitempty"`
	MetadataSize uint32 `json:"metadata_size,omitempty"`
	// EntryPointToken is the CLI header value: a MethodDef token, a File token
	// for a native entry, or zero for a library.
	EntryPointToken uint32               `json:"entry_point_token,omitempty"`
	EntryPoint      string               `json:"entry_point,omitempty"`
	References      []ManagedAssemblyRef `json:"references,omitempty"`
	TypeRefs        []ManagedTypeRef     `json:"type_refs,omitempty"`
	TypeSpecs       []ManagedTypeSpec    `json:"type_specs,omitempty"`
	MemberRefs      []ManagedMemberRef   `json:"member_refs,omitempty"`
	MethodSpecs     []ManagedMethodSpec  `json:"method_specs,omitempty"`
	Types           []ManagedType        `json:"types,omitempty"`
	Methods         []ManagedMethod      `json:"methods,omitempty"`
}

// ManagedStream is one metadata heap or table stream inside the CLI metadata.
type ManagedStream struct {
	Name   string `json:"name"`
	Offset uint32 `json:"offset"`
	Size   uint32 `json:"size"`
}

// ManagedAssembly describes the manifest assembly of the image.
type ManagedAssembly struct {
	Name           string `json:"name"`
	Version        string `json:"version,omitempty"`
	Culture        string `json:"culture,omitempty"`
	PublicKeyToken string `json:"public_key_token,omitempty"`
	Flags          uint32 `json:"flags,omitempty"`
}

// ManagedAssemblyRef is one assembly reference in the AssemblyRef table.
type ManagedAssemblyRef struct {
	Token          uint32 `json:"token"`
	Name           string `json:"name"`
	Version        string `json:"version,omitempty"`
	Culture        string `json:"culture,omitempty"`
	PublicKeyToken string `json:"public_key_token,omitempty"`
}

// ManagedTypeRef is one TypeRef row. Scope names the resolution scope in
// display form, such as an assembly or a module.
type ManagedTypeRef struct {
	Token     uint32 `json:"token"`
	Scope     string `json:"scope,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	FullName  string `json:"full_name"`
}

// ManagedTypeSpec is one TypeSpec row rendered as a type name, such as
// "System.Collections.Generic.List`1<int32>".
type ManagedTypeSpec struct {
	Token uint32 `json:"token"`
	Name  string `json:"name"`
}

// ManagedMethodSpec is one MethodSpec row rendered with its instantiation.
type ManagedMethodSpec struct {
	Token   uint32 `json:"token"`
	Display string `json:"display"`
}

// ManagedType is one TypeDef row. Methods holds indexes into ManagedImage.Methods
// so the method table is stored once.
type ManagedType struct {
	Token         uint32         `json:"token"`
	Namespace     string         `json:"namespace,omitempty"`
	Name          string         `json:"name"`
	FullName      string         `json:"full_name"`
	Flags         uint32         `json:"flags,omitempty"`
	Attributes    []string       `json:"attributes,omitempty"`
	BaseType      string         `json:"base_type,omitempty"`
	Interfaces    []string       `json:"interfaces,omitempty"`
	EnclosingType string         `json:"enclosing_type,omitempty"`
	Methods       []int32        `json:"methods,omitempty"`
	Fields        []ManagedField `json:"fields,omitempty"`
}

// ManagedMemberRef is one MemberRef row. Kind is "method" or "field" from the
// signature calling convention.
type ManagedMemberRef struct {
	Token     uint32 `json:"token"`
	Parent    string `json:"parent,omitempty"`
	Name      string `json:"name"`
	Kind      string `json:"kind,omitempty"`
	Signature string `json:"signature,omitempty"`
}

// ManagedField is one Field row that belongs to a type.
type ManagedField struct {
	Token      uint32   `json:"token"`
	Name       string   `json:"name"`
	Flags      uint32   `json:"flags,omitempty"`
	Attributes []string `json:"attributes,omitempty"`
	Type       string   `json:"type,omitempty"`
}

// ManagedMethod is one MethodDef row. Body is nil until a caller decodes IL.
type ManagedMethod struct {
	Token         uint32             `json:"token"`
	RVA           uint32             `json:"rva,omitempty"`
	Name          string             `json:"name"`
	DeclaringType int32              `json:"declaring_type,omitempty"`
	ImplFlags     uint16             `json:"impl_flags,omitempty"`
	Flags         uint16             `json:"flags,omitempty"`
	Attributes    []string           `json:"attributes,omitempty"`
	Signature     string             `json:"signature,omitempty"`
	ReturnType    string             `json:"return_type,omitempty"`
	Parameters    []string           `json:"parameters,omitempty"`
	GenericArity  int                `json:"generic_arity,omitempty"`
	Body          *ManagedMethodBody `json:"body,omitempty"`
}

// IsIL reports whether the method body is CIL. A native or runtime-implemented
// method carries no IL to decode.
func (m *ManagedMethod) IsIL() bool {
	return m != nil && m.RVA != 0 && m.ImplFlags&0x3 == 0
}

// ManagedMethodBody is one decoded CIL body.
type ManagedMethodBody struct {
	MaxStack          uint16                    `json:"max_stack,omitempty"`
	InitLocals        bool                      `json:"init_locals,omitempty"`
	CodeSize          uint32                    `json:"code_size"`
	LocalVariables    []string                  `json:"local_variables,omitempty"`
	Instructions      []ManagedInstruction      `json:"instructions,omitempty"`
	ExceptionHandlers []ManagedExceptionHandler `json:"exception_handlers,omitempty"`
}

// ManagedInstruction is one decoded CIL instruction. Operand is the rendered
// operand text; raw tokens and offsets stay in Targets and Operand.
type ManagedInstruction struct {
	Offset  uint32 `json:"offset"`
	Size    uint32 `json:"size"`
	Opcode  string `json:"opcode"`
	Name    string `json:"name"`
	Operand string `json:"operand,omitempty"`
	// Token is the raw metadata token of a token operand. Operand keeps the
	// rendered form; consumers that need the number (a call target, a string
	// reference) must not parse the text.
	Token   uint32   `json:"token,omitempty"`
	Targets []uint32 `json:"targets,omitempty"`
}

// ManagedExceptionHandler is one EH clause of a method body.
type ManagedExceptionHandler struct {
	Kind          string `json:"kind"`
	TryOffset     uint32 `json:"try_offset"`
	TryLength     uint32 `json:"try_length"`
	HandlerOffset uint32 `json:"handler_offset"`
	HandlerLength uint32 `json:"handler_length"`
	CatchType     string `json:"catch_type,omitempty"`
}

// ManagedSummary is the small, metadata-only view used by a header check.
type ManagedSummary struct {
	Runtime         string `json:"runtime"`
	RuntimeVersion  string `json:"runtime_version,omitempty"`
	MetadataVersion string `json:"metadata_version,omitempty"`
	Assembly        string `json:"assembly,omitempty"`
	Types           int    `json:"types"`
	Methods         int    `json:"methods"`
	ILMethods       int    `json:"il_methods"`
}

// Summary returns counts without decoding any method body.
func (m *ManagedImage) Summary() ManagedSummary {
	summary := ManagedSummary{}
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
func (m *ManagedImage) MethodByToken(token uint32) *ManagedMethod {
	if m == nil {
		return nil
	}
	index := sort.Search(len(m.Methods), func(i int) bool { return m.Methods[i].Token >= token })
	if index < len(m.Methods) && m.Methods[index].Token == token {
		return &m.Methods[index]
	}
	return nil
}

// TypeByToken returns the type with one metadata token, or nil.
func (m *ManagedImage) TypeByToken(token uint32) *ManagedType {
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
func (m *ManagedImage) TypeByFullName(name string) *ManagedType {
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
func (m *ManagedImage) MethodsOfType(name string) []*ManagedMethod {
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
	methods := make([]*ManagedMethod, 0, len(m.Types[typeIndex].Methods))
	for _, methodIndex := range m.Types[typeIndex].Methods {
		if int(methodIndex) < len(m.Methods) {
			methods = append(methods, &m.Methods[methodIndex])
		}
	}
	return methods
}

// MethodsByName returns methods whose simple name or type-qualified display
// name matches. Overloads share a simple name, so the caller decides which one
// to use from the returned slice.
func (m *ManagedImage) MethodsByName(name string) []*ManagedMethod {
	if m == nil {
		return nil
	}
	var result []*ManagedMethod
	shortType, shortMember, hasShort := strings.Cut(name, "::")
	for index := range m.Methods {
		method := &m.Methods[index]
		qualified := method.Name
		typeName := ""
		if method.DeclaringType >= 0 && int(method.DeclaringType) < len(m.Types) {
			typeName = m.Types[method.DeclaringType].FullName
			qualified = typeName + "::" + method.Name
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
