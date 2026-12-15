package scripting_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestShellOutputFlow(t *testing.T) {
	const prelude = `origin() { echo hello; }
observe() { : "$1"; }
line() { echo "$1"; }
twice() { line "$1"; }
field() { echo "$2"; }
tally() { echo "$#"; }
joined() { echo "$*"; }
pass() { line "$@"; }
sample() {
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"folded output", `out=$(origin); observe "$out"`, true},
		{"status", `out=$(origin); observe "$?"`, false},
		{"unused tail", `ignore() { echo gray; }; observe "$(ignore 1 "$(origin)")"`, false},
		{"parameter", `observe "$(field gray "$(origin)")"`, true},
		{"unread", `observe "$(field "$(origin)" gray)"`, false},
		{"missing", `observe "$(field "$(origin)")"`, false},
		{"count", `observe "$(tally "$(origin)")"`, false},
		{"joined", `observe "$(joined gray "$(origin)")"`, true},
		{"forwarded list", `observe "$(pass "$(origin)")"`, true},
		{"nested calls", `observe "$(twice "$(origin)")"`, true},
		{"separate calls", `old=$(twice "$(origin)"); observe "$(twice gray)"`, false},
		{"dynamic local function", `local label=line; observe "$($label "$(origin)")"`, true},
		{"reference write", `local color=gray; local -n alias=color; alias=$(origin); observe "$color"`, true},
		{"reference read", `local color=gray; local -n alias=color; color=$(origin); observe "$alias"`, true},
		{"unrelated binding", `local a=gray b=blue; local -n alias=b; alias=$(origin); observe "$a"`, false},
		{"equal strings", `if test "$1"; then x=hello; else x=$(origin); fi; observe "$x"`, true},
		{"known guard", `x=gray; [ 7 -ge 3 ] || x=$(origin); observe "$x"`, false},
		{"unknown guard", `x=gray; [ "$1" -ge 3 ] || x=$(origin); observe "$x"`, true},
		{"string guard", `x=gray; test "left" = "right" || x=$(origin); observe "$x"`, true},
		{"second write", `local x=gray; if test "$1"; then x=$(origin); else x=red; fi; if test "$2"; then x=green; else x=blue; fi; observe "$x"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.BASH, "demo.sh", prelude+tc.body+"\n}\nsample \"$@\"\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}

func TestShellArithmeticStorage(t *testing.T) {
	const prelude = `origin(){ printf '11'; }
observe(){ printf '%s' "$1"; }
`
	for _, tc := range []struct{ name, body string }{
		{"write", `tag=1; v1=$b; (( v$tag = a )); observe "$v1"`},
		{"read", `tag=n; n_x=$a; n_y=$b; observe "$(( ${tag}_x+3 ))"`},
		{"increment", `tag=3; v3=$a; (( v$tag++ )); observe "$v3"`},
		{"index", `v=("$b" 2); (( v[1] = a )); observe "${v[1]}"`},
		{"index once", `n=1; v=("$b" 2); (( v[n++] = a )); observe "${v[1]}:$n"`},
		{"compound", `tag=4; v4=("$b" "$a"); (( v$tag[1]+=3 )); observe "${v4[1]}"`},
		{"append", `v=([1]="$a" [1]+=3 [0]="$b"); observe "${v[1]}"`},
		{"associative", `declare -A v; v=([key]="$b" [key]+="$a"); observe "${v[key]}"`},
		{"indexed overwrite", `v=([0]="$b" [0]="$a"); observe "${v[0]}"`},
		{"associative overwrite", `declare -A v; v=([key]="$b" [key]="$a"); observe "${v[key]}"`},
		{"append sparse", `v=([2]="$b" [0]=2); v+=("$a"); observe "${v[3]}"`},
		{"retain earlier", `v=([1]="$b" [2]="$a"); v+=([1]=3); observe "${v[2]}"`},
		{"append scalar", `v=$b; v+=("$a"); observe "${v[1]}"`},
		{"append associative", `declare -A v; v=([k]="$a" [m]="$b"); v+=([k]+=3 [k]+=4); observe "${v[k]}"`},
		{"append twice", `v=([2]="$a" [1]="$b"); v+=([2]+=3 [2]+=4); observe "${v[2]}"`},
		{"positional write", `setmark(){ local key=$1; : $(( ${key}_x = $2 )); }; setmark red "$a"; setmark sky "$b"; observe "$red_x"`},
		{"positional read", `load(){ local key=$1; res=$(( ${key}_r )); }; q_r=$a; r_r=$b; load q; observe "$res"`},
		{"positional copy", `cpvar(){ local dst=$1 src=$2; (( ${dst}_x = ${src}_x )); }; c_x=$b; d_x=$a; cpvar c d; observe "$c_x"`},
		{"positional overwrite", `store(){ local tag=$1; (( ${tag}_x = $2 )); }; store u "$b"; store u "$a"; observe "$u_x"`},
		{"fixed base", `observe "$(( 10#$a ))"`},
		{"fixed base braces", `observe "$(( 16#${a} ))"`},
		{"radix", `r=10; observe "$(( ${r}#$a ))"`},
		{"empty", `(( )); z=$(( )); observe "$a:$z"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range []bool{true, false} {
				init := `a=$(origin); b=7; `
				if !want {
					init = `a=7; b=$(origin); `
				}
				flow.CheckQueries(t, ssaconfig.BASH, "demo.sh", prelude+init+tc.body+"\n", want, flow.Backward, flow.Forward)
			}
		})
	}
}

func TestShellArithmeticUnresolvedName(t *testing.T) {
	for _, src := range []string{
		`(( v$unknown = 3 ))`,
		`save(){ local key=$1; (( v$key = 3 )); }; save "$unknown"`,
		`save(){ local key=$1; (( v$key = 3 )); }`,
		`save(){ local key=$1 v1; (( v$key = 3 )); }; save 1`,
	} {
		t.Run(src, func(t *testing.T) {
			parse := func(name string) (*ssaapi.Program, error) {
				return ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.BASH), ssaapi.WithMemory(name == ""), ssaapi.WithProgramName(name), ssaapi.WithEnableCache(false))
			}
			p, err := parse("")
			require.NoError(t, err)
			require.True(t, p.Program.CompileDiagnostics().Incomplete())
			p.Close()
			name := uuid.NewString()
			defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			defer ssaapi.ProgramCache.Remove(name)
			db, err := parse(name)
			require.NoError(t, err)
			before := db.Program.CompileDiagnostics()
			require.True(t, before.Incomplete())
			db.Close()
			ssaapi.ProgramCache.Remove(name)
			loaded, err := ssaapi.FromDatabase(name)
			require.NoError(t, err)
			defer loaded.Close()
			require.True(t, loaded.IsFromDatabase())
			require.Equal(t, before, loaded.Program.CompileDiagnostics())
		})
	}
}
