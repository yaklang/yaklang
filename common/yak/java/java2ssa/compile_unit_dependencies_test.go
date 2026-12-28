package java2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
)

func TestJavaQualifiedReferencesIgnoreLiteralsAndComments(t *testing.T) {
	source := []byte(`package app;
import dep.api.*;
class C extends base.Parent {
  nested.pkg.Type x;
  String text = "not.a.Dependency";
  // missing.one.Type x;
  /* missing.two.Type x; */
}`)
	masked := planscan.MaskCommentsAndStrings(source, planscan.CommentFamilyC, planscan.MaskConfig{})
	refs := javaQualifiedReferences(masked)
	require.ElementsMatch(t, []string{"dep.api", "base.Parent", "nested.pkg.Type"}, refs)
}

func TestResolveJavaImportUsesLongestPackage(t *testing.T) {
	packages := map[string]string{"a": "java:a", "a.b": "java:a.b", "a.bc": "java:a.bc"}
	require.Equal(t, "java:a.b", resolveJavaImport(packages, "a.b.Outer.Inner.method"))
	require.Equal(t, "java:a.bc", resolveJavaImport(packages, "a.bc"))
	require.Empty(t, resolveJavaImport(packages, "abc.Type"))
}

func TestJavaClassForNameAddsDependencyEdge(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/App.java", `package app;
class App {
  void f() throws Exception {
    Class.forName("dep.Plugin");
  }
}`)
	vf.AddFile("src/dep/Plugin.java", `package dep;
public class Plugin {}`)
	vf.AddFile("src/other/Other.java", `package other;
public class Other {}`)
	files := []string{"src/app/App.java", "src/dep/Plugin.java", "src/other/Other.java"}
	builder := &SSABuilder{}
	_, edges := builder.PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "java:app", To: "java:dep", Kind: "forName", Raw: "dep.Plugin"})
	for _, edge := range edges {
		require.NotEqual(t, "java:other", edge.To, "an unrelated package must stay unreachable")
	}
}

func TestJavaSpringBootApplicationScansOwnPackage(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/Application.java", `package app;
@SpringBootApplication
public class Application {
  public static void main(String[] args) {}
}`)
	vf.AddFile("src/app/web/Controller.java", `package app.web;
public class Controller {}`)
	vf.AddFile("src/other/Other.java", `package other;
public class Other {}`)
	files := []string{"src/app/Application.java", "src/app/web/Controller.java", "src/other/Other.java"}
	builder := &SSABuilder{}
	_, edges := builder.PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "java:app", To: "java:app.web", Kind: "component-scan", Raw: "app"})
	for _, edge := range edges {
		require.NotEqual(t, "java:other", edge.To, "component scan must not leave the base package")
	}
}

func TestJavaSpringBootApplicationScanBasePackages(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/Application.java", `package app;
@SpringBootApplication(scanBasePackages = {"ext", "app.boot"})
public class Application {}`)
	vf.AddFile("src/ext/Ext.java", `package ext;
public class Ext {}`)
	vf.AddFile("src/app/boot/Boot.java", `package app.boot;
public class Boot {}`)
	vf.AddFile("src/other/Other.java", `package other;
public class Other {}`)
	files := []string{"src/app/Application.java", "src/ext/Ext.java", "src/app/boot/Boot.java", "src/other/Other.java"}
	builder := &SSABuilder{}
	_, edges := builder.PlanCompileUnits(vf, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "java:app", To: "java:ext", Kind: "component-scan", Raw: "ext"})
	require.Contains(t, edges, ssa.UnitRef{From: "java:app", To: "java:app.boot", Kind: "component-scan", Raw: "app.boot"})
	for _, edge := range edges {
		require.NotEqual(t, "java:other", edge.To)
	}
}

type javaCountingPlanFS struct {
	filesys_interface.FileSystem
	reads map[string]int
}

func (f *javaCountingPlanFS) ReadFile(name string) ([]byte, error) {
	f.reads[name]++
	return f.FileSystem.ReadFile(name)
}

func TestJavaPlanCompileUnitsReadsSourcesOnce(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/a/A.java", "package a;\nimport b.B;\nclass A { B b; String s = \"plain\"; }\n")
	vf.AddFile("src/b/B.java", "package b;\nclass B {}\n")
	files := []string{"src/a/A.java", "src/b/B.java"}
	counting := &javaCountingPlanFS{FileSystem: vf, reads: make(map[string]int)}
	builder := &SSABuilder{}
	_, edges := builder.PlanCompileUnits(counting, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Equal(t, map[string]int{"src/a/A.java": 1, "src/b/B.java": 1}, counting.reads)
	require.NotEmpty(t, edges)

	clear(counting.reads)
	astBuilder := &SSABuilder{}
	_, astEdges := astBuilder.PlanCompileUnits(counting, files, ssa.UnitPlanOptions{})
	require.Empty(t, astEdges)
	require.Equal(t, map[string]int{"src/a/A.java": 1, "src/b/B.java": 1}, counting.reads,
		"AST-only planning still reads each source once for its package header")
}
