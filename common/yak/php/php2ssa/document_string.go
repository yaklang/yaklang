package php2ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Text in a nowdoc is literal. Heredocs use interpolated string semantics,
// except that double quotes need no escape. Keep a single literal for long
// runs of text so a document does not emit one instruction per line.
func (y *builder) documentString(i *phpparser.StringContext) ssa.Value {
	content := i.HereDocContent()
	if content == nil || i.EndDoc() == nil || i.HereDocIdentiferName() == nil {
		return y.EmitConstInst("")
	}
	literal := strings.HasPrefix(i.HereDocIdentiferName().GetText(), "'")
	end := i.EndDoc().GetText()
	indent := end[:len(end)-len(strings.TrimLeft(end, " \t"))]
	var text strings.Builder
	var result ssa.Value
	add := func(v ssa.Value) {
		if utils.IsNil(v) {
			return
		}
		if result == nil {
			result = v
		} else {
			result = y.EmitBinOp(ssa.OpAdd, result, v)
		}
	}
	flush := func() {
		if text.Len() > 0 {
			add(y.EmitConstInst(text.String()))
			text.Reset()
		}
	}
	insert := func(v ssa.Value) {
		flush()
		add(y.phpStringPart(v))
	}
	lineStart, indirect := true, false
	for index, part := range content.GetChildren() {
		if y.IsStop() {
			break
		}
		switch item := part.(type) {
		case antlr.TerminalNode:
			raw := item.GetText()
			switch item.GetSymbol().GetTokenType() {
			case phpparser.PHPParserHereDocText:
				nl := raw == "\n" || raw == "\r\n" || raw == "\r"
				if nl && index == content.GetChildCount()-1 {
					continue
				}
				if lineStart && indent != "" {
					if len(raw) < len(indent) && strings.HasPrefix(indent, raw) {
						raw = ""
					} else {
						raw = strings.TrimPrefix(raw, indent)
					}
				}
				if !literal && raw != `\"` {
					raw = documentText(raw)
				}
				text.WriteString(raw)
				lineStart = nl
			case phpparser.PHPParserHereDocVariable:
				insert(y.documentVariable(raw))
				lineStart = false
			case phpparser.PHPParserCurlyOpen:
				indirect = raw == "${"
				lineStart = false
			}
		case phpparser.IExpressionContext:
			if !indirect {
				insert(y.VisitExpression(item))
				continue
			}
			if start := item.GetStart(); start != nil && start.GetTokenType() == phpparser.PHPParserLabel && start == item.GetStop() {
				insert(y.documentVariable("$" + start.GetText()))
				continue
			}
			name := y.VisitExpression(item)
			if c, ok := ssa.ToConstInst(name); ok && c.IsString() {
				insert(y.documentVariable("$" + c.VarString()))
			} else {
				insert(name)
			}
		}
	}
	flush()
	if result == nil {
		return y.EmitConstInst("")
	}
	return result
}

func (y *builder) documentVariable(text string) ssa.Value {
	name, index, indexed := strings.Cut(text, "[")
	name, member, field := strings.Cut(name, "->")
	original := y.readArrayVariable(y.resolveReferenceAlias(name))
	if utils.IsNil(original) {
		original = y.EmitUndefined(name)
	}
	if field {
		return y.ReadMemberCallValue(original, y.EmitConstInst(member))
	}
	if !indexed {
		return original
	}
	index = strings.TrimSuffix(index, "]")
	var key ssa.Value
	if strings.HasPrefix(index, "$") {
		key = y.readArrayVariable(y.resolveReferenceAlias(index))
		if utils.IsNil(key) {
			key = y.EmitUndefined(index)
		}
	} else if n, err := strconv.ParseInt(index, 10, 64); err == nil {
		key = y.EmitConstInst(n)
	} else {
		key = y.EmitConstInst(index)
	}
	return y.ReadMemberCallValue(original, key)
}

func documentText(raw string) string {
	if len(raw) < 2 || raw[0] != '\\' {
		return raw
	}
	switch raw[1] {
	case 'x', 'X':
		if n, err := strconv.ParseUint(raw[2:], 16, 8); err == nil {
			return string([]byte{byte(n)})
		}
	case '0', '1', '2', '3', '4', '5', '6', '7':
		// Unlike a Unicode escape an octal escape contributes one byte.
		if n, err := strconv.ParseUint(raw[1:], 8, 16); err == nil {
			return string([]byte{byte(n)})
		}
	case 'u':
		if r, ok := phpparser.DocumentCodepoint(raw); ok {
			return string(r)
		}
	}
	return interpolationText(raw)
}
