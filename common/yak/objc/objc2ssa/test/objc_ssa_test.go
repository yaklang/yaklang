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

func TestObjCCheckPrintlnBasicsAndFunctions(t *testing.T) {
	ssatest.CheckPrintlnValue(`
int Add(int a, int b) {
    return a + b;
}
void Run(void) {
    int a = 1;
    int b = 2;
    println(a + b);
    int c = Add(2, 3);
    println(c);
    NSString *title = @"hello";
    println(title);
}
`, []string{"3", "Function-Add(2,3)", `"hello"`}, t, ssaapi.WithLanguage(ssaconfig.OBJC))
}

func TestObjCCheckPrintlnControlFlow(t *testing.T) {
	t.Run("branch phi", func(t *testing.T) {
		ssatest.CheckPrintlnValue(`
void PrintBranch(int value) {
    int result = 0;
    if (value > 0) {
        result = 1;
    } else {
        result = -1;
    }
    println(result);
}
`, []string{"phi(result)[1,-1]"}, t, ssaapi.WithLanguage(ssaconfig.OBJC))
	})
	t.Run("loop phi", func(t *testing.T) {
		ssatest.CheckPrintlnValue(`
void PrintLoop(void) {
    int total = 0;
    for (int i = 0; i < 3; i++) {
        total += i;
    }
    println(total);
}
`, []string{"phi(total)[0,add(total, phi(i)[0,add(i, 1)])]"}, t, ssaapi.WithLanguage(ssaconfig.OBJC))
	})
}

func TestObjCCheckPrintlnMessageSend(t *testing.T) {
	ssatest.CheckPrintlnValue(`
@interface Greeter : NSObject
- (NSString *)greeting;
@end

@implementation Greeter
- (NSString *)greeting {
    return @"hello";
}
@end

void Run(Greeter *greeter) {
    NSString *title = [greeter greeting];
    println(title);
}
`, []string{`Function-greeting(Parameter-greeter)`}, t, ssaapi.WithLanguage(ssaconfig.OBJC))
}

func TestObjCSyntaxFlowParameterToCallArgument(t *testing.T) {
	ssatest.CheckSyntaxFlow(t, `
#import <Foundation/Foundation.h>

@interface Transformer : NSObject
- (NSString *)transform:(NSString *)input;
@end

@implementation Transformer
- (NSString *)transform:(NSString *)input {
    return input;
}
@end

void Run(Transformer *transformer, NSString *secret) {
    NSString *value = @"masked";
    [transformer transform:secret];
    [transformer transform:value];
}
`, `*transform*(* as $arg)
$arg #-> as $def
`, map[string][]string{
		"def": {`"masked"`, "Parameter-secret", "Parameter-transformer"},
	}, ssaapi.WithLanguage(ssaconfig.OBJC))
}

func TestObjCSyntaxFlowMultiFileImportAndReturn(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("Transformer.h", `
#import <Foundation/Foundation.h>
@interface Transformer : NSObject
- (NSString *)transform:(NSString *)input;
@end
`)
	vf.AddFile("Transformer.m", `
#import "Transformer.h"
@implementation Transformer
- (NSString *)transform:(NSString *)input {
    return input;
}
@end
`)
	vf.AddFile("main.m", `
#import "Transformer.h"
void Run(Transformer *transformer) {
    NSString *source = @"hello";
    NSString *result = [transformer transform:source];
    println(result);
}
`)
	ssatest.CheckSyntaxFlowWithFS(t, vf, `*transform*(* as $arg)
$arg #-> as $def
`, map[string][]string{
		"def": {`"hello"`},
	}, true, ssaapi.WithLanguage(ssaconfig.OBJC))
}

func TestObjCModernSyntaxLowering(t *testing.T) {
	progs := compileObjCProject(t, map[string]string{
		"main.m": `
@import Foundation;
#import <Foundation/Foundation.h>

@interface Box<ObjectType> : NSObject
@property (nonatomic, copy, nullable) ObjectType value;
- (NSArray<ObjectType> *)items;
@end

@implementation Box
@synthesize value = _value;
- (NSArray<ObjectType> *)items {
    NSMutableArray<ObjectType> *array = [NSMutableArray<ObjectType> array];
    for (ObjectType item in @[self.value]) {
        [array addObject:item];
    }
    return array;
}
@end

typedef enum : NSUInteger {
    BoxStateIdle = 0,
    BoxStateBusy = 1,
} BoxState;

void Visit(Box<NSString *> *box, NSArray<NSString *> *values) {
    NSString *fallback = @"fallback";
    NSString *selected = box.value ?: fallback;
    for (NSString *item in values) {
        if (@available(iOS 13.0, *)) {
            [box setValue:item];
        }
    }
    [box setValue:selected];
}
`,
	})
	prog := progs[0]
	bp := prog.Program.GetBluePrint("Box")
	require.NotNil(t, bp)
	require.NotNil(t, bp.GetNormalMember("value"))
	require.NotNil(t, bp.GetNormalMethod("items"))
	require.NotNil(t, bp.GetNormalMethod("setValue:"))
	require.NotNil(t, bp.GetNormalMethod("value"))
	items, ok := ssa.ToFunction(bp.GetNormalMethod("items"))
	require.True(t, ok)
	require.NotEmpty(t, items)
	visit := findObjCFunction(t, prog, "Visit")
	setValue, ok := ssa.ToFunction(bp.GetNormalMethod("setValue:"))
	require.True(t, ok)
	require.NotEmpty(t, objcCallsTo(t, visit, setValue))
	var hasNext bool
	for _, blockID := range visit.Blocks {
		block, ok := visit.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, instID := range block.Insts {
			inst, ok := visit.GetInstructionById(instID)
			if !ok {
				continue
			}
			if _, ok := inst.(*ssa.Next); ok {
				hasNext = true
			}
		}
	}
	require.True(t, hasNext, "fast enumeration must lower to Next")
}

