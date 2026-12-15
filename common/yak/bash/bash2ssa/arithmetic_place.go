package bash2ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"mvdan.cc/sh/v3/syntax"
)

// arithmeticPlace holds the result of evaluating a shell lvalue once.
// In particular, a subscript such as n++ must not be visited again at store.
type arithmeticPlace struct {
	name    string
	key     ssa.Value
	dynamic ssa.Value
}

func (ab *astBuilder) unresolvedArithmetic() {
	file := ""
	if editor := ab.GetEditor(); editor != nil {
		file = editor.GetUrl()
	}
	ab.GetProgram().RecordCompileDiagnostic("unsupported", file, "arithmetic target depends on a runtime expansion")
}

func (ab *astBuilder) arithmeticName(word *syntax.Word) (string, ssa.Value) {
	raw := ab.dynamicOperands[word]
	var start, ref, end string
	if raw != "" {
		i := strings.IndexByte(raw, '$')
		if i < 0 || strings.Contains(raw, "#") {
			return "", nil
		}
		expr := arithmeticParameter.FindString(raw[i:])
		if expr == "" {
			return "", nil
		}
		start, ref, end = raw[:i], paramName(expr), raw[i+len(expr):]
	} else if len(word.Parts) > 1 {
		// A read such as x$index is already a valid arithmetic word in
		// mvdan/sh. Resolve it using the same expansion rules as a write.
		var name strings.Builder
		for _, part := range word.Parts {
			switch p := part.(type) {
			case *syntax.Lit:
				name.WriteString(p.Value)
			case *syntax.ParamExp:
				if ref != "" || p.Param == nil || !syntax.ValidName(p.Param.Value) || p.Index != nil || p.Excl || p.Length || p.Width || p.Slice != nil || p.Repl != nil || p.Exp != nil || p.Names != 0 {
					return "", nil
				}
				start, ref = name.String(), p.Param.Value
				name.Reset()
			default:
				return "", nil
			}
		}
		end = name.String()
		// An accepted word may be numeric (e.g. 10#$digits). If its
		// fixed parts preclude a variable name, retain ordinary word and
		// conversion semantics instead of attempting a dynamic load.
		if start != "" && !syntax.ValidName(start) || !syntax.ValidName("_"+end) {
			return "", nil
		}
	}
	if ref == "" {
		return "", nil
	}
	value := ab.readOrCreate(ref)
	if text, known := arithmeticText(value); known {
		result := start + text + end
		if _, err := strconv.ParseInt(result, 0, 64); err == nil && raw == "" {
			// A numeric prefix can form an octal or hexadecimal literal,
			// not a variable name. Let ordinary word lowering keep its input.
			return "", nil
		}
		if syntax.ValidName(result) {
			return result, nil
		}
	} else if name := ab.captureArithmetic(value, start, end); name != "" {
		return name, nil
	}
	ab.unresolvedArithmetic()
	return "", ab.intrinsic("arith.name", ab.EmitConstInst(start), value, ab.EmitConstInst(end))
}

func (ab *astBuilder) arithmeticPlace(expr syntax.ArithmExpr) (arithmeticPlace, bool) {
	word, ok := expr.(*syntax.Word)
	if !ok || word == nil {
		return arithmeticPlace{}, false
	}
	var index syntax.ArithmExpr
	name, dynamic := ab.arithmeticName(word)
	if len(word.Parts) == 1 {
		if p, ok := word.Parts[0].(*syntax.ParamExp); ok && p.Param != nil && p.Index != nil && p.Short {
			index = p.Index
			if name == "" && dynamic == nil {
				name = p.Param.Value
			}
		}
	}
	if name == "" && dynamic == nil {
		if name, ok = arithmeticVariableName(expr); !ok || !syntax.ValidName(name) {
			return arithmeticPlace{}, false
		}
	}
	target := arithmeticPlace{name: ab.referenceTarget(name), dynamic: dynamic}
	if index != nil {
		target.key = ab.arrayKey(target.name, index)
		if utils.IsNil(target.key) {
			return arithmeticPlace{}, false
		}
	}
	return target, true
}

func (ab *astBuilder) readPlace(target arithmeticPlace) ssa.Value {
	var value ssa.Value
	if target.dynamic != nil {
		value = ab.intrinsic("arith.load", target.dynamic)
	} else {
		value = ab.readOrCreate(target.name)
	}
	if target.key != nil {
		value = ab.ReadMemberCallValue(value, target.key)
	}
	if utils.IsNil(value) {
		return ab.EmitUndefined("arithmetic")
	}
	return ab.number(value)
}

func (ab *astBuilder) writePlace(place arithmeticPlace, v ssa.Value) {
	switch {
	case utils.IsNil(v):
		return
	case place.dynamic != nil:
		if place.key != nil {
			ab.intrinsic("arith.store", place.dynamic, place.key, v)
		} else {
			ab.intrinsic("arith.store", place.dynamic, v)
		}
	case place.key != nil:
		ab.assignElement(place.name, place.key, v, false)
	default:
		ab.put(place.name, v)
	}
}

func (ab *astBuilder) arithmeticRadix(raw string) ssa.Value {
	part := func(text string) ssa.Value {
		if strings.HasPrefix(text, "$") {
			return ab.readOrCreate(paramName(text))
		}
		return ab.EmitConstInst(text)
	}
	radix, digits, _ := strings.Cut(raw, "#")
	return ab.intrinsic("arith.radix", part(radix), part(digits))
}
