package java2ssa

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func newJavaUnitTestProgram(t *testing.T, name string) *ssa.Program {
	t.Helper()
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(name))
	require.NoError(t, err)
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	require.NotNil(t, prog)
	return prog
}

func TestResolveJavaMethodOverloadByType(t *testing.T) {
	y := newJavaBuilderForUnitTest()
	prog := newJavaUnitTestProgram(t, "java-overload-test")
	class := ssa.NewBlueprint("Demo")

	intMethod := prog.NewFunction("pick_int")
	stringMethod := prog.NewFunction("pick_string")

	y.registerJavaMethodOverload(class, "pick", intMethod, []javaParamSignature{
		{key: "number", typ: ssa.CreateNumberType()},
	}, false)
	y.registerJavaMethodOverload(class, "pick", stringMethod, []javaParamSignature{
		{key: "string", typ: ssa.CreateStringType()},
	}, false)

	fb := newJavaFunctionBuilderForUnitTest(t)
	argInt := fb.EmitConstInst(1)
	argString := fb.EmitConstInst("a")
	require.Equal(t, ssa.NumberTypeKind, argInt.GetType().GetTypeKind())
	require.Equal(t, ssa.StringTypeKind, argString.GetType().GetTypeKind())

	intScore, _, ok := y.scoreJavaCallableCandidate(y.methodOverloads[class]["pick"][0], []ssa.Value{argInt})
	require.True(t, ok)
	stringScore, _, ok := y.scoreJavaCallableCandidate(y.methodOverloads[class]["pick"][1], []ssa.Value{argInt})
	require.False(t, ok)
	require.Greater(t, intScore, stringScore)

	require.Equal(t, intMethod, y.resolveJavaMethodOverload(class, "pick", []ssa.Value{argInt}))
	require.Equal(t, stringMethod, y.resolveJavaMethodOverload(class, "pick", []ssa.Value{argString}))
}

func TestResolveJavaConstructorOverloadByType(t *testing.T) {
	y := newJavaBuilderForUnitTest()
	prog := newJavaUnitTestProgram(t, "java-ctor-test")
	class := ssa.NewBlueprint("DemoCtor")

	intCtor := prog.NewFunction("ctor_int")
	stringCtor := prog.NewFunction("ctor_string")

	y.registerJavaConstructorOverload(class, intCtor, []javaParamSignature{
		{key: "number", typ: ssa.CreateNumberType()},
	}, false)
	y.registerJavaConstructorOverload(class, stringCtor, []javaParamSignature{
		{key: "string", typ: ssa.CreateStringType()},
	}, false)

	fb := newJavaFunctionBuilderForUnitTest(t)
	argInt := fb.EmitConstInst(2)
	argString := fb.EmitConstInst("x")
	require.Equal(t, ssa.NumberTypeKind, argInt.GetType().GetTypeKind())
	require.Equal(t, ssa.StringTypeKind, argString.GetType().GetTypeKind())

	intScore, _, ok := y.scoreJavaCallableCandidate(y.constructorOverloads[class][0], []ssa.Value{argInt})
	require.True(t, ok)
	stringScore, _, ok := y.scoreJavaCallableCandidate(y.constructorOverloads[class][1], []ssa.Value{argInt})
	require.False(t, ok)
	require.Greater(t, intScore, stringScore)

	require.Equal(t, intCtor, y.resolveJavaConstructorOverload(class, []ssa.Value{argInt}))
	require.Equal(t, stringCtor, y.resolveJavaConstructorOverload(class, []ssa.Value{argString}))
}

func TestJavaStableCallableNameDeterministic(t *testing.T) {
	class := ssa.NewBlueprint("StableClass")
	params := []javaParamSignature{
		{key: "number", typ: ssa.CreateNumberType()},
		{key: "string", typ: ssa.CreateStringType()},
	}

	y1 := newJavaBuilderForUnitTest()
	y2 := newJavaBuilderForUnitTest()

	name1 := y1.javaStableCallableName("method", class, "mix", params, false, nil)
	name2 := y2.javaStableCallableName("method", class, "mix", params, false, nil)
	require.Equal(t, name1, name2)

	name3 := y1.javaStableCallableName("method", class, "mix", params, false, nil)
	require.NotEqual(t, name1, name3)
}

