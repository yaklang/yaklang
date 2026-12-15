package bash2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"

	"mvdan.cc/sh/v3/syntax"
)

func TestParseBashAST(t *testing.T) {
	builder := CreateBuilder()
	raw, err := builder.ParseAST(`x=$(curl -s http://example.com); echo "$x" | bash`, nil)
	require.NoError(t, err)

	file, ok := raw.(*syntax.File)
	require.True(t, ok)
	require.Len(t, file.Stmts, 2)

	first, ok := file.Stmts[0].Cmd.(*syntax.CallExpr)
	require.True(t, ok)
	require.Len(t, first.Assigns, 1)
	require.Equal(t, "x", first.Assigns[0].Name.Value)
	require.NotNil(t, first.Assigns[0].Value)
	require.Len(t, first.Assigns[0].Value.Parts, 1)
	_, ok = first.Assigns[0].Value.Parts[0].(*syntax.CmdSubst)
	require.True(t, ok)

	second, ok := file.Stmts[1].Cmd.(*syntax.BinaryCmd)
	require.True(t, ok)
	require.Equal(t, syntax.Pipe, second.Op)

	echo, ok := second.X.Cmd.(*syntax.CallExpr)
	require.True(t, ok)
	require.Len(t, echo.Args, 2)
	require.Equal(t, "echo", echo.Args[0].Lit())
	require.Len(t, echo.Args[1].Parts, 1)
	quoted, ok := echo.Args[1].Parts[0].(*syntax.DblQuoted)
	require.True(t, ok)
	require.Len(t, quoted.Parts, 1)
	_, ok = quoted.Parts[0].(*syntax.ParamExp)
	require.True(t, ok)

	bashStmt, ok := second.Y.Cmd.(*syntax.CallExpr)
	require.True(t, ok)
	require.Equal(t, "bash", bashStmt.Args[0].Lit())
}

func TestBashArithmeticOperatorExpansion(t *testing.T) {
	builder := CreateBuilder()
	src := `for ((i=1; i*i $cmp n; i+=step)); do echo "$((i ${op} n))"; done`
	raw, err := builder.ParseAST(src, nil)
	require.NoError(t, err)
	file, ok := raw.(*dynamicArithmeticFile)
	require.True(t, ok)
	require.Len(t, file.operators, 2)
	for node, name := range file.operators {
		require.Equal(t, map[string]string{"cmp": "$cmp", "op": "${op}"}[name], src[node.OpPos.Offset():node.Y.Pos().Offset()-1])
	}

	plain, err := builder.ParseAST(`echo "$((a * $factor))"`, nil)
	require.NoError(t, err)
	require.IsType(t, (*syntax.File)(nil), plain)
	for _, malformed := range []string{
		`for ((i=1; i $bad ; i++)); do :; done`,
		`echo "$((1 $op 2))"; if`,
		`echo "$((i ${op:-x} n))"`,
		`echo "$((1 $a 2 $b 3 $c 4 $d 5 $e 6))"`,
	} {
		_, err := builder.ParseAST(malformed, nil)
		require.Error(t, err, malformed)
	}
}

func TestArithmeticExpansionPositions(t *testing.T) {
	b := CreateBuilder()
	for _, src := range []string{`(( v$tag = n ))`, `(( ++v$tag ))`, `value=$(( ${prefix}_x[1]++ ))`, `echo $(( ${base}#f ))`} {
		raw, err := b.ParseAST(src, nil)
		require.NoError(t, err, src)
		f, ok := raw.(*dynamicArithmeticFile)
		require.True(t, ok, src)
		require.Len(t, f.operands, 1)
		for word, text := range f.operands {
			i := int(word.Pos().Offset())
			require.Equal(t, text, src[i:i+len(text)])
		}
	}
	for _, bad := range []string{`(( x$tag = ))`, `(( (v+1) = 2 ))`, `echo $(( a[2][1] ))`, `(( x$tag++ )); if`, `a=([x]+=3`, `echo $(( 2+ ))`, `echo $(( ${base}# ))`} {
		_, err := b.ParseAST(bad, nil)
		require.Error(t, err, bad)
	}
}

func TestBashExpansionRecoveryRequiresMatchingNode(t *testing.T) {
	b := CreateBuilder()
	for _, code := range []string{
		`a[0]=(1 2)`, `x=([k]=123 show`, `x[0+]=1 f`, `x[0]=(1 2) f`,
		`echo "${#v#word}"`, `echo "${###"`, `echo "${x[@]: + }"`,
	} {
		_, err := b.ParseAST(code, nil)
		require.Error(t, err, code)
	}
	const src = "echo 前缀\nv=(one \"$x\") f\n"
	raw, err := b.ParseAST(src, nil)
	require.NoError(t, err)
	file := raw.(*dynamicArithmeticFile)
	call := file.Stmts[1].Cmd.(*syntax.CallExpr)
	require.Equal(t, "f", call.Args[0].Lit())
	v := call.Assigns[0].Value
	require.Equal(t, `(one "$x")`, src[v.Pos().Offset():v.End().Offset()])
	require.EqualValues(t, 2, v.Pos().Line())
}
