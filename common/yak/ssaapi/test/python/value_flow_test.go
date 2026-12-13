package python

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type pythonFlowCase struct {
	name, body string
	want       bool
}

func checkPythonPrograms(t *testing.T, source string, check func(*testing.T, *ssaapi.Program)) {
	t.Helper()
	fs := filesys.NewVirtualFs()
	fs.AddFile("demo.py", source)
	for _, mode := range []string{"memory", "reload"} {
		t.Run(mode, func(t *testing.T) {
			name := ""
			if mode == "reload" {
				name = uuid.NewString()
				defer func() { ssadb.DeleteProgram(ssadb.GetDB(), name) }()
			}
			programs, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(ssaconfig.PYTHON), ssaapi.WithMemory(mode == "memory"), ssaapi.WithProgramName(name), ssaapi.WithEnableCache(false))
			require.NoError(t, err)
			require.Len(t, programs, 1)
			p := programs[0]
			defer p.Close()
			if mode == "reload" {
				ssaapi.ProgramCache.Remove(name)
				defer ssaapi.ProgramCache.Remove(name)
				p, err = ssaapi.FromDatabase(name)
				require.NoError(t, err)
				require.True(t, p.IsFromDatabase())
				defer p.Close()
			}
			check(t, p)
		})
	}
}

func checkPythonObservedFlow(t *testing.T, cases []pythonFlowCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code := "def origin(): return 42\ndef observe(v): pass\ndef demo(flag):\n    x = origin()\n    " + strings.ReplaceAll(tc.body, "\n", "\n    ") + "\n"
			checkPythonPrograms(t, code, func(t *testing.T, p *ssaapi.Program) {
				query := `origin() as $start
observe(* as $args) as $end
observe(* #{until: "* & $start"}-> as $found)
$start -{until: "* & $end"}-> as $forward`
				result, err := p.SyntaxFlowWithError(query)
				require.NoError(t, err)
				require.Empty(t, result.GetErrors())
				require.Len(t, result.GetValues("start"), 1)
				require.Len(t, result.GetValues("args"), 1)
				require.Len(t, result.GetValues("end"), 1)
				require.Equal(t, tc.want, len(result.GetValues("found")) > 0, "backward")
				require.Equal(t, tc.want, len(result.GetValues("forward")) > 0, "forward")
			})
		})
	}
}

func TestPythonBranchObservedFlow(t *testing.T) {
	checkPythonObservedFlow(t, []pythonFlowCase{
		{"first matching alternative", `match "ab"[0]:
    case "b" | "a": result=x
    case _: result=0
observe(result)`, true},
		{"discard unreachable fallback", `match "ab"[0]:
    case "a": result=0
    case _: result=x
observe(result)`, false},
		{"first binding in two dynamic branches", `match flag:
    case True: result=x
    case _: result=0
observe(result)`, true},
		{"guard skips later wildcard", `match 3:
    case v if flag: result=v
    case 3: result=1
    case _: result=x
observe(result)`, false},
		{"first assignment across if", `if flag:
    result=0
else:
    result=x
observe(result)`, true},
		{"only the projected member", `match {"item":[x, 1]}:
    case {"item":[unused,selected]}: value=selected
    case _: value=x
observe(value)`, false},
		{"star with suffix", `match (1, 2, x, 4):
    case (first, *middle, 4): value=middle[-1]
    case _: value=0
observe(value)`, true},
		{"copy before mutation", `items=[x, 1]
copy=items[:]
items[0]=0
observe(copy[0])`, true},
		{"skip via negative step", `items=[x, 1]
observe(items[::-1][0])`, false},
	})
}

