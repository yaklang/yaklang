package ssa

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestBooleanConstantNeedsPayload(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "bool-payload")
	b := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	for _, c := range []*ConstInst{b.EmitConstInst(nil), b.EmitConstInst("false"), b.EmitConstInst(0)} {
		c.SetType(CreateBooleanType())
		require.False(t, c.IsBoolean())
		require.Nil(t, CalcConstUnary(c, OpNot))
		require.Nil(t, CalcConstBinary(c, b.EmitConstInst(true), OpEq))
		require.Nil(t, CalcConstBinarySide(c, b.EmitConstInst(true), OpLogicAnd))
	}
	for _, v := range []bool{true, false} {
		c := b.EmitConstInst(v)
		require.True(t, c.IsBoolean())
		require.Equal(t, !v, CalcConstUnary(c, OpNot).Boolean())
		require.True(t, CalcConstBinary(c, b.EmitConstInst(v), OpEq).Boolean())
	}
}

func TestMemberReceiverRequiresActualValue(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "actual-receiver")
	b := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	value := b.EmitConstInst(42)
	c := b.NewCall(b.EmitUndefined("run"), []Value{value})
	c.SetProgram(prog)
	c.Args = append(c.Args, 0, -1)
	c.ArgMember = c.Args
	for _, kind := range []ParameterMemberCallKind{ParameterCall, ParameterMemberCall, MoreParameterMember} {
		p := &parameterMemberInner{MemberCallKind: kind}
		got, ok := p.GetActualParam(c)
		require.True(t, ok)
		require.Equal(t, value.GetId(), got.GetId())
		for _, i := range []int{-1, 1, 2, 3} {
			p.MemberCallObjectIndex = i
			got, ok := p.GetActualParam(c)
			require.False(t, ok)
			require.Nil(t, got)
		}
	}
}

func TestLazyFailuresReachCompileDiagnostics(t *testing.T) {
	prog := newDeferredBuildTestProgram(t, "lazy-diagnostics")
	bad := func() { panic("unfinished body") }
	good := 0
	prog.RegisterDeferredBuild(DeferredBuildKindFile, "first", bad)
	prog.RegisterDeferredBuild(DeferredBuildKindFile, "second", func() { good++ })
	prog.RunDeferredBuilds()
	require.Equal(t, 1, good)
	fn := prog.NewFunction("nested")
	fn.AddLazyBuilder(bad)
	fn.Build()
	bp := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName)).CreateBlueprint("Item")
	bp.AddLazyBuilder(bad)
	bp.Build()
	d := prog.CompileDiagnostics()
	require.True(t, d.Incomplete())
	require.Equal(t, 3, d.InternalErrors)
	require.Len(t, d.Examples, 3)
	for _, ex := range d.Examples {
		require.Equal(t, "internal", ex.Kind)
		require.Contains(t, ex.Message, "unfinished body")
	}
	fn.AddLazyBuilder(func() { good++ })
	fn.Build()
	require.Equal(t, 2, good)
	require.Equal(t, d, prog.CompileDiagnostics())
}

func TestObjectAliasResolution(t *testing.T) {
	obj := NewStructType()
	var typ Type = obj
	for i := 0; i < 1024; i++ {
		typ = NewAliasType("T", "", typ)
	}
	require.Same(t, obj, UnderlyingObjectType(typ))
	require.Same(t, obj, UnderlyingObjectType(obj))
	require.Nil(t, UnderlyingObjectType(NewAliasType("N", "", CreateBooleanType())))
	x := NewAliasType("A", "", nil)
	y := NewAliasType("B", "", x)
	require.Nil(t, UnderlyingObjectType(y))
	x.elem = x
	require.Nil(t, UnderlyingObjectType(y))
	x.elem = y
	require.Nil(t, UnderlyingObjectType(x))
	require.Nil(t, UnderlyingObjectType(y))
	require.Nil(t, UnderlyingObjectType((*AliasType)(nil)))
}

func TestCompileDiagnosticsAreBoundedAndStable(t *testing.T) {
	p := newDeferredBuildTestProgram(t, "diagnostic-roundtrip")
	for i := 0; i < 23; i++ {
		p.RecordCompileDiagnostic("file", strings.Repeat("例", 200), strings.Repeat("×", 254)+"\xfeΩä")
	}
	d := p.CompileDiagnostics()
	require.Equal(t, 23, d.FileErrors)
	require.Len(t, d.Examples, 20)
	for _, e := range d.Examples {
		require.True(t, utf8.ValidString(e.File) && utf8.ValidString(e.Message))
		require.LessOrEqual(t, len(e.File), 512)
		require.LessOrEqual(t, len(e.Message), 512)
	}
	enc, err := json.Marshal(d)
	require.NoError(t, err)
	var got CompileDiagnostics
	require.NoError(t, json.Unmarshal(enc, &got))
	require.Equal(t, d, got)
	d.Examples[0].Message = ""
	require.Equal(t, got, p.CompileDiagnostics())
}

func TestLazyBuildDrainsOnlyOwnedMethods(t *testing.T) {
	for _, parallel := range []bool{true, false} {
		app := newDeferredBuildTestProgram(t, "method-owner")
		app.SetConcurrentUnitBuild(parallel)
		app.SetDeferMethodBuildOnLookup(true)
		provider := app.NewLibrary("provider", []string{"provider"})
		consumer := app.NewLibrary("consumer", []string{"consumer"})
		b := provider.GetAndCreateFunctionBuilder("", string(MainFunctionName))
		bp := b.CreateBlueprint("Widget")
		consumer.Blueprint.Set("imported", bp)
		var called []string
		bp.AddLazyBuilder(func() { called = append(called, "class") })
		method := func(name string) *Function {
			f := provider.NewFunction(name)
			f.AddLazyBuilder(func() { called = append(called, name) })
			return f
		}
		bp.RegisterNormalMethod("Read", method("read"))
		bp.RegisterStaticMethod("Parse", method("parse"))
		bp.RegisterMagicMethod(Constructor, method("new"))
		// A method may also be inherited by a local class.
		local := consumer.GetAndCreateFunctionBuilder("", string(MainFunctionName)).CreateBlueprint("Local")
		local.RegisterNormalMethod("Inherited", method("inherited"))
		var own int
		consumer.NewFunction("mainTask").AddLazyBuilder(func() { own++ })
		consumer.LazyBuildCurrentProgram()
		require.Equal(t, 1, own)
		want := []string{"class", "read", "parse", "new", "inherited"}
		if parallel {
			require.Empty(t, called)
		} else {
			require.ElementsMatch(t, want, called)
		}
		provider.LazyBuildCurrentProgram()
		consumer.LazyBuildCurrentProgram()
		require.ElementsMatch(t, want, called)
	}
}
