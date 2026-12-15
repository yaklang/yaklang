package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestLocalMacroFlow(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, tc := range []struct{ name, defs, expr string }{
			{"physical", "", "0 + \\\n a"},
			{"crlf", "", "0 + \\\r\n a"},
			{"split name", "#define KEEP(x,y) x", "KE\\\nEP(a,b)"},
			{"split definition", "#def\\\nine KEEP(x,y) x", "KEEP(a,b)"},
			{"continued comment", "", "a // comment \\\n + b\n"},
			{"continued literal", "", "\"fo\\\no\"[0]?a:b"},
			{"terminator", "", `"xy"[2]?b:a`},
			{"octal", "", `"\101"[0]==65?a:b`},
			{"adjacent", "", `"a" "b"[1]?a:b`},
			{"embedded zero", "", `"a\0c"[1]?b:a`},
			{"logical and", "", "(2&&3)==1?a:b"},
			{"logical or", "", "(0||4)==1?a:b"},
			{"promotion", "", "(4>7)==0?a:b"},
			{"negation", "", "!0?a:b"},
			{"early and", "int pick(int a,int b){0&&(a=b);return a;}", "pick(a,b)"},
			{"early or", "int pick(int a,int b){7||(a=b);return a;}", "pick(a,b)"},
			{"array write", `int pick(int a,int b){char s[]="ab";s[0]=0;return s[0]?b:a;}`, "pick(a,b)"},
			{"array alias", `int pick(int a,int b){char s[]="ab";char *p=s;p[1]=0;return s[1]?b:a;}`, "pick(a,b)"},
			{"array fill", `int pick(int a,int b){char s[5]="ab";return s[4]?b:a;}`, "pick(a,b)"},
			{"array isolation", `int pick(int a,int b){char s[]="ab", t[]="ab"; t[0]=0; return s[0]?a:b;}`, "pick(a,b)"},
			{"argument", "#define KEEP(x,y) (x)", "KEEP(a,b)"},
			{"rescan", "#define LAST(x,y) (y)\n#define TAKE LAST", "TAKE(b,a)"},
			{"multiline", "#define KEEP(x,y) \\\n (x)", "KEEP(\r\n a,\r\n b)"},
			{"paste", "#define INDEX 1\n#define SELECT(x) choose##x\n#define chooseINDEX a\n#define choose1 b", "SELECT(INDEX)"},
			{"nested", "#define KEEP(x,y) (x)\n#define BOX(x) KEEP(x,0)", "BOX(BOX(a))"},
			{"conditional", "#define ENABLE 1\n#if ENABLE\n#define TAKE a\n#else\n#define TAKE b\n#endif", "TAKE"},
			{"redefined", "#define TAKE b\n#undef TAKE\n#define TAKE a", "TAKE"},
		} {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/%t", lang, tc.name, want), func(t *testing.T) {
					a, b := "origin()", "7"
					if !want {
						a, b = b, a
					}
					src := fmt.Sprintf("int origin(){return 11;}\nvoid observe(int x){}\nvoid run(){int a=%s; int b=%s;\n/* 雪 */ observe(%s);}", a, b, tc.expr)
					code := tc.defs + "\n" + src
					t.Run("string", func(t *testing.T) {
						checkObservedCompilation(t, lang, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
							return ssaapi.Parse(code, append(opts, ssaapi.WithIgnoreSyntaxError(false))...)
						}, want, observedFlowQuery, forwardObservedQuery)
					})
					t.Run("header", func(t *testing.T) {
						file := "unit.c"
						if lang == ssaconfig.CPP {
							file = "unit.cpp"
						}
						checkObservedFiles(t, lang, map[string]string{"select.h": tc.defs + "\n", file: "#include \"select.h\"\n" + src}, want, observedFlowQuery, forwardObservedQuery)
					})
				})
			}
		}
	}
}

