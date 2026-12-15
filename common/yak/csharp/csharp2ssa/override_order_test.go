package csharp2ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestSetterEffectsFollowDeclarationOrder(t *testing.T) {
	r := &csharpConstructorRegistry{}
	for _, n := range []int{16, 3, 9} {
		r.reset()
		base := ssa.NewBlueprint("View")
		base.SetKind(ssa.BlueprintInterface)
		r.markDeclared(base)
		var order, want []string

		for i := n; i > 0; i-- {
			name := fmt.Sprintf("Type%d", i)
			cl := ssa.NewBlueprint(name)
			cl.AddLazyBuilder(func() { order = append(order, name) })

			want = append(want, name)
			r.markDeclared(cl)
			r.markDeclared(cl)
		}
		extra := ssa.NewBlueprint("NotDeclared")
		extra.AddLazyBuilder(func() { order = append(order, "unrelated") })
		skip := ssa.NewBlueprint("AlsoAnInterface")
		skip.SetKind(ssa.BlueprintInterface)
		skip.AddLazyBuilder(func() { order = append(order, "interface") })
		r.markDeclared(skip)
		method := csharpMethod{function: ssa.NewFunctionWithType("render", nil), key: csharpMethodKey{class: base, name: "render"}}
		r.linkVirtualOverrides(method)
		r.linkVirtualOverrides(method)
		require.Equal(t, want, order)

	}
}
