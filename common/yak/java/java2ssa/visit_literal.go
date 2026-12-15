package java2ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils/yakunquote"

	"github.com/yaklang/yaklang/common/log"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (y *singleFileBuilder) VisitLiteral(raw javaparser.ILiteralContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.LiteralContext)
	if i == nil {
		return nil
	}

	var res ssa.Value
	if ret := i.IntegerLiteral(); ret != nil {
		res = y.VisitIntegerLiteral(ret)
	} else if ret := i.FloatLiteral(); ret != nil {
		res = y.VisitFloatLiteral(ret)
	} else if ret := i.CHAR_LITERAL(); ret != nil {
		lit := ret.GetText()
		s, err := unquoteJavaLiteral(lit)
		if err != nil {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), fmt.Sprintf("unquote error %s", err))
			return y.EmitUndefined(lit)
		}
		if len([]rune(s)) != 1 {
			return y.EmitUndefined(lit)
		}
		runeChar := []rune(s)[0]
		if runeChar < 256 {
			res = y.EmitConstInst(byte(runeChar))
		} else {
			res = y.EmitConstInst(runeChar)
		}
	} else if ret := i.STRING_LITERAL(); ret != nil {
		text := ret.GetText()
		if text == "\"\"" {
			res = y.EmitConstInst(text)
		}
		val, err := unquoteJavaLiteral(text)
		if err != nil {
			log.Errorf("javaast %s: unquote error %s", y.CurrentRange.String(), err)
			return y.EmitUndefined(text)
		}
		res = y.EmitConstInst(val)
	} else if ret := i.BOOL_LITERAL(); ret != nil {
		boolLit, err := strconv.ParseBool(ret.GetText())
		if err != nil {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), fmt.Sprintf("parse bool error %s", err))
			return y.EmitConstInst(boolLit)
		}
		res = y.EmitConstInst(boolLit)
	} else if ret = i.NULL_LITERAL(); ret != nil {
		res = y.EmitConstInstNil()
	} else if ret = i.TEXT_BLOCK(); ret != nil {
		text := ret.GetText()
		val, err := unquoteJavaTextBlock(text)
		if err != nil {
			log.Errorf("javaast %s: parse text block: %s", y.CurrentRange.String(), err)
			val = text
		}
		res = y.EmitConstInst(val)
	}
	// set full type name for right literal value
	t := res.GetType()
	newTyp := y.AddFullTypeNameRaw(t.String(), t)
	res.SetType(newTyp)
	return res
}

// Java string escapes are not the same as yakunquote.Unquote. Go and Yak
// require exactly three octal digits and reject `\s`. Java allows one to three
// octal digits (\0..\377) and text blocks use `\s` for a space. Normalizing
// those here keeps the shared decoder unchanged for Yak, PHP, and JavaScript.
func unquoteJavaLiteral(literal string) (string, error) {
	return yakunquote.Unquote(normalizeJavaEscapes(literal, false))
}

// JLS 3.10.6: strip incidental indentation before interpreting escapes.
// The closing delimiter contributes its indentation when on its own line.
func unquoteJavaTextBlock(text string) (string, error) {
	if len(text) < 7 || !strings.HasPrefix(text, "\"\"\"") || !strings.HasSuffix(text, "\"\"\"") {
		return "", strconv.ErrSyntax
	}
	text = strings.ReplaceAll(text[3:len(text)-3], "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	_, body, ok := strings.Cut(text, "\n")
	if !ok {
		return "", strconv.ErrSyntax
	}
	lines := strings.Split(body, "\n")
	const space = " \t\f"
	indent := len(body)
	for n, line := range lines {
		leading := len(line) - len(strings.TrimLeft(line, space))
		if leading < len(line) || n == len(lines)-1 {
			if leading < indent {
				indent = leading
			}
		}
	}
	for n, line := range lines {
		if len(line) <= indent {
			lines[n] = ""
		} else {
			lines[n] = strings.TrimRight(line[indent:], space)
		}
	}
	return yakunquote.UnquoteInner(normalizeJavaEscapes(strings.Join(lines, "\n"), true), 0)
}

func normalizeJavaEscapes(literal string, textBlock bool) string {
	var normalized strings.Builder
	normalized.Grow(len(literal))
	for i := 0; i < len(literal); i++ {
		if literal[i] != '\\' || i+1 == len(literal) {
			normalized.WriteByte(literal[i])
			continue
		}
		i++
		c := literal[i]
		if textBlock && c == '\n' {
			continue
		}
		if c >= '0' && c <= '7' {
			limit := 2
			if c <= '3' {
				limit = 3
			}
			value := int(c - '0')
			for n := 1; n < limit && i+1 < len(literal) && literal[i+1] >= '0' && literal[i+1] <= '7'; n++ {
				i++
				value = value*8 + int(literal[i]-'0')
			}
			fmt.Fprintf(&normalized, "\\u%04x", value)
		} else if c == 's' {
			normalized.WriteByte(' ')
		} else {
			normalized.WriteByte('\\')
			normalized.WriteByte(c)
		}
	}
	return normalized.String()
}

// integer literal
func (y *singleFileBuilder) VisitIntegerLiteral(raw javaparser.IIntegerLiteralContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.IntegerLiteralContext)
	if i == nil {
		return nil
	}

	var err error
	originIntStr := i.GetText()
	intStr := strings.ReplaceAll(strings.ToLower(originIntStr), "_", "")
	long := strings.HasSuffix(intStr, "l")
	intStr = strings.TrimSuffix(intStr, "l")
	var resultInt64 int64
	switch true {
	case strings.HasPrefix(intStr, "0b"): // 二进制
		resultInt64, err = strconv.ParseInt(intStr[2:], 2, 64)
	case strings.HasPrefix(intStr, "0x"): // 十六进制
		resultInt64, err = strconv.ParseInt(intStr[2:], 16, 64)
	case strings.HasPrefix(intStr, "0o"): // 八进制
		resultInt64, err = strconv.ParseInt(intStr[2:], 8, 64)
	case len(intStr) > 1 && intStr[0] == '0':
		resultInt64, err = strconv.ParseInt(intStr[1:], 8, 64)
	default:
		resultInt64, err = strconv.ParseInt(intStr, 10, 64)
	}
	if err != nil {
		log.Debugf("javaast %s: %s", y.CurrentRange.String(), fmt.Sprintf("const parse %s as integer literal... is to large for int64: %v", originIntStr, err))
		// big.NewInt(0).SetString()
		// return nil
		v := y.EmitConstInst(intStr)
		v.SetType(ssa.CreateNumberType())
		return v
	}
	if long {
		return y.EmitConstInst(resultInt64)
	}
	return y.EmitConstInst(int(int32(resultInt64)))
}

func (y *singleFileBuilder) VisitFloatLiteral(raw javaparser.IFloatLiteralContext) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*javaparser.FloatLiteralContext)
	if i == nil {
		return nil
	}

	lit := i.GetText()
	if strings.HasPrefix(lit, ".") {
		lit = "0" + lit
	}
	f, _ := strconv.ParseFloat(lit, 64)
	return y.EmitConstInst(f)

}
