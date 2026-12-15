package ssaapi

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
	"github.com/yaklang/yaklang/common/yak/yaklang"
)

func Test_Phi_WithGoto(t *testing.T) {
	code := `package main

		func test(enabled bool) {
			a := 1
			if enabled {
				a = 5
				goto end
			}else{
				b := a // not phi
		end:
				c := a // phi
			}
		}
`
	ssatest.CheckWithName("phi-with-goto", t, code, func(prog *ssaapi.Program) error {
		prog.Show()
		phis := prog.SyntaxFlow("c as $c").GetValues("c")
		nophis := prog.SyntaxFlow("b as $b").GetValues("b")
		phi := phis[0]
		nophi := nophis[0]

		_, ok := ssa.ToPhi(phi.GetSSAInst())
		if !ok {
			t.Fatal("not phi")
		}
		_, ok = ssa.ToPhi(nophi.GetSSAInst())
		if ok {
			t.Fatal("is phi")
		}

		return nil
	}, ssaapi.WithLanguage(ssaconfig.GO))

}

func Test_Phi_WithGoto_inLoop(t *testing.T) {
	// Both paths are feasible. With fewer than two iterations the first
	// call sees 1. The assignment of 2 jumps directly to the second call.
	const code = `package main
func println(v int) {}
func route(n int) {
 a := 1
 for i:=0; i<n; i++ {
   if i==1 {
    a=2
    goto label1
   }
 }
 println(a)
label1:
 println(a)
}
`
	ssatest.CheckWithName("phi-with-goto-in-loop", t, code, func(prog *ssaapi.Program) error {
		res, err := prog.SyntaxFlowWithError("println(* as $a,)")
		require.NoError(t, err)
		require.Empty(t, res.GetErrors())
		require.False(t, res.IsIncomplete())
		args := res.GetValues("a")
		require.Len(t, args, 2)
		var arrived *ssa.Phi
		for _, value := range args {
			if phi, ok := ssa.ToPhi(value.GetSSAInst()); ok {
				require.Nil(t, arrived)
				arrived = phi
			} else {
				require.EqualValues(t, 1, value.GetConstValue())
			}
		}
		require.NotNil(t, arrived)
		require.Len(t, arrived.GetBlock().Preds, 2)
		require.Len(t, arrived.Edge, 2)
		for idx, id := range arrived.Edge {
			value, ok := arrived.GetValueById(id)
			require.True(t, ok)
			c, ok := ssa.ToConstInst(value)
			require.True(t, ok)
			require.EqualValues(t, idx+1, c.GetRawValue())
		}
		require.LessOrEqual(t, len(arrived.GetControlFlowConditions()), 1)
		return nil
	}, ssaapi.WithLanguage(ssaconfig.GO))
}

func Test_MemberCall_WithPhi(t *testing.T) {
	code := `package main
	
	func main() {
		a := function1()
		if b {
			a = function2()
		}
		
		a.test()
	}
`
	t.Run("member-call-with-phi", func(t *testing.T) {
		ssatest.CheckSyntaxFlow(t, code, `
		function1() as $entry
		$entry.test as $output
`, map[string][]string{
			"entry":  {"Undefined-function1()"},
			"output": {"Undefined-a.test"},
		}, ssaapi.WithLanguage(ssaconfig.GO))
	})

	code = `package main

	func main() {
		a := function1()
		if b {
			if c {
				a = function2()
			}else{
				a = function3()
			}
			a.test()
		}
		a.test()
	}
`
	t.Run("member-call-with-phi-ex", func(t *testing.T) {
		ssatest.CheckSyntaxFlow(t, code, `
		function1() as $entry
		$entry.test as $output
`, map[string][]string{
			"entry":  {"Undefined-function1()"},
			"output": {"Undefined-a.test"},
		}, ssaapi.WithLanguage(ssaconfig.GO))
	})

	code = `package main

	func main() {
		a := function1()
		if b {
			a = function2()
			a.test(2)
		}
		a.test(1)
	}
`
	t.Run("member-call-and-param-with-phi", func(t *testing.T) {
		ssatest.CheckSyntaxFlow(t, code, `
		function1() as $f1
		function2() as $f2

		$f1.test(, * #-> as $output1) 
		$f2.test(, * #-> as $output2) 
`, map[string][]string{
			"output1": {"1"},
			"output2": {"1", "2"},
		}, ssaapi.WithLanguage(ssaconfig.GO))
	})

	code = `package main

	func main() {
		a := function1() // 1 5
		if b {
			a.test(1)
			a = function2() // 2 4 5
			if c {
				a.test(2)
				if d {
					a = function3() // nil
				}
				a = function4() // 3 4 5
				a.test(3)
			}
			a.test(4)
		}
		a.test(5)
	}
`
	t.Run("member-call-with-phi-complex", func(t *testing.T) {
		ssatest.CheckSyntaxFlow(t, code, `
		function1() as $f1
		function2() as $f2
		function3() as $f3
		function4() as $f4

		$f1.test(, * #-> as $output1) 
		$f2.test(, * #-> as $output2) 
		$f3.test(, * #-> as $output3) 
		$f4.test(, * #-> as $output4) 
`, map[string][]string{
			"output1": {"1", "5"},
			"output2": {"2", "4", "5"},
			"output4": {"3", "4", "5"},
		}, ssaapi.WithLanguage(ssaconfig.GO))
	})
}

