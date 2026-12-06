package scanner

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast"
)

func TestLiteralValues(t *testing.T) {
	for _, tc := range []struct {
		src   string
		kind  ast.Kind
		value string
	}{
		{"'plain'", ast.KindStringLiteral, "plain"},
		{"'line\\\r\ncontinued'", ast.KindStringLiteral, "linecontinued"},
		{"`a\r\nb\rc\nd`", ast.KindNoSubstitutionTemplateLiteral, "a\nb\nc\nd"},
		{"`a\\n${value}`", ast.KindTemplateHead, "a\n"},
		{"`" + strings.Repeat("x\\t", 2048) + "`", ast.KindNoSubstitutionTemplateLiteral, strings.Repeat("x\t", 2048)},
	} {
		s := NewScanner()
		s.SetText(tc.src)
		require.Equal(t, tc.kind, s.Scan())
		require.Equal(t, tc.value, s.TokenValue())
	}
}
