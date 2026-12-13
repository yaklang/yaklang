package bash2ssa

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Bash can expand a parameter in operator position before evaluating arithmetic.
// mvdan/sh requires a literal operator. Keep the expansion on the corresponding
// AST node so it cannot be mistaken for a static comparison during lowering.
type dynamicArithmeticFile struct {
	*syntax.File
	operators map[*syntax.BinaryArithm]string
}

var arithmeticParameter = regexp.MustCompile(`^\$(?:([a-zA-Z_][a-zA-Z_0-9]*)|\{([a-zA-Z_][a-zA-Z_0-9]*)\})`)

func parseDynamicArithmetic(src string, err error) *dynamicArithmeticFile {
	// Retry only at a reported expansion, with a fixed budget per file. The
	// replacement has identical byte length so source ranges remain valid.
	names := make(map[uint]string)
	for attempt := 0; attempt < 4; attempt++ {
		diag, ok := err.(syntax.ParseError)
		if !ok {
			return nil
		}
		offset := diag.Pos.Offset()
		if offset >= uint(len(src)) {
			return nil
		}
		param := arithmeticParameter.FindStringSubmatch(src[offset:])
		if param == nil {
			return nil
		}
		names[offset] = param[1] + param[2]
		end := int(offset) + len(param[0])
		src = src[:offset] + "==" + strings.Repeat(" ", len(param[0])-2) + src[end:]
		var file *syntax.File
		file, err = syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
		if err != nil {
			continue
		}
		operators := make(map[*syntax.BinaryArithm]string)
		syntax.Walk(file, func(node syntax.Node) bool {
			if op, ok := node.(*syntax.BinaryArithm); ok && op.Op == syntax.Eql && op.X != nil && op.Y != nil {
				if name, found := names[op.OpPos.Offset()]; found {
					operators[op] = name
				}
			}
			return true
		})
		// Never accept a replacement in another syntactic context.
		if len(operators) != len(names) {
			return nil
		}
		return &dynamicArithmeticFile{File: file, operators: operators}
	}
	return nil
}