func TestPythonUnpackObservedFlow(t *testing.T) {
	checkPythonObservedFlow(t, []pythonFlowCase{
		{"nested target", `first, (second, third) = (0, [x, 1])
observe(second)`, true},
		{"nested sibling", `[first, (second, third)] = (0, [x, 1])
observe(third)`, false},
		{"swap reads before stores", `items = [x, 1]
items[0], items[1] = items[1], items[0]
observe(items[1])`, true},
		{"evaluate RHS only once", `items = [(0, 0), (x, 1)]
both = left, right = items.pop()
observe(both[0])`, true},
		{"deferred index", `i = 0
items = [x, 1]
i, items[i] = 1, 2
observe(items[0])`, true},
		{"fresh mutable star", `a, *tail = (x,)
tail.append(1)
observe(tail[-1])`, false},
		{"star inside expression", `a, b, c = *[1, x], 0
observe(b)`, true},
		{"empty unpack in RHS", `empty = *[],
observe((x,1)[len(empty)])`, true},
		{"star group before suffix", `a, *middle, z = (0, x, 1, 2)
middle.pop()
observe(middle[-1])`, true},
		{"return tuple last", `def pair(a,b): return (b, a)
unused, value = pair(x, 1)
observe(value)`, true},
		{"return tuple sibling", `def pair(a,b): return (b, a)
value, unused = pair(x, 1)
observe(value)`, false},
		{"return negative subscript", `def pair(a,b): return [a, b]
observe(pair(0, x)[-1])`, true},
		{"return suffix", `def pair(a,b): return [a, b]
*middle, value = pair(x, 0)
observe(value)`, false},
		{"implicit multiple values", `def pair(a,b): return a, b
unused, value = pair(1, x)
observe(value)`, true},
		{"one-tuple", `value, = x,
observe(value)`, true},
		{"nested targets at join", `if flag:
    first, (second, third) = 1, (2, x)
else:
    first, (second, third) = 1, (2, 3)
observe(third)`, true},
	})
}

func TestPythonBufferObservedFlow(t *testing.T) {
	const setup = "from io import StringIO\nbuf = StringIO()\n"
	checkPythonObservedFlow(t, []pythonFlowCase{
		{"qualified import", `import io as streams
buf=streams.StringIO()
buf.write(str(x))
observe(buf.getvalue())`, true},
		{"binary import", `from io import BytesIO as Buffer
buf=Buffer()
buf.writelines([str(x).encode(), b"tail"])
observe(buf.getvalue())`, true},
		{"alias", setup + `other=buf
other.write(str(x))
observe(buf.getvalue())`, true},
		{"different instances", setup + `other=StringIO()
other.write(str(x))
observe(buf.getvalue())`, false},
		{"future write", setup + `value=buf.getvalue()
buf.write(str(x))
observe(value)`, false},
		{"seek keeps contents", setup + `buf.write(str(x))
buf.seek(0)
observe(buf.getvalue())`, true},
		{"multiple contributions", setup + `buf.write("first")
buf.write(str(x))
buf.write("last")
observe(buf.getvalue())`, true},
		{"clear alias", setup + `buf.write(str(x))
other=buf
other.truncate(0)
observe(buf.getvalue())`, false},
		{"clear initial", `from io import StringIO
buf=StringIO(str(x))
buf.truncate(0)
buf.write("fixed")
observe(buf.getvalue())`, false},
		{"old snapshot", `from io import BytesIO
buf=BytesIO(str(x).encode())
old=buf.getvalue()
buf.truncate(0)
observe(old)`, true},
		{"conditional write", setup + `if flag:
    buf.write(str(x))
observe(buf.getvalue())`, true},
		{"two call sites", setup + `def add(b, y): b.write(str(y))
other=StringIO()
add(buf, 1)
add(other, x)
observe(buf.getvalue())`, false},
		{"two arguments", setup + `def add(b, y, unused): b.write(str(y))
add(buf, x, 2)
observe(buf.getvalue())`, true},
		{"unused argument", setup + `def add(b, y, unused): b.write(str(y))
add(buf, 1, x)
observe(buf.getvalue())`, false},
		{"closure write", setup + `def add(y): buf.write(str(y))
add(x)
observe(buf.getvalue())`, true},
		{"local alias return", setup + `def alias(b): return b
other=alias(buf)
other.write(str(x))
observe(buf.getvalue())`, true},
		{"forwarded writes", setup + `def add(b, val): b.write(str(val))
def twice(b, val):
    add(b, 1)
    add(b, val)
twice(buf, x)
observe(buf.getvalue())`, true},
		{"forwarded to different buffer", setup + `def add(b, val): b.write(str(val))
def twice(b, val):
    add(b, val)
    add(b, 0)
twice(buf, 0)
twice(StringIO(), x)
observe(buf.getvalue())`, false},
		{"returned alias writes", setup + `def identity(b): return b
other=identity(buf)
buf.write(str(x))
observe(other.getvalue())`, true},
		{"shadowed import", `from io import StringIO
class Receiver:
    def write(self, v): pass
    def getvalue(self): return "fixed"
StringIO=Receiver
buf=StringIO()
buf.write(str(x))
observe(buf.getvalue())`, false},
	})
}

