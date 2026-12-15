package yak2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestProjectFileBuildOrder(t *testing.T) {
	builder := &SSABuilder{}
	order := func(t *testing.T, files ...string) []int {
		t.Helper()
		asts := make([]ssa.FrontAST, len(files))
		for i, code := range files {
			tree, err := FrontEnd(code+"\n", builder.GetAntlrCache())
			require.NoError(t, err)
			defer ssa.ReleaseASTRoot(tree)
			asts[i] = tree
		}
		ids := builder.FileBuildOrder(asts)
		if ids == nil {
			for i := range files {
				ids = append(ids, i)
			}
		}
		return ids
	}
	const provider = "readX = () => 42"
	const caller = "emit(readX())"
	for _, tc := range []struct {
		name  string
		files []string
		want  []int
	}{
		{"dependency", []string{caller, provider}, []int{1, 0}},
		{"transitive dependency", []string{"emit(mapX())", "func mapX(){return readX()}", provider}, []int{2, 1, 0}},
		{"cycles retain original order", []string{caller, "readX=()=>getX()", "getX=()=>readX()"}, []int{0, 1, 2}},
		{"entry with include", []string{`include "other.yak"; emit(readX())`, provider}, []int{0, 1}},
		{"nested include", []string{caller, `readX=()=>{include "body.yak";return 1}`}, []int{0, 1}},
		{"competing assignment", []string{caller, provider, "readX=3"}, []int{0, 1, 2}},
		{"declaration", []string{caller, provider, "var readX"}, []int{0, 1, 2}},
		{"mixed statements", []string{caller, "run();" + provider}, []int{0, 1}},
		{"unrelated statements", []string{"one()", caller, "two()", provider}, []int{0, 3, 1, 2}},
		{"quoted", []string{`emit("readX()")`, provider}, []int{0, 1}},
		{"comment", []string{"// readX()\nemit(3)", provider}, []int{0, 1}},
		{"member", []string{"emit(obj.readX())", provider}, []int{0, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, order(t, tc.files...)) })
	}
}
