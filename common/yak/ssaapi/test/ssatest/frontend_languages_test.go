package ssatest

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestFrontendLuaRustKotlinScalaCompile checks project-level symbol registration.
// Grammar-only tests run separately in the syntax-g4 workflow.
func TestFrontendLuaRustKotlinScalaCompile(t *testing.T) {
	cases := []struct {
		name string
		lang ssaconfig.Language
		file string
		code string
		refs []string
	}{
		{
			name: "lua",
			lang: ssaconfig.LUA,
			file: "main.lua",
			code: `
local function add(a, b)
    return a + b
end

function main()
    local x = 1
    x = add(x, 2)
    if x > 2 then
        x = x - 1
    end
    while x < 10 do
        x = x + 1
    end
    println(x)
end

main()
`,
			refs: []string{"add", "main", "x"},
		},
		{
			name: "rust",
			lang: ssaconfig.RUST,
			file: "main.rs",
			code: `
fn add(a: i32, b: i32) -> i32 {
    let c = a + b;
    return c;
}

fn main() {
    let mut x = 1;
    x = add(x, 2);
    if x > 2 {
        x = x - 1;
    }
    while x < 10 {
        x = x + 1;
    }
    println!("{}", x);
}
`,
			refs: []string{"add", "main", "x"},
		},
		{
			name: "kotlin",
			lang: ssaconfig.KOTLIN,
			file: "main.kt",
			code: `
package com.example

fun add(a: Int, b: Int): Int {
    return a + b
}

fun main() {
    var x = 1
    x = add(x, 2)
    if (x > 2) {
        println(x)
    }
    while (x < 10) {
        x += 1
    }
}
`,
			refs: []string{"add", "main"},
		},
		{
			name: "scala",
			lang: ssaconfig.SCALA,
			file: "Main.scala",
			code: `
package com.example

object Main {
  def add(a: Int, b: Int): Int = {
    a + b
  }

  def main(args: Array[String]): Unit = {
    var x: Int = 1
    x = add(x, 2)
    if (x > 2) {
      println(x)
    } else {
      println(0)
    }
    while (x < 10) {
      x = x + 1
    }
  }
}
`,
			refs: []string{"add", "main"},
		},
		{
			name: "swift",
			lang: ssaconfig.SWIFT,
			file: "main.swift",
			code: `
struct Counter {
    let start: Int
    func add(_ delta: Int) -> Int { return start + delta }
}
func run() -> Int { return Counter(start: 2).add(3) }
`,
			refs: []string{"Counter", "run"},
		},
		{
			name: "objective-c",
			lang: ssaconfig.OBJC,
			file: "main.m",
			code: `
@interface Counter : NSObject
- (int)add:(int)delta;
@end
@implementation Counter
- (int)add:(int)delta { return delta + 2; }
@end
int run(Counter *counter) { return [counter add:3]; }
`,
			refs: []string{"Counter", "run"},
		},
		{
			name: "perl",
			lang: ssaconfig.PERL,
			file: "main.pl",
			code: `
sub add {
    my ($a, $b) = @_;
    return $a + $b;
}
my $x = 1;
$x = add($x, 2);
print $x;
`,
			refs: []string{"add"},
		},
		{
			name: "erlang",
			lang: ssaconfig.ERLANG,
			file: "main.erl",
			code: `
-module(demo).
-export([add/2, main/0]).
add(A, B) -> A + B.
main() ->
    X = add(1, 2),
    println(X),
    ok.
`,
			refs: []string{"add", "main"},
		},
		{
			name: "ruby",
			lang: ssaconfig.RUBY,
			file: "main.rb",
			code: `
def add(a, b)
  a + b
end
x = add(1, 2)
if x > 1
  puts x
end
`,
			refs: []string{"add"},
		},
		{
			name: "r",
			lang: ssaconfig.R,
			file: "main.r",
			code: `
add <- function(a, b) a + b
x <- add(1, 2)
if (x > 1) {
  print(x)
}
`,
			refs: []string{"add"},
		},
		{
			name: "fortran",
			lang: ssaconfig.FORTRAN,
			file: "main.f90",
			code: `
program main
integer :: x
x = add(1, 2)
print *, x
contains
integer function add(a, b)
integer, intent(in) :: a, b
add = a + b
end function add
end program main
`,
			refs: []string{"add"},
		},
		{
			name: "cpp",
			lang: ssaconfig.CPP,
			file: "main.cpp",
			code: `
class Counter {
public:
    Counter() : total_(0) {}
    void add(int value) { total_ += value; }
    int total() const { return total_; }
private:
    int total_;
};

int main() {
    Counter counter;
    for (int i = 0; i < 3; i++) {
        counter.add(i);
    }
    return counter.total();
}
`,
			refs: []string{"Counter", "main", "counter"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vf := filesys.NewVirtualFs()
			vf.AddFile(tc.file, tc.code)

			progs, err := ssaapi.ParseProjectWithFS(
				vf,
				ssaapi.WithLanguage(tc.lang),
				ssaapi.WithMemory(),
			)
			require.NoError(t, err)
			require.NotEmpty(t, progs)

			prog := progs[0]
			for _, ref := range tc.refs {
				require.NotEmpty(t, prog.Ref(ref), "missing SSA symbol %q", ref)
			}
		})
	}
}

func TestAddedFrontendsRegistration(t *testing.T) {
	cases := []struct {
		lang    ssaconfig.Language
		export  string
		ext     string
		aliases []string
	}{
		{ssaconfig.SWIFT, "Swift", ".swift", []string{"swift", "swiftlang"}},
		{ssaconfig.OBJC, "ObjectiveC", ".m", []string{"objc", "objective-c", "objectivec", "objective_c", "obj-c"}},
		{ssaconfig.PERL, "Perl", ".pl", []string{"perl", "pl"}},
		{ssaconfig.ERLANG, "Erlang", ".erl", []string{"erlang", "erl"}},
		{ssaconfig.RUBY, "Ruby", ".rb", []string{"ruby", "rb"}},
		{ssaconfig.R, "R", ".r", []string{"r", "rlang"}},
		{ssaconfig.FORTRAN, "Fortran", ".f90", []string{"fortran", "f90", "f95", "for"}},
	}
	for _, tc := range cases {
		t.Run(string(tc.lang), func(t *testing.T) {
			require.Contains(t, ssaconfig.GetAllSupportedLanguages(), string(tc.lang))
			require.Equal(t, tc.ext, tc.lang.GetFileExt())
			require.Equal(t, tc.lang, ssaapi.Exports[tc.export])
			_, ok := ssaapi.LanguageBuilderCreater[tc.lang]
			require.True(t, ok, "builder must be registered for %s", tc.lang)
			for _, alias := range tc.aliases {
				got, err := ssaconfig.ValidateLanguage(alias)
				require.NoError(t, err, alias)
				require.Equal(t, tc.lang, got, alias)
				require.Equal(t, tc.lang, ssaconfig.CanonicalLanguage(ssaconfig.Language(alias)), alias)
			}
		})
	}
}
