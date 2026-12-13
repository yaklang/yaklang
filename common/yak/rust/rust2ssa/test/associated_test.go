package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestRustEmptyLineComments(t *testing.T) {
	for _, prefix := range []string{"//", "///", "////", "//!"} {
		for _, line := range []string{"\n", "\r\n"} {
			t.Run(prefix+line, func(t *testing.T) {
				code := prefix + line + `fn keep(x:i32) -> i32 { x }
fn main() { println(keep(73)); }`
				checkSymbols(t, code, "keep", "main")
				ssatest.CheckSyntaxFlow(t, rustWithPrintln(code), `println(* #-> * as $source)`, map[string][]string{"source": {"73"}}, ssaapi.WithLanguage(ssaconfig.RUST))
			})
		}
	}
}

func TestRustAssociatedItems(t *testing.T) {
	t.Run("two concrete impls and forward calls", func(t *testing.T) {
		ssatest.CheckSyntaxFlow(t, rustWithPrintln(`
struct Left { x:i32 }
struct Right { x:i32 }
trait Select { fn pick(&self, arg:i32) -> i32; }
fn main() {
 let left=Left { x: 41 };
 let right=Right { x: 55 };
 first(left.pick(21));
 second(right.pick(99));
}
impl Select for Left { fn pick(&self, arg:i32) -> i32 { self.x } }
impl Select for Right { fn pick(&self, arg:i32) -> i32 { arg } }
`), `first(* #-> * as $first)
second(* #-> * as $second)`, map[string][]string{"first": {"41"}, "second": {"99"}}, ssaapi.WithLanguage(ssaconfig.RUST))
	})
	t.Run("trait default, constant, shadowing", func(t *testing.T) {
		ssatest.CheckSyntaxFlow(t, rustWithPrintln(`
const LIMIT:i32=29;
trait Label {
 const LIMIT:i32=37;
 fn show(&self,arg:i32)->i32 { arg }
}
struct Badge { value:i32 }
impl Label for Badge {}
fn show(arg:i32) -> i32 { 19 }
fn main() {
 let badge=Badge{value:9};
 member(badge.show(77));
 plain(show(11));
 global(LIMIT);
 bound(Badge::LIMIT);
}
`), `member(* #-> * as $member)
plain(* #-> * as $plain)
global(* #-> * as $global)
bound(* #-> * as $bound)`, map[string][]string{"member": {"77"}, "plain": {"19"}, "global": {"29"}, "bound": {"37"}}, ssaapi.WithLanguage(ssaconfig.RUST))
	})
}

func TestRustMacroItems(t *testing.T) {
	code := `
macro_rules! select { ($trait:ident, $x:expr) => { $x }; ($x:expr) => { $x }; }
fn main() { let input=91; println(select!(input)); record!(input); }
`
	checkSymbols(t, code, "main", "select!", "record!")
	ssatest.CheckSyntaxFlowContain(t, rustWithPrintln(code), `println(* #-> * as $source)`, map[string][]string{"source": {"91"}}, ssaapi.WithLanguage(ssaconfig.RUST))
}

func TestRustQualifiedAndBorrowedMethods(t *testing.T) {
	ssatest.CheckSyntaxFlow(t, rustWithPrintln(`
struct Badge { value:i32 }
trait A { fn choose(&self, value:i32) -> i32 { value } }
trait B { fn choose(&self, value:i32) -> i32; }
impl A for Badge {}
impl B for Badge { fn choose(&self, value:i32) -> i32 { 14 } }
impl Badge {
 const LIMIT:i32=35;
 fn choose(&self, value:i32) -> i32 { const LIMIT:i32=49; LIMIT }
}
fn borrowed(item: &Badge) -> i32 { item.choose(2) }
fn main() {
 let s=Badge{value:31};
 from_ref(borrowed(&s));
 explicit_a(<Badge as A>::choose(&s,17));
 explicit_b(<Badge as B>::choose(&s,28));
 associated(Badge::LIMIT);
}
`), `from_ref(* #-> * as $ref)
explicit_a(* #-> * as $a)
explicit_b(* #-> * as $b)
associated(* #-> * as $constant)`, map[string][]string{"ref": {"49"}, "a": {"17"}, "b": {"14"}, "constant": {"35"}}, ssaapi.WithLanguage(ssaconfig.RUST))
}

func TestRustReceiverRejectsStaticFunction(t *testing.T) {
	ssatest.CheckSyntaxFlow(t, rustWithPrintln(`
struct Thing { value:i32 }
impl Thing { fn tag(x:i32) -> i32 { 11 } }
trait Label { fn tag(&self,x:i32) -> i32 { x } }
impl Label for Thing {}
fn main() {
 let s=Thing { value:32 };
 on_type(Thing::tag(13));
 on_value(s.tag(23));
}
`), `on_type(* #-> * as $ty)
on_value(* #-> * as $val)`, map[string][]string{"ty": {"11"}, "val": {"23"}}, ssaapi.WithLanguage(ssaconfig.RUST))
}
