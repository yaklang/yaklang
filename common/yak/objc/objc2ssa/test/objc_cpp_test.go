package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/objc/objc2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestObjCppProjectLowersObjectiveCInMixedTU(t *testing.T) {
	raw, err := codeFS.ReadFile("code/objc_cpp.mm")
	require.NoError(t, err)
	progs := compileObjCProject(t, map[string]string{"objc_cpp.mm": string(raw)})
	require.NotEmpty(t, progs)

	bp := progs[0].Program.GetBluePrint("CppWorker")
	require.NotNil(t, bp)
	runMethod, ok := ssa.ToFunction(bp.GetNormalMethod("run:"))
	require.True(t, ok, "run: must lower from Objective-C++ TU")
	workMethod, ok := ssa.ToFunction(bp.GetNormalMethod("work:"))
	require.True(t, ok, "work: must lower from Objective-C++ TU")
	require.NotEmpty(t, objcCallsTo(t, workMethod, runMethod), "[self run:] must resolve")
}

func TestObjCppHeaderCompatibilityPatterns(t *testing.T) {
	src := `namespace demo {
struct Table;
class Base {};

class Widget final : public Base {
 public:
  inline const Widget& name() const ABSL_ATTRIBUTE_LIFETIME_BOUND { return *this; }
  static bool Validate(std::string* s) { return s != nullptr; }
  inline PROTOBUF_ALWAYS_INLINE void SetName(std::string* value);
  friend struct ::demo::Table;

  struct Impl_ {
    inline explicit constexpr Impl_(int value) noexcept;
    PROTOBUF_TSAN_DECLARE_MEMBER
  };
  union { Impl_ impl_; };
};
}  // namespace demo

@interface HeaderWorker : NSObject
- (int)value;
@end

@implementation HeaderWorker
- (int)value { return demo::Widget::Validate(0) ? 1 : 0; }
@end
`
	ast, err := objc2ssa.Frontend(src)
	require.NoError(t, err)
	require.NotNil(t, ast)

	progs := compileObjCProject(t, map[string]string{"header_compat.mm": src})
	bp := progs[0].Program.GetBluePrint("HeaderWorker")
	require.NotNil(t, bp)
	_, ok := ssa.ToFunction(bp.GetNormalMethod("value"))
	require.True(t, ok, "Objective-C method must survive C++ header compatibility syntax")
}
