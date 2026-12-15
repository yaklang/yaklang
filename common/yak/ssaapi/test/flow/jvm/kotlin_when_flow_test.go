package jvm_test

import (
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
	"strings"
	"testing"
)

func TestKotlinWhenAndCastFlow(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"declared subject", "val answer = when (val saved = input) { else -> saved }", true},
		{"outer name survives", "val saved = input\n when(val saved=3){else->saved}\n val answer = saved", true},
		{"shadowed name", "val saved = input\n val answer = when(val saved=3){else->saved}", false},
		{"guard succeeds", "val answer=when(1){1 if true -> input; else -> 2}", true},
		{"guard fails", "val answer=when(1){1 if false -> input; else -> 2}", false},
		{"guard can fall through", "val answer=when(1){1 if false -> 2; else -> input}", true},
		{"unmatched condition", "val answer=when(1){2 if true -> input; else -> 2}", false},
		{"named guard", "val answer=when(val n=3){3 if n==3 -> input; else -> 2}", true},
		{"named guard fails", "val answer=when(val n=3){3 if n==4 -> input; else -> 2}", false},
		{"ordinary rebinding", "val field: Int\n field=input\n val answer=field", true},
		{"ordinary overwrite", "val field: Int\n field=42\n val answer=field", false},
		{"casts", "val answer=input as Any as Int", true},
		{"unused cast", "val ignored=input as Any as Int\n val answer=7", false},
		{"cast alias", "val copy=input as Number as Int\n val answer=copy+2", true},
		{"inferred parameter", "val apply:(Int)->Int=fun(x)=x+2\n val answer=apply(input)", true},
		{"constant function", "val apply:(Int)->Int=fun(x)=42\n val answer=apply(input)", false},
		{"trailing comma", "val apply:(Int,Int,)->Int=fun(x:Int,y,)=y\n val answer=apply(3,input)", true},
		{"wrong position", "val apply:(Int,Int,)->Int=fun(x:Int,y,)=y\n val answer=apply(input,3)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckFiles(t, ssaconfig.KOTLIN, map[string]string{
				"api/Read.kt": "package sample\nfun origin():Int=11\nfun observe(x:Int) {}",
				"app/Main.kt": "package sample\nfun run(){\n val input=origin()\n " + tc.body + "\n observe(answer)\n}",
			}, tc.want, flow.Backward, flow.Forward)
		})
	}
}

func TestKotlinBackingFieldFlow(t *testing.T) {
	for _, declaration := range []string{
		"val item: Int\n   field = first",
		"val item: Int\n   field: Int = first + 1",
		"val copy = first\n val item: Int\n   field = copy",
	} {
		for _, args := range []string{"source, 3", "3, source"} {
			t.Run(declaration+"/"+args, func(t *testing.T) {
				flow.CheckFiles(t, ssaconfig.KOTLIN, map[string]string{
					"model/Box.kt": "package model\nclass Box(first:Int,second:Int) {\n " + declaration + "\n}",
					"app/Main.kt": `package app
import model.Box
fun origin() = 7
fun observe(x:Int) {}
fun run() { val source=origin(); observe(Box(` + args + `).item) }`,
				}, strings.HasPrefix(args, "source"), flow.Backward, flow.Forward)
			})
		}
	}
}
