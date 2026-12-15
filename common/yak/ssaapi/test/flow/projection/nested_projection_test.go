package projection_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// The leaf is read through an optional forwarding function. The negative
// case still contains both anchors, in a sibling of the selected field.
func TestNestedFieldProjection(t *testing.T) {
	for _, depth := range []int{2, 8} {
		for _, wrap := range []bool{false, true} {
			for _, want := range []bool{false, true} {
				left, right := "origin()", "7"
				if !want {
					left, right = right, left
				}
				js := "{name:" + left + ",other:" + right + "}"
				py := "{\"name\":" + left + ",\"other\":" + right + "}"
				lua := "{name=" + left + ",other=" + right + "}"
				php := "[\"name\"=>" + left + ",\"other\"=>" + right + "]"
				types := "type R0 struct{name,other int}\n"
				init := "R0{" + left + "," + right + "}"
				for i := 1; i < depth; i++ {
					js = "{box:" + js + "}"
					py = "{\"box\":" + py + "}"
					lua = "{box=" + lua + "}"
					php = "[\"box\"=>" + php + "]"
					types += fmt.Sprintf("type R%d struct{box R%d}\n", i, i-1)
					init = fmt.Sprintf("R%d{%s}", i, init)
				}
				path := strings.Repeat(".box", depth-1) + ".name"
				fields := strings.Repeat(`["box"]`, depth-1) + `["name"]`
				target := "selectField"
				if wrap {
					target = "relay"
				}
				goBody := fmt.Sprintf("func selectField(p R%d)int{return p%s}\n", depth-1, path)
				jsBody := "function selectField(p){return p" + path + ";}\n"
				pyBody := "def selectField(p): return p" + fields + "\n"
				luaBody := "function selectField(p) return p" + path + " end\n"
				phpBody := "function selectField($p){return $p" + fields + ";}\n"
				if wrap {
					goBody += fmt.Sprintf("func relay(p R%d)int{return selectField(p)}\n", depth-1)
					jsBody += "function relay(p){return selectField(p);}\n"
					pyBody += "def relay(p): return selectField(p)\n"
					luaBody += "function relay(p) return selectField(p) end\n"
					phpBody += "function relay($p){return selectField($p);}\n"
				}
				types = "package sample\nfunc origin()int{return 3}\nfunc observe(v int){}\n" + types + goBody
				caller := "package sample\nfunc run(){p:=" + init + ";observe(" + target + "(p))}\n"
				web := "function origin(){return 3;} function observe(n){}\n" + jsBody + "function run(){let p=" + js + ";observe(" + target + "(p));}\n"
				for _, tc := range []struct {
					name  string
					lang  ssaconfig.Language
					files map[string]string
				}{
					{"go", ssaconfig.GO, map[string]string{"a.go": types, "z.go": caller}},
					{"go-forward", ssaconfig.GO, map[string]string{"z.go": types, "a.go": caller}},
					{"js", ssaconfig.TS, map[string]string{"unit.js": web}},
					{"ts", ssaconfig.TS, map[string]string{"unit.ts": web}},
					{"python", ssaconfig.PYTHON, map[string]string{"unit.py": "def origin(): return 3\ndef observe(v): pass\n" + pyBody + "def run():\n    p=" + py + "\n    observe(" + target + "(p))\n"}},
					{"lua", ssaconfig.LUA, map[string]string{"unit.lua": "function origin() return 3 end\nfunction observe(x) end\n" + luaBody + "function run() local p=" + lua + ";observe(" + target + "(p)) end\n"}},
					{"php", ssaconfig.PHP, map[string]string{"unit.php": "<?php function origin(){return 3;} function observe($v){}\n" + phpBody + "function run(){$p=" + php + ";observe(" + target + "($p));}\n"}},
				} {
					t.Run(fmt.Sprintf("%s/%d/%s/%t", tc.name, depth, target, want), func(t *testing.T) {
						flow.CheckFiles(t, tc.lang, tc.files, want, flow.Backward, flow.Forward)
					})
				}
			}
		}
	}
}

func TestFieldLimitSurvivesReload(t *testing.T) {
	// Each additional Go pointer selector consumes a payload
	// projection and a field projection. 128 selectors reach depth 255.
	for _, depth := range []int{8, 128, 129, 255, 256} {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			name := uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			defer ssaapi.ProgramCache.Remove(name)
			code := "package p\ntype Node struct{next *Node}\nfunc leaf(n *Node)*Node{return n" + strings.Repeat(".next", depth) + "}\n"
			p, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO), ssaapi.WithEnableCache(false), ssaapi.WithProgramName(name))
			require.NoError(t, err)
			check := func(p *ssaapi.Program) {
				t.Helper()
				d := p.Program.CompileDiagnostics()
				require.Equal(t, depth > 128, d.MemberLimits != 0, "%+v", d)
				require.Equal(t, depth > 128, d.Incomplete(), "%+v", d)
				r, err := p.SyntaxFlowWithError(`leaf as $f`)
				require.NoError(t, err)
				require.NotEmpty(t, r.GetValues("f"))
				require.Equal(t, depth > 128, r.IsIncomplete())
			}
			check(p)
			p.Close()
			ssaapi.ProgramCache.Remove(name)
			q, err := ssaapi.FromDatabase(name)
			require.NoError(t, err)
			defer q.Close()
			check(q)
		})
	}
}

func TestFieldSnapshotOrder(t *testing.T) {
	decl := `package item
 type Batch struct{ inner Record }
 type Record struct{ first,second int }
 func origin()int{return 4}
 func observe(n int){}
 func pick(p Batch)int{return p.inner.first}
 `
	relay := `package item
 func route(p Batch)int{return send(p)}
 func send(q Batch)int{return pick(q)}
 `
	for _, want := range []bool{false, true} {
		lit := "origin(),1"
		if !want {
			lit = "1,origin()"
		}
		use := "package item\nfunc run(){p:=Batch{Record{" + lit + "}};observe(route(p))}"
		for i, order := range [][]string{{relay, decl, use}, {use, relay, decl}, {use, decl, relay}, {decl, relay, use}} {
			t.Run(fmt.Sprintf("%d/%t", i, want), func(t *testing.T) {
				files := map[string]string{"a.go": order[0], "b.go": order[1], "c.go": order[2]}
				flow.CheckFiles(t, ssaconfig.GO, files, want, flow.Backward, flow.Forward)
			})
		}
	}
}
