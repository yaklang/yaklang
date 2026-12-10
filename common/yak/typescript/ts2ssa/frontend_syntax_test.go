package ts2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/core"
)

func TestFrontendModernModule(t *testing.T) {
	file, err := FrontendWithPath("src/service.mts", `
		export {};
		await using resource = await open();
		@sealed
		class Service {
			#value = 1n;
			read(other?: Service) { return other?.read?.() ?? this.#value; }
		}
		const config = {enabled: true} satisfies Record<string, boolean>;
		await process(config);
	`)
	require.NoError(t, err)
	require.Equal(t, core.ScriptTargetESNext, file.LanguageVersion)
	last := file.Statements.Nodes[len(file.Statements.Nodes)-1]
	require.Equal(t, ast.KindAwaitExpression, last.AsExpressionStatement().Expression.Kind)
}

func TestFrontendFileKind(t *testing.T) {
	b := &SSABuilder{}
	for _, tc := range []struct {
		path string
		kind core.ScriptKind
		src  string
	}{
		{"src/component.tsx", core.ScriptKindTSX, "const view = (p: Props) => <><Box {...p} /></>"},
		{"src/component.jsx", core.ScriptKindJSX, "const view = <Box value={items?.[0]} />"},
		{"src/module.mjs", core.ScriptKindJS, "export default await load()"},
		{"src/module.cjs", core.ScriptKindJS, "module.exports = config?.value"},
		{"src/module.cts", core.ScriptKindTS, "export = <Value>input"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			require.True(t, b.FilterFile(tc.path))
			require.True(t, b.FilterParseAST(tc.path))
			file, err := FrontendWithPath(tc.path, tc.src)
			require.NoError(t, err)
			require.Equal(t, tc.kind, file.ScriptKind)
			require.Equal(t, tc.path, file.FileName())
		})
	}
	require.False(t, b.FilterParseAST("src/config.json"))
	_, err := FrontendWithPath("src/component.ts", "const view = <Box />")
	require.Error(t, err)
}

func TestFrontendPathlessGrammar(t *testing.T) {
	b := &SSABuilder{}
	tree, err := b.ParseAST("const view = <Box />", nil)
	require.NoError(t, err)
	require.Equal(t, core.ScriptKindTSX, tree.(*ast.SourceFile).ScriptKind)
	tree, err = b.ParseAST("const value = <Box>input", nil)
	require.NoError(t, err)
	require.Equal(t, core.ScriptKindTS, tree.(*ast.SourceFile).ScriptKind)
	_, err = b.ParseAST("render(): void { return <Box/> }", nil)
	require.Error(t, err)
}

func TestFrontendTopLevelAwait(t *testing.T) {
	for _, path := range []string{"main.mjs", "main.mts"} {
		file, err := FrontendWithPath(path, "await (load());")
		require.NoError(t, err)
		require.Equal(t, ast.KindAwaitExpression, file.Statements.Nodes[0].AsExpressionStatement().Expression.Kind)
	}
	file, err := FrontendWithPath("main.ts", "export {}; await (load()); const broken = ;")
	require.Error(t, err)
	require.Len(t, file.Diagnostics(), 1)
	require.Contains(t, file.Identifiers, "broken")
}
