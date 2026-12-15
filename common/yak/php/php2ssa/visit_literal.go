package php2ssa

import (
	"errors"
	"math"
	"math/big"
	"path"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils"

	"github.com/yaklang/yaklang/common/log"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

func (y *builder) VisitConstant(raw phpparser.IConstantContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.ConstantContext)
	if i == nil {
		return nil
	}

	if i.Null() != nil {
		return y.EmitConstInstNil()
	} else if i.LiteralConstant() != nil {
		return y.VisitLiteralConstant(i.LiteralConstant())
	} else if i.MagicConstant() != nil {
		if v := y.magicPath(i.MagicConstant().GetText()); v != nil {
			return v
		}
		return y.EmitUndefined(i.MagicConstant().GetText())
	} else {
		log.Warnf("unknown constant: %s", i.GetText())
	}
	return nil
}

func (y *builder) VisitLiteralConstant(raw phpparser.ILiteralConstantContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.LiteralConstantContext)
	if i == nil {
		return nil
	}

	if i.Real() != nil {
		/*
			// 匹配小数点后没有数字的情况
			$number2 = "123."; // LNum '.'

			// 匹配小数点前没有数字的情况
			$number3 = ".456"; // '.' LNum

			// 匹配有指数部分的数字
			$number4 = "123.456e7"; // LNum '.' LNum ExponentPart
			$number5 = "123.456E7"; // LNum '.' LNum ExponentPart
			$number6 = "123e7";     // LNum ExponentPart
			$number7 = ".456e7";    // '.' LNum ExponentPart

			// 匹配整数
			$number8 = "123"; // LNum
		*/
		pre, exponent, ok := strings.Cut(strings.ReplaceAll(strings.ToLower(i.Real().GetText()), "_", ""), "e")
		var exponentInt float64 = 1
		var preFloat = codec.Atof(pre)
		if ok {
			if len(exponent) > 0 {
				switch exponent[0] {
				case '-':
					rest := codec.Atoi(exponent[1:])
					exponentInt = math.Pow(10, -float64(rest))
				case '+':
					rest := codec.Atoi(exponent[1:])
					exponentInt = math.Pow(10, float64(rest))
				default:
					rest := codec.Atoi(exponent)
					exponentInt = math.Pow(10, float64(rest))
				}
			}
			preFloat = exponentInt * preFloat
		}
		return y.EmitConstInst(preFloat)
	} else if i.BooleanConstant() != nil {
		switch strings.ToLower(i.BooleanConstant().GetText()) {
		case `true`:
			return y.EmitConstInst(true)
		default: // case `false`:
			return y.EmitConstInst(false)
		}
	} else if i.NumericConstant() != nil {
		return y.VisitNumericConstant(i.NumericConstant())
	} else if i.StringConstant() != nil {
		// log.Infof("string constant: %s", i.GetText())
		// magic! php string literal constant is not need any quote!
		return y.EmitConstInst(i.GetText())
	}

	return nil
}

func (y *builder) VisitNumericConstant(raw phpparser.INumericConstantContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()

	i, _ := raw.(*phpparser.NumericConstantContext)
	if i == nil {
		return nil
	}

	literal := i.GetText()
	result, err := strconv.ParseInt(literal, 0, 64)
	if err == nil {
		return y.EmitConstInst(result)
	}
	// PHP promotes integer literals outside the native signed range to
	// floating point. Parse the original radix before rounding to float64.
	if errors.Is(err, strconv.ErrRange) {
		if wide, ok := new(big.Int).SetString(literal, 0); ok {
			value, _ := wide.Float64()
			return y.EmitConstInst(value)
		}
	}
	y.NewError(ssa.Error, "number", "invalid integer literal")
	return y.EmitUndefined(literal)

}

func (y *builder) VisitString_(raw phpparser.IStringContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*phpparser.StringContext)
	if i == nil {
		return nil
	}
	if i.StartNowDoc() != nil {
		return y.documentString(i)
	}
	var constValue ssa.Value
	if len(i.AllInterpolatedStringPart()) != 0 {
		for _, part := range i.AllInterpolatedStringPart() {
			value := y.phpStringPart(y.VisitInterpolatedStringPart(part))
			if utils.IsNil(constValue) {
				constValue = value
			} else {
				constValue = y.EmitBinOp(ssa.OpAdd, constValue, value)
			}
		}
	} else {
		if quoted := i.SingleQuoteString(); quoted != nil {
			raw := quoted.GetText()
			if len(raw) >= 2 {
				return y.EmitConstInst(phpSingleEscapes.Replace(raw[1 : len(raw)-1]))
			}
		} else if len(i.AllDoubleQuote()) > 0 {
			return y.EmitConstInst("")
		}
		return y.EmitConstInst(i.GetText())
	}
	return constValue
}

