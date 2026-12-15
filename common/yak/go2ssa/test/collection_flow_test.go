package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestKeyedSequenceIndexesAndOverwrite(t *testing.T) {
	ssatest.CheckPrintlnValue(`package main
type Inner struct { Values []string }
type Outer struct { Inner }
func main() {
	o := Outer{Inner: Inner{Values: []string{4: "first", "next", 1: "reset", "after"}}}
	o.Values[4] = "changed"
	println(o.Inner.Values[4])
	println(o.Values[5])
	println(o.Values[1])
	println(o.Values[2])
	m := map[string]string{"a": "old", "b": "other"}
	m["a"] = "new"
	println(m["a"])
	println(m["b"])
}`, []string{`"changed"`, `"next"`, `"reset"`, `"after"`, `"new"`, `"other"`}, t)
}

func TestBuilderContentThroughFormatAndReset(t *testing.T) {
	code := `package main
import text "strings"
import "fmt"
func main() {
	var b text.Builder
	println(b.String())
	b.WriteString(fmt.Sprintf("%s", "before"))
	println(b.String())
	b.Reset()
	b.WriteString("after")
	println(b.String())
}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO))
	require.NoError(t, err)
	calls := prog.Ref("println").GetUsers()
	require.Len(t, calls, 3)
	require.Equal(t, "", calls[0].GetOperand(1).GetConstValue())
	first := calls[1].GetOperand(1).GetTopDefs().String()
	require.Contains(t, first, "before")
	require.Equal(t, "after", calls[2].GetOperand(1).GetConstValue())
}

func TestPromotedMethodThroughClosure(t *testing.T) {
	code := `package main
type Inner struct { Text string }
func (i Inner) Read() string { return i.Text }
type Envelope struct { Inner }
func main() {
	e := Envelope{Inner: Inner{Text: "payload"}}
	callback := func(prefix string) string { return prefix + e.Read() }
	println(callback("prefix"))
}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`println(* #-> as $origin)`)
	require.NoError(t, err)
	origins := result.GetValues("origin").String()
	require.Contains(t, origins, "prefix")
	require.Contains(t, origins, "payload")
}

func TestConstantBranchAndShadowedBoolean(t *testing.T) {
	code := `package main
func use(false bool) {
	if false { println(3) } else { println(4) }
}
func main() {
	value := 0
	if false { println(1) } else if true { value = 2 } else { println(5) }
	println(value)
}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`println(* #-> as $origin)`)
	require.NoError(t, err)
	var values []string
	for _, v := range res.GetValues("origin") {
		values = append(values, v.String())
	}
	require.ElementsMatch(t, []string{"2", "3", "4"}, values)
}

func TestUnknownCallThroughRecordPointer(t *testing.T) {
	for _, tc := range []struct {
		name, stmt string
		reachable  bool
	}{
		{"external", "api.Fill(&x)", true},
		{"alias", "p := &x; api.Fill(p)", true},
		{"method", "api.New().Fill(&x)", true},
		{"local write", "fill(&x)", true},
		{"local read", "read(&x)", false},
		{"by value", "api.Fill(x)", false},
		{"other object", "var y Record; api.Fill(&y)", false},
		{"overwritten", `api.Fill(&x); x.Name = ""`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := ssaapi.Parse(`package p
import "example/api"
type Record struct { Name string }
func read(r *Record) {}
func fill(r *Record) { r.Name = "filled" }
func f() {
	var x Record
	before := x.Name
	`+tc.stmt+`
	if before != "" { println(1) }
	if x.Name == "" { return }
	println(2)
}`, ssaapi.WithLanguage(ssaconfig.GO))
			require.NoError(t, err)
			defer prog.Close()
			result, err := prog.SyntaxFlowWithError(`println(* as $observed)`)
			require.NoError(t, err)
			require.False(t, result.IsIncomplete())
			if tc.reachable {
				require.Len(t, result.GetValues("observed"), 1)
				require.Equal(t, "2", result.GetValues("observed")[0].String())
			} else {
				require.Empty(t, result.GetValues("observed"))
			}
		})
	}
}
