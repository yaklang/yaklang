package kotlin2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

func TestRestoreLabeledLambdaDeclaration(t *testing.T) {
	const src = `package sample
// α
private fun <T> publish(x: T): Box<T> = Box onCreate@{ input: T ->
    emit(input)
}
fun unrelated() = 9
`
	tree, err := Frontend(src)
	require.NoError(t, err)
	fn := tree.TopLevelObject(0).Declaration().FunctionDeclaration()
	start := fn.GetStart()
	file := &sourceFile{editor: memedit.NewMemEditor(src), defs: map[int]*declaration{start.GetStart(): {}}}
	body := functionBody{file: file, start: start.GetStart(), end: fn.GetStop().GetStop(), line: start.GetLine(), column: start.GetColumn()}
	got := body.parse(nil)
	require.NotNil(t, got)
	require.Equal(t, fn.GetText(), got.GetText())
	body.end--
	require.Nil(t, body.parse(nil), "stale declaration boundaries must not match")
}
