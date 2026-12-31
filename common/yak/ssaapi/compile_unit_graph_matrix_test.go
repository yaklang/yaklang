package ssaapi

import (
	"reflect"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// expectedCompileCapabilities is the authoritative capability matrix for the
// 21 registered language frontends.
var expectedCompileCapabilities = map[ssaconfig.Language]ssa.CompileCapabilities{
	ssaconfig.GO: {
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		DeferMethodBuildOnLookup: true,
	},
	ssaconfig.JAVA: {
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		ConcurrentUnitPreHandler: true,
		DeferMethodBuildOnLookup: true,
	},
	ssaconfig.PYTHON: {
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		ConcurrentUnitPreHandler: true,
	},
	ssaconfig.TS: {
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		ConcurrentUnitPreHandler: true,
	},
	ssaconfig.PHP: {
		DependencyGraphComplete:  true,
		ConcurrentUnitPreHandler: true,
	},
	ssaconfig.CSHARP:  {DependencyGraphComplete: true},
	ssaconfig.C:       {DependencyGraphComplete: true},
	ssaconfig.OBJC:    {DependencyGraphComplete: true},
	ssaconfig.CPP:     {DependencyGraphComplete: true},
	ssaconfig.KOTLIN:  {DependencyGraphComplete: true},
	ssaconfig.LUA:     {DependencyGraphComplete: true},
	ssaconfig.BASH:    {DependencyGraphComplete: true},
	ssaconfig.SCALA:   {PredeclareSplitCycles: true},
	ssaconfig.RUST:    {PredeclareSplitCycles: true},
	ssaconfig.SWIFT:   {},
	ssaconfig.Yak:     {},
	ssaconfig.PERL:    {DependencyGraphComplete: true},
	ssaconfig.ERLANG:  {},
	ssaconfig.RUBY:    {DependencyGraphComplete: true},
	ssaconfig.R:       {DependencyGraphComplete: true},
	ssaconfig.FORTRAN: {DependencyGraphComplete: true},
}

// compileGraphIncompleteReason documents every frontend that keeps entry
// reachability disabled even though PlanCompileUnits emits dependency edges.
var compileGraphIncompleteReason = map[ssaconfig.Language]string{
	ssaconfig.SCALA:  "package/import/enclosing edges are modeled; implicit/given lookup and reflection remain unmodeled",
	ssaconfig.RUST:   "Cargo/mod/use edges are modeled; build.rs, cfg and proc-macros can still add sources",
	ssaconfig.SWIFT:  "import edges are scanned; SPM target and implicit same-module edges are not modeled",
	ssaconfig.Yak:    "include edges are scanned for ordering; runtime include strings keep legacy entry-root semantics",
	ssaconfig.ERLANG: "module/include/import/behaviour edges are modeled; unqualified remote calls can add dependencies",
}

func sortedLanguages(m map[ssaconfig.Language]ssa.CreateBuilder) []ssaconfig.Language {
	languages := make([]ssaconfig.Language, 0, len(m))
	for language := range m {
		languages = append(languages, language)
	}
	sort.Slice(languages, func(i, j int) bool { return languages[i] < languages[j] })
	return languages
}

func TestCompileCapabilitiesLanguageMatrix(t *testing.T) {
	registered := sortedLanguages(LanguageBuilderCreater)
	require.Len(t, registered, 21, "capability matrix must cover every registered language")
	for _, language := range registered {
		expected, ok := expectedCompileCapabilities[language]
		require.Truef(t, ok, "%v is missing from the capability matrix", language)
		create := LanguageBuilderCreater[language]
		require.NotNilf(t, create, "%v has no builder constructor", language)
		builder := create()
		require.NotNilf(t, builder, "%v constructor returned nil", language)
		caps := builder.CompileCapabilities()
		require.Equalf(t, expected, caps, "%v capabilities differ from the matrix", language)

		if caps.DeferMethodBuildOnLookup {
			require.Truef(t, caps.ConcurrentUnitBuild, "%v defers method lookup without concurrent unit build", language)
		}
		if !caps.DependencyGraphComplete {
			require.NotEmptyf(t, compileGraphIncompleteReason[language],
				"%v disables entry reachability without a documented reason", language)
		} else {
			require.Emptyf(t, compileGraphIncompleteReason[language],
				"%v has a complete graph but is listed as incomplete", language)
		}

		// Zero-value builders must not rely on CreateBuilder initialization.
		zeroType := reflect.TypeOf(builder)
		require.Equal(t, reflect.Pointer, zeroType.Kind())
		zero, ok := reflect.New(zeroType.Elem()).Interface().(ssa.Builder)
		require.Truef(t, ok, "%v zero value does not implement ssa.Builder", language)
		require.NotPanicsf(t, func() {
			require.Equal(t, caps, zero.CompileCapabilities())
			_, _ = zero.PlanCompileUnits(filesys.NewVirtualFs(), nil, ssa.UnitPlanOptions{IncludeDependencies: true})
		}, "%v zero-value capability/plan calls panicked", language)
	}
	for language := range expectedCompileCapabilities {
		_, ok := LanguageBuilderCreater[language]
		require.Truef(t, ok, "capability matrix lists %v but no builder is registered", language)
	}
}

func TestUnitWorkerCountsFromCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name             string
		caps             ssa.CompileCapabilities
		wantPre, wantBld int
		wantDrain        bool
	}{
		{"go", ssa.CompileCapabilities{ConcurrentUnitBuild: true}, 1, 4, false},
		{"java", ssa.CompileCapabilities{ConcurrentUnitBuild: true, ConcurrentUnitPreHandler: true}, 4, 4, false},
		{"php", ssa.CompileCapabilities{ConcurrentUnitPreHandler: true}, 4, 1, true},
		{"serial", ssa.CompileCapabilities{}, 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := ssaconfig.New(ssaconfig.ModeProjectCompile, ssaconfig.WithCompileConcurrency(4))
			require.NoError(t, err)
			c := &Config{Config: cfg, LanguageBuilder: &capsTestBuilder{caps: tc.caps}}
			pre, build, drain := unitWorkerCounts(c, nil)
			require.Equal(t, tc.wantPre, pre)
			require.Equal(t, tc.wantBld, build)
			require.Equal(t, tc.wantDrain, drain)
		})
	}
}

