package yak2ssa

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// The yaklang runtime exposes a flat namespace of builtin functions
// (print, len, die, make, ...) on top of the language syntax. Compiling a
// standalone .yak file with yak2ssa has no runtime attached, so without these
// symbols every call to a builtin is reported as "Value undefined:<name>".
//
// This table is the single source of truth for that namespace on the compile
// side. It intentionally contains functions only: yaklang modules (str, codec,
// poc, ...) are not injected here, so compiling a .yak file never pulls the
// whole standard library into the program.
//
// The table cannot reuse the real implementations in
// common/yak/yaklang/lib/builtin: that package depends on
// common/yak/yaklang, which depends on yaklib -> ssaapi -> yak2ssa, so the
// import would be a cycle. SSA only needs the Go signature of each symbol to
// build its extern function; the bodies below are never executed. Signatures
// therefore mirror the runtime ones, and only primitive Go types are used so
// no foreign package type leaks into the compiled program.
var builtinSymbols = map[string]any{
	// print family
	"print":        func(a ...any) (int, error) { return 0, nil },
	"println":      func(a ...any) (int, error) { return 0, nil },
	"printf":       func(format string, a ...any) (int, error) { return 0, nil },
	"sprint":       func(a ...any) string { return "" },
	"sprintln":     func(a ...any) string { return "" },
	"sprintf":      func(format string, a ...any) string { return "" },
	"fprint":       func(w any, a ...any) (int, error) { return 0, nil },
	"fprintln":     func(w any, a ...any) (int, error) { return 0, nil },
	"fprintf":      func(w any, format string, a ...any) (int, error) { return 0, nil },
	"yakit_output": func(items ...any) {},
	"yakit_save":   func(items ...any) {},
	"yakit_status": func(items ...any) {},

	// container / slice builtins
	"append":    func(a any, vals ...any) any { return nil },
	"copy":      func(dst, src any) int { return 0 },
	"delete":    func(m, key any) {},
	"get":       func(m, key any, defaults ...any) any { return nil },
	"len":       func(a any) int { return 0 },
	"cap":       func(a any) int { return 0 },
	"set":       func(m any, args ...any) {},
	"close":     func(v any) {},
	"make":      func(typ any, args ...int) any { return nil },
	"mkmap":     func(typ any, n ...int) any { return nil },
	"mkslice":   func(typ any, args ...any) any { return nil },
	"mapFrom":   func(args ...any) any { return nil },
	"mapOf":     func(key, val any) any { return nil },
	"slice":     func(typ any, args ...int) any { return nil },
	"sliceFrom": func(args ...any) any { return nil },
	"sliceOf":   func(typ any) any { return nil },
	"sub":       func(a, i, j any) any { return nil },
	"error":     func(i any) error { return nil },
	"max":       func(args ...any) any { return nil },
	"min":       func(args ...any) any { return nil },

	// control / error handling
	"panic":  func(v any) {},
	"panicf": func(format string, args ...any) {},
	"die":    func(err any) {},
	"fail":   func(msg ...any) {},
	"retry":  func(i int, handler func() bool) {},

	// assertions
	"assert":      func(b bool, reason ...any) {},
	"assertTrue":  func(b bool, reason ...any) {},
	"assertf":     func(b bool, f string, items ...any) {},
	"assertEmpty": func(i any) {},
	"isEmpty":     func(i any) bool { return false },

	// conversions
	"atoi":         func(s string) int { return 0 },
	"parseInt":     func(s string, bases ...int) int { return 0 },
	"parseFloat":   func(s string) float64 { return 0 },
	"parseBool":    func(i any) bool { return false },
	"parseBoolean": func(i any) bool { return false },
	"parseStr":     func(i any) string { return "" },
	"parseString":  func(i any) string { return "" },
	"parseTime":    func(layout, value string) (any, error) { return nil, nil },
	"chr":          func(i any) string { return "" },
	"ord":          func(i any) int { return 0 },
	"type":         func(i any) any { return nil },
	"typeof":       func(i any) any { return nil },
	"callable":     func(i any) bool { return false },

	// output / inspection helpers
	"dump":    func(i ...any) {},
	"sdump":   func(i ...any) string { return "" },
	"desc":    func(i any) {},
	"descStr": func(i any) string { return "" },
	"input":   func(prompt string) string { return "" },
	"sleep":   func(i float64) {},
	"wait":    func(i any) {},
	"tick1s":  func(f func() bool) {},

	// time / random
	"timestamp":           func() int { return 0 },
	"nanotimestamp":       func() int { return 0 },
	"datetime":            func() string { return "" },
	"date":                func() string { return "" },
	"now":                 func() any { return nil },
	"timestampToDatetime": func(t int) string { return "" },
	"timestampToTime":     func(t int) any { return nil },
	"datetimeToTimestamp": func(s string) (int, error) { return 0, nil },
	"randn":               func(min, max int) int { return 0 },
	"randstr":             func(length int) string { return "" },
	"uuid":                func() string { return "" },

	// logging
	"loglevel":   func(level string) {},
	"logquiet":   func() {},
	"logdiscard": func() {},
	"logrecover": func() {},

	// engine-bound helpers (also registered by the yak runtime)
	"eval":                   func(code string) {},
	"yakfmt":                 func(code string) string { return "" },
	"yakfmtWithError":        func(code string) (string, error) { return "", nil },
	"getScopeInspects":       func() ([]any, error) { return nil, nil },
	"getFromScope":           func(v string, vals ...any) any { return nil },
	"waitAllAsyncCallFinish": func() {},
	"import":                 func(file, exportsName string) (any, error) { return nil, nil },
}

// BuiltinSymbols returns a copy of the yaklang builtin function table used for
// SSA compilation. The copy belongs to the caller; overriding one entry does
// not change the table other compilations use.
func BuiltinSymbols() map[string]any {
	ret := make(map[string]any, len(builtinSymbols))
	for name, value := range builtinSymbols {
		ret[name] = value
	}
	return ret
}

// InjectBuiltinSymbols merges the builtin function symbols into the program
// being compiled. Symbols already configured by the caller (for example an
// explicit ssa.withExternValue option, or the static analyzer's plugin symbol
// table) are kept as-is, so this only fills the gaps.
func InjectBuiltinSymbols(b *ssa.FunctionBuilder) {
	if b == nil {
		return
	}
	prog := b.GetProgram()
	if prog == nil {
		return
	}
	if prog.ExternInstance == nil {
		prog.ExternInstance = make(map[string]any, len(builtinSymbols))
	}
	for name, value := range builtinSymbols {
		if _, ok := prog.ExternInstance[name]; ok {
			continue
		}
		prog.ExternInstance[name] = value
	}
}
