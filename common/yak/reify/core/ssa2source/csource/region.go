package csource

import (
	"strconv"
	"strings"
)

type blockTransfer struct {
	copies []string
	jump   string
}

// The last copy on a returning edge has no later reader. When its
// destination has the function's exact return type, the return performs
// the same conversion and the right-hand side still runs exactly once.
func (e *ssaEmitter) returnTransfer(lines []string, jump string, ret *CType) blockTransfer {
	last := len(lines) - 1
	name, rhs, ok := strings.Cut(lines[last], " = ")
	typ := e.declNameTypes[name]
	if _, temp := parseValueName(name); !ok || !temp || e.isParamName(name) || !copyScalar(typ) || !copyScalar(ret) {
		return blockTransfer{copies: lines, jump: jump}
	}
	if jump == "return "+name+";" && Declare(typ, "") == Declare(ret, "") {
		return blockTransfer{copies: lines[:last], jump: "return " + rhs}
	}
	if folded, ok := e.maskedConstantReturn(typ, ret, name, strings.TrimSuffix(rhs, ";"), jump); ok {
		return blockTransfer{copies: lines[:last], jump: folded}
	}
	return blockTransfer{copies: lines, jump: jump}
}

// A masked return can consume a constant on its incoming edge. Use the
// emitter's register view only when a whole pointer cast preserves all
// bits. A narrow assignment or a different return type stays explicit.
func (e *ssaEmitter) maskedConstantReturn(t, ret *CType, name, literal, jump string) (string, bool) {
	if t.Alias != "" || ret.Alias != "" || ret.Kind != TypeUInt || ret.Bits != 64 ||
		!strings.HasPrefix(jump, "return (") || !strings.HasSuffix(jump, ");") {
		return "", false
	}
	expr := jump[len("return ") : len(jump)-1]
	if isVoidPointerCType(t) {
		cast := "(uint64_t)(" + name + ")"
		inner := e.pointerBits(literal)
		if inner == literal || !strings.HasPrefix(expr, "("+cast+" & ") {
			return "", false
		}
		literal, expr = inner, strings.Replace(expr, cast, name, 1)
	} else if t.Kind != TypeUInt || t.Bits != 64 {
		return "", false
	}
	match := lowMaskCopy.FindStringSubmatch(expr)
	if match == nil || match[1] != name || !strings.HasPrefix(literal, "0x") || !strings.HasSuffix(literal, "ULL") {
		return "", false
	}
	n, err := strconv.ParseUint(literal[2:len(literal)-3], 16, 64)
	if err != nil {
		return "", false
	}
	mask, err := strconv.ParseUint(match[2], 16, 64)
	return "return 0x" + strconv.FormatUint(n&mask, 16) + "ULL;", err == nil
}
