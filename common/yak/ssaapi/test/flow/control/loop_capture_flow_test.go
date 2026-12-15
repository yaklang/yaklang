package control_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// An omitted projection must not delete a live static key or introduce a
// dependency on a different variable from the enclosing loop.
func TestRangeProjectionFlow(t *testing.T) {
	const goLibrary = `package demo
func origin() int { return 7 }
func observe(v int) {}
`
	const phpLibrary = `<?php
function origin() {return 7;}
function observe($v) {}
`
	for _, tc := range []struct {
		name               string
		lang               ssaconfig.Language
		file, body         string
		positive, negative string
	}{
		{"go-index", ssaconfig.GO, "run.go", `package demo
func run(values []int) {
 item := origin()
 for i := range values { f := func(){observe(PICK)}; f(); _=i }
 _ = item
}`, "item", "i"},
		{"go-reuse", ssaconfig.GO, "run.go", `package demo
func run(values []int) {
 var i int
 item := origin()
 for i = range values { observe(PICK) }
 _ = item; _ = i
}`, "item", "i"},
		{"go-capture", ssaconfig.GO, "run.go", `package demo
func run(values []int) {
 item:=origin()
 for i:=range values { for j:=range values { func(){observe(PICK)}(); _=j }; _=i }
 _=item
}`, "item", "j"},
		{"php-value", ssaconfig.PHP, "run.php", phpLibrary + `$item=origin(); $values=['code'=>PICK]; foreach($values as $curr){ observe($curr); }`, "$item", "0"},
		{"php-key-value", ssaconfig.PHP, "run.php", phpLibrary + `$values=['code'=>origin()]; foreach($values as $k=>$curr){ observe(PICK); }`, "$curr", "$k"},
		{"php-inline", ssaconfig.PHP, "run.php", phpLibrary + `$item=origin(); foreach([PICK] as $curr){ observe($curr); }`, "$item", "4"},
		{"yak-index", ssaconfig.Yak, "run.yak", `item=origin()
values=[5,6]
for i := range values {observe(PICK)}`, "item", "i"},
		{"yak-reuse", ssaconfig.Yak, "run.yak", `item=origin()
values=[5,6]
i=0
for i = range values {observe(PICK)}`, "item", "i"},
		{"yak-nested", ssaconfig.Yak, "run.yak", `item=origin()
values=[5,6]
for i := range values {for j := range values {observe(PICK)}}`, "item", "j"},
	} {
		for _, want := range []bool{false, true} {
			v, label := tc.negative, "independent"
			if want {
				v, label = tc.positive, "dependent"
			}
			t.Run(tc.name+"/"+label, func(t *testing.T) {
				files := map[string]string{tc.file: strings.ReplaceAll(tc.body, "PICK", v)}
				if tc.lang == ssaconfig.GO {
					files["api.go"] = goLibrary
				}
				flow.CheckFiles(t, tc.lang, files, want, flow.Backward, flow.Forward)
			})
		}
	}
}