func TestPythonReturnedShapeObservedFlow(t *testing.T) {
	checkPythonObservedFlow(t, []pythonFlowCase{
		{"in helper after append", `def f(a,b):
    t=[b]
    t.append(a)
    return t
observe(f(x,0)[-1])`, true},
		{"in helper after pop", `def f(a,b):
    t=[a,b]
    t.pop()
    return t
observe(f(1,x)[-1])`, false},
		{"whole aggregate", `def f(a,b): return [a,b]
observe(f(0,x))`, true},
		{"dynamic index", `def f(a,b): return [a,b]
i=0 if flag else 1
observe(f(x,0)[i])`, true},
		{"nested", `def f(a,b): return [0,[a,b]]
observe(f(x,0)[1][0])`, true},
		{"other nested member", `def f(a,b): return [0,[a,b]]
observe(f(0,x)[1][0])`, false},
		{"forwarded", `def f(a,b): return [a,b]
def forward(a,b): return f(a,b)
observe(forward(x,0)[1])`, false},
		{"dictionary through wrapper", `def f(a,b): return {"pair":[a,b]}
def forward(a,b): return f(a,b)
observe(forward(0,x)["pair"][-1])`, true},
		{"nested dictionary sibling", `def f(a,b): return {"row":{"id":a,"note":b}}
observe(f(x,0)["row"]["note"])`, false},
		{"numeric-looking string", `def f(a,b): return {"0":a,"1":b}
def forward(a,b): return f(a,b)
observe(forward(0,x)["1"])`, true},
		{"backwards index in map", `def f(a,b): return {-1:a,1:b}
observe(f(x,0)[-1])`, true},
		{"capture used after match", `match [flag,x]:
    case [True, value]: pass
    case [False, value]: pass
observe(value)`, true},
		{"rest mapping", `match {"a":x,"b":0}:
    case {"b":v, **rest}: value=rest["a"]
observe(value)`, true},
		{"rest excludes consumed entry", `match {"a":0,"b":x}:
    case {"b":v, **rest}: value=rest["a"]
observe(value)`, false},
		{"key may match", `key="a" if flag else "b"
match {key:x}:
    case {"a":value}: pass
    case _: value=1
observe(value)`, true},
	})
}

func TestPythonDefaultArgumentObservedFlow(t *testing.T) {
	checkPythonObservedFlow(t, []pythonFlowCase{
		{"omitted", `def pick(i=x, j=0): return i
observe(pick())`, true},
		{"named override", `def pick(i=x, j=0): return i
observe(pick(i=0))`, false},
		{"named subsequent argument", `def pick(i=x, j=0): return i
observe(pick(j=0))`, true},
		{"unused default", `def pick(i=0, j=x): return i
observe(pick())`, false},
		{"independent calls", `def pick(i=x): return i+1
unused=pick()
observe(pick(0))`, false},
		{"overridden inside", `def pick(i=x): observe(i)
pick(0)`, false},
		{"nested call", `def copy(v): return v
def pick(i=x): return copy(i)
observe(pick())`, true},
	})
}

func TestPythonFormatObservedFlow(t *testing.T) {
	checkPythonObservedFlow(t, []pythonFlowCase{
		{"named key", `row={"name":x, "age":0}
observe("user {0[name]}".format(row))`, true},
		{"different key", `row={"name":0, "age":x}
observe("user {0[name]}".format(row))`, false},
		{"nested selection", `observe("{rows[1][name]}".format(rows=[{"name":0},{"name":x}]))`, true},
		{"other field", `observe("{rows[1][name]}".format(rows=[{"name":x},{"name":0}]))`, false},
	})
}

func TestPythonRaiseObservedFlow(t *testing.T) {
	checkPythonObservedFlow(t, []pythonFlowCase{
		{"discard rejected branch", `result = 0
if flag:
    result = x
    raise ValueError()
observe(result)`, false},
		{"retain other branch", `result = x
if flag:
    result = 0
    raise ValueError()
observe(result)`, true},
		{"return after raise is unreachable", `def project(v):
    if flag:
        raise ValueError()
        return v
    return 0
observe(project(x))`, false},
		{"caught exception", `result = 0
try:
    raise ValueError()
except ValueError:
    result = x
observe(result)`, true},
	})
}

