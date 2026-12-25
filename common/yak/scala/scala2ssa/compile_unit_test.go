package scala2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestScalaPlanCompileUnitsSkipsCommentsAndStrings(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/Main.scala", `package com.app
// import com.no.Comment
/* import com.no.Block; com.no.Block.x */
val text = "import com.no.String; com.no.String.y"
import com.lib.{A, B => B2}
object Main
`)
	vf.AddFile("src/lib/Types.scala", "package com.lib\nclass A; class B\n")
	vf.AddFile("src/no/Comment.scala", "package com.no\nclass Comment\n")
	files := []string{"src/app/Main.scala", "src/lib/Types.scala", "src/no/Comment.scala"}
	_, edges := new(SSABuilder).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "scala:com.app", To: "scala:com.lib", Kind: "import", Raw: "com.lib.A"})
	require.Contains(t, edges, ssa.UnitRef{From: "scala:com.app", To: "scala:com.lib", Kind: "import", Raw: "com.lib.B"})
	for _, edge := range edges {
		require.NotEqual(t, "scala:com.no", edge.To)
	}
}

func TestScalaPlanCompileUnitsPackageForms(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("braced/A.scala", "package a { package b { object X } }\n")
	vf.AddFile("chained/B.scala", "package x\npackage y\nimport a.b.X\nobject Y\n")
	vf.AddFile("parallel/C.scala", "package p { object P }\npackage q { object Q }\n")
	vf.AddFile("use/UseQ.scala", "package u\nimport q.Q\nobject UseQ\n")
	files := []string{"braced/A.scala", "chained/B.scala", "parallel/C.scala", "use/UseQ.scala"}
	units, edges := new(SSABuilder).PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	byKey := map[string]*ssa.CompileUnit{}
	for _, unit := range units {
		byKey[unit.Key] = unit
	}
	require.Contains(t, byKey, "scala:a.b")
	require.Contains(t, byKey, "scala:x.y")
	require.Contains(t, byKey, "scala:p")
	require.Contains(t, byKey, "scala:u")
	require.Contains(t, edges, ssa.UnitRef{From: "scala:x.y", To: "scala:a.b", Kind: "import", Raw: "a.b.X"})
	require.Contains(t, edges, ssa.UnitRef{From: "scala:u", To: "scala:p", Kind: "import", Raw: "q.Q"})
}
