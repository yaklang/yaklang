package python2ssa_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func checkObserved(t *testing.T, source, query string, want ...string) {
	t.Helper()
	program, err := ssaapi.Parse(source, ssaapi.WithLanguage(ssaconfig.PYTHON), ssaapi.WithMemory())
	require.NoError(t, err)
	result, err := program.SyntaxFlowWithError(query)
	require.NoError(t, err)
	var got []string
	for _, v := range result.GetValues("value") {
		got = append(got, v.String())
	}
	require.ElementsMatch(t, want, got)
}

func TestPythonCollectionAndStringFlow(t *testing.T) {
	for _, tc := range []struct{ name, code, want string }{
		{"f-string", `name = "page"
observe(f"{{{name.upper_name if False else name}}} {3}")`, `"{page} 3"`},
		{"format", `observe("{second}/{0}".format("a", second="b", ignored="c"))`, `"b/a"`},
		{"percent", `observe("%s %% %s" % ("a", 3))`, `"a % 3"`},
		{"unicode slice", `observe("a\u03a9bc"[::-2])`, `"cΩ"`},
		{"join replace", `observe("/".join(["a", "bb"]).replace("b","c",1))`, `"a/cb"`},
		{"list alias", `items = []
alias = items
items.append("old")
alias.append("keep")
items.pop(0)
observe(alias[0])`, `"keep"`},
		{"negative list overwrite", `values = ["old"]
values.append("wrong")
values[-1] = "right"
observe(values[1])`, `"right"`},
		{"dict overwrite", `d = {"keep":"old", "other":"wrong"}
d["keep"] = "new"
observe(d.get("keep","fallback"))`, `"new"`},
		{"match branch", `match "abc"[1]:
    case "x" | "y":
        v = "wrong"
    case "b":
        v = "right"
observe(v)`, `"right"`},
		{"boolean branch", `observe("yes" if isinstance(5,int) and "x" not in "abc" else "no")`, `"yes"`},
	} {
		t.Run(tc.name, func(t *testing.T) { checkObserved(t, tc.code, "observe(* as $value)", tc.want) })
	}
}

func TestPythonStringZeroShortCircuit(t *testing.T) {
	program, err := ssaapi.Parse(`def test():
    data = source()
    text = "0" or dead(data)
    operand(text)
    branch("live" if text and not "" else dead(data))
`, ssaapi.WithLanguage(ssaconfig.PYTHON), ssaapi.WithMemory())
	require.NoError(t, err)
	result, err := program.SyntaxFlowWithError(`
dead() as $dead
operand(* as $operand)
branch(* as $branch)
`)
	require.NoError(t, err)
	require.Empty(t, result.GetValues("dead"), "neither the right operand of or nor the else arm is evaluated")
	for symbol, want := range map[string]string{"operand": "0", "branch": "live"} {
		values := result.GetValues(symbol)
		require.Len(t, values, 1, symbol)
		require.Equal(t, want, values[0].GetConstValue(), symbol)
	}
}

