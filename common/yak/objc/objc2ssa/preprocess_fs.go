package objc2ssa

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
)

func (s *SSABuilder) newObjCPreprocessFS(underlying fi.FileSystem) fi.FileSystem {
	config := preprocess.DefaultConfig()
	// Objective-C headers carry @interface/@protocol and inline C helpers;
	// follow project imports/includes in source order so declarations are
	// visible to the translation unit that imports them.
	config.InlineProjectHeaders = true
	config.ResolveProjectAngleIncludes = true
	config.HeaderExtensions = []string{".h"}
	config.Defines = map[string]string{
		"__OBJC__":                "1",
		"NS_ASSUME_NONNULL_BEGIN": "1",
		"NS_ASSUME_NONNULL_END":   "1",
	}
	config.PredefinedMacros = objcPredefinedMacros
	for _, path := range config.ExternalIncludeDirs {
		root, err := preprocess.OpenExternalRoot(path)
		if err != nil {
			log.Warnf("c preprocess: skip external include root %q: %v", path, err)
			continue
		}
		config.ExternalIncludeFS = append(config.ExternalIncludeFS, &externalHeaderCache{
			FileSystem: root,
			files:      make(map[string]cachedHeader),
		})
	}
	config.ExternalIncludeDirs = []string{}
	project := preprocess.BuildProject(underlying, config)
	hookFS := filesys.NewHookFS(underlying)
	hookFS.AddReadHook(&filesys.ReadHook{
		Matcher: filesys.HookMatcherFunc(s.FilterFile),
		AfterRead: func(ctx *filesys.ReadHookContext, data []byte) ([]byte, error) {
			if s.headerUnits && strings.EqualFold(filepath.Ext(ctx.Name), ".h") {
				out, err := project.PreprocessHeaderUnitChecked(ctx.Name, string(data))
				return []byte(out), err
			}
			out, err := project.PreprocessTU(ctx.Name, string(data))
			if err != nil {
				return nil, err
			}
			return []byte(out), nil
		},
	})
	return hookFS
}

type cachedHeader struct {
	content []byte
	err     error
}

// Each translation unit applies its own macro state. Only cache the raw
// headers and failed lookups from the external includes shared by the project.
type externalHeaderCache struct {
	fi.FileSystem
	mu    sync.Mutex
	files map[string]cachedHeader
	bytes int
}

