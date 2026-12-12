package csource

import (
	"math"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// This file holds the cast and conversion policy of the SSA emitter.
//
// LowIR inserts a type cast at every load, store, pointer add and promotion,
// and a literal reading of those casts made one expression carry several of
// them, most of them no-ops: (uint64_t) over a uint64_t value, (void *) over a
// void * value, and (uintptr_t) as an intermediate that no C dialect needs when
// a pointer cast already does the job. The helpers below answer two questions
// for each site: which C type the rendered text already has, and whether a cast
// between two types changes it.

// integerCType reports the C integer family: the casts between its members are
// implicit and never change a value's bit pattern beyond truncation.
func integerCType(t *CType) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case TypeInt, TypeUInt, TypeChar, TypeBool:
		return true
	}
	return false
}

// pointerCType reports a C type that converts to and from other object
// pointers implicitly. Arrays decay to a pointer of their element type.
func pointerCType(t *CType) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case TypePointer, TypeArray, TypeFunc:
		return true
	}
	return false
}

// sameCType reports that two C types denote the same type. A cast from one to
// the other has no effect on the rendered text.
func sameCType(a, b *CType) bool {
	if a == nil || b == nil {
		return false
	}
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case TypePointer:
		return a.Elem == nil || b.Elem == nil || sameCType(a.Elem, b.Elem)
	case TypeArray:
		return sameCType(a.Elem, b.Elem)
	case TypeStruct:
		return a.Name == b.Name && a.Union == b.Union
	case TypeFunc:
		return true
	default:
		return a.Bits == b.Bits && a.Signed == b.Signed
	}
}

// implicitConversion reports that an assignment from one type to the other is
// well formed C without an explicit cast. A pointer and an integer do not
// convert implicitly, and a structure needs an exact type match.
func implicitConversion(to, from *CType) bool {
	if to == nil || from == nil {
		return false
	}
	if sameCType(to, from) {
		return true
	}
	if integerCType(to) && integerCType(from) {
		return true
	}
	if pointerCType(to) && pointerCType(from) {
		// void * accepts any object pointer. Two concrete pointer types are
		// different types in C: assigning one to the other needs a cast.
		return isVoidPointerCType(to) || isVoidPointerCType(from)
	}
	if to.Kind == TypeFloat && (integerCType(from) || from.Kind == TypeFloat) {
		return true
	}
	if integerCType(to) && from.Kind == TypeFloat {
		return true
	}
	return false
}

// redundantCast reports that wrapping text of type from in a cast to to leaves
// both the C type and the value unchanged.
// constantCastFits reports a cast of an integer literal whose value the target
// type already holds. The literal keeps its value and its width, so the cast
// only restates what the digits say.
func constantCastFits(typ *CType, text string) bool {
	if typ == nil || !integerCType(typ) || typ.Bits < 64 {
		return false
	}
	literal := strings.TrimSpace(text)
	literal = strings.TrimPrefix(literal, "(")
	literal = strings.TrimSuffix(literal, ")")
	digits := strings.TrimSuffix(strings.TrimSuffix(literal, "ULL"), "UL")
	if digits == literal && !strings.HasSuffix(literal, "U") {
		return false
	}
	digits = strings.TrimSuffix(digits, "U")
	if !strings.HasPrefix(digits, "0x") {
		return false
	}
	value, err := strconv.ParseUint(digits[2:], 16, 64)
	if err != nil {
		return false
	}
	if typ.Signed && value > math.MaxInt64 {
		// The literal would turn negative; the cast states that on purpose.
		return false
	}
	return true
}

func redundantCast(to, from *CType) bool {
	if to == nil || from == nil {
		return false
	}
	if sameCType(to, from) {
		return true
	}
	if from.Kind == TypeBool && integerCType(to) {
		// A comparison is 0 or 1; widening it to an integer states nothing.
		return true
	}
	if integerCType(to) && integerCType(from) && from.Bits < 32 && to.Bits >= 32 {
		// C promotes a narrow integer to int before the wider operation, and
		// that conversion already carries the value the cast would state.
		return true
	}
	if integerCType(to) && integerCType(from) && from.Bits == 32 && to.Bits >= 32 && (from.Signed || !to.Signed) {
		// A 32-bit signed value keeps its value through int, and an unsigned
		// one widens to an unsigned target the same way.
		return true
	}
	if pointerCType(to) && pointerCType(from) {
		// T * -> void * is implicit; a cast back from void * has to stay,
		// because the pointee type is what the next dereference uses.
		if to.Kind == TypePointer && to.Elem != nil && to.Elem.Kind == TypeVoid {
			return true
		}
	}
	return false
}