func TestResolveJavaMethodOverloadPreferFixedOverVariadic(t *testing.T) {
	y := newJavaBuilderForUnitTest()
	prog := newJavaUnitTestProgram(t, "java-overload-variadic-test")
	class := ssa.NewBlueprint("DemoVariadic")

	fixed := prog.NewFunction("pick_fixed")
	variadic := prog.NewFunction("pick_variadic")

	y.registerJavaMethodOverload(class, "pick", fixed, []javaParamSignature{
		{key: "number", typ: ssa.CreateNumberType()},
	}, false)
	y.registerJavaMethodOverload(class, "pick", variadic, []javaParamSignature{
		{key: "number", typ: ssa.CreateNumberType()},
	}, true)

	fb := newJavaFunctionBuilderForUnitTest(t)
	arg := fb.EmitConstInst(7)

	require.Equal(t, fixed, y.resolveJavaMethodOverload(class, "pick", []ssa.Value{arg}))
}

func TestResolveJavaMethodOverloadFromParentBlueprint(t *testing.T) {
	y := newJavaBuilderForUnitTest()
	prog := newJavaUnitTestProgram(t, "java-overload-parent-test")
	parent := ssa.NewBlueprint("Parent")
	child := ssa.NewBlueprint("Child")
	child.AddParentBlueprint(parent)

	parentMethod := prog.NewFunction("pick_parent")
	childMethod := prog.NewFunction("pick_child")
	y.registerJavaMethodOverload(parent, "pick", parentMethod, []javaParamSignature{
		{key: "string", typ: ssa.CreateStringType()},
	}, false)
	y.registerJavaMethodOverload(child, "pick", childMethod, []javaParamSignature{
		{key: "number", typ: ssa.CreateNumberType()},
	}, false)

	fb := newJavaFunctionBuilderForUnitTest(t)
	argInt := fb.EmitConstInst(1)
	argString := fb.EmitConstInst("x")

	require.Equal(t, childMethod, y.resolveJavaMethodOverload(child, "pick", []ssa.Value{argInt}))
	require.Equal(t, parentMethod, y.resolveJavaMethodOverload(child, "pick", []ssa.Value{argString}))
}

func TestResolveJavaMethodOverloadTieBreakByDeclarationOrder(t *testing.T) {
	y := newJavaBuilderForUnitTest()
	prog := newJavaUnitTestProgram(t, "java-overload-order-test")
	class := ssa.NewBlueprint("DemoOrder")

	first := prog.NewFunction("pick_first")
	second := prog.NewFunction("pick_second")

	y.registerJavaMethodOverload(class, "pick", first, []javaParamSignature{
		{key: "number", typ: ssa.CreateNumberType()},
	}, false)
	y.registerJavaMethodOverload(class, "pick", second, []javaParamSignature{
		{key: "number", typ: ssa.CreateNumberType()},
	}, false)

	fb := newJavaFunctionBuilderForUnitTest(t)
	arg := fb.EmitConstInst(3)
	require.Equal(t, first, y.resolveJavaMethodOverload(class, "pick", []ssa.Value{arg}))
}

func TestResolveJavaNullOverloadByMostSpecificType(t *testing.T) {
	for _, tc := range []struct {
		name       string
		childFirst bool
	}{
		{name: "parent first"},
		{name: "child first", childFirst: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			y := newJavaBuilderForUnitTest()
			prog := newJavaUnitTestProgram(t, "java-most-specific-test")
			owner := ssa.NewBlueprint("Overloaded")
			parent := ssa.NewBlueprint("Parent")
			middle := ssa.NewBlueprint("Middle")
			child := ssa.NewBlueprint("Child")
			middle.AddParentBlueprint(parent)
			child.AddParentBlueprint(middle)
			parentPick, childPick := prog.NewFunction("pick_parent"), prog.NewFunction("pick_child")
			parentCtor, childCtor := prog.NewFunction("ctor_parent"), prog.NewFunction("ctor_child")
			register := func(param *ssa.Blueprint, pick, ctor *ssa.Function) {
				params := []javaParamSignature{{key: param.Name, typ: param}}
				y.registerJavaMethodOverload(owner, "pick", pick, params, false)
				y.registerJavaConstructorOverload(owner, ctor, params, false)
			}
			if tc.childFirst {
				register(child, childPick, childCtor)
				register(parent, parentPick, parentCtor)
			} else {
				register(parent, parentPick, parentCtor)
				register(child, childPick, childCtor)
			}
			null := newJavaFunctionBuilderForUnitTest(t).EmitConstInstNil()
			require.Equal(t, ssa.NullTypeKind, null.GetType().GetTypeKind())
			args := []ssa.Value{null}
			best, ambiguous := y.selectBestJavaCallable(y.methodOverloads[owner]["pick"], args)
			require.False(t, ambiguous)
			require.Same(t, childPick, best.function)
			require.Same(t, childPick, y.resolveJavaMethodOverload(owner, "pick", args))
			require.Same(t, childCtor, y.resolveJavaConstructorOverload(owner, args))
		})
	}
}