func Test_ImportPackage_WithPhi(t *testing.T) {
	code := `package main

	import "github.com/your/template"

	func main() {
		t, err := template.New().Parse()
		if err != nil {
			t, err = template.New().Parse()
		}
		t.Execute(w, messages)
	}`

	t.Run("import-package-with-phi", func(t *testing.T) {
		ssatest.CheckSyntaxFlow(t, code, `
		template?{<fullTypeName>?{have: 'github.com/your/template'}} as $entry;
		$entry.New() as $new;
		$new.Parse()<getMembers> as $tmp 
		$tmp.Execute(, * #-> as $sink);
		`, map[string][]string{
			"sink": {"Undefined-w", "Undefined-messages"},
		}, ssaapi.WithLanguage(ssaconfig.GO))
	})
}

func Test_PhiType(t *testing.T) {
	code := `package main

	func main() {
		encodePayload,err = codec.AESCBCEncrypt("", "", "")
		if err {
			// panic("codec AES CBC Encrypt error")
            return 
		}	
        print(encodePayload)
	}`

	symbol := yaklang.New().GetFntable()
	opts := make([]ssaconfig.Option, 0)
	tmp := reflect.TypeOf(make(map[string]interface{}))
	for name, item := range symbol {
		itype := reflect.TypeOf(item)
		if itype == tmp {
			opts = append(opts, ssaapi.WithExternLib(name, item.(map[string]interface{})))
		}
	}
	opts = append(opts, ssaapi.WithLanguage(ssaconfig.GO))

	ssatest.Check(t, code, func(prog *ssaapi.Program) error {
		prog.Show()
		res, err := prog.SyntaxFlowWithError(`
		print( * as $para)
		$para<typeName()> as $typeName 
		`)
		require.NoError(t, err)
		typeName := res.GetValues("typeName")
		// typeName
		require.True(t, len(typeName) == 1)
		require.Equal(t, typeName[0].String(), "\"bytes\"")

		return nil
	}, opts...)
}

