package csharp2ssa

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestGlobalUsingRegistryResetsWithProjectPartition(t *testing.T) {
	builder := CreateBuilder().(*SSABuilder)

	first := filesys.NewVirtualFs()
	first.AddFile("Globals.cs", `
global using Demo.Domain;
global using Alias = Demo.Domain.Payload;
global using static Demo.Utility.Helpers;
`)
	_, _ = builder.PlanCompileUnits(first, []string{"Globals.cs"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	registered := builder.globalUsings.snapshot()
	require.Equal(t, []string{"Demo.Domain"}, registered.namespaces)
	require.Equal(t, []string{"Demo.Utility.Helpers"}, registered.statics)
	require.Equal(t, "Demo.Domain.Payload", registered.aliases["Alias"])
	require.NotNil(t, registered.aliasTypes["Alias"])

	second := filesys.NewVirtualFs()
	second.AddFile("Local.cs", `using Demo.Local; class Local { }`)
	_, _ = builder.PlanCompileUnits(second, []string{"Local.cs"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	reset := builder.globalUsings.snapshot()
	require.Empty(t, reset.namespaces)
	require.Empty(t, reset.statics)
	require.Empty(t, reset.aliases)
	require.Empty(t, reset.aliasTypes)
}

func TestScanGlobalUsingDirectivesUsesCSharpTokens(t *testing.T) {
	source := `
/*
global using Fake.FromComment;
*/
var text = @"first line
global using Fake.FromString;";

global
using Demo.Domain;
global /* legal trivia */ using static Demo.Utility.Helpers;
global using Alias =
    Demo.Domain.Payload;
`

	builder := CreateBuilder().(*SSABuilder)
	builder.prepareGlobalUsings(scanCSharpGlobalUsingDirectives(source))
	registered := builder.globalUsings.snapshot()

	require.Equal(t, []string{"Demo.Domain"}, registered.namespaces)
	require.Equal(t, []string{"Demo.Utility.Helpers"}, registered.statics)
	require.Equal(t, "Demo.Domain.Payload", registered.aliases["Alias"])
	require.NotContains(t, registered.namespaces, "Fake.FromComment")
	require.NotContains(t, registered.namespaces, "Fake.FromString")
}

func TestScanCSharpFileUsesTokensForNamespaceAndUsings(t *testing.T) {
	scan := scanCSharpFile(`
/*
namespace Fake.FromComment { using Fake.CommentImport; }
global using Fake.CommentGlobal;
*/
global
using Demo.Shared;
using
    Demo.Root;
using RootAlias = global::Demo.Aliases.Payload;
using static
    Demo.Utility.Helpers;
namespace
    Real.Project
{
    using /* legal trivia */
        Demo.Inner;

    namespace Nested {
        class NestedType { }
    }

    class Consumer {
        const string Noise = @"namespace Fake.FromString { using Fake.StringImport; }";
        void Run() {
            using var handle = Open();
        }
    }
}
`)

	require.Equal(t, "Real.Project", scan.namespaceName)
	require.Equal(t, []string{"Real.Project", "Real.Project.Nested"}, scan.namespaceNames)
	require.Equal(t, []csharpScannedUsing{
		{target: "Demo.Shared", global: true},
		{target: "Demo.Root"},
		{target: "global::Demo.Aliases.Payload"},
		{target: "Demo.Utility.Helpers"},
		{target: "Demo.Inner"},
	}, scan.usings)
	require.Len(t, scan.globalDirectives, 1)
	require.Contains(t, scan.globalDirectives[0], "Demo.Shared")

	fileScoped := scanCSharpFile(`
namespace Real.FileScoped;
using
    Demo.AfterNamespace;
class Consumer { }
`)
	require.Equal(t, "Real.FileScoped", fileScoped.namespaceName)
	require.Equal(t, []string{"Real.FileScoped"}, fileScoped.namespaceNames)
	require.Equal(t, []csharpScannedUsing{{target: "Demo.AfterNamespace"}}, fileScoped.usings)
}

func TestCSharpPlanResolvesNestedAndSiblingNamespaces(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("target/Combined.cs", `
namespace Demo.First {
    namespace Nested { public class NestedTarget { } }
}
namespace Demo.Second { public class SiblingTarget { } }
`)
	vf.AddFile("consumer/Consumer.cs", `
using Demo.First.Nested;
using Demo.Second;
namespace Demo.Consumer { public class Consumer { } }
`)

	builder := CreateBuilder().(*SSABuilder)
	units, edges := builder.PlanCompileUnits(vf, []string{"consumer/Consumer.cs", "target/Combined.cs"}, ssa.UnitPlanOptions{IncludeDependencies: true})

	// Partition keeps the first namespace as the physical unit key, while all
	// other namespaces declared by that file resolve to the same dependency.
	require.Contains(t, edges, ssa.UnitRef{
		From: "csharp:Demo.Consumer", To: "csharp:Demo.First", Kind: "using", Raw: "Demo.First.Nested",
	})
	require.Contains(t, edges, ssa.UnitRef{
		From: "csharp:Demo.Consumer", To: "csharp:Demo.First", Kind: "using", Raw: "Demo.Second",
	})
	for _, unit := range units {
		require.NotEqual(t, "csharp:Demo.Second", unit.Key)
		require.NotEqual(t, "csharp:Demo.First.Nested", unit.Key)
	}
}

func TestCSharpPlanPointsFromConsumerToImportedTarget(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("shared/Shared.cs", `namespace Demo.Shared { public class Shared { } }`)
	vf.AddFile("domain/Domain.cs", `namespace Demo.Domain { public class Domain { } }`)
	vf.AddFile("globals/Globals.cs", `
global using Demo.Shared;
namespace Demo.Globals { public class Marker { } }
`)
	vf.AddFile("consumer/Consumer.cs", `
/* namespace Fake.Comment { using Fake.Import; } */
using
    Demo.Domain;
namespace
    Demo.App
{
    public class Consumer {
        const string Noise = @"namespace Fake.String; using Fake.StringImport;";
    }
}
`)

	builder := CreateBuilder().(*SSABuilder)
	units, edges := builder.PlanCompileUnits(vf, []string{
		"consumer/Consumer.cs",
		"domain/Domain.cs",
		"globals/Globals.cs",
		"shared/Shared.cs",
	}, ssa.UnitPlanOptions{IncludeDependencies: true})

	require.Contains(t, edges, ssa.UnitRef{
		From: "csharp:Demo.App", To: "csharp:Demo.Domain", Kind: "using", Raw: "Demo.Domain",
	})
	require.Contains(t, edges, ssa.UnitRef{
		From: "csharp:Demo.App", To: "csharp:Demo.Shared", Kind: "global-using-target", Raw: "Demo.Shared",
	})
	for _, edge := range edges {
		require.NotEqual(t, "global-using", edge.Kind, "global declaration units must not induce artificial back edges")
		require.False(t, edge.From == "csharp:Demo.App" && edge.To == "csharp:Demo.Globals",
			"consumer must depend on the real global import target, not its declaration file")
	}

	unitKeys := make([]string, 0, len(units))
	for _, unit := range units {
		unitKeys = append(unitKeys, unit.Key)
	}
	require.Contains(t, unitKeys, "csharp:Demo.App")
	require.NotContains(t, unitKeys, "csharp:Fake.Comment")
	require.NotContains(t, unitKeys, "csharp:Fake.String")
}

type csharpCountingPlanFS struct {
	filesys_interface.FileSystem
	reads map[string]int
}

func (f *csharpCountingPlanFS) ReadFile(name string) ([]byte, error) {
	f.reads[name]++
	return f.FileSystem.ReadFile(name)
}

func TestCSharpPlanCompileUnitsSingleReadAndStateless(t *testing.T) {
	builder := CreateBuilder().(*SSABuilder)
	first := filesys.NewVirtualFs()
	first.AddFile("a/A.cs", "using B;\nnamespace A { class A {} }\n")
	first.AddFile("b/B.cs", "namespace B { class B {} }\n")
	countFirst := &csharpCountingPlanFS{FileSystem: first, reads: make(map[string]int)}
	units, edges := builder.PlanCompileUnits(countFirst, []string{"a/A.cs", "b/B.cs"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Len(t, units, 2)
	require.Equal(t, map[string]int{"a/A.cs": 1, "b/B.cs": 1}, countFirst.reads)
	require.Contains(t, edges, ssa.UnitRef{From: "csharp:A", To: "csharp:B", Kind: "using", Raw: "B"})

	second := filesys.NewVirtualFs()
	second.AddFile("zeta/Zeta.cs", "namespace Zeta { class Zeta {} }\n")
	countSecond := &csharpCountingPlanFS{FileSystem: second, reads: make(map[string]int)}
	units2, edges2 := builder.PlanCompileUnits(countSecond, []string{"zeta/Zeta.cs"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Len(t, units2, 1)
	require.Equal(t, "csharp:Zeta", units2[0].Key)
	require.Equal(t, map[string]int{"zeta/Zeta.cs": 1}, countSecond.reads)
	require.Empty(t, edges2, "reused builder must not retain first project's using edges")
}

func TestMaskCSharpInactiveRegex(t *testing.T) {
	src := []byte("namespace App {\n#if false\nusing Fake;\nnamespace Fake { }\n#else\nusing Real;\n#endif\n#if DEBUG\nusing DebugOnly;\n#endif\n}\n")
	masked := maskCSharpInactive(src)
	require.Equal(t, len(src), len(masked))
	require.Equal(t, strings.Count(string(src), "\n"), strings.Count(string(masked), "\n"))
	require.NotContains(t, string(masked), "using Fake")
	require.NotContains(t, string(masked), "namespace Fake")
	require.Contains(t, string(masked), "using Real")
	require.Contains(t, string(masked), "using DebugOnly")
}

func TestScanCSharpSingleLineNamespaceUsingAndGlobalIdentifier(t *testing.T) {
	scan := scanCSharpFile("int global = 1;\nusing Bar;\nnamespace Foo { using Baz; }\n")
	require.Equal(t, "Foo", scan.namespaceName)
	require.Equal(t, []string{"Foo"}, scan.namespaceNames)
	require.Equal(t, []csharpScannedUsing{{target: "Bar"}, {target: "Baz"}}, scan.usings)
	require.Empty(t, scan.globalDirectives)
}
