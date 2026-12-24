package test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

// TestAllObjCFixturesLowerToSSA compiles every syntax fixture through the SSA
// pipeline, guarding lowering and preprocessor integration.
func TestAllObjCFixturesLowerToSSA(t *testing.T) {
	entries, err := codeFS.ReadDir("code")
	require.NoError(t, err)
	count := 0
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if entry.IsDir() || (ext != ".m" && ext != ".mm") {
			continue
		}
		count++
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			raw, err := codeFS.ReadFile("code/" + name)
			require.NoError(t, err)
			vf := filesys.NewVirtualFs()
			vf.AddFile(name, string(raw))
			progs, err := ssaapi.ParseProjectWithFS(
				vf,
				ssaapi.WithLanguage(ssaconfig.OBJC),
				ssaapi.WithMemory(),
			)
			require.NoError(t, err)
			require.NotEmpty(t, progs)
		})
	}
	require.Positive(t, count, "no Objective-C fixtures found")
}

func findObjCFunction(t *testing.T, prog *ssaapi.Program, name string) *ssa.Function {
	t.Helper()
	fn := prog.Program.GetFunction(name, "")
	require.NotNilf(t, fn, "function %q was not lowered", name)
	return fn
}

func objcCallsTo(t *testing.T, caller, callee *ssa.Function) []*ssa.Call {
	t.Helper()
	var calls []*ssa.Call
	for _, blockID := range caller.Blocks {
		block, ok := caller.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, instID := range block.Insts {
			inst, ok := caller.GetInstructionById(instID)
			if !ok {
				continue
			}
			call, ok := ssa.ToCall(inst)
			if !ok {
				continue
			}
			target, ok := caller.GetValueById(call.Method)
			if !ok || target == nil {
				continue
			}
			if target.GetId() == callee.GetId() {
				calls = append(calls, call)
			}
		}
	}
	return calls
}

func TestObjCClassMessageAndProperties(t *testing.T) {
	progs := compileObjCProject(t, map[string]string{
		"visit.m": `
#import <Foundation/Foundation.h>

@interface BaseObject : NSObject
- (id)init;
@end

@implementation BaseObject
- (id)init { return self; }
@end

@interface VisitLog : BaseObject
@property (nonatomic, copy) NSString *title;
@property (nonatomic, readonly) NSInteger visits;
+ (instancetype)alloc;
+ (VisitLog *)logWithTitle:(NSString *)title;
- (id)initWithTitle:(NSString *)title;
- (NSInteger)recordVisit;
@end

@implementation VisitLog {
    NSInteger _visits;
}
@synthesize title = _title;

+ (VisitLog *)logWithTitle:(NSString *)title {
    VisitLog *log = [[self alloc] initWithTitle:title];
    return log;
}

- (id)initWithTitle:(NSString *)title {
    self = [super init];
    if (self) {
        self.title = title;
        _visits = 0;
    }
    return self;
}

- (NSInteger)recordVisit {
    _visits++;
    return _visits;
}
@end

int Drive(VisitLog *log) {
    [log recordVisit];
    [log setTitle:@"hello"];
    log.title = @"world";
    NSString *dot = log.title;
    NSString *t = [log title];
    VisitLog *other = [VisitLog logWithTitle:t];
    NSInteger n = [other recordVisit];
    return n;
}
`,
	})
	prog := progs[0]
	bp := prog.Program.GetBluePrint("VisitLog")
	require.NotNil(t, bp)
	require.NotNil(t, bp.GetNormalMember("title"), "property member")
	require.NotNil(t, bp.GetNormalMember("_title"), "synthesized ivar")
	require.NotNil(t, bp.GetNormalMethod("initWithTitle:"))
	require.NotNil(t, bp.GetNormalMethod("recordVisit"))
	require.NotNil(t, bp.GetStaticMethod("logWithTitle:"))
	getter := bp.GetNormalMethod("title")
	require.NotNil(t, getter, "property getter prototype")
	require.NotNil(t, bp.GetNormalMethod("setTitle:"), "property setter prototype")

	drive := findObjCFunction(t, prog, "Drive")
	for _, selector := range []string{"recordVisit", "setTitle:", "title"} {
		method, ok := ssa.ToFunction(bp.GetNormalMethod(selector))
		require.Truef(t, ok, "missing instance method %s", selector)
		require.NotEmptyf(t, objcCallsTo(t, drive, method), "Drive must call %s", selector)
	}
	logWithTitle, ok := ssa.ToFunction(bp.GetStaticMethod("logWithTitle:"))
	require.True(t, ok)
	require.NotEmpty(t, objcCallsTo(t, drive, logWithTitle), "Drive must call class method")

	logFn := findObjCFunction(t, prog, "VisitLog::+logWithTitle:")
	alloc, ok := ssa.ToFunction(bp.GetStaticMethod("alloc"))
	require.True(t, ok)
	require.NotEmpty(t, objcCallsTo(t, logFn, alloc), "[self alloc] resolves to class method")
	initFn, ok := ssa.ToFunction(bp.GetNormalMethod("initWithTitle:"))
	require.True(t, ok)
	require.NotEmpty(t, objcCallsTo(t, logFn, initFn), "[[self alloc] initWithTitle:] resolves to instance method")

	initBody := findObjCFunction(t, prog, "VisitLog::initWithTitle:")
	base := prog.Program.GetBluePrint("BaseObject")
	require.NotNil(t, base)
	baseInit, ok := ssa.ToFunction(base.GetNormalMethod("init"))
	require.True(t, ok)
	require.NotEmpty(t, objcCallsTo(t, initBody, baseInit), "[super init] resolves to superclass method")
}

