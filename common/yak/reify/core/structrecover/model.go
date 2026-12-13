// Package structrecover recovers aggregate layouts from the memory facts of a
// lifted program. It follows the evidence-first approach of OSPREY and TRex:
// field offsets and widths come from access facts, pointer and array fields
// from how the loaded values are used, and conflicting objects are merged by
// their structural signature.
package structrecover

import "fmt"

// Kind is the recovered storage class of one field.
type Kind uint8

const (
	KindUnknown Kind = iota
	KindInt
	KindUInt
	KindPointer
	KindArray
	KindFloat
	KindStruct
)

// String returns the C spelling of the kind.
func (k Kind) String() string {
	switch k {
	case KindInt:
		return "int"
	case KindUInt:
		return "uint"
	case KindPointer:
		return "pointer"
	case KindArray:
		return "array"
	case KindStruct:
		return "struct"
	case KindFloat:
		return "float"
	default:
		return "unknown"
	}
}

// Field is one recovered member of an aggregate.
type Field struct {
	Offset    int64  `json:"offset"`
	Size      int64  `json:"size"`
	Kind      Kind   `json:"kind"`
	Name      string `json:"name,omitempty"`
	Stride    int64  `json:"stride,omitempty"`
	Count     int64  `json:"count,omitempty"`
	PointerTo int64  `json:"pointer_to,omitempty"`
	// CharPointer marks a pointer whose bytes are used as text.
	CharPointer bool `json:"char_pointer,omitempty"`
	// Char marks a byte array used as text.
	Char bool `json:"char,omitempty"`
	// PointerDepth is 1 for T*, 2 for T**, and so on.
	PointerDepth int `json:"pointer_depth,omitempty"`
	// Pointee names the target type for a pointer field when a known ABI
	// supplies it (for example v8::Isolate for Environment.isolate_).
	Pointee string `json:"pointee,omitempty"`
	// Unsigned marks an integer or array whose source type is unsigned.
	Unsigned bool `json:"unsigned,omitempty"`
	// FunctionPointer marks a pointer used as an indirect call target.
	FunctionPointer bool `json:"function_pointer,omitempty"`
	// Nested holds the members of an embedded aggregate. Its offsets are
	// relative to this field.
	Nested     *Struct `json:"nested,omitempty"`
	Read       bool    `json:"read,omitempty"`
	Write      bool    `json:"write,omitempty"`
	Hits       int     `json:"hits"`
	Confidence float64 `json:"confidence"`
	// unsignedHits and signedHits count the uses that show the field's
	// signedness. They are internal: the model exposes the decision, not the
	// tally.
	unsignedHits int
	signedHits   int
	// vector marks a field written by a SIMD move. A C struct copy has no
	// member table, so the field is real evidence; a known ABI layout (struct
	// stat) drops it before normalizing the scalar member table.
	vector bool
}

// End returns the first byte after the field. An array field stores the
// element size in Size and the element count in Count.
func (f Field) End() int64 {
	size := f.Size
	if f.Kind == KindArray && f.Count > 0 {
		size *= f.Count
	}
	return f.Offset + size
}

// Struct is one recovered aggregate layout.
type Struct struct {
	Name    string  `json:"name,omitempty"`
	Size    int64   `json:"size"`
	Fields  []Field `json:"fields"`
	Members []int64 `json:"members,omitempty"`
	// Functions lists the recovered function names whose accesses produced this
	// layout. Members are internal SSA ids; this is the reverse lookup a caller
	// can act on.
	Functions  []string `json:"functions,omitempty"`
	Hits       int      `json:"hits"`
	Conflicts  int      `json:"conflicts,omitempty"`
	Score      float64  `json:"score"`
	Confidence float64  `json:"confidence"`
	Union      bool     `json:"union,omitempty"`
	// UnionMembers keeps the narrower or differently typed accesses that
	// conflict at one offset. Fields holds the widest span.
	UnionMembers []Field `json:"union_members,omitempty"`
	Recursive    bool    `json:"recursive,omitempty"`
	// Stack reports a frame-relative aggregate instead of a pointed-to object.
	Stack bool `json:"stack,omitempty"`
	// Interior marks a view of a pointer parameter whose selected fields do
	// not include offset zero. It is a real object view, not an address slot.
	Interior bool `json:"interior,omitempty"`
	// FixedBase marks an object whose base comes from a relocation or GOT hint.
	// Two different fixed bases must not merge by field shape alone.
	FixedBase bool `json:"fixed_base,omitempty"`
	// Fragment marks a partial view of an object that starts before the first
	// observed field. The offsets are real accesses, but the view proves no
	// complete type: fields keep field_<offset> names.
	Fragment bool `json:"fragment,omitempty"`
	// Flavor names a recognizable standard-library layout when the language
	// hint identifies it (go-slice, go-string, rust-vec, cpp-object).
	Flavor string `json:"flavor,omitempty"`
	// origin is the single location the layout came from: an absolute address,
	// a fixed relocation base or one argument location. It is internal state
	// for the merge pass; a zero value means an object with no fixed identity.
	origin int64
	// methodClass is the class scope of the first method that observed the
	// view. A fragment uses it as partial-type evidence. It is internal state
	// and is never serialized.
	methodClass string
	// class is the Itanium class scope of the C++ methods whose arg0 this view
	// came from. It is internal state and is never serialized.
	class string
	// inductionStride is the positive byte stride observed on a loop-induction
	// pointer phi for this object. It is internal state and is never serialized.
	inductionStride int64
}

// Signature identifies a layout by its field shape, ignoring names, widths of
// pointers beyond size, and hit counts. Two objects with the same signature
// are instances of the same type in the recovered model.
func (s *Struct) Signature() string {
	if s == nil {
		return ""
	}
	key := ""
	for _, field := range s.Fields {
		key += fmt.Sprintf("%d:%d:%d;", field.Offset, field.Size, field.Kind)
	}
	return key
}

// layoutKey identifies a layout by offsets and sizes only. Pointer evidence is
// merged across instances before the kind is finalized.
func (s *Struct) layoutKey() string {
	if s == nil {
		return ""
	}
	key := ""
	for _, field := range s.Fields {
		key += fmt.Sprintf("%d:%d;", field.Offset, field.Size)
	}
	return key
}

// clone returns a copy that callers may refine without touching the evidence.
func (s *Struct) clone() *Struct {
	if s == nil {
		return nil
	}
	out := *s
	out.Fields = append([]Field(nil), s.Fields...)
	out.UnionMembers = append([]Field(nil), s.UnionMembers...)
	out.Members = append([]int64(nil), s.Members...)
	return &out
}
