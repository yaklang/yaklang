package kotlin2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestKotlinPlanCompileUnitsSkipsCommentsAndStrings(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/A.kt", `package a
// import b.B
/* import c.C; com.no.Type.run() */
import d.D
val text = "import e.E; com.no.Other.run()"
class A { val x = com.real.Thing.run() }
`)
	vf.AddFile("b/B.kt", "package b\n")
	vf.AddFile("c/C.kt", "package c\n")
	vf.AddFile("d/D.kt", "package d\n")
	vf.AddFile("e/E.kt", "package e\n")
	vf.AddFile("real/Thing.kt", "package com.real\n")
	files := []string{"a/A.kt", "b/B.kt", "c/C.kt", "d/D.kt", "e/E.kt", "real/Thing.kt"}
	_, edges := new(SSABuilder).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "kotlin:a", To: "kotlin:d", Kind: "import", Raw: "d.D"})
	require.Contains(t, edges, ssa.UnitRef{From: "kotlin:a", To: "kotlin:com.real", Kind: "qualified", Raw: "com.real.Thing.run"})
	for _, edge := range edges {
		require.NotContains(t, []string{"kotlin:b", "kotlin:c", "kotlin:e", "kotlin:com.no"}, edge.To)
	}
}