func TestObjCBlocksLiteralsAndExceptionSyntax(t *testing.T) {
	progs := compileObjCProject(t, map[string]string{
		"blocks.m": `
#import <Foundation/Foundation.h>

typedef void (^VisitHandler)(NSInteger value);

@interface Collector : NSObject
- (void)addValue:(NSInteger)value;
@end

@implementation Collector
- (void)addValue:(NSInteger)value {
}
@end

void RunVisitor(Collector *collector) {
    VisitHandler handler = ^(NSInteger value) {
        [collector addValue:value];
    };
    handler(3);
    NSArray *items = @[@1, @2];
    NSDictionary *map = @{@"one": @1};
    SEL sel = @selector(addValue:);
    const char *enc = @encode(NSInteger);
    BOOL ok = @YES;
    NSNumber *boxed = @(ok);
    @try {
        [collector addValue:1];
    } @catch (NSException *e) {
        [collector addValue:2];
    } @finally {
        [collector addValue:3];
    }
    @synchronized(collector) {
        [collector addValue:4];
    }
    @autoreleasepool {
        [collector addValue:5];
    }
}
`,
	})
	prog := progs[0]
	bp := prog.Program.GetBluePrint("Collector")
	require.NotNil(t, bp)
	addValue, ok := ssa.ToFunction(bp.GetNormalMethod("addValue:"))
	require.True(t, ok)
	fn := findObjCFunction(t, prog, "RunVisitor")
	require.NotEmpty(t, objcCallsTo(t, fn, addValue), "message sends in blocks/try/sync resolve")
	require.NotEmpty(t, fn.ChildFuncs, "block literal must lower to an anonymous child function")
	childVal, ok := fn.GetValueById(fn.ChildFuncs[0])
	require.True(t, ok, "child block function not found")
	blockFn, ok := ssa.ToFunction(childVal)
	require.True(t, ok, "child value is not a function")
	require.NotEmpty(t, objcCallsTo(t, blockFn, addValue), "block body message send resolves")
}

func TestObjCHeaderImportAndMacroProject(t *testing.T) {
	progs := compileObjCProject(t, map[string]string{
		"Counter.h": `
#import <Foundation/Foundation.h>
NS_ASSUME_NONNULL_BEGIN
typedef NS_ENUM(NSInteger, CounterState) {
    CounterStateIdle = 0,
    CounterStateBusy = 1
};
@interface Counter : NSObject
@property (nonatomic) NSInteger count;
- (void)increment;
@end
NS_ASSUME_NONNULL_END
`,
		"Counter.m": `
#import "Counter.h"
@implementation Counter
- (void)increment {
    self.count = self.count + 1;
}
@end
int RunCounter(Counter *counter) {
    [counter increment];
    return counter.count;
}
`,
	})
	prog := progs[0]
	bp := prog.Program.GetBluePrint("Counter")
	require.NotNil(t, bp, "imported interface must create blueprint")
	require.NotNil(t, bp.GetNormalMethod("increment"))
	require.NotNil(t, bp.GetNormalMember("count"))
	increment, ok := ssa.ToFunction(bp.GetNormalMethod("increment"))
	require.True(t, ok)
	run := findObjCFunction(t, prog, "RunCounter")
	require.NotEmpty(t, objcCallsTo(t, run, increment))
}

func TestObjCSyntaxFlowMessageArgumentDataflow(t *testing.T) {
	code := `
#import <Foundation/Foundation.h>

@interface Sink : NSObject
- (void)setTitle:(NSString *)title;
@end

@implementation Sink
- (void)setTitle:(NSString *)title {
}
@end

void RunSink(Sink *sink) {
    NSString *title = @"hello";
    [sink setTitle:title];
}
`
	vf := filesys.NewVirtualFs()
	vf.AddFile("main.m", code)
	ssatest.CheckSyntaxFlowWithFS(t, vf, `*setTitle*(* as $arg)
$arg #-> as $def
`, map[string][]string{
		"def": {`"hello"`},
	}, true, ssaapi.WithLanguage(ssaconfig.OBJC))
}
