package python2ssa_test

import (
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
