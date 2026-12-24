package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestObjCppLowersNamespacesFunctionsClassesAndTemplates(t *testing.T) {
	src := `
namespace demo {
using Count = int;
int Add(int a, int b) { return a + b; }
int UseAlias(Count value) { return value + 1; }
int UseAliasQualified(demo::Count value) { return value + 2; }

template <typename T>
T Twice(T input) {
    return input + input;
}

class Counter {
public:
    explicit Counter(int start) : value_(start) {}
    int Next() { return ++value_; }
    operator bool() const { return value_ != 0; }
    int Get() const;
    int Read() const;
    static int Answer() { return 42; }
private:
    int value_;
};

int Counter::Get() const { return value_; }
int Counter::Read() const { return this->value_; }

template <typename T>
class Box {
public:
    T value;
    T Get() { return value; }
};

struct Point {
    int x;
    int y;
    int Sum() const { return x + y; }
};

class BaseCounter {
public:
    int BaseValue() { return 3; }
};

class ChildCounter : public BaseCounter {
public:
    int ChildValue() { return BaseValue(); }
};
}

namespace outer {
namespace inner {
int Nested(int value) { return value + 5; }
}
}

namespace ext {
int Defined(int value);
}
int ext::Defined(int value) { return value * 2; }

int UseDemo(int v) {
    int sum = demo::Add(v, 2);
    int twice = demo::Twice(v);
    return sum + twice + demo::Counter::Answer();
}

int UseCounter(demo::Counter *counter) {
    return counter->Next() + counter->Get() + counter->Read();
}

int UseTemplateClass(demo::Box<int> *box) {
    return box->Get();
}

int UseInherited(demo::ChildCounter *counter) {
    return counter->BaseValue() + counter->ChildValue();
}

int UsePoint(demo::Point *point) {
    return point->Sum();
}

int UseNested(int value) {
    return outer::inner::Nested(value);
}

int UseExt(int value) {
    return ext::Defined(value);
}
`
	progs := compileObjCProject(t, map[string]string{"demo.mm": src})
	prog := progs[0]
	addFn := prog.Program.GetFunction("demo::Add", "")
	require.NotNil(t, addFn)
	twiceFn := prog.Program.GetFunction("demo::Twice", "")
	require.NotNil(t, twiceFn)
	useFn := prog.Program.GetFunction("UseDemo", "")
	require.NotNil(t, useFn)
	require.True(t, useFn.IsFinished())
	require.NotEmpty(t, objcCallsTo(t, useFn, addFn))
	require.NotEmpty(t, objcCallsTo(t, useFn, twiceFn))
	bp := prog.Program.GetBluePrint("demo::Counter")
	require.NotNil(t, bp)
	require.NotNil(t, bp.GetNormalMember("value_"))
	nextFn, ok := ssa.ToFunction(bp.GetNormalMethod("Next"))
	require.True(t, ok)
	require.True(t, nextFn.IsFinished())
	getFn, ok := ssa.ToFunction(bp.GetNormalMethod("Get"))
	require.True(t, ok)
	require.True(t, getFn.IsFinished())
	readFn, ok := ssa.ToFunction(bp.GetNormalMethod("Read"))
	require.True(t, ok)
	require.True(t, readFn.IsFinished())
	answerFn, ok := ssa.ToFunction(bp.GetStaticMethod("Answer"))
	require.True(t, ok)
	require.True(t, answerFn.IsFinished())
	require.NotEmpty(t, objcCallsTo(t, useFn, answerFn))
	useCounter := prog.Program.GetFunction("UseCounter", "")
	require.NotNil(t, useCounter)
	require.NotEmpty(t, objcCallsTo(t, useCounter, nextFn))
	require.True(t, prog.Program.GetFunction("demo::UseAlias", "").IsFinished())
	require.True(t, prog.Program.GetFunction("demo::UseAliasQualified", "").IsFinished())
	conversionFn, ok := ssa.ToFunction(bp.GetNormalMethod("operator bool"))
	require.True(t, ok)
	require.True(t, conversionFn.IsFinished())
	nestedFn := prog.Program.GetFunction("outer::inner::Nested", "")
	require.NotNil(t, nestedFn)
	require.True(t, nestedFn.IsFinished())
	useNested := prog.Program.GetFunction("UseNested", "")
	require.NotNil(t, useNested)
	require.NotEmpty(t, objcCallsTo(t, useNested, nestedFn))
	extFn := prog.Program.GetFunction("ext::Defined", "")
	require.NotNil(t, extFn)
	require.True(t, extFn.IsFinished())
	useExt := prog.Program.GetFunction("UseExt", "")
	require.NotNil(t, useExt)
	require.NotEmpty(t, objcCallsTo(t, useExt, extFn))
	require.NotEmpty(t, objcCallsTo(t, useCounter, getFn))
	require.NotEmpty(t, objcCallsTo(t, useCounter, readFn))
	boxBP := prog.Program.GetBluePrint("demo::Box")
	require.NotNil(t, boxBP)
	boxGet, ok := ssa.ToFunction(boxBP.GetNormalMethod("Get"))
	require.True(t, ok)
	require.True(t, boxGet.IsFinished())
	useBox := prog.Program.GetFunction("UseTemplateClass", "")
	require.NotNil(t, useBox)
	require.NotEmpty(t, objcCallsTo(t, useBox, boxGet))
	childBP := prog.Program.GetBluePrint("demo::ChildCounter")
	require.NotNil(t, childBP)
	baseValue, ok := ssa.ToFunction(childBP.GetNormalMethod("BaseValue"))
	require.True(t, ok)
	childValue, ok := ssa.ToFunction(childBP.GetNormalMethod("ChildValue"))
	require.True(t, ok)
	require.True(t, childValue.IsFinished())
	useInherited := prog.Program.GetFunction("UseInherited", "")
	require.NotNil(t, useInherited)
	require.NotEmpty(t, objcCallsTo(t, useInherited, baseValue))
	require.NotEmpty(t, objcCallsTo(t, useInherited, childValue))
	require.NotEmpty(t, objcCallsTo(t, childValue, baseValue), "unqualified base method call in subclass")
	ctorFn, ok := ssa.ToFunction(bp.Constructor)
	require.True(t, ok)
	require.True(t, ctorFn.IsFinished())
	point := prog.Program.GetBluePrint("demo::Point")
	require.NotNil(t, point)
	obj, _ := ssa.ToObjectType(point.Container().GetType())
	require.NotNil(t, obj)
	require.NotNil(t, point.GetNormalMember("x"))
	require.NotNil(t, point.GetNormalMember("y"))
	sumFn, ok := ssa.ToFunction(point.GetNormalMethod("Sum"))
	require.True(t, ok)
	require.True(t, sumFn.IsFinished())
	usePoint := prog.Program.GetFunction("UsePoint", "")
	require.NotNil(t, usePoint)
	require.NotEmpty(t, objcCallsTo(t, usePoint, sumFn))
}