func TestPythonUnmodeledMutationsInvalidateListFacts(t *testing.T) {
	for _, tc := range []struct {
		name, mutation string
	}{
		{"extend", "xs.extend([src])"},
		{"insert", "alias.insert(0, src)"},
		{"clear", "xs.clear()"},
		{"remove", `xs.remove("safe")`},
		{"reverse", "xs.reverse()"},
		{"sort", "xs.sort()"},
		{"slice setitem", "xs.__setitem__(slice(None), [src])"},
		{"unknown call with alias", "mutate(alias)"},
		{"custom println extern", "println(alias)"},
		{"pop with dynamic index", "xs.pop(index())"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`src = source()
xs = ["safe"]
alias = xs
before(xs[-1])
%s
sink(xs[-1])
first(alias[0])
length(len(xs))
xs[0] = "new"
after(alias[0])
`, tc.mutation)
			program, err := ssaapi.Parse(src,
				ssaapi.WithLanguage(ssaconfig.PYTHON),
				ssaapi.WithMemory(),
				ssaapi.WithExternValue(map[string]any{"println": func(...any) (int, error) { return 0, nil }}),
			)
			require.NoError(t, err)
			result, err := program.SyntaxFlowWithError(`
before(* as $before)
sink(* as $last)
first(* as $first)
length(* as $length)
after(* as $after)
source() as $source
sink(* #{until: "* & $source"}-> as $origin)
`)
			require.NoError(t, err)
			for _, name := range []string{"last", "first", "length"} {
				values := result.GetValues(name)
				require.Len(t, values, 1, name)
				require.False(t, values[0].IsConstInst(), "%s resolved to %s", name, values[0])
			}
			require.Len(t, result.GetValues("before"), 1)
			require.Len(t, result.GetValues("after"), 1)
			require.Equal(t, `"safe"`, result.GetValues("before")[0].String())
			require.Equal(t, `"new"`, result.GetValues("after")[0].String())
			if tc.name == "extend" {
				require.Len(t, result.GetValues("source"), 1)
				require.Len(t, result.GetValues("origin"), 1)
				require.Equal(t, result.GetValues("source")[0].GetId(), result.GetValues("origin")[0].GetId())
			}
		})
	}
}

func TestPythonLocalHelperMutationInvalidatesListFacts(t *testing.T) {
	program, err := ssaapi.Parse(`def mutate(values):
	values.pop(0)

values = ["removed", "kept"]
mutate(values)
length(len(values))
item(values[0])
`, ssaapi.WithLanguage(ssaconfig.PYTHON), ssaapi.WithMemory())
	require.NoError(t, err)
	result, err := program.SyntaxFlowWithError(`
length(* as $length)
item(* as $item)
`)
	require.NoError(t, err)
	for _, check := range []struct {
		name string
		want string
	}{
		{name: "item", want: `"kept"`},
		{name: "length", want: "1"},
	} {
		values := result.GetValues(check.name)
		require.Len(t, values, 1, check.name)
		if values[0].IsConstInst() {
			require.Equal(t, check.want, values[0].String(), "%s resolved to a stale value", check.name)
		}
	}
}

func TestPythonListPopShiftBudget(t *testing.T) {
	for _, size := range []int{256, 257} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			src := `xs = ["removed", "next",` + strings.Repeat(`"tail",`, size-2) + `]
xs.pop(0)
observe(xs[0])`
			checkObserved(t, src, "observe(* as $value)", `"next"`)
		})
	}

	src := `xs = ["prefix", "removed", source(),` + strings.Repeat(`"tail",`, 257) + `]
xs.pop(1)
observe(xs[0])
sink(xs[1])`
	program, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.PYTHON), ssaapi.WithMemory())
	require.NoError(t, err)
	result, err := program.SyntaxFlowWithError(`
observe(* as $prefix)
sink(* as $shifted)
source() as $source
sink(* #{until: "* & $source"}-> as $origin)
`)
	require.NoError(t, err)
	require.Len(t, result.GetValues("prefix"), 1)
	require.Equal(t, `"prefix"`, result.GetValues("prefix")[0].String())
	require.Len(t, result.GetValues("shifted"), 1)
	require.False(t, result.GetValues("shifted")[0].IsConstInst())
	require.Len(t, result.GetValues("origin"), 1)
}

func TestPythonCallBinding(t *testing.T) {
	checkObserved(t, `def select(first, second="b", *, last="c"):
    return first
observe(select(last="wrong", **{"first":"right"}))
`, "observe(* #-> * as $value)", `"right"`)
	checkObserved(t, `def select(*values, **options):
    return options["key"]
observe(select(*("unused",), **{"key":"right"}))
`, "observe(* #-> * as $value)", `"right"`)
}

func TestPythonObjectFieldFlow(t *testing.T) {
	checkObserved(t, `class Holder:
    def __init__(self, item):
        self.item = item
    def read(self):
        return self.item
    def __enter__(self):
        return self.read()
class Child(Holder):
    pass
with Child("right") as result:
    observe(result)
`, "observe(* #-> * as $value)", `"right"`)
}