// castText wraps text in a cast to typ unless the text already has that type.
func castText(typ *CType, from *CType, text string) string {
	if redundantCast(typ, from) || constantCastFits(typ, text) {
		return text
	}
	return "(" + CTypeName(typ) + ")(" + text + ")"
}

// assignText renders the value of one assignment expression. An implicit
// conversion performs the same conversion a cast would, so the cast is only
// kept where C does not convert implicitly: pointer to integer, integer to
// pointer and structure copies.
func assignText(to, from *CType, text string) string {
	if to == nil {
		return text
	}
	if pointerCType(to) && isNullPointerLiteral(text) {
		// 0 is a null pointer constant in C; the cast states nothing.
		return text
	}
	if implicitConversion(to, from) || alreadyCasted(to, text) || constantCastFits(to, text) {
		// A literal that fits the target converts without a cast, the same way
		// an implicit conversion does.
		return text
	}
	return "(" + CTypeName(to) + ")(" + text + ")"
}

// isNullPointerLiteral reports the integer literal 0, with or without a
// numeric suffix.
func isNullPointerLiteral(text string) bool {
	switch text {
	case "0", "0ULL", "0UL", "0U", "0L":
		return true
	}
	return false
}

// alreadyCasted reports that text is spelled as the same cast already. A member
// access re-wraps its base with the type its layout was resolved on, and the
// base of a nested access is exactly that cast.
func alreadyCasted(to *CType, text string) bool {
	if to == nil {
		return false
	}
	name := CTypeName(to)
	return strings.HasPrefix(text, "(("+name+")(") || strings.HasPrefix(text, "("+name+")(")
}

// castExpr wraps text with a C cast unless it already carries that type.
func castExpr(to *CType, text string) string {
	if alreadyCasted(to, text) {
		return text
	}
	return "((" + CTypeName(to) + ")(" + text + "))"
}

// isTemporaryValue reports a generated 64-bit value: an instruction result, a
// phi or a load result. Parameters, constants and function symbols name a real
// typed object and keep their declaration type.
func isTemporaryValue(value ssa.Value) bool {
	switch value.(type) {
	case *ssa.Parameter, *ssa.ConstInst, *ssa.Function, *ssa.ExternLib:
		return false
	}
	return true
}

// callArgText renders one argument. A narrow integer parameter truncates the
// argument, and the generated C states that truncation instead of relying on
// the implicit conversion; every other conversion follows assignText.
func callArgText(to, from *CType, text string) string {
	if to != nil && integerCType(to) && to.Bits > 0 && to.Bits < 64 {
		if from == nil || !integerCType(from) || from.Bits >= to.Bits {
			return "(" + CTypeName(to) + ")(" + text + ")"
		}
	}
	return assignText(to, from, text)
}

// assignmentText renders value for an assignment whose destination already has
// the value's declared type: the outermost cast only restates that type. The
// cast is kept when the value's own source type would not convert implicitly,
// as in an integer that came from a pointer.
func (e *ssaEmitter) assignmentText(value ssa.Value, destination *CType) string {
	if e.readsComputedName(value) {
		return e.valueName(value.GetId())
	}
	return e.definitionText(value, destination)
}

// definitionText expands this value, not a name for its as-yet unwritten result.
func (e *ssaEmitter) definitionText(value ssa.Value, destination *CType) string {
	return e.expandExpression(value, 0)
}

// exprCType reports the C type of the text e.expression renders for value. A
// parameter and a local keep the type their declaration uses, which may be a
// DWARF type that is narrower or wider than the SSA value type.
func (e *ssaEmitter) exprCType(value ssa.Value) *CType {
	if e.readsComputedName(value) {
		return e.valueType(value.GetId())
	}
	return e.definitionCType(value)
}

func (e *ssaEmitter) definitionCType(value ssa.Value) *CType {
	if value == nil {
		return nil
	}
	switch typed := value.(type) {
	case *ssa.TypeCast:
		return e.cType(typed.GetType())
	case *ssa.BinOp:
		if (typed.Op == ssa.OpAdd || typed.Op == ssa.OpSub) && (e.pointerOperand(typed.X) || e.pointerOperand(typed.Y)) {
			// This emitter performs pointer-typed additions and subtractions in
			// uintptr_t arithmetic, so the rendered expression is an integer.
			return unsignedType(int64(e.p.pointerSize))
		}
		return e.valueType(value.GetId())
	case *ssa.UnOp:
		return e.cType(typed.GetType())
	case *ssa.Parameter:
		if typ := e.paramCType[typed.GetId()]; typ != nil {
			return typ
		}
		return e.cType(typed.GetType())
	case *ssa.ConstInst:
		return e.constCType(typed)
	}
	return e.valueType(value.GetId())
}

