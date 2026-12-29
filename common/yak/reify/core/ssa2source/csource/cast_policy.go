package csource

import (
	"math"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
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
	// A signed value can be negative. Dropping an unsigned conversion
	// can change the next extension, e.g. (uint64_t)(uint32_t)(int8_t)-1.
	if integerCType(from) && from.Signed && to.Kind == TypeUInt {
		return false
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

// Cross the pointer boundary at full address width. In particular, a
// narrow integer cannot represent every pointer even if the eventual
// reader is interested only in the low register bits.
func explicitCastText(to, from *CType, text string) string {
	if to != nil && to.Kind == TypeUInt && from != nil && from.Kind == TypePointer && from.Size == 8 {
		// A generated pointer view need not interrupt an unsigned
		// register conversion. Keep the final width even for a narrow read.
		if inner, ok := castOperand(text, "(void *)"); ok {
			if to.Bits == 64 {
				if strings.HasSuffix(inner, "ULL") && constantCastFits(to, inner) {
					return inner
				}
				return "(" + CTypeName(to) + ")(" + inner + ")"
			}
			if literal, ok := literal32(to, inner); ok {
				return literal
			}
		}
		if inner, ok := castOperand(text, "(void *)(uintptr_t)"); ok && to.Bits == 64 {
			return "(uintptr_t)(" + inner + ")"
		}
	}
	if integerCType(to) && from != nil && from.Kind == TypePointer {
		if inner, ok := maskedRegister(text); ok && from.Size == 8 {
			text = inner
		} else if to.Kind != TypeBool && to.Bits > 0 && to.Bits < from.Size*8 {
			return "(" + CTypeName(to) + ")(uintptr_t)(" + text + ")"
		}
	}
	if to != nil && to.Kind == TypePointer && integerCType(from) && from.Bits > 0 && from.Bits < to.Size*8 {
		return "(" + CTypeName(to) + ")(uintptr_t)(" + text + ")"
	}
	if to != nil && to.Kind == TypeFloat && from != nil {
		if from.Kind == TypePointer || from.Kind == TypeArray {
			return "(" + CTypeName(to) + ")(uintptr_t)(" + text + ")"
		}
		if from.Kind == TypeVec128 {
			return "(" + CTypeName(to) + ")(__reify_v128_to_u64(" + text + "))"
		}
	}
	return "(" + CTypeName(to) + ")(" + text + ")"
}

// Use the literal's own 32-bit type when all its bits and its sign
// already agree with the conversion. Keep out-of-range casts explicit.
func literal32(to *CType, text string) (string, bool) {
	if to == nil || to.Bits != 32 || (to.Kind != TypeInt && to.Kind != TypeUInt) ||
		!strings.HasPrefix(text, "0x") || !strings.HasSuffix(text, "ULL") {
		return "", false
	}
	n, err := strconv.ParseUint(text[2:len(text)-3], 16, 32)
	if err != nil || (to.Signed && n > math.MaxInt32) {
		return "", false
	}
	if to.Signed {
		return strings.TrimSuffix(text, "ULL"), true
	}
	return strings.TrimSuffix(text, "LL"), true
}

// castText wraps text in a cast to typ unless the text already has that type.
func castText(typ *CType, from *CType, text string) string {
	if literal, ok := literal32(typ, text); ok {
		return literal
	}
	if redundantCast(typ, from) || constantCastFits(typ, text) {
		return text
	}
	return explicitCastText(typ, from, text)
}

// Address recovery can briefly render a masked register as a byte pointer.
// Keep the mask when a 64-bit pointer is immediately read as an integer.
// Only accept the complete form produced by addressExpression.
func maskedRegister(text string) (string, bool) {
	inner, ok := strings.CutPrefix(text, "((uint8_t *)(")
	if !ok || strings.ContainsAny(inner, `"'`) {
		return "", false
	}
	inner, ok = strings.CutSuffix(inner, "))")
	if !ok || !maskedWord(inner) {
		return "", false
	}
	return inner, true
}

func maskedWord(inner string) bool {
	if stripOuterParens(inner) == inner {
		return false
	}
	for _, mask := range []string{" & 0xffULL)", " & 0xffffULL)", " & 0xffffffffULL)"} {
		if strings.HasSuffix(inner, mask) {
			return true
		}
	}
	return false
}

// assignText renders the value of one assignment expression. An implicit
// conversion performs the same conversion a cast would, so the cast is only
// kept where C does not convert implicitly: pointer to integer, integer to
// pointer and structure copies.
func assignText(to, from *CType, text string) string {
	if to == nil {
		return text
	}
	if integerCType(to) && from != nil && from.Kind == TypePointer && from.Size == 8 {
		if inner, ok := maskedRegister(text); ok {
			return inner
		}
	}
	if (pointerCType(to) || integerCType(to)) && text == "(void *)(0)" {
		return "0"
	}
	if (pointerCType(to) || integerCType(to)) && isNullPointerLiteral(text) {
		// Zero is valid for both an integer and a null pointer.
		return text
	}
	if implicitConversion(to, from) || alreadyCasted(to, text) || constantCastFits(to, text) {
		// A literal that fits the target converts without a cast, the same way
		// an implicit conversion does.
		return text
	}
	return explicitCastText(to, from, text)
}

// isNullPointerLiteral reports the integer literal 0, with or without a
// numeric suffix.
func isNullPointerLiteral(text string) bool {
	switch text {
	case "0", "0ULL", "0UL", "0U", "0L", "0x0ULL":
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
	return castCoversWholeExpression(CTypeName(to), strings.TrimSpace(text))
}

// castCoversWholeExpression distinguishes a cast around the complete
// expression from a compound expression whose first operand happens to start
// with the same cast, e.g. ((void *)(a) - (void *)(b)).
func castCoversWholeExpression(name, text string) bool {
	if text == "" || name == "" {
		return false
	}
	if text[0] == '(' {
		if close := matchingParen(text, 0); close == len(text)-1 {
			if castCoversWholeExpression(name, strings.TrimSpace(text[1:close])) {
				return true
			}
		}
	}
	typePrefix := "(" + name + ")"
	if !strings.HasPrefix(text, typePrefix) {
		return false
	}
	rest := strings.TrimSpace(text[len(typePrefix):])
	if rest == "" || rest[0] != '(' {
		return false
	}
	for len(rest) > 0 {
		if rest[0] != '(' {
			return false
		}
		close := matchingParen(rest, 0)
		if close < 0 {
			return false
		}
		rest = strings.TrimSpace(rest[close+1:])
	}
	return true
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

// A plain name uses its emitted declaration. The SSA type of an
// address expression can instead describe the first element of an
// array, even though the expression takes the address of the array.
func (e *ssaEmitter) callArgument(to, from *CType, text string) string {
	return e.callArgumentValue(to, from, text, nil)
}

func (e *ssaEmitter) callArgumentValue(to, from *CType, text string, value ssa.Value) string {
	// A shorter call can inherit a vector slot from another call site.
	// The padding zero must initialize the union, not cast an int to it.
	if from == nil && to != nil && to.Kind == TypeVec128 && text == "0" {
		return e.coerceExprToVec128(nil, text)
	}
	if to != nil && to.Kind == TypePointer && validIdentifier(text) {
		if decl := e.declNameTypes[text]; decl != nil && decl.Kind == TypePointer && CTypeName(decl) == CTypeName(to) {
			return text
		}
	}
	return e.callArgText(to, from, text, value)
}

// callArgText renders one argument. A narrow integer parameter truncates the
// argument, and the generated C states that truncation instead of relying on
// the implicit conversion; every other conversion follows assignText.
func (e *ssaEmitter) callArgText(to, from *CType, text string, value ssa.Value) string {
	if to != nil && to.Kind == TypeVec128 && (from == nil || from.Kind != TypeVec128) {
		return e.coerceExprToVec128(value, text)
	}
	if to != nil && integerCType(to) && to.Bits > 0 && to.Bits < 64 {
		if sameCType(to, from) {
			return text
		}
		if literal, ok := literal32(to, text); ok {
			return literal
		}
		if from == nil || !integerCType(from) || from.Bits >= to.Bits {
			return explicitCastText(to, from, text)
		}
	}
	return assignText(to, from, text)
}

// assignmentText renders value for an assignment whose destination already has
// the value's declared type: the outermost cast only restates that type. The
// cast is kept when the value's own source type would not convert implicitly,
// as in an integer that came from a pointer.
func (e *ssaEmitter) assignmentText(value ssa.Value, destination *CType) string {
	if c, ok := value.(*ssa.ConstInst); ok && destination != nil && destination.Kind == TypePointer {
		if text, ok := e.dataPointerAssignment(c, destination); ok {
			return text
		}
	}
	if e.readsComputedName(value) {
		return e.valueName(value.GetId())
	}
	return e.definitionText(value, destination)
}

// Keep the data pointer when the destination is a pointer. The usual
// register expression casts it to a uint64_t, which cannot be assigned
// implicitly to a pointer field. String literals and difference bases
// already render as addresses.
func (e *ssaEmitter) dataPointerAssignment(c *ssa.ConstInst, destination *CType) (string, bool) {
	addr, ok := constAddress(c)
	if !ok || addr == 0 || e.differenceBases[addr] {
		return "", false
	}
	if _, literal := e.literalAt(addr); literal {
		return "", false
	}
	blob, offset, ok := e.data.ensure(addr)
	if !ok {
		return "", false
	}
	text := e.data.pointerExpr(blob, offset)
	if e.data.codeOnly {
		return assignText(destination, unsignedType(8), text), true
	}
	return assignText(destination, e.bytePointerType(), text), true
}

// definitionText expands this value, not a name for its as-yet unwritten result.
func (e *ssaEmitter) definitionText(value ssa.Value, destination *CType) string {
	if cast, ok := ssa.ToTypeCast(value); ok {
		target := e.cType(value.GetType())
		if inner, ok := e.fn.GetValueById(cast.Value); ok && inner != nil {
			if constant, ok := ssa.ToConstInst(inner); ok {
				dest := destination
				if dest == nil || dest.Kind != TypePointer {
					dest = target
				}
				if dest != nil && dest.Kind == TypePointer {
					if text, ok := e.dataPointerAssignment(constant, dest); ok {
						return text
					}
				}
			}
			from := e.exprCType(inner)
			if absorbsCast(destination, target, from) {
				text := e.expressionAt(inner, 0)
				if target.Kind == TypeFloat && (e.isVec128Value(inner) || isVec128ResultText(text)) {
					// A vector helper returns the union; convert its scalar lane
					// in expandExpression instead of absorbing the cast.
				} else {
					if target.Kind == TypeUInt && target.Bits == 64 && destination != nil && destination.Bits == 64 {
						if folded, ok := e.zeroExtendedText(inner, text); ok {
							return folded
						}
					}
					return text
				}
			}
		}
	}
	return e.expandExpression(value, 0)
}

// exprCType reports the C type of the text e.expression renders for value. A
// parameter and a local keep the type their declaration uses, which may be a
// DWARF type that is narrower or wider than the SSA value type.
func (e *ssaEmitter) exprCType(value ssa.Value) *CType {
	if e.readsComputedName(value) {
		return e.materializedType(value.GetId())
	}
	return e.definitionCType(value)
}

func (e *ssaEmitter) definitionCType(value ssa.Value) *CType {
	if value == nil {
		return nil
	}
	if canonical, ok := e.aliasIDs[value.GetId()]; ok && canonical != 0 && canonical != value.GetId() {
		// The text is the alias name, so the type is the one that name has.
		return e.materializedType(canonical)
	}
	switch typed := value.(type) {
	case *ssa.Call:
		if e.inlineIDs[typed.GetId()] {
			// The text is the call expression, which carries the return type
			// the callee's declaration states.
			if typ := e.callReturnCType(typed); typ != nil {
				return typ
			}
			return e.valueType(typed.GetId())
		}
		return e.materializedType(typed.GetId())
	case *ssa.TypeCast:
		target := e.cType(typed.GetType())
		// expressionBody elides the cast of a comparison. Its value fits,
		// but a shift still needs the width of the actual C operand.
		if integerCType(target) {
			if base, ok := e.fn.GetValueById(typed.Value); ok && integerComparison(base) {
				return e.exprCType(base)
			}
		}
		return target
	case *ssa.BinOp:
		return e.binOpTextCType(typed, false)
	case *ssa.UnOp:
		return e.unOpTextCType(typed)
	case *ssa.Parameter:
		if typ := e.paramCType[typed.GetId()]; typ != nil {
			return typ
		}
		return e.cType(typed.GetType())
	case *ssa.ConstInst:
		return e.constCType(typed)
	}
	return e.materializedType(value.GetId())
}

// Two addresses must be added as integers. The same applies when a sum
// is compared with an addend for carry: C pointer addition can let the
// optimizer discard the wraparound path.
func integerSum(sum *ssa.BinOp, leftPointer, rightPointer bool) bool {
	if leftPointer && rightPointer {
		return true
	}
	if !leftPointer && !rightPointer && !isPointerSSA(sum.GetType()) {
		return false
	}
	for _, user := range sum.GetUsers() {
		cmp, ok := ssa.ToBinOp(user)
		if ok && (cmp.Op == ssa.OpLt || cmp.Op == ssa.OpGtEq) &&
			cmp.X == sum.GetId() && (cmp.Y == sum.X || cmp.Y == sum.Y) {
			return true
		}
	}
	return false
}

// A size computed in a general register can pass through a pointer
// reinterpretation before the final displacement is added. Keep the
// arithmetic unsigned until a consumer actually needs an address.
func (e *ssaEmitter) offsetOperand(v ssa.Value) (ssa.Value, bool) {
	cast, ok := v.(*ssa.TypeCast)
	if ok && e.inlineIDs[cast.GetId()] && e.p.pointerSize == 8 && isPointerSSA(cast.GetType()) {
		inner, _ := e.fn.GetValueById(cast.Value)
		if _, ok := inner.(*ssa.BinOp); ok {
			if t := e.exprCType(inner); t != nil && t.Kind == TypeUInt && t.Bits == 64 {
				return inner, false
			}
		}
	}
	return v, e.renderedPointer(v)
}

// binOpTextCType reports the C type of the text a binary operation renders.
// It has to follow the renderer, not the SSA type: a bitwise operation over a
// pointer is written as 64-bit integer arithmetic, and a comparison always
// yields a C int, so a destination reached by that text needs the conversion
// the declaration states.
// plainVoidPointerExpression reports whether the rendered operand text has
// C type void * (with no concrete pointee alias), where GNU byte arithmetic is
// already well typed. A compound expression rooted at frame or a declared
// uint8_t * / struct pointer is not plain void * even when its SSA result type
// says ptr64.
func (e *ssaEmitter) plainVoidPointerExpression(value ssa.Value, text string) bool {
	trimmed := strings.TrimSpace(text)
	for strings.HasPrefix(trimmed, "(") && matchingParen(trimmed, 0) == len(trimmed)-1 {
		trimmed = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	tokens := readIdentifierTokens(trimmed)
	if len(tokens) == 0 {
		return false
	}
	for _, token := range tokens {
		if token == "frame" || token == "__reify_frame" {
			return false
		}
		if typ := e.declaredType(token); typ != nil && pointerCType(typ) {
			if !isVoidPointerCType(typ) || typ.Alias != "" {
				return false
			}
		}
	}
	if typ := e.exprCType(value); typ != nil && pointerCType(typ) {
		return isVoidPointerCType(typ) && typ.Alias == ""
	}
	return false
}

func readIdentifierTokens(text string) []string {
	var out []string
	for i := 0; i < len(text); {
		if !isIdentByte(text[i]) || (text[i] >= '0' && text[i] <= '9') {
			i++
			continue
		}
		start := i
		for i < len(text) && isIdentByte(text[i]) {
			i++
		}
		out = append(out, text[start:i])
	}
	return out
}

func (e *ssaEmitter) binOpTextCType(binop *ssa.BinOp, callArgument bool) *CType {
	if e.wrapWidth(binop) != 0 {
		return unsignedType(8)
	}
	left, _ := e.fn.GetValueById(binop.X)
	right, _ := e.fn.GetValueById(binop.Y)
	var leftPointer, rightPointer bool
	switch binop.Op {
	case ssa.OpAdd:
		left, leftPointer = e.offsetOperand(left)
		right, rightPointer = e.offsetOperand(right)
	case ssa.OpSub:
		left, leftPointer = e.offsetOperand(left)
		rightPointer = e.renderedPointer(right)
	default:
		leftPointer = e.renderedPointer(left)
		rightPointer = e.renderedPointer(right)
	}
	if (binop.Op == ssa.OpAdd || binop.Op == ssa.OpSub) &&
		!leftPointer && !rightPointer && isPointerSSA(binop.GetType()) {
		// Address recovery can turn an integer register plus a constant
		// into an explicit address. Other integer operands stay numeric,
		// even if a later phi gave their result a pointer type.
		_, rhsConstant := constInt(right)
		_, lhsConstant := constInt(left)
		if e.binOpOperandIsFrame(binop.X) || e.binOpOperandIsFrame(binop.Y) {
			return e.bytePointerType()
		}
		if rhsConstant || (lhsConstant && binop.Op == ssa.OpAdd) {
			if info := e.analyzeRaw(binop, 0); !info.failed && !info.isAbsolute && info.base != "" {
				// At a call boundary addressExpression only emits addresses
				// for frame storage. Other numeric offsets need conversion
				// to the declared parameter type. Keep their address role
				// when selecting register arithmetic inside an expression.
				if callArgument && info.base != "frame" {
					return unsignedType(8)
				}
				return e.cType(binop.GetType())
			}
		}
		return unsignedType(8)
	}
	switch binop.Op {
	case ssa.OpAdd:
		if integerSum(binop, leftPointer, rightPointer) {
			return unsignedType(8)
		}
		if leftPointer || rightPointer {
			// Byte offset arithmetic reads and writes a byte pointer. Keeping
			// that type is also what makes a caller cast the sum to the
			// pointer type the callee's parameter states.
			return e.bytePointerType()
		}
	case ssa.OpSub:
		if leftPointer && rightPointer {
			// A difference of addresses is a byte count, an integer.
			return signedType(8)
		}
		if leftPointer {
			return e.bytePointerType()
		}
		if rightPointer {
			return unsignedType(8)
		}
	case ssa.OpMul, ssa.OpDiv, ssa.OpMod:
		// A product, quotient or remainder used as an address can acquire the
		// pointer type of a later phi. The C expression is still numeric.
		if isPointerSSA(binop.GetType()) || leftPointer || rightPointer {
			return unsignedType(8)
		}
	case ssa.OpShr:
		if typ := e.cType(binop.GetType()); typ.Signed {
			return typ
		}
		return unsignedType(8)
	case ssa.OpAnd, ssa.OpOr, ssa.OpXor, ssa.OpAndNot, ssa.OpShl:
		// The renderer states the 64-bit integer its operands are taken as.
		return unsignedType(8)
	}
	switch binaryOperator(binop.Op) {
	case "==", "!=", "<", ">", "<=", ">=":
		return &CType{Kind: TypeInt, Bits: 32, Size: 4}
	}
	return e.cType(binop.GetType())
}

// unOpTextCType reports the C type of the text a unary operation renders.
func (e *ssaEmitter) unOpTextCType(unop *ssa.UnOp) *CType {
	switch unop.Op {
	case ssa.OpNeg:
		return signedType(8)
	case ssa.OpBitwiseNot:
		return unsignedType(8)
	}
	return e.cType(unop.GetType())
}

// renderedPointer reports that the text the emitter writes for value is a C
// pointer. The SSA type is not enough: the same value renders as integer
// arithmetic when a reader asks for a 64-bit integer, and two addresses added
// write a number.
func (e *ssaEmitter) renderedPointer(value ssa.Value) bool {
	if value == nil {
		return false
	}
	typ := e.exprCType(value)
	return typ != nil && (typ.Kind == TypePointer || typ.Kind == TypeArray)
}

// Only strip complete generated casts. A leading cast may instead
// belong to the first operand of a longer expression.
func castOperand(text, prefix string) (string, bool) {
	operand, ok := strings.CutPrefix(text, prefix)
	if !ok || !strings.HasPrefix(operand, "(") || !strings.HasSuffix(operand, ")") ||
		strings.Contains(operand, "/*") || strings.Contains(operand, "//") || strings.ContainsAny(operand, `"'`) {
		return "", false
	}
	inner := stripOuterParens(operand)
	return inner, len(inner) < len(operand) && inner != ""
}

// A rendering pass can revise a pointer temporary to an integer. Keep
// the final integer conversion, but skip a transient void pointer view
// when the target pointer has the same width. Only peel a complete cast.
func (e *ssaEmitter) pointerBits(text string) string {
	if e.p == nil || e.p.pointerSize != 8 {
		return text
	}
	if inner, ok := castOperand(text, "(void *)"); ok {
		return inner
	}
	return text
}

// uint64PointerText converts a rendered pointer expression to uint64_t. On a
// 64-bit target uint64_t has the pointer width, so C permits the direct cast;
// the uintptr_t intermediate is only needed for narrower pointer targets.
func (e *ssaEmitter) uint64PointerText(text string) string {
	if e.p != nil && e.p.pointerSize == 8 {
		return "(uint64_t)(" + text + ")"
	}
	return "(uint64_t)(uintptr_t)(" + text + ")"
}

// pointerAddressCast renders an explicit cast from an address expression to a
// pointer type. A 64-bit target permits one direct cast; narrower pointer
// targets keep the uintptr_t intermediate.
func (e *ssaEmitter) pointerAddressCast(typeName, text string) string {
	if e.p != nil && e.p.bits == 64 {
		return "(" + typeName + ")(" + text + ")"
	}
	return "(" + typeName + ")(uintptr_t)(" + text + ")"
}

// selectArmText converts one arm of a pointer conditional to the result type.
// Same-type arms need no cast; other pointer arms need one cast only.
func (e *ssaEmitter) selectArmText(dt, from *CType, text string) string {
	if dt == nil {
		return text
	}
	if from != nil && sameCType(dt, from) {
		return text
	}
	if from != nil && pointerCType(from) && e.p != nil && e.p.pointerSize == 8 {
		return "(" + CTypeName(dt) + ")(" + text + ")"
	}
	return assignText(dt, from, text)
}

// integerOperandText turns a pointer operand into the 64-bit integer the
// operation works on. C does not convert a pointer implicitly, so the cast
// states the bit pattern the arithmetic reads.
func (e *ssaEmitter) integerOperandText(value ssa.Value, text string) string {
	if !e.renderedPointer(value) {
		// A coalesced/inline wrapper can carry an integer SSA type while its
		// rendered text is still the pointer temporary's declaration.
		if validIdentifier(text) {
			if declared := e.declNameTypes[text]; declared != nil && (declared.Kind == TypePointer || declared.Kind == TypeArray) {
				return e.uint64PointerText(text)
			}
			if value != nil {
				if typ := e.valueType(value.GetId()); pointerCType(typ) {
					return e.uint64PointerText(text)
				}
			}
		}
		if e.pointerArithmeticText(text) {
			return e.uint64PointerText(text)
		}
		return text
	}
	if e.p != nil && e.p.pointerSize == 8 {
		if inner, ok := maskedRegister(text); ok {
			return inner
		}
	}
	if strings.HasPrefix(text, "(uint64_t)(") {
		return text
	}
	inner := e.pointerBits(text)
	if e.p != nil && e.p.pointerSize == 8 && strings.HasSuffix(inner, "ULL") && constantCastFits(unsignedType(8), inner) {
		return inner
	}
	return "(uint64_t)(" + inner + ")"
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
		// Match the exact void * return in the emitted prototype. Other
		// pointer-like library results can have a concrete pointee type.
		switch name {
		case "malloc", "calloc", "realloc", "memcpy", "memmove", "memset", "memchr":
			return e.p.pointerType()
		}
		// A size_t result has the same width and signedness as the
		// target's size type. Keep the cast for other header declarations.
		if def, ok := symbol.Lookup(name); ok && def.Return.Kind == symbol.Size {
			return unsignedType(e.p.pointerSize)
		}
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
	return cTypeU64
}

// numericConstCType answers the C type of a numeric literal that may render as
// an address rather than as a number.
func (e *ssaEmitter) numericConstCType(value uint64) *CType {
	if e.differenceBases[value] {
		return e.p.pointerType()
	}
	if _, ok := e.literalAt(value); ok {
		return e.bytePointerType()
	}
	if _, _, ok := e.data.ensure(value); ok {
		return e.bytePointerType()
	}
	return cTypeU64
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
	if folded, ok := e.zeroExtendedText(value, text); ok {
		return folded
	}
	typ := e.exprCType(value)
	if typ != nil {
		switch {
		case typ.Kind == TypeUInt && typ.Bits >= 64:
			return text
		case typ.Kind == TypePointer || typ.Kind == TypeArray:
			return "(uint64_t)(" + e.pointerBits(text) + ")"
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
	if folded, ok := e.zeroExtendedText(value, text); ok {
		return folded
	}
	// A coalesced/inline wrapper can report an integer SSA type while its
	// rendered text is still the pointer temporary's declaration. Check the
	// spelling before accepting the integer wrapper type.
	if validIdentifier(text) {
		if declared := e.declNameTypes[text]; declared != nil && (declared.Kind == TypePointer || declared.Kind == TypeArray) {
			return e.uint64PointerText(text)
		}
	}
	// Pointer arithmetic hidden behind an inline integer cast must still be
	// converted through uintptr_t before a bitwise operation.
	if e.pointerArithmeticText(text) {
		return e.uint64PointerText(text)
	}
	// A folded select can render pointer arms even when its wrapper reports an
	// integer type; convert the pointer value to an unsigned word for bitwise
	// integer arithmetic.
	if value != nil && strings.Contains(text, " ? ") {
		if vt := e.valueType(value.GetId()); vt != nil && (vt.Kind == TypePointer || vt.Kind == TypeArray) {
			return e.uint64PointerText(text)
		}
	}
	if call, ok := ssa.ToCall(value); ok {
		if rt := e.callReturnCType(call); rt != nil && (rt.Kind == TypePointer || rt.Kind == TypeArray) {
			return e.uint64PointerText(e.pointerBits(text))
		}
	}
	if rt := e.renderedCallPointerCType(text); rt != nil {
		return e.uint64PointerText(e.pointerBits(text))
	}
	typ := e.exprCType(value)
	if typ == nil && value != nil {
		// A coalesced select can lose its SSA type while its declaration still
		// carries the pointer type; keep the rendered bit pattern numeric.
		typ = e.valueType(value.GetId())
	}
	if typ != nil {
		if wideIntegerCType(typ) || typ.Kind == TypeBool {
			return text
		}
		if typ.Kind == TypePointer || typ.Kind == TypeArray {
			return e.uint64PointerText(e.pointerBits(text))
		}
	}
	if _, isConstant := value.(*ssa.ConstInst); isConstant {
		return text
	}
	return "(uint64_t)(" + text + ")"
}

func (e *ssaEmitter) renderedCallPointerCType(text string) *CType {
	s := strings.TrimSpace(text)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	end := 0
	for end < len(s) && (isIdentByte(s[end]) || s[end] == '_') {
		end++
	}
	if end == 0 || end >= len(s) || s[end] != '(' {
		return nil
	}
	callee := s[:end]
	if e.functionByName != nil {
		if fn := e.functionByName[callee]; fn != nil {
			ret, _, _ := e.signature(fn)
			if ret != nil && (ret.Kind == TypePointer || ret.Kind == TypeArray) {
				return ret
			}
		}
	}
	if desc := e.modelExtern(callee); desc != nil && desc.Return != nil && (desc.Return.Kind == TypePointer || desc.Return.Kind == TypeArray) {
		return desc.Return
	}
	if def, ok := symbol.Lookup(callee); ok {
		if rt := csourceFuncFromDef(def, e.p).Return; rt != nil && (rt.Kind == TypePointer || rt.Kind == TypeArray) {
			return rt
		}
	}
	if stdlibExternPointerReturns[callee] || headerExterns[callee] {
		if stdlibExternPointerReturns[callee] {
			return e.p.pointerType()
		}
	}
	return nil
}

func (e *ssaEmitter) pointerArithmeticText(text string) bool {
	if isPointerExprText(text) {
		return true
	}
	s := strings.TrimSpace(text)
	opens := 0
	for len(s) > 0 && s[0] == '(' {
		opens++
		s = strings.TrimSpace(s[1:])
	}
	if opens == 0 || s == "" {
		return false
	}
	end := 0
	for end < len(s) && (s[end] == '_' || s[end] >= 'a' && s[end] <= 'z' || s[end] >= 'A' && s[end] <= 'Z' || s[end] >= '0' && s[end] <= '9') {
		end++
	}
	if end == 0 {
		return false
	}
	root := s[:end]
	if root == "frame" {
		// A bare frame base is pointer arithmetic when the expression
		// continues with an operator.
		rest := strings.TrimSpace(s[end:])
		return strings.HasPrefix(rest, "+") || strings.HasPrefix(rest, "-") || rest == ")" || rest == ""
	}
	if declared := e.declNameTypes[root]; declared != nil && (declared.Kind == TypePointer || declared.Kind == TypeArray) {
		rest := strings.TrimSpace(s[end:])
		return strings.HasPrefix(rest, "+") || strings.HasPrefix(rest, "-")
	}
	return false
}

// bytePointerType is C's byte pointer: pointer arithmetic on it is unscaled,
// which is how LowIR adds offsets. It names an unknown pointer honestly, and
// unlike uint8_t * it counts as a typed C type.
func (e *ssaEmitter) bytePointerType() *CType {
	if e != nil && e.p != nil {
		if e.p.pointerSize == 4 {
			return cTypeBytePtr4
		}
		if e.p.pointerSize == 8 {
			return cTypeBytePtr8
		}
	}
	if e != nil && e.p != nil {
		return &CType{Kind: TypePointer, Elem: cTypeByte, Size: e.p.pointerSize}
	}
	return cTypeBytePtr8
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
		// The plain form is only valid while the declaration really has the
		// pointee pointer type. A view can name a different type (or a name can
		// be reused), and then the cast is what makes the access well formed.
		declared := e.declaredType(address)
		if sameCType(declared, &CType{Kind: TypePointer, Elem: pointee, Bits: 64, Size: 8}) {
			return "(*" + address + ")"
		}
	}
	return derefText(pointee, address)
}

// repairAssignment states the conversion C requires between a variable and the
// value assigned to it. The declaration of the pass is the authority: a pointer
// cannot take an integer and an integer cannot take a pointer without a cast,
// whatever the type inferred for the value said. Only the pointer/integer
// boundary is repaired, because that is the one C never converts implicitly.
func (e *ssaEmitter) repairAssignment(text string) string {
	equal := strings.Index(text, " = ")
	if equal < 0 || !strings.HasSuffix(text, ";") {
		return text
	}
	target := strings.TrimSpace(text[:equal])
	if !validIdentifier(target) {
		return text
	}
	to := e.declaredType(target)
	if to == nil {
		return text
	}
	right := strings.TrimSpace(text[equal+3 : len(text)-1])
	// A full-width integer view of a declared object pointer can flow
	// straight to a void pointer. A narrower intermediate loses bits.
	if isVoidPointerCType(to) && to.Alias == "" && to.Size == 8 && e.p != nil && e.p.pointerSize == 8 {
		bits := e.pointerBits(right)
		for _, prefix := range []string{"(uint64_t)", "(uintptr_t)", "(void *)(uintptr_t)"} {
			name, ok := castOperand(bits, prefix)
			if !ok || !validIdentifier(name) {
				continue
			}
			original := e.declaredType(name)
			if original != nil && original.Kind == TypePointer && original.Size == 8 && original.Alias == "" &&
				(original.Elem == nil || original.Elem.Kind != TypeFunc) {
				return text[:equal+3] + name + ";"
			}
		}
	}
	from := e.textCType(right)
	// A recovered pointer can have a literal address on just one phi
	// edge. The emitted integer literal needs a cast at that assignment.
	if from == nil && pointerCType(to) && constantCastFits(unsignedType(8), right) {
		from = unsignedType(8)
	}
	if from == nil || implicitConversion(to, from) {
		return text
	}
	if wideIntegerCType(to) && from.Kind == TypePointer {
		right = e.pointerBits(right)
	}
	return text[:equal+3] + assignText(to, from, right) + ";"
}

// textCType answers the C type of a rendered expression when the text states
// it: a declared name, an explicit cast, a comparison, or a dereference written
// with its pointee type. Anything else stays unknown and the statement keeps
// the text the emitter produced.
func (e *ssaEmitter) textCType(text string) *CType {
	if text == "" {
		return nil
	}
	if validIdentifier(text) {
		return e.declaredType(text)
	}
	widened := strings.TrimLeft(text, "(")
	for _, name := range integerCastNames {
		if strings.HasPrefix(widened, name+")(") {
			return unsignedType(8)
		}
	}
	if typ, ok := e.pointerCastTextCType(text); ok {
		return typ
	}
	if comparisonResult(text) {
		return &CType{Kind: TypeInt, Bits: 32, Size: 4}
	}
	return nil
}

// integerCastNames lists the integer spellings the renderer puts in front of a
// value it widens or narrows.
var integerCastNames = []string{
	"uint64_t", "int64_t", "uintptr_t", "uint32_t", "int32_t",
	"uint16_t", "int16_t", "uint8_t", "int8_t", "bool",
}

// pointerCastTextCType recognises the leading cast of a pointer expression.
// The renderer writes ((void *)(TEXT)) or ((struct name *)(TEXT)), and the
// pointee text never contains a parenthesis, so the first " *)(" separates the
// type from the operand.
func (e *ssaEmitter) pointerCastTextCType(text string) (*CType, bool) {
	var trimmed string
	switch {
	case strings.HasPrefix(text, "(("):
		trimmed = text[2:]
	case strings.HasPrefix(text, "("):
		trimmed = text[1:]
	default:
		return nil, false
	}
	if trimmed == "" || !isTypeStart(trimmed[0]) {
		return nil, false
	}
	at := strings.Index(trimmed, " *)(")
	if at < 0 {
		if at = strings.Index(trimmed, " *)"); at < 0 {
			return nil, false
		}
	}
	// The cast identifies a pointer but does not state its width.
	// Treat an unknown width conservatively during assignment repair.
	typ := &CType{Kind: TypePointer}
	if e.p != nil {
		typ.Size = e.p.pointerSize
		typ.Bits = typ.Size * 8
	}
	return typ, true
}

func isTypeStart(ch byte) bool {
	return ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z'
}

// comparisonResult reports a parenthesised comparison, which C evaluates to an
// int. The operator has to sit at the outermost level of the expression so a
// comparison nested inside an operand does not count.
func comparisonResult(text string) bool {
	if !strings.HasPrefix(text, "(") {
		return false
	}
	depth := 0
	for index := 0; index < len(text); index++ {
		switch ch := text[index]; ch {
		case '(':
			depth++
		case ')':
			if depth--; depth < 0 {
				return false
			}
		case '=', '!', '<', '>':
			if depth == 1 {
				return true
			}
		}
	}
	return false
}

func (e *ssaEmitter) binOpOperandIsFrame(id int64) bool {
	if e == nil {
		return false
	}
	if e.paramNames[id] == "frame" || e.valueNames[id] == "frame" {
		return true
	}
	if canonical, ok := e.aliasIDs[id]; ok && canonical != 0 && (e.paramNames[canonical] == "frame" || e.valueNames[canonical] == "frame") {
		return true
	}
	if value, ok := e.getValue(id); ok && value != nil {
		if value.GetName() == "frame" || value.GetName() == "entry_rsp" {
			return true
		}
	}
	return false
}
