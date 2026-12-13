package tests

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestCSharpLogicalPatterns(t *testing.T) {
	CheckCSharpPrintlnValue(`
println(1 is 1 or 2 and 3);
println(1 is (1 or 2) and 3);
println(2 is >= 2 and < 5);
println(1 is not (1 or 2));
println(4 is not < 3);
println("b" is "a" or "b");
println(2 is 1 or 2 && false);
`, []string{"true", "false", "true", "false", "true", "true", "false"}, t)
}

func TestCSharpConstantPatternResults(t *testing.T) {
	code := CreateCSharpProgram(`
int a = 3;
int b = 9;
precedence((1 is 1 or 2 and 3) ? a : b);
grouped((1 is (1 or 2) and 3) ? a : b);
second(2 switch { 4 or 5 => a, 1 or 2 => b, _ => 42 });
rangeMatch(3 switch { >= 1 and < 6 => a, _ => b });
fallback(9 switch { 2 or 3 => a, _ => b });
guarded(2 switch { >= 0 when false => b, _ => a });
`)
	ssatest.CheckSyntaxFlow(t, code, `
precedence(* #-> * as $precedence)
grouped(* #-> * as $grouped)
second(* #-> * as $second)
rangeMatch(* #-> * as $range)
fallback(* #-> * as $fallback)
guarded(* #-> * as $guarded)
`, map[string][]string{
		"precedence": {"3"}, "grouped": {"9"}, "second": {"9"},
		"range": {"3"}, "fallback": {"9"}, "guarded": {"3"},
	}, ssaapi.WithLanguage(ssaconfig.CSHARP))
}