func TestJavaConstructorOverloadsConcurrentRegistrationAndResolution(t *testing.T) {
	writer, reader := newJavaBuilderForUnitTest(), newJavaBuilderForUnitTest()
	reader.javaCallableRegistry = writer.javaCallableRegistry
	prog := newJavaUnitTestProgram(t, "java-concurrent-overload-test")
	class := ssa.NewBlueprint("Overloaded")
	intCtor, stringCtor := prog.NewFunction("ctor_int"), prog.NewFunction("ctor_string")
	intParams := []javaParamSignature{{key: "int", typ: ssa.CreateNumberType()}}
	stringParams := []javaParamSignature{{key: "String", typ: ssa.CreateStringType()}}
	writer.registerJavaConstructorOverload(class, intCtor, intParams, false)
	args := []ssa.Value{newJavaFunctionBuilderForUnitTest(t).EmitConstInst(1)}
	intCtor.Build()

	const workers, iterations = 8, 64
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < iterations; j++ {
				writer.registerJavaConstructorOverload(class, stringCtor, stringParams, false)
				if got := reader.resolveJavaConstructorOverload(class, args); got != intCtor {
					t.Errorf("resolved %p, want %p", got, intCtor)
					return
				}
			}
		}()
	}
	close(start)
	wg.Wait()
	require.Len(t, writer.constructorOverloads[class], 1+workers*iterations)
	require.Equal(t, 1+workers*iterations, writer.callableDeclOrder)
}

func newJavaBuilderForUnitTest() *singleFileBuilder {
	return &singleFileBuilder{
		javaCallableRegistry: newJavaCallableRegistry(),
		stableNameCollision:  make(map[string]int),
	}
}

func newJavaFunctionBuilderForUnitTest(t *testing.T) *ssa.FunctionBuilder {
	prog := newJavaUnitTestProgram(t, "java-arg-builder-test")
	editor := memedit.NewMemEditorWithFileUrl("class A {}", "/tmp/Test.java")
	prog.PushEditor(editor)
	builder := prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	builder.SetEditor(editor)
	return builder
}

func TestLazyReceiverKeepsOverloadBinding(t *testing.T) {
	for _, name := range []string{"accept", "select"} {
		t.Run(name, func(t *testing.T) {
			y := newJavaBuilderForUnitTest()
			y.FunctionBuilder = newJavaFunctionBuilderForUnitTest(t)
			p := y.GetProgram()
			receiver := y.EmitEmptyContainer()
			key := y.EmitConstInst(name)
			method := p.NewFunction(name)
			method.SetMethod(true, receiver.GetType())
			member := y.ReadMemberCallMethod(receiver, key)
			require.NotNil(t, member)
			ssa.Point(member, method)
			require.Equal(t, member.GetId(), y.readJavaMethod(receiver, key, method).GetId())
			row := &ssadb.IrCode{CodeID: receiver.GetId()}
			require.NoError(t, ssa.Instruction2IrCode(receiver, row))
			raw, err := ssa.NewLazyInstructionFromIrCode(row, p, true)
			require.NoError(t, err)
			reloaded, ok := ssa.ToValue(raw)
			require.True(t, ok)
			require.NotSame(t, receiver, reloaded)
			require.Equal(t, member.GetId(), y.readJavaMethod(reloaded, key, method).GetId())
			alternative := p.NewFunction(name + "Other")
			alternative.SetMethod(true, receiver.GetType())
			rival := y.readJavaMethod(reloaded, key, alternative)
			require.NotEqual(t, member.GetId(), rival.GetId())
			require.Equal(t, method.GetId(), member.GetReference().GetId())
			require.Equal(t, alternative.GetId(), rival.GetReference().GetId())
		})
	}
}

func TestFreshCallResultBindsResolvedJavaMethodOnce(t *testing.T) {
	y := newJavaBuilderForUnitTest()
	y.FunctionBuilder = newJavaFunctionBuilderForUnitTest(t)
	p := y.GetProgram()
	receiver := y.EmitCall(y.NewCall(p.NewFunction("factory"), nil))
	key := y.EmitConstInst("process")
	first := p.NewFunction("processA")
	first.SetMethod(true, receiver.GetType())
	second := p.NewFunction("processB")
	second.SetMethod(true, receiver.GetType())

	bound := y.readJavaMethod(receiver, key, first)
	stored, ok := ssa.GetLatestMemberByKey(receiver, key)
	require.True(t, ok)
	require.Equal(t, bound.GetId(), stored.GetId(), "the first call should not leave an unused placeholder")
	require.Equal(t, first.GetId(), bound.GetReference().GetId())
	rival := y.readJavaMethod(receiver, key, second)
	require.NotEqual(t, bound.GetId(), rival.GetId())
	require.Equal(t, second.GetId(), rival.GetReference().GetId())
	require.Equal(t, first.GetId(), bound.GetReference().GetId())
}