func TestPythonClosureAndDecorator(t *testing.T) {
	checkObserved(t, `def decorate():
    def wrapper(fn):
        return fn
    return wrapper
@decorate()
def choose(prefix):
    projection = lambda value: prefix + value
    return projection("tail")
observe(choose("head"))
`, "observe(* #-> *?{opcode: const} as $value)", `"head"`, `"tail"`)
}

func TestPythonAttributeAndSubscript(t *testing.T) {
	checkObserved(t, `class Record:
    pass
item = Record()
setattr(item,"tags",{})
item.tags["value"] = "new"
observe(getattr(item,"tags")["value"])
`, "observe(* as $value)", `"new"`)
}

func TestPythonForwardedArgumentContainers(t *testing.T) {
	checkObserved(t, `def pick(*items, **opts):
    return opts["id"]
def forward(*items, **opts):
    return pick(*items, **opts)
observe(forward("ignore", id="right"))
`, "observe(* #-> * as $value)", `"right"`)
}

func TestPythonComprehensionScope(t *testing.T) {
	checkObserved(t, `x = "outer"
d = {x: x+1 for x in [1,2]}
observe(x)
observe(d[2])`, "observe(* as $value)", `"outer"`, "3")
}

func TestPythonDynamicFormatting(t *testing.T) {
	checkObserved(t, `def render(item, width):
    return f"{item:>{width}}"
observe(render("body", 11))
`, "observe(* #-> *?{opcode: const} as $value)", `"body"`, "11", `">"`)
}

func TestPythonDefaultArgumentFlow(t *testing.T) {
	checkObserved(t, `initial = "first"
def read(value=initial):
    return value
initial = "second"
observe(read())
`, "observe(* #-> * as $value)", `"first"`)
}

func TestPythonConfigParserDataflow(t *testing.T) {
	const code = `import configparser as config

def run():
    settings = config.ConfigParser()
    settings.add_section("local")
    settings.add_section("remote")
    settings.set("local", "Title", source())
    settings.set("remote", "title", "separate section")
    alias = settings
    observe(alias.get("local", "title"))
    alias.set("local", "TITLE", "overwritten")
    safe(settings.get("local", "title"))
    safe(settings.get("remote", "title"))
    other = config.ConfigParser()
    other.add_section("local")
    other.set("local", "Title", "separate instance")
    safe(other.get("local", "title"))
`
	checkObserved(t, code, `
source() as $source
observe(* #{until: "* & $source"}-> as $value)
`, `FreeValue-source()`)
	checkObserved(t, code, `
source() as $source
safe(* #{until: "* & $source"}-> as $value)
`)
}

func TestPythonHelperReturnFormatDataflow(t *testing.T) {
	const code = `class Wrapper:
    def read(self):
        return source()

def render():
    item = Wrapper().read()
    if not item:
        item = "fallback"
    return "first {unused_name}, second {item}, third {static}, end {static}!".format(
        item=item, static="fixed", unused_name="heading", ignored=unrelated())

observe(render())
`
	checkObserved(t, code, `
source() as $source
unrelated() as $unrelated
$source + $unrelated as $inputs
observe(* #{until: "* & $inputs"}-> as $value)
`, `FreeValue-source()`)
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.PYTHON), ssaapi.WithMemory())
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`render<getReturns>?{opcode: call} as $format`)
	require.NoError(t, err)
	require.Len(t, result.GetValues("format"), 1)
}

func TestPythonMixedPhiFormattingDataflow(t *testing.T) {
	prog, err := ssaapi.Parse(`def render(flag):
    value = "fixed"
    if flag:
        value = source()
    observe(f"{value}")
    observe("{}".format(value))
`, ssaapi.WithLanguage(ssaconfig.PYTHON), ssaapi.WithMemory())
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`
source() as $source
observe(* #{until: "* & $source"}-> as $flow)
observe(* as $formatted)
$formatted #{until: "*?{opcode: typecast}"}-> as $conversions
`)
	require.NoError(t, err)
	require.Len(t, result.GetValues("flow"), 1)
	require.Len(t, result.GetValues("conversions"), 2)
}
