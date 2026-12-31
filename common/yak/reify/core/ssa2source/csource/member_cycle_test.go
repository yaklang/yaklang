package csource

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TestResolveMemberBreaksPointerCycle reproduces the recursion that overflowed
// the stack on tmux and ffmpeg: a recovered pointer type whose element is
// itself. The resolver must stop, say why, and leave the output marked partial.
func TestResolveMemberBreaksPointerCycle(t *testing.T) {
	pointer := &CType{Kind: TypePointer, Name: "node"}
	pointer.Elem = pointer
	e := &ssaEmitter{model: &Model{Structs: map[string]*StructDef{}}}

	suffix, resolved, ok := e.resolveMember(pointer, 16)
	if !ok {
		t.Fatalf("a cycle must return a usable member, got ok=false")
	}
	if suffix != "" {
		t.Fatalf("a cycle must not invent a member name, got %q", suffix)
	}
	if resolved == nil {
		t.Fatalf("a cycle must keep the enclosing type")
	}
	if !e.partial {
		t.Fatalf("a cycle must mark the output partial")
	}
	if !hasDiagnostic(e.diags, "member_cycle") {
		t.Fatalf("a cycle must record a diagnostic, got %v", e.diags)
	}
}

// TestResolveMemberBreaksValueCycle covers a structure that contains itself by
// value at a nonzero offset, which keeps the relative offset constant.
func TestResolveMemberBreaksValueCycle(t *testing.T) {
	node := &CType{Kind: TypeStruct, Name: "node", Size: 16}
	e := &ssaEmitter{model: &Model{Structs: map[string]*StructDef{
		"node": {Name: "node", Size: 16, Fields: []Field{
			{Name: "next", Offset: 0, Size: 16, Type: node},
		}},
	}}}

	suffix, resolved, ok := e.resolveMember(node, 8)
	if !ok {
		t.Fatalf("a value cycle must return a usable member")
	}
	// The walk keeps the last named field and stops there: it compiles, and the
	// diagnostic records that the offset inside it is unresolved.
	if suffix != ".next" {
		t.Fatalf("a value cycle must stop at the last named field, got %q", suffix)
	}
	if resolved == nil {
		t.Fatalf("a value cycle must keep the enclosing type")
	}
	if !e.partial || !hasDiagnostic(e.diags, "member_cycle") {
		t.Fatalf("a value cycle must mark partial and record a diagnostic")
	}
}

// TestResolveMemberStopsAtDepthLimit bounds a deep but acyclic nesting. The
// stack must not grow with the type graph.
func TestResolveMemberStopsAtDepthLimit(t *testing.T) {
	element := &CType{Kind: TypeInt, Bits: 8, Size: 1}
	for depth := 0; depth < 64; depth++ {
		element = &CType{Kind: TypeArray, Len: 4, Size: 4 * element.SizeBytes(), Elem: element}
	}
	e := &ssaEmitter{model: &Model{Structs: map[string]*StructDef{}}}

	if _, _, ok := e.resolveMember(element, 2); !ok {
		t.Fatalf("a deep nesting must still return a result")
	}
	if !e.partial || !hasDiagnostic(e.diags, "member_depth") {
		t.Fatalf("a deep nesting must mark partial and record member_depth, got %v", e.diags)
	}
}

func hasDiagnostic(diagnostics []core.Diagnostic, code string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == code {
			return true
		}
	}
	return false
}

// A byte inside a pointer field belongs to the pointer slot, not to the
// pointee's first member. Do not build a member chain through T **.
func TestResolveMemberDoesNotEnterPointerField(t *testing.T) {
	inner := &CType{Kind: TypeStruct, Name: "inner", Size: 16}
	pointer := &CType{Kind: TypePointer, Elem: &CType{Kind: TypePointer, Elem: inner, Size: 8}, Size: 8}
	outer := &CType{Kind: TypeStruct, Name: "outer", Size: 8}
	e := &ssaEmitter{model: &Model{Structs: map[string]*StructDef{
		"inner": {Name: "inner", Size: 16, Fields: []Field{
			{Name: "field_0x0_ptr", Offset: 0, Size: 8, Type: &CType{Kind: TypePointer, Elem: &CType{Kind: TypeVoid}, Size: 8}},
		}},
		"outer": {Name: "outer", Size: 8, Fields: []Field{
			{Name: "field_0x0_ptr", Offset: 0, Size: 8, Type: pointer},
		}},
	}}}
	if suffix, resolved, ok := e.resolveMember(outer, 2); ok {
		t.Fatalf("a pointer field interior must not resolve as a member: suffix=%q type=%v", suffix, resolved)
	}
}
