package java2ssa

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func javaStringConstant(v ssa.Value) (string, bool) {
	c, ok := ssa.ReachingConstant(v)
	if !ok || !c.IsString() {
		return "", false
	}
	text, ok := c.GetRawValue().(string)
	return text, ok && utf8.ValidString(text)
}

func javaStringCall(method string, receiver ssa.Value, args []ssa.Value) (any, bool) {
	text, known := javaStringConstant(receiver)
	if !known {
		return nil, false
	}
	switch {
	case method == "length" && len(args) == 0:
		return len(utf16.Encode([]rune(text))), true
	case method == "isEmpty" && len(args) == 0:
		return len(text) == 0, true
	case method == "substring" && (len(args) == 1 || len(args) == 2):
		units := utf16.Encode([]rune(text))
		bounds := [2]int{0, len(units)}
		for i, arg := range args {
			c, ok := ssa.ReachingConstant(arg)
			if !ok || !c.IsNumber() || c.Number() < 0 || c.Number() > int64(len(units)) {
				return nil, false
			}
			pos := int(c.Number())
			// A Java substring may split a surrogate pair. An isolated
			// surrogate has no representation as a Unicode scalar in Go.
			if pos < len(units) && units[pos] >= 0xdc00 && units[pos] <= 0xdfff {
				return nil, false
			}
			bounds[i] = pos
		}
		if bounds[0] <= bounds[1] {
			return string(utf16.Decode(units[bounds[0]:bounds[1]])), true
		}
	case len(args) == 1:
		arg, ok := javaStringConstant(args[0])
		if !ok {
			return nil, false
		}
		switch method {
		case "equals":
			return text == arg, true
		case "startsWith":
			return strings.HasPrefix(text, arg), true
		case "endsWith":
			return strings.HasSuffix(text, arg), true
		case "indexOf":
			i := strings.Index(text, arg)
			if i < 0 {
				return -1, true
			}
			return len(utf16.Encode([]rune(text[:i]))), true
		}
	}
	return nil, false
}