func (c *externalHeaderCache) ReadFile(name string) ([]byte, error) {
	key := filepath.ToSlash(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.files[key]; ok {
		return entry.content, entry.err
	}
	content, err := c.FileSystem.ReadFile(name)
	const maxEntries = 4096
	const maxBytes = 16 << 20
	if len(c.files) < maxEntries && len(content) <= maxBytes-c.bytes &&
		(err == nil || errors.Is(err, fs.ErrNotExist)) {
		c.files[key] = cachedHeader{content, err}
		c.bytes += len(content)
	}
	return content, err
}

var objcPredefinedMacros = []string{
	// Foundation/Apple macros are not present when system headers are
	// skipped. Expand them to declarations the C-family grammar accepts.
	"#define NS_ENUM(_type, _name) enum _name _name; enum _name",
	"#define NS_OPTIONS(_type, _name) enum _name _name; enum _name",
	"#define NS_CLOSED_ENUM(_type, _name) enum _name _name; enum _name",
	"#define NS_ERROR_ENUM(_domain, _name) enum _name _name; enum _name",
	"#define OBJC_ENUM(_type, _name) enum _name _name; enum _name",
	"#define CF_ENUM(_type, _name) enum _name _name; enum _name",
	"#define CF_OPTIONS(_type, _name) enum _name _name; enum _name",
	"#define CF_CLOSED_ENUM(_type, _name) enum _name _name; enum _name",
	"#define NS_TYPED_ENUM",
	"#define NS_TYPED_EXTENSIBLE_ENUM",
	"#define NS_STRING_ENUM",
	"#define NS_EXTENSIBLE_STRING_ENUM",
	"#define NS_ASSUME_NONNULL_BEGIN",
	"#define NS_ASSUME_NONNULL_END",
	"#define NS_ASSUME_NONNULL",
	"#define NS_DESIGNATED_INITIALIZER",
	"#define NS_UNAVAILABLE",
	"#define NS_REQUIRES_SUPER",
	"#define NS_REQUIRES_NIL_TERMINATION",
	"#define NS_RETURNS_NOT_RETAINED",
	"#define NS_RETURNS_RETAINED",
	"#define NS_RETURNS_INNER_POINTER",
	"#define NS_CONSUMED",
	"#define CF_CONSUMED",
	"#define NS_NOESCAPE",
	"#define NS_FORMAT_ARGUMENT(_n)",
	"#define NS_FORMAT_FUNCTION(_a, _b)",
	"#define NS_FORMAT_FUNCTION_START(_a, _b)",
	"#define NS_FORMAT_FUNCTION_END(_a, _b)",
	"#define NS_SWIFT_NAME(_name)",
	"#define NS_SWIFT_UNAVAILABLE(_msg)",
	"#define NS_SWIFT_UNAVAILABLE_FROM_ASYNC(_msg)",
	"#define NS_SWIFT_ASYNC(...)",
	"#define NS_SWIFT_ASYNC_NAME(_name)",
	"#define NS_SWIFT_DISABLE_ASYNC",
	"#define NS_SWIFT_NONISOLATED",
	"#define NS_SWIFT_NOTHROW",
	"#define NS_SWIFT_REFINED",
	"#define NS_SWIFT_SENDABLE",
	"#define NS_SWIFT_UI_ACTOR",
	"#define NS_SWIFT_MAIN_ACTOR",
	"#define NS_REFINED_FOR_SWIFT",
	"#define NS_AVAILABLE(_mac, _ios)",
	"#define NS_AVAILABLE_IOS(_v)",
	"#define NS_AVAILABLE_MAC(_v)",
	"#define NS_DEPRECATED(...)",
	"#define NS_DEPRECATED_IOS(...)",
	"#define NS_DEPRECATED_MAC(...)",
	"#define NS_CLASS_AVAILABLE(...)",
	"#define NS_CLASS_AVAILABLE_IOS(_v)",
	"#define NS_CLASS_DEPRECATED(...)",
	"#define NS_CLASS_DEPRECATED_IOS(...)",
	"#define NS_EXTENSION_UNAVAILABLE(...)",
	"#define NS_EXTENSION_UNAVAILABLE_IOS(_msg)",
	"#define NS_EXTENSION_UNAVAILABLE_MAC(_msg)",
	"#define NS_EXTENSION_UNAVAILABLE_WATCHOS(_msg)",
	"#define NS_EXTENSION_UNAVAILABLE_TVOS(_msg)",
	"#define NS_ENUM_AVAILABLE(...)",
	"#define NS_ENUM_DEPRECATED(...)",
	"#define API_AVAILABLE(...)",
	"#define API_UNAVAILABLE(...)",
	"#define API_DEPRECATED(...)",
	"#define API_DEPRECATED_WITH_REPLACEMENT(...)",
	"#define UNAVAILABLE_ATTRIBUTE __attribute__((unavailable))",
	"#define DEPRECATED_ATTRIBUTE __attribute__((deprecated))",
	"#define DEPRECATED_MSG_ATTRIBUTE(_msg) __attribute__((deprecated(_msg)))",
	"#define CF_RETURNS_RETAINED __attribute__((ns_returns_retained))",
	"#define CF_RETURNS_NOT_RETAINED __attribute__((ns_returns_not_retained))",
	"#define FOUNDATION_EXPORT extern",
	"#define FOUNDATION_EXTERN extern",
	"#define FOUNDATION_INLINE static inline",
	"#define FOUNDATION_STATIC_INLINE static inline",
	"#define NS_INLINE static inline",
	"#define NS_EXTERN extern",
	"#define NS_EXPORT extern",
	"#define OBJC_EXPORT extern",
	"#define OBJC_EXTERN extern",
	"#define UIKIT_EXTERN extern",
	"#define UIKIT_STATIC_INLINE static inline",
	"#define CF_EXPORT extern",
	"#define CF_EXTERN extern",
	"#define CF_INLINE static inline",
	"#define CG_EXTERN extern",
	"#define CG_INLINE static inline",
	"#define CA_EXTERN extern",
	"#define CA_INLINE static inline",
	"#define __BEGIN_DECLS",
	"#define __END_DECLS",
	"#define CF_EXTERN_C_BEGIN",
	"#define CF_EXTERN_C_END",
	"#define __unused",
	"#define GS_WINAPI",
	"#define DNSSD_API",
	"#define __auto_type auto",
	"#define __block",
	"#define __weak",
	"#define __strong",
	"#define __unsafe_unretained",
	"#define __autoreleasing",
	"#define __kindof",
	"#define __covariant",
	"#define __contravariant",
	"#define IBOutlet",
	"#define IBOutletCollection(...)",
	"#define IBAction void",
	"#define nullable",
	"#define nonnull",
	"#define _Nullable",
	"#define _Nonnull",
	"#define _Null_unspecified",
	"#define nullable_result",
	"#define _Nullable_result",
	"#define __nullable",
	"#define __nonnull",
	"#define __null_unspecified",
	"#define NS_NONATOMIC_IOSONLY nonatomic",
	"#define NS_NONATOMIC_MACONLY nonatomic",
	// CoreMedia macros used by capture/media projects when SDK headers are
	// unavailable. Parenthesized constants keep them valid in `if` conditions.
	"#define CMTIME_IS_INDEFINITE(time) (0)",
	"#define CMTIME_IS_VALID(time) (1)",
	"#define CMTIME_IS_INVALID(time) (0)",
	"#define CMTIME_IS_NUMERIC(time) (1)",
	// Common XCTest/Quick/Specta wrappers when test framework headers are absent.
	// They expand real Objective-C containers so test bodies stay in the AST.
	"#define SpecBegin(name) @interface name##Spec : NSObject @end @implementation name##Spec",
	"#define SpecEnd @end",
	"#define QuickSpecBegin(name) @interface name##Spec : NSObject @end @implementation name##Spec - (void)spec {",
	"#define QuickSpecEnd } @end",
	"#define QuickConfigurationBegin(name) @interface name : NSObject @end @implementation name",
	"#define QuickConfigurationEnd @end",
	// Standard compiler/limits macros allow project headers to pick the same
	// branches as a 64-bit Clang target without an installed SDK/limits.h.
	"#define __STDC__ 1",
	"#define __STDC_VERSION__ 201112L",
	"#define __LP64__ 1",
	"#define CHAR_BIT 8",
	"#define SCHAR_MIN (-128)",
	"#define SCHAR_MAX 127",
	"#define UCHAR_MAX 255",
	"#define CHAR_MIN SCHAR_MIN",
	"#define CHAR_MAX SCHAR_MAX",
	"#define SHRT_MIN (-32767 - 1)",
	"#define SHRT_MAX 32767",
	"#define USHRT_MAX 65535",
	"#define INT_MIN (-2147483647 - 1)",
	"#define INT_MAX 2147483647",
	"#define UINT_MAX 4294967295U",
	"#define LONG_MIN (-9223372036854775807L - 1)",
	"#define LONG_MAX 9223372036854775807L",
	"#define ULONG_MAX 18446744073709551615UL",
	"#define LLONG_MIN (-9223372036854775807LL - 1)",
	"#define LLONG_MAX 9223372036854775807LL",
	"#define ULLONG_MAX 18446744073709551615ULL",
	"#define SIZE_MAX 18446744073709551615UL",
	"#define PTRDIFF_MAX 9223372036854775807L",
	"#define FLT_MIN 1.17549435e-38",
	"#define FLT_MAX 3.40282347e+38",
	"#define FLT_EPSILON 1.19209290e-07",
	"#define DBL_MIN 2.2250738585072014e-308",
	"#define DBL_MAX 1.7976931348623157e+308",
	"#define DBL_EPSILON 2.2204460492503131e-16",
	"#define INT8_MIN (-128)",
	"#define INT8_MAX 127",
	"#define UINT8_MAX 255",
	"#define INT16_MIN (-32767 - 1)",
	"#define INT16_MAX 32767",
	"#define UINT16_MAX 65535",
	"#define INT32_MIN (-2147483647 - 1)",
	"#define INT32_MAX 2147483647",
	"#define UINT32_MAX 4294967295U",
	"#define INT64_MIN (-9223372036854775807LL - 1)",
	"#define INT64_MAX 9223372036854775807LL",
	"#define UINT64_MAX 18446744073709551615ULL",
	// GNUstep ObjectTesting.h is generated/installed out of tree. These
	// wrappers drop harness-only assertions and retain ordinary test bodies
	// when a test file is parsed without that generated header.
	"#define PASS(...) ;",
	"#define PASS_RUNS(...) ;",
	"#define PASS_EXCEPTION(...) ;",
	"#define PASS_EQUAL(...) ;",
	"#define START_SET(...)",
	"#define END_SET(...)",
	"#define TEST_FOR_CLASS(...)",
	"#define SKIP(...) ;",
	"#define NS_DURING",
	"#define NS_HANDLER",
	"#define NS_ENDHANDLER",
	"#define AUTORELEASE(x) (x)",
	"#define RETAIN(x) (x)",
	"#define RELEASE(x) ((void)(x))",
	"#define DESTROY(x) ((void)(x))",
	"#define ASSIGN(x, y) ((x) = (y))",
	"#define CREATE_AUTORELEASE_POOL(x)",
	"#define EPSILON 0.0001",
}