// pointerOperand reports that the operand is an SSA pointer.
func (e *ssaEmitter) pointerOperand(id int64) bool {
	if e == nil || e.fn == nil {
		return false
	}
	value, _ := e.fn.GetValueById(id)
	return value != nil && isPointerSSA(value.GetType())
}

// callReturnCType reports the return type of the callee as the emitted C
// declares it. The SSA type of the call result can differ from it, for example
// an integer carrier for a function whose signature returns a structure
// pointer, and the assignment then needs a cast.
func (e *ssaEmitter) callReturnCType(call *ssa.Call) *CType {
	if call == nil {
		return nil
	}
	callee, ok := call.GetValueById(call.Method)
	if !ok || callee == nil {
		return nil
	}
	if function, ok := callee.(*ssa.Function); ok {
		if e.selected[function.GetName()] && !e.knownExtern(function.GetName()) {
			if canonical := e.functionByName[function.GetName()]; canonical != nil {
				function = canonical
			}
			ret, _, _ := e.signature(function)
			return ret
		}
	}
	name := e.emittedName(callee.GetName())
	if !validIdentifier(name) {
		name = sanitize(name)
	}
	if description := e.modelExtern(name); description != nil && description.Return != nil {
		return description.Return
	}
	if headerExterns[name] {
		// The header declares the real type; the assignment keeps its cast.
		return nil
	}
	if _, ok := callee.(*ssa.Function); ok {
		// externPrototypes declares every other callee as `uint64_t name()`.
		// Returning that type keeps the assignment from adding a cast the
		// prototype already states.
		return unsignedType(8)
	}
	return nil
}

// constCType reports the C type of a rendered literal. Integer literals carry
// an unsigned 64-bit suffix, so they already have the LowIR width. An integer
// that names a printable string or a data blob renders as an address, so its
// text is a pointer even though its raw value is a number.
func (e *ssaEmitter) constCType(constant *ssa.ConstInst) *CType {
	if constant == nil {
		return nil
	}
	switch raw := constant.GetRawValue().(type) {
	case string:
		return e.bytePointerType()
	case bool:
		return &CType{Kind: TypeBool, Bits: 1, Size: 1}
	case float32:
		return &CType{Kind: TypeFloat, Bits: 32, Size: 4}
	case float64:
		return &CType{Kind: TypeFloat, Bits: 64, Size: 8}
	case int64:
		return e.numericConstCType(uint64(raw))
	case uint64:
		return e.numericConstCType(raw)
	case int:
		return e.numericConstCType(uint64(raw))
	case uint:
		return e.numericConstCType(uint64(raw))
	case int32:
		return e.numericConstCType(uint64(raw))
	case uint32:
		return e.numericConstCType(uint64(raw))
	case int16:
		return e.numericConstCType(uint64(raw))
	case uint16:
		return e.numericConstCType(uint64(raw))
	case int8:
		return e.numericConstCType(uint64(raw))
	case uint8:
		return e.numericConstCType(uint64(raw))
	}
	return &CType{Kind: TypeUInt, Bits: 64, Size: 8}
}

// numericConstCType answers the C type of a numeric literal that may render as
// an address rather than as a number.
func (e *ssaEmitter) numericConstCType(value uint64) *CType {
	if e.artifact != nil {
		if text, ok := e.artifact.StringAt(value, 256); ok && len(text) >= 2 {
			return e.bytePointerType()
		}
	}
	if _, _, ok := e.data.ensure(value); ok {
		return e.bytePointerType()
	}
	return &CType{Kind: TypeUInt, Bits: 64, Size: 8}
}

// isVoidPointerCType reports a pointer to void, the type every object pointer
// converts to and from implicitly.
func isVoidPointerCType(t *CType) bool {
	if t == nil || t.Kind != TypePointer {
		return false
	}
	return t.Elem == nil || t.Elem.Kind == TypeVoid
}

// uint64Text renders an operand that has to take part in 64-bit unsigned
// arithmetic. A value that is a 64-bit unsigned variable, a literal with a ULL
// suffix, or a pointer (one cast) needs no further widening.
func (e *ssaEmitter) uint64Text(value ssa.Value, text string) string {
	if value == nil {
		return text
	}
	typ := e.exprCType(value)
	if typ != nil {
		switch {
		case typ.Kind == TypeUInt && typ.Bits >= 64:
			return text
		case typ.Kind == TypeBool:
			// A comparison already yields 0 or 1 in the 64-bit expression
			// that consumes it.
			return text
		case typ.Kind == TypePointer || typ.Kind == TypeArray:
			return "(uint64_t)(" + text + ")"
		}
	}
	if _, isConstant := value.(*ssa.ConstInst); isConstant {
		// Integer literals print with a ULL suffix; the ones that do not (0)
		// promote to the other operand's width.
		return text
	}
	return "(uint64_t)(" + text + ")"
}