func TestPhi_in_loop(t *testing.T) {
	t.Skip()
	ruleNewJSON := `
new() as $f
$f.JSON as $a
*.JSON as $b
`
	ruleGinJSON := `
gin.Context as $f
$f.JSON as $a
*.JSON as $b
`
	// want: SyntaxFlow 捕获变量名 -> 预期匹配数量
	cases := []struct {
		name string
		code string
		rule string
		want map[string]int
	}{
		{
			name: "If return",
			code: `package api

		func GetUserEmail() {
			f := new()

			if err != nil {
				f.JSON(1)
				return
			}
			for row.Next() {
				if err != nil {
					f.JSON(2)
				}
			}

			f.JSON(3)
		}
		`,
			rule: ruleNewJSON,
			// 这里没有 phi，f 只有一个值（return 对 call 类型有特殊处理）
			want: map[string]int{"f": 1, "a": 2, "b": 2},
		},
		{
			name: "If return inside loop",
			code: `package api

		func GetUserEmail() {
			f := new()

			if err != nil {
				f.JSON(1)
				return
			}
			for row.Next() {
				if err != nil {
					f.JSON(2)
					return
				}
			}

			f.JSON(3)
		}
		`,
			rule: ruleNewJSON,
			want: map[string]int{"f": 1, "a": 1, "b": 3},
		},
		{
			name: "If phi inside loop",
			code: `package api

		func GetUserEmail() {
			f := new()

			if err != nil {
				f.JSON(1)
				f = new2()
			}

			f.JSON(2)
			for row.Next() {
				if err != nil {
					f.JSON(3)
				}
			}

			f.JSON(4)
		}
		`,
			rule: ruleNewJSON,
			want: map[string]int{"f": 1, "a": 2, "b": 2},
		},
		{
			name: "If return in param",
			code: `package api

import (
	"github.com/gin-gonic/gin"
)

func GetUserEmail(f *gin.Context) {
	if err != nil {
		f.JSON(1)
		return
	}

	f.JSON(2)
	for row.Next() {
		if err != nil {
			f.JSON(3)
		}
	}

	f.JSON(4)
}
`,
			rule: ruleGinJSON,
			want: map[string]int{"f": 3, "a": 4, "b": 4},
		},
		{
			name: "If return inside loop in param",
			code: `package api

import (
	"github.com/gin-gonic/gin"
)

func GetUserEmail(f *gin.Context) {
	if err != nil {
		f.JSON(1)
		return
	}

	f.JSON(2)
	for row.Next() {
		if err != nil {
			f.JSON(3)
			return
		}
	}

	f.JSON(4)
}
`,
			rule: ruleGinJSON,
			want: map[string]int{"f": 2, "a": 2, "b": 4},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ssatest.CheckResult(t, tc.code, tc.rule, func(res *ssaapi.SyntaxFlowResult) {
				res.Show()
				for varName, wantLen := range tc.want {
					require.Len(t, res.GetValues(varName), wantLen, varName)
				}
			}, nil, []ssaconfig.Option{ssaapi.WithLanguage(ssaconfig.GO)})
		})
	}
}

func TestPhi_in_loop_real(t *testing.T) {
	t.Skip()
	rule := `
gin.Context as $input
$input.JSON as $a
*.JSON as $b
`
	emailAPIPreamble := `package api

import (
	"database/sql"
	"fmt"

	"github.com/gin-gonic/gin"
)

type emailResponse struct {
	ID    int
	Email string
}

func SqliteConn() *sql.DB {
	db, err := sql.Open("sqlite3", "sql.db")
	if err != nil {
		fmt.Println(err)
	}
	return db
}

`

	cases := []struct {
		name string
		code string
		want map[string]int
	}{
		{
			name: "If",
			code: emailAPIPreamble + `func GetUserEmail(c *gin.Context) {
	db := SqliteConn()
	defer db.Close()

	sql := "SELECT id,email FROM user;"
	row, err := db.Query(sql)
	if err != nil {
		fmt.Println(err.Error())
		c.JSON(400, gin.H{"code": 400, "msg": "query error!"})
		return
	}
	var emailResponseSlice []emailResponse

	c.JSON(200, gin.H{"code": 200, "data": emailResponseSlice})
}
`,
			want: map[string]int{"input": 2, "a": 2, "b": 2},
		},
		{
			name: "If-For",
			code: emailAPIPreamble + `func GetUserEmail(c *gin.Context) {
	db := SqliteConn()
	defer db.Close()

	sql := "SELECT id,email FROM user;"
	row, err := db.Query(sql)
	if err != nil {
		fmt.Println(err.Error())
		c.JSON(400, gin.H{"code": 400, "msg": "query error!"})
		return
	}
	var emailResponseSlice []emailResponse
	for row.Next() {
		var email emailResponse
		err := row.Scan(&email.ID, &email.Email)
		if err != nil {
			fmt.Println(err.Error())
			c.JSON(400, gin.H{"code": 400, "msg": "scan error!"})
		}
		emailResponseSlice = append(emailResponseSlice, email)
	}

	c.JSON(200, gin.H{"code": 200, "data": emailResponseSlice})
}
`,
			want: map[string]int{"input": 3, "a": 3, "b": 3},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ssatest.CheckResult(t, tc.code, rule, func(res *ssaapi.SyntaxFlowResult) {
				res.Show()
				for varName, wantLen := range tc.want {
					require.Len(t, res.GetValues(varName), wantLen, varName)
				}
			}, nil, []ssaconfig.Option{ssaapi.WithLanguage(ssaconfig.GO)})
		})
	}
}