func TestMacroSourceLocations(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, call := range []string{"FR\\\nOM()", "F\\\r\nRO\\\nM()", "OUTER(FR\\\nOM())", "FROM()", "FROM(\r\n)", "OUTER(FROM())"} {
			t.Run(fmt.Sprintf("%s/%s", lang, strings.TrimSpace(call)), func(t *testing.T) {
				src := "#define FROM() origin()\r\n#define OUTER(v) (v)\r\nint origin(){return 11;}\r\nvoid observe(int n){}\r\nvoid run(){/* 雪 */ int n=" + call + "; observe(n);}\r\n"
				withObservedProgram(t, lang, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
					return ssaapi.Parse(src, append(opts, ssaapi.WithIgnoreSyntaxError(false))...)
				}, func(t *testing.T, p *ssaapi.Program) {
					r, err := p.SyntaxFlowWithError("origin() as $src; observe() as $dst")
					require.NoError(t, err)
					require.False(t, r.IsIncomplete())
					// C records the postfix suffix, while C++ uses the expression statement.
					// The macro expansion must not shift either of those native spans.
					dst := "(n)"
					if lang == ssaconfig.CPP {
						dst = "observe(n);"
					}
					for name, text := range map[string]string{"src": call, "dst": dst} {
						require.Len(t, r.GetValues(name), 1)
						rg := r.GetValues(name)[0].GetRange()
						require.NotNil(t, rg)
						require.Equal(t, src, rg.GetEditor().GetSourceCode())
						require.Equal(t, text, rg.GetText())
					}
				})
			})
		}
	}
}

func TestLocalMacroLimit(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, name := range []string{"FIRST", "PRESERVE"} {
			src := "#define " + name + "(x) x\nint value=" + strings.Repeat(name+"(", 270) + "1" + strings.Repeat(")", 270) + ";"
			_, err := ssaapi.Parse(src, ssaapi.WithLanguage(lang), ssaapi.WithMemory(true), ssaapi.WithEnableCache(false), ssaapi.WithIgnoreSyntaxError(false))
			require.ErrorIs(t, err, preprocess.ErrMacroExpansionLimit)
		}
	}
}

func TestCFunctionDeclarationsAcrossUnits(t *testing.T) {
	for _, proto := range []string{"", "static int pick(int,int);\n", "static int pick(int x,int y);\n"} {
		for _, callee := range []string{"left", "right"} {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%d/%t", callee, len(proto), want), func(t *testing.T) {
					a, b := "origin()", "7"
					if (callee == "left") != want {
						a, b = b, a
					}
					files := map[string]string{
						"api.h": "int left(int,int);\nint right(int,int);\n",
						"main.c": fmt.Sprintf(`#include "api.h"
int origin(void){return 11;}
void observe(int n){}
void run(void){int a=%s;int b=%s;observe(%s(a,b));}
`, a, b, callee),
						"left.h":  proto + "static int pick(int x,int y){return x;}\n",
						"right.h": proto + "static int pick(int x,int y){return y;}\n",
						"left.c": `#include "api.h"
#include "left.h"
int left(int a,int b){return pick(a,b);}
`,
						"right.c": `#include "api.h"
#include "right.h"
int right(int a,int b){return pick(a,b);}
`,
					}
					checkObservedFiles(t, ssaconfig.C, files, want, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestCConstantBranchObservability(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, tc := range []struct {
			name, body string
			want       bool
		}{
			{"dead call", "int x=0?origin():15;", false},
			{"live call", "int x=0?15:origin();", true},
			{"nested live", "int x=1?(0?7:origin()):3;", true},
			{"nested dead", "int x=1?(0?origin():7):3;", false},
			{"and", "int x=7;0&&(x=origin());", false},
			{"or", "int x=7;1||(x=origin());", false},
			{"possible and skip", "int x=origin();flag&&(x=7);", true},
			{"possible or skip", "int x=origin();flag||(x=7);", true},
			{"possible and write", "int x=7;flag&&(x=origin());", true},
			{"possible or write", "int x=7;flag||(x=origin());", true},
			{"known and write", "int x=origin();1&&(x=7);", false},
			{"known or write", "int x=origin();0||(x=7);", false},
			{"absorbing or", "int x=origin();if (flag||(4>1)){x=7;}", false},
			{"absorbing and", "int x=7;if(flag&&0){x=origin();}", false},
			{"always write", "int x=7;if(flag||3){x=origin();}", true},
			{"never write", "int x=origin();if(flag&&(4<1)){x=7;}", true},
		} {
			t.Run(fmt.Sprintf("%s/%s", lang, tc.name), func(t *testing.T) {
				file := "a.c"
				if lang == ssaconfig.CPP {
					file = "a.cpp"
				}
				code := "int origin(void){return 11;} void observe(int n){} void run(int flag){" + tc.body + "observe(x);}"
				checkObservedQueries(t, lang, file, code, tc.want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}
