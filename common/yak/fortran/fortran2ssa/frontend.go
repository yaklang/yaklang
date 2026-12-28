package fortran2ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	fortranparser "github.com/yaklang/yaklang/common/yak/fortran/fortran2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// looksLikeFixedFortran detects classic fixed-form comments. Free-form files
// never start a line with c/C/* followed by comment text in column one.
func looksLikeFixedFortran(raw []byte) bool {
	lines := strings.SplitN(string(raw), "\n", 201)
	for i, line := range lines {
		if i >= 200 {
			break
		}
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		switch line[0] {
		case 'c', 'C', '*':
			return true
		}
	}
	return false
}

func parseFortranANTLR(src string) (*antlr4ast.AST, error) {
	ctx, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		fortranparser.NewFortranLexer,
		fortranparser.NewFortranParser,
		nil,
		nil,
		nil,
		func(parser *fortranparser.FortranParser) fortranparser.ITranslation_unitContext {
			return parser.Translation_unit()
		},
	)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("empty Fortran parse tree")
	}
	return &antlr4ast.AST{Context: ctx, Source: []byte(src)}, nil
}

func parseFortranFallbackANTLR(src string) (*antlr4ast.AST, error) {
	ctx, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		fortranparser.NewFortranLexer,
		fortranparser.NewFortranParser,
		nil,
		nil,
		nil,
		func(parser *fortranparser.FortranParser) fortranparser.IFallback_fileContext {
			return parser.Fallback_file()
		},
	)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("empty Fortran fallback parse tree")
	}
	return &antlr4ast.AST{Context: ctx, Source: []byte(src)}, nil
}

// Frontend parses Fortran source with the generated ANTLR4 Fortran grammar.
// It tries free/fixed and conditional-compilation variants, fragment wrapping,
// and finally a permissive token-level ANTLR rule for legacy files.
func Frontend(src string, _ ...*ssa.AntlrCache) (*antlr4ast.AST, error) {
	// Very large legacy files can make the structured ATN prediction
	// expensive; keep them on the linear token-level ANTLR fallback.
	if len(src) > 64*1024 || strings.Count(src, "\n") > 1500 {
		return parseFortranFallbackANTLR(src)
	}
	raw := []byte(src)
	fixed := looksLikeFixedFortran(raw)
	modes := []int{0, 1, 2}
	if !strings.Contains(src, "#") {
		modes = []int{0}
	}
	var candidates [][]byte
	if fixed {
		candidates = append(candidates, preprocessFortran(raw, 0, true), preprocessFortran(raw, 0, false))
	} else {
		candidates = append(candidates, preprocessFortran(raw, 0, false), preprocessFortran(raw, 0, true))
	}
	for _, cm := range modes[1:] {
		if fixed {
			candidates = append(candidates, preprocessFortran(raw, cm, true), preprocessFortran(raw, cm, false))
		} else {
			candidates = append(candidates, preprocessFortran(raw, cm, false), preprocessFortran(raw, cm, true))
		}
	}
	for _, vb := range candidates {
		if ast, err := parseFortranANTLR(string(vb)); err == nil {
			return ast, nil
		}
	}
	for _, base := range [][]byte{
		preprocessFortran(raw, 0, fixed),
		preprocessFortran(raw, 0, !fixed),
	} {
		wrapped := make([]byte, 0, len(base)+64)
		wrapped = append(wrapped, []byte("program __fortran_fragment__\n")...)
		wrapped = append(wrapped, base...)
		wrapped = append(wrapped, []byte("\nend program __fortran_fragment__\n")...)
		if ast, err := parseFortranANTLR(string(wrapped)); err == nil {
			return ast, nil
		}
	}
	// A legacy file that still fails the structured grammar still gets a
	// complete ANTLR token parse tree instead of dropping the file.
	ast, err := parseFortranFallbackANTLR(string(candidates[0]))
	if err != nil {
		return nil, err
	}
	return ast, nil
}