func TestPythonGuardConditionObservedFlow(t *testing.T) {
	checkPythonPrograms(t, `
def first(v):
    if "?" in v:
        raise ValueError()
    try:
        observe(v)
    except ValueError:
        return None

def second(v):
    if v is None:
        return None
    observe(v)

def third(v):
    observe(v)
`, func(t *testing.T, p *ssaapi.Program) {
		res, err := p.SyntaxFlowWithError(`observe() as $calls
$calls?{<cfgGuards()>?{opcode: panic || opcode: return}.condition<sourceCode>?{have: /\bin\b/}} as $selected
$calls?{<cfgGuards()>.condition} as $guarded
$calls - $guarded as $unguarded`)
		require.NoError(t, err)
		require.Empty(t, res.GetErrors())
		require.Len(t, res.GetValues("calls"), 3)
		require.Len(t, res.GetValues("guarded"), 2)
		require.Len(t, res.GetValues("unguarded"), 1)
		require.Len(t, res.GetValues("selected"), 1)
		require.Equal(t, "first", res.GetValues("selected")[0].GetFunction().GetName())
		require.Equal(t, "third", res.GetValues("unguarded")[0].GetFunction().GetName())
	})
}

func TestPythonBufferForwardingSize(t *testing.T) {
	// Each wrapper forwards its argument twice. Copying the entire summary
	// at each site instead of joining contributions would grow exponentially.
	const depth = 12
	var src strings.Builder
	src.WriteString("from io import StringIO\ndef add0(b, v): b.write(v)\n")
	for i := 1; i <= depth; i++ {
		fmt.Fprintf(&src, "def add%d(b, v):\n    add%d(b, v)\n    add%d(b, v)\n", i, i-1, i-1)
	}
	fmt.Fprintf(&src, "def demo(v):\n    b = StringIO()\n    add%d(b, v)\n    return b.getvalue()\n", depth)
	p, err := ssaapi.Parse(src.String(), ssaapi.WithLanguage(ssaconfig.PYTHON), ssaapi.WithMemory(), ssaapi.WithEnableCache(false))
	require.NoError(t, err)
	defer p.Close()
	count := p.Program.Cache.GetFlushAccounting().InstructionsTotal
	require.Positive(t, count)
	require.Less(t, count, int64(64*depth))
}

func TestPythonBoundedEdgesObservedFlow(t *testing.T) {
	// The seeds meet at join at different distances. Reversing their order
	// must not change which seed can reach finish in two steps.
	for _, first := range []string{"far", "near"} {
		t.Run(first, func(t *testing.T) {
			setup := "a = seed(1)\nb = seed(2)"
			if first == "near" {
				setup = "b = seed(2)\na = seed(1)"
			}
			checkPythonPrograms(t, setup+`
p = relay(a)
q = join(b,p)
finish(q)
other(stop(a))

def fn():
    return produce()
`, func(t *testing.T, p *ssaapi.Program) {
				res, err := p.SyntaxFlowWithError(`
seed() as $seeds
finish() as $end
other() as $other
stop() as $stop
relay() as $relay
join() as $join
$seeds<getUsers(maxDepth=2)> as $bothLayers
$seeds<getUsers(depth=2)> as $secondLayer
$bothLayers & $relay as $first
$secondLayer & $relay as $notSecond
$seeds?{<getUsers(maxDepth=2)> & $end} as $close
$seeds?{<getUsers(maxDepth=3)> & $end} as $either
$seeds?{<getUsers(maxDepth=2)> & $end} as $closeAgain
$seeds<getUsers(maxDepth=3, exclude=$stop)> as $unblocked
$unblocked & $end as $reachable
$unblocked & $stop as $boundary
$unblocked & $other as $beyond
$end<getOperands(maxDepth=2)> & $seeds as $backTwo
$end<getOperands(maxDepth=3)> & $seeds as $backThree
$end<getOperands(maxDepth=3, exclude=$join)> & $seeds as $cut
$bothLayers & $join as $shared
$stop<getUsers(maxDepth=2, exclude=$stop)> as $excludedRoot
produce() as $produce
$produce<getUsers>?{opcode: return}<getOperands> & $produce as $returned
`)
				require.NoError(t, err)
				require.Empty(t, res.GetErrors())
				for name, n := range map[string]int{
					"seeds": 2, "first": 1, "notSecond": 0,
					"close": 1, "closeAgain": 1, "either": 2,
					"reachable": 1, "boundary": 0, "beyond": 0,
					"backTwo": 1, "backThree": 2, "cut": 0,
					"shared": 1, "excludedRoot": 0, "returned": 1,
				} {
					require.Len(t, res.GetValues(name), n, name)
				}
				require.Equal(t, res.GetValues("backTwo")[0].GetId(), res.GetValues("close")[0].GetId())
			})
		})
	}
}