// wideIntegerCType reports a 64-bit C integer. Every cast between the members
// of this family keeps the two's complement bit pattern.
func wideIntegerCType(t *CType) bool {
	return integerCType(t) && t.Bits >= 64 && t.Kind != TypeChar && t.Kind != TypeBool
}

// bitwiseText renders an operand of a bitwise operator. The operator works on
// the C integer that holds the value; a 64-bit value already has the LowIR
// width, so only a narrower operand or a pointer needs a widening cast.
func (e *ssaEmitter) bitwiseText(value ssa.Value, text string) string {
	if value == nil {
		return text
	}
	typ := e.exprCType(value)
	if typ != nil {
		if wideIntegerCType(typ) || typ.Kind == TypeBool {
			return text
		}
		if typ.Kind == TypePointer || typ.Kind == TypeArray {
			return "(uint64_t)(" + text + ")"
		}
	}
	if _, isConstant := value.(*ssa.ConstInst); isConstant {
		return text
	}
	return "(uint64_t)(" + text + ")"
}

// bytePointerType is C's byte pointer: pointer arithmetic on it is unscaled,
// which is how LowIR adds offsets. It names an unknown pointer honestly, and
// unlike uint8_t * it counts as a typed C type.
func (e *ssaEmitter) bytePointerType() *CType {
	return &CType{Kind: TypePointer, Elem: &CType{Kind: TypeChar, Bits: 8, Size: 1}, Size: e.p.pointerSize}
}

// bytePointerText renders a value that is added to a byte offset. LowIR adds
// bytes, so a pointer operand becomes a uint8_t pointer; one that already is a
// byte pointer keeps its spelling.
func (e *ssaEmitter) bytePointerText(value ssa.Value, text string) string {
	if typ := e.exprCType(value); typ != nil {
		if isVoidPointerCType(typ) {
			// void * arithmetic is byte arithmetic in the C dialects the
			// generated file targets (gcc, clang); the pointer keeps its
			// honest type and the offset needs no byte-pointer cast.
			return text
		}
		if typ.Kind == TypePointer || typ.Kind == TypeArray {
			elem := typ.Elem
			if elem != nil && (elem.Kind == TypeChar || (elem.Kind == TypeUInt && elem.Bits <= 8)) {
				return text
			}
		}
	}
	if strings.HasPrefix(text, "((uint8_t *)(") || strings.HasPrefix(text, "(uint8_t *)(") {
		return text
	}
	return "((uint8_t *)(" + text + "))"
}

// derefText renders an lvalue of type pointee at address. The cast is written
// directly: C allows a pointer to be built from an integer or another pointer
// with one cast, so no uintptr_t intermediate is needed.
// splitDerefText recovers the address from a dereference the emitter wrote as
// (*(TYPE *)(ADDR)). The type text never contains a parenthesis, so the first
// " *)(" separates it from the address.
func splitDerefText(text string) (string, bool) {
	const prefix = "(*("
	if !strings.HasPrefix(text, prefix) || !strings.HasSuffix(text, "))") {
		return "", false
	}
	rest := text[len(prefix) : len(text)-2]
	if strings.HasPrefix(rest, "(") {
		rest = rest[1:]
	}
	const marker = " *)("
	at := strings.Index(rest, marker)
	if at < 0 {
		return "", false
	}
	address := rest[at+len(marker):]
	for strings.HasPrefix(address, "(") && strings.HasSuffix(address, ")") {
		address = address[1 : len(address)-1]
	}
	if address == "" {
		return "", false
	}
	return address, true
}

func derefText(pointee *CType, address string) string {
	if alreadyCasted(&CType{Kind: TypePointer, Elem: pointee, Bits: 64, Size: 8}, address) {
		// The address already has the pointee pointer type; one dereference is
		// the whole access.
		return "(*(" + address + "))"
	}
	return "(*(" + CTypeName(pointee) + " *)(" + address + "))"
}

// derefAddress renders a dereference whose address is a name. A name the body
// only ever dereferences with one pointee type is declared as that pointer, so
// the access is a plain dereference and the cast goes away.
func (e *ssaEmitter) derefAddress(pointee *CType, address string) string {
	if pointee != nil && validIdentifier(address) && e.derefPointees[address] == CTypeName(pointee) {
		return "(*" + address + ")"
	}
	return derefText(pointee, address)
}
