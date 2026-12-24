package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/objc/objc2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestAfter7ObjCRegressionsStayParseableAndLower(t *testing.T) {
	src := `_Pragma("GCC diagnostic push")
GS_WINAPI int after7_helper(void);

@interface After7Worker : NSObject
- (int)run;
@end

@implementation After7Worker
- (int)run {
  NSMutableDictionary<NSString *, NSData *> *dict = [[NSMutableDictionary<NSString *, NSData *> alloc] init];
  Class serializer = [AFHTTPResponseSerializer <AFURLResponseSerialization> class];
  __auto_type indirect = dict;
  id pi = @M_PI;
  SEL sel = @selector((count));
  id path = @GNUSTEP_TARGET_USER_DIR_APPS;
  id copied = [(id)(dict) copy];
  BOOL ok = NO;
  NS_DURING
    ok = (indirect != nil && serializer != nil && pi != nil && sel != NULL && path != nil && copied != nil);
  NS_HANDLER
    ok = NO;
  NS_ENDHANDLER
  return ok ? 1 : 0;
}
@end
`
	ast, err := objc2ssa.Frontend(src)
	require.NoError(t, err)
	require.NotNil(t, ast)

	progs := compileObjCProject(t, map[string]string{"after7_regression.m": src})
	bp := progs[0].Program.GetBluePrint("After7Worker")
	require.NotNil(t, bp)
	_, ok := ssa.ToFunction(bp.GetNormalMethod("run"))
	require.True(t, ok, "Objective-C method must lower after the regression fixes")
}

func TestAfter7ObjCppRegressionsStayParseableAndLower(t *testing.T) {
	src := `namespace after7 {
template <typename T>
struct is_objc_pointer : std::false_type {};

enum class Mode { kFirst, kSecond };

struct Node {
  Node* next = nullptr;
};

void Walk(Node* node) {
  for (; node; node = node->next) {}
}

class Base {
 public:
  void Run();
};

class Derived : public Base {
 public:
  using Base::Run;
  explicit operator bool() const { return true; }
};

class RE2Arg {
 public:
  template <typename T>
  using CanParseFrom = typename std::enable_if<
      std::is_member_function_pointer<
          decltype(static_cast<bool (T::*)(const char*, size_t)>(&T::ParseFrom))>::value,
      int>::type;
};

void StaticChecks() {
  static_assert(is_objc_pointer<NSObject*>{}, "NSObject");
}
}  // namespace after7

@interface After7CppWorker : NSObject
- (int)run;
@end

@implementation After7CppWorker
- (int)run {
  DatabaseId database_id(MakeString(projectID), MakeString([After7CppWorker class]));
  return database_id ? 1 : 0;
}
@end
`
	ast, err := objc2ssa.Frontend(src)
	require.NoError(t, err)
	require.NotNil(t, ast)

	progs := compileObjCProject(t, map[string]string{"after7_regression.mm": src})
	bp := progs[0].Program.GetBluePrint("After7CppWorker")
	require.NotNil(t, bp)
	_, ok := ssa.ToFunction(bp.GetNormalMethod("run"))
	require.True(t, ok, "Objective-C++ method must lower after header compatibility fixes")
}
