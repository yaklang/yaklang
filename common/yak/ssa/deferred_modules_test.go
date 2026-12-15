package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrderModuleTasks(t *testing.T) {
	file := func(name, unit string, imports ...string) *deferredBuildTask {
		return &deferredBuildTask{id: "file:/" + name, kind: DeferredBuildKindFile, unitKey: unit, imports: imports}
	}
	importer := file("main", "unit", "lib", "other", "external")
	middle := file("lib", "unit", "/base")
	base := file("base", "unit", "main")
	other := file("other", "another")
	extra := &deferredBuildTask{id: "x"}
	list := []*deferredBuildTask{importer, extra, middle, other, base}
	orderModuleTasks(list)
	require.Equal(t, []*deferredBuildTask{base, extra, middle, other, importer}, list)
}

func TestModuleBodiesRespectUnitDependencies(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "deferred-unit-order")
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	var ran, finished []string
	module := func(unit, name string) {
		prog.BeginCompileUnit(unit)
		defer prog.EndCompileUnit()
		prog.RegisterModuleBuild(name, nil, builder, nil, func(*FunctionBuilder) {
			require.Equal(t, unit, prog.CurrentCompileUnit())
			ran = append(ran, name)
		})
	}
	module("app", "first")
	prog.BeginCompileUnit("app")
	prog.RegisterFileBuild("ordinary", nil, builder, func(*FunctionBuilder) {
		ran = append(ran, "ordinary")
	})
	prog.EndCompileUnit()
	module("provider", "init")
	module("app", "second")
	module("provider", "export")
	require.True(t, prog.RunDeferredBuildsForUnitsWithUnitCallback([]string{"provider", "app"}, nil, func(key string) bool {
		finished = append(finished, key)
		return true
	}))
	require.Equal(t, []string{"init", "ordinary", "export", "first", "second"}, ran)
	require.Equal(t, []string{"provider", "app"}, finished)
}