type capsTestBuilder struct {
	ssa.Builder
	caps ssa.CompileCapabilities
}

func (b *capsTestBuilder) CompileCapabilities() ssa.CompileCapabilities { return b.caps }
func (b *capsTestBuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, _ ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return ssa.DefaultPartitionCompileUnits("", fs, files), nil
}

type builderWrapper struct {
	ssa.Builder
}

func TestBuilderWrapperForwardsCapabilitiesAndPlan(t *testing.T) {
	for _, language := range []ssaconfig.Language{ssaconfig.GO, ssaconfig.JAVA, ssaconfig.PHP, ssaconfig.SCALA} {
		t.Run(string(language), func(t *testing.T) {
			inner := LanguageBuilderCreater[language]()
			wrapped := &builderWrapper{Builder: inner}
			require.Equal(t, inner.CompileCapabilities(), wrapped.CompileCapabilities())
			vf := filesys.NewVirtualFs()
			var files []string
			switch language {
			case ssaconfig.GO:
				vf.AddFile("a/a.go", "package a\n")
				files = []string{"a/a.go"}
			case ssaconfig.JAVA:
				vf.AddFile("a/A.java", "package a; class A {}\n")
				files = []string{"a/A.java"}
			case ssaconfig.PHP:
				vf.AddFile("a/a.php", "<?php require __DIR__ . '/b.php';")
				vf.AddFile("a/b.php", "<?php function b() {}")
				files = []string{"a/a.php", "a/b.php"}
			case ssaconfig.SCALA:
				vf.AddFile("a/A.scala", "package a\nobject A\n")
				files = []string{"a/A.scala"}
			}
			innerUnits, innerEdges := inner.PlanCompileUnits(vf, append([]string(nil), files...), ssa.UnitPlanOptions{IncludeDependencies: true})
			wrappedUnits, wrappedEdges := wrapped.PlanCompileUnits(vf, append([]string(nil), files...), ssa.UnitPlanOptions{IncludeDependencies: true})
			require.Equal(t, innerUnits, wrappedUnits)
			require.Equal(t, innerEdges, wrappedEdges)
		})
	}
}

func sortedLanguageCapabilities() []ssaconfig.Language {
	out := make([]ssaconfig.Language, 0, len(expectedCompileCapabilities))
	for language := range expectedCompileCapabilities {
		out = append(out, language)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