// Only the delimiter and a backslash are special in single-quoted text.
var phpSingleEscapes = strings.NewReplacer(`\\`, `\`, `\'`, `'`)

// PHP uses the same scalar-to-string rules for concatenation and interpolation.
// Keep a use-def edge for conversions that cannot be folded.
func (y *builder) phpStringPart(v ssa.Value) ssa.Value {
	if utils.IsNil(v) {
		return v
	}
	if c, ok := ssa.ToConstInst(v); ok {
		switch raw := c.GetRawValue().(type) {
		case string:
			return v
		case nil:
			return y.EmitConstInst("")
		case bool:
			if raw {
				return y.EmitConstInst("1")
			}
			return y.EmitConstInst("")
		}
		if text, ok := c.FormatInt(); ok {
			return y.EmitConstInst(text)
		}
	}
	if typ := v.GetType(); typ != nil && typ.GetTypeKind() == ssa.StringTypeKind {
		return v
	}
	return y.EmitTypeCast(v, ssa.CreateStringType())
}

func (y *builder) VisitIdentifier(raw phpparser.IIdentifierContext) string {
	if y == nil || raw == nil || y.IsStop() {
		return ""
	}
	identifier := raw.(*phpparser.IdentifierContext)
	if identifier.Key() != nil {
		//todo: hook __dir__
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	r := raw.GetText()
	if strings.HasPrefix(r, "\\") {
		r = r[1:]
	}
	return r
}

func (y *builder) VisitInterpolatedStringPart(raw phpparser.IInterpolatedStringPartContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*phpparser.InterpolatedStringPartContext)
	if i == nil {
		return nil
	}
	if i.Chain() != nil {
		return y.VisitChain(i.Chain())
	}
	if i.Expression() != nil {
		return y.VisitExpression(i.Expression())
	}
	return y.EmitConstInst(interpolationText(i.GetText()))
}

func interpolationText(text string) string {
	// An escaped character arrives as its own token. Backslashes in
	// qualified names and other unknown escape sequences remain literal.
	if len(text) == 2 && text[0] == '\\' {
		switch text[1] {
		case '\\', '"', '$':
			text = text[1:]
		case 'n':
			text = "\n"
		case 'r':
			text = "\r"
		case 't':
			text = "\t"
		case 'e':
			text = "\x1b"
		case 'f':
			text = "\f"
		case 'v':
			text = "\v"
		}
	}
	return text
}

func (y *builder) magicPath(name string) ssa.Value {
	if !strings.EqualFold(name, "__DIR__") && !strings.EqualFold(name, "__FILE__") {
		return nil
	}
	if editor := y.GetEditor(); editor != nil && editor.GetFilename() != "" {
		file := path.Join(editor.GetFolderPath(), editor.GetFilename())

		switch strings.ToUpper(name) {
		case "__DIR__":
			return y.EmitConstInst(path.Dir(file))
		case "__FILE__":
			return y.EmitConstInst(file)
		}
	}
	return nil
}

func (y *builder) constantIncludePath(value ssa.Value) (string, bool) {
	op, ok := ssa.ToBinOp(value)
	if !ok || op.Op != ssa.OpAdd {
		return "", false
	}
	left, _ := op.GetValueById(op.X)
	right, _ := op.GetValueById(op.Y)
	suffix, ok := ssa.ToConstInst(right)
	if !ok || !suffix.IsString() {
		return "", false
	}
	call, ok := ssa.ToCall(left)
	if !ok || len(call.Args) != 1 || call.IsEllipsis {
		return "", false
	}
	raw, _ := call.GetValueById(call.Method)
	fn, ok := ssa.ToFunction(raw)
	if !ok || !fn.IsExtern() || !strings.EqualFold(fn.GetName(), "dirname") {
		return "", false
	}
	arg, _ := call.GetValueById(call.Args[0])
	source, ok := ssa.ToConstInst(arg)
	if !ok || !source.IsString() {
		return "", false
	}
	file, valid := source.GetRawValue().(string)
	part, plain := suffix.GetRawValue().(string)
	if !valid || !plain {
		return "", false
	}
	return path.Dir(file) + part, true
}