func functionCallTargetNames(fn *ssa.Function) []string {
	var names []string
	if fn == nil {
		return names
	}
	for _, blockID := range fn.Blocks {
		block, ok := fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, instID := range block.Insts {
			inst, ok := fn.GetInstructionById(instID)
			if !ok {
				continue
			}
			call, ok := ssa.ToCall(inst)
			if !ok {
				continue
			}
			target, ok := fn.GetValueById(call.Method)
			if ok && target != nil {
				names = append(names, target.GetName())
			}
		}
	}
	return names
}

func TestObjCppLambdaNewDeleteAndCallLowering(t *testing.T) {
	src := `
namespace demo {
class Counter {
public:
    explicit Counter(int start) : value_(start) {}
    ~Counter() { value_ = 0; }
    int Next() { return ++value_; }
private:
    int value_;
};
}

int RunCpp(int input) {
    auto lambda = [](int a, int b) -> int { return a + b; };
    demo::Counter *counter = new demo::Counter(input);
    int value = lambda(input, counter->Next());
    delete counter;
    return value;
}
`
	progs := compileObjCProject(t, map[string]string{"lambda.mm": src})
	prog := progs[0]
	runFn := prog.Program.GetFunction("RunCpp", "")
	require.NotNil(t, runFn)
	require.True(t, runFn.IsFinished())
	require.NotEmpty(t, runFn.ChildFuncs, "lambda body must become a child function")
	bp := prog.Program.GetBluePrint("demo::Counter")
	require.NotNil(t, bp)
	require.NotNil(t, bp.GetNormalMethod("Next"))
	ctorFn, ok := ssa.ToFunction(bp.Constructor)
	require.True(t, ok)
	require.True(t, ctorFn.IsFinished())
	require.NotEmpty(t, objcCallsTo(t, runFn, ctorFn), "new demo::Counter must call its constructor")
	nextFn, ok := ssa.ToFunction(bp.GetNormalMethod("Next"))
	require.True(t, ok)
	require.NotEmpty(t, objcCallsTo(t, runFn, nextFn), "method call on new object must resolve")
	dtorFn, ok := ssa.ToFunction(bp.Destructor)
	require.True(t, ok)
	require.NotEmpty(t, objcCallsTo(t, runFn, dtorFn), "delete must call the class destructor")
	require.Contains(t, functionCallTargetNames(runFn), "free", "delete must emit a free call")
}

func TestObjCppHeaderFragmentIncludedInsideImplementation(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("FragmentHeader.h", `
- (int)fragmentValue { return VALUE; }
- (const char *)fragmentType { return @encode(__typeof__(VALUE)); }
- (NSString *)fragmentDescription:(id)locale { return [NSString stringWithFormat: FORMAT, VALUE]; }
`)
	vf.AddFile("fragment.mm", `
#define VALUE 9
#define FORMAT @"%i"
@interface FragmentHost : NSObject
@end
@implementation FragmentHost
#include "FragmentHeader.h"
@end
`)
	progs, err := ssaapi.ParseProjectWithFS(vf, ssaapi.WithLanguage(ssaconfig.OBJC), ssaapi.WithMemory())
	require.NoError(t, err)
	require.NotEmpty(t, progs)
	bp := progs[0].Program.GetBluePrint("FragmentHost")
	require.NotNil(t, bp)
	require.NotNil(t, bp.GetNormalMethod("fragmentValue"))
	require.NotNil(t, bp.GetNormalMethod("fragmentType"))
	require.NotNil(t, bp.GetNormalMethod("fragmentDescription:"))
	ssatest.CheckSyntaxFlowWithFS(t, vf, `fragmentValue(* as $arg)`, map[string][]string{}, true,
		ssaapi.WithLanguage(ssaconfig.OBJC), ssaapi.WithMemory())
}