func TestObjCHeaderOnlyProject(t *testing.T) {
	progs := compileObjCProject(t, map[string]string{
		"Declaration.h": `
#import <Foundation/Foundation.h>
@interface HeaderOnly : NSObject
@property (nonatomic) NSInteger value;
- (void)reset;
@end
`,
	})
	require.NotNil(t, progs[0].Program.GetBluePrint("HeaderOnly"))
}

func TestObjCAttributesBeforeTopLevelDeclarations(t *testing.T) {
	progs := compileObjCProject(t, map[string]string{
		"attributes.m": `
__attribute__((deprecated("old")))
@protocol LegacyProtocol <NSObject>
- (void)legacy;
@end

__attribute__((deprecated("old")))
@class LegacyClass;

__attribute__((deprecated("old")))
@interface LegacyClass : NSObject <LegacyProtocol>
@property (nonatomic, , readonly) NSString *note;
@end

__attribute__((deprecated("old")))
@implementation LegacyClass
- (void)legacy {
}
@end
`,
	})
	bp := progs[0].Program.GetBluePrint("LegacyClass")
	require.NotNil(t, bp)
	require.NotNil(t, bp.GetNormalMethod("legacy"))
	require.NotNil(t, bp.GetNormalMember("note"))
}

func TestObjCAdditionalCompatibilitySyntax(t *testing.T) {
	progs := compileObjCProject(t, map[string]string{
		"compat.m": `
@import Foundation;
@import Foundation.NSObject;

@interface BaseCompat : NSObject
@end

@implementation BaseCompat
@end

@protocol CompatProtocol <NSObject>
- (void)legacy;
@end

@interface DerivedCompat : BaseCompat <CompatProtocol>
@end

@implementation DerivedCompat : BaseCompat
- (void)legacy {
    NSString *format = @"value: %" PRIuPTR;
    id boxed = @-20;
    (void)format;
    (void)boxed;
}
@end

void CompatCalls(id proxy, id target) {
    [proxy manyArgs:1 :2 :3];
}

NSString *const kDollarToken = $BUILD_VALUE;

typedef struct _CompatDefsStruct {
    @defs(DerivedCompat)
} CompatDefsStruct_t;

void CompatForIn(id items) {
    void (^handler)(id) = ^(id value) {
        (void)value;
    };
    for (id entry in items) {
        handler(entry);
    }
    for (id __unused child in items) {
        handler(child);
    }
    for (void (^step)(id) in @[handler]) {
        step(items);
    }
    NSString *message = [NSString stringWithFormat:@"message 0x%" PRIxPTR
        @" (tail)"];
    (void)message;
    switch ((int)items) {
    case '0' ... '9':
        break;
    default:
        break;
    }
}

QuickSpecBegin(CompatQuickSpec)
describe(@"compat", ^{
    it(@"runs", ^{
        expect(@-20).to(equal(@-20));
    });
});
QuickSpecEnd

SpecBegin(CompatSpecta)
{
    id value;
}
- (void)setUp {
    value = [value new];
}
SpecEnd
`,
	})
	bp := progs[0].Program.GetBluePrint("DerivedCompat")
	require.NotNil(t, bp)
	require.NotNil(t, bp.GetNormalMethod("legacy"))
	require.NotNil(t, progs[0].Program.GetBluePrint("CompatQuickSpecSpec"))
	require.NotNil(t, progs[0].Program.GetBluePrint("CompatSpectaSpec"))
}

func TestObjCSyntaxFlowMethodReturnToNextCall(t *testing.T) {
	ssatest.CheckSyntaxFlow(t, `
#import <Foundation/Foundation.h>

@interface Transformer : NSObject
- (NSString *)transform:(NSString *)input;
- (void)consume:(NSString *)output;
@end

@implementation Transformer
- (NSString *)transform:(NSString *)input {
    return input;
}
- (void)consume:(NSString *)output {
}
@end

void Run(Transformer *transformer, NSString *source) {
    NSString *output = [transformer transform:source];
    [transformer consume:output];
}
`, `*consume*(* as $arg)
$arg #-> as $def
`, map[string][]string{
		"def": {"Parameter-source", "Parameter-transformer"},
	}, ssaapi.WithLanguage(ssaconfig.OBJC))
}
