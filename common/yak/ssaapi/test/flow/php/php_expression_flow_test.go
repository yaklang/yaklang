package php_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestPHPExpressionFlow(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"arrow-first", "$f=fn($x,$y)=>$x; observe($f($v,1));", true},
		{"arrow-static", "$f=static fn($x,$y)=>$y; observe($f(1,$v));", true},
		{"arrow-other", "$f=fn($x,$y)=>$x; observe($f(1,$v));", false},
		{"arrow-attr", "$f=#[A] static fn($x)=>$x; observe($f($v));", true},
		{"arrow-ref", "$f=fn&(&$x)=>$x; observe($f($v));", true},
		{"arrow-default", "$f=fn($x=3)=>$x; observe($f());", false},
		{"arrow-capture", "$f=fn()=>$v; observe($f());", true},
		{"arrow-old", "$f=fn()=>$v; $v=0; observe($f());", true},
		{"arrow-later", "$x=0; $f=fn()=>$x; $x=$v; observe($f());", false},
		{"arrow-param", "$f=fn($v)=>$v; observe($f(1));", false},
		{"arrow-nested", "$f=fn()=>fn()=>$v; $g=$f(); $v=0; observe($g());", true},
		{"arrow-nested-later", "$x=0; $f=fn()=>fn()=>$x; $g=$f(); $x=$v; observe($g());", false},
		{"arrow-shadow", "$f=fn($v)=>fn()=>$v; $g=$f(5); observe($g());", false},
		{"closure-reassign", "$f=function()use($v){$v=3;return $v;}; $f(); observe($v);", true},
		{"closure-overwrite-inside", "$f=function()use($v){$v=3;return $v;}; observe($f());", false},
		{"reserved-instance", "$o=new class{function include($m){return $m;}}; observe($o->include($v));", true},
		{"reserved-instance-unused", "$o=new class{function include($m){return 3;}}; observe($o->include($v));", false},
		{"index-read", "$f=fn($p)=>[0,$p]; observe($f($v)[1]);", true},
		{"index-read-sibling", "$f=fn($p)=>[$p,0]; observe($f($v)[1]);", false},
		{"nested-index", "$f=fn($p)=>['q'=>[0,$p]]; observe($f($v)['q'][1]);", true},
		{"nested-index-sibling", "$f=fn($p)=>['q'=>[0,$p]]; observe($f($v)['q'][0]);", false},
		{"chain-outer", "$f=fn($p)=>fn($q)=>$p; observe($f($v)(2));", true},
		{"chain-inner", "$f=fn($p)=>fn($q)=>$q; observe($f(3)($v));", true},
		{"chain-ignored", "$f=fn($p)=>fn($q)=>$q; observe($f($v)(2));", false},
		{"chain-ignored-inner", "$f=fn($p)=>fn($q)=>$p; observe($f(3)($v));", false},
		{"prefix-index", "$f=fn($p)=>[$p,0]; observe(++$f($v)[0]);", true},
		{"prefix-sibling", "$f=fn($p)=>[$p,0]; observe(++$f($v)[1]);", false},
		{"postfix-index", "$f=fn($p)=>[0,$p]; observe($f($v)[1]--);", true},
		{"postfix-sibling", "$f=fn($p)=>[0,$p]; observe($f($v)[0]--);", false},
		{"postfix-record", "$f=fn($p)=>['v'=>$p]; observe($f($v)['v']++);", true},
		{"property-read", "$f=fn($p)=>(object)['v'=>$p]; observe($f($v)->v);", true},
		{"property-read-sibling", "$f=fn($p)=>(object)['v'=>$p,'w'=>0]; observe($f($v)->w);", false},
		{"postfix-property", "$f=fn($p)=>(object)['v'=>$p]; observe($f($v)->v++);", true},
		{"postfix-constant", "$f=fn($p)=>(object)['v'=>0]; observe($f($v)->v++);", false},
		{"arrow-write", "$f=fn()=>($v=0); $f(); observe($v);", true},
		{"closure-old", "$f=function()use($v){return $v;}; $v=0; observe($f());", true},
		{"closure-later", "$x=0; $f=function()use($x){return $x;}; $x=$v; observe($f());", false},
		{"closure-without-use", "$f=function(){return $v;}; observe($f());", false},
		{"closure-by-ref", "$x=0; $f=function()use(&$x){return $x;}; $x=$v; observe($f());", true},
		{"closure-by-ref-overwrite", "$f=function()use(&$v){return $v;}; $v=0; observe($f());", false},
		{"reference-kept", "$f=function()use(&$v){return $v;}; $x=1; observe($f());", true},
		{"reference-second", "$x=0; $f=function()use(&$x){return $x;}; $f(); $x=$v; observe($f());", true},
		{"reference-first", "$x=0; $f=function()use(&$x){return $x;}; $i=$f(); $x=$v; $f(); observe($i);", false},
		{"reference-write", "$x=0; $f=function($p)use(&$x){$x=$p;}; $f($v); observe($x);", true},
		{"reference-clear", "$f=function()use(&$v){$v=0;}; $f(); observe($v);", false},
		{"reference-nested", "$x=$v; $f=function()use(&$x){return $x;}; $g=function($x)use($f){return $f();}; observe($g(0));", true},
		{"reference-nested-alias", "$x=0; $f=function()use(&$x){return $x;}; $g=function($x)use($f){return $f();}; observe($g($v));", false},
		{"referenced-unused", "$x=0; $f=function()use(&$x){return 5;}; $x=$v; observe($f());", false},
		{"referenced-overwrite-local", "$f=function()use(&$v){$v=7;return $v;}; observe($f());", false},
		{"reference-read-then-write", "$f=function()use(&$v){$t=$v;$v=1;return $t;}; observe($f());", true},
		{"reference-second-clear", "$f=function()use(&$v){return $v;}; $f(); $v=0; observe($f());", false},
		{"separate-captures", "$x=0; $f=function()use($x,&$v){return $x;}; $x=$v; observe($f());", false},
		{"both-captures", "$x=0; $f=function()use($x,&$v){return $v;}; $x=$v; observe($f());", true},
		{"closure-attr", "$f=#[A] function($x){return $x;}; observe($f($v));", true},
		{"match", "observe(match(2){1=>3,2=>$v,default=>0});", true},
		{"match-labels", "observe(match(2){1,2=>$v,default=>0});", true},
		{"match-other", "observe(match(2){1=>$v,default=>0});", false},
		{"match-default", "observe(match(2){default=>$v,1=>0});", true},
		{"match-before", "observe(match(2){default=>$v,2=>0});", false},
		{"match-strict", "observe(match(2){'2'=>$v,default=>0});", false},
		{"match-boolean", "observe(match(true){1=>$v,default=>0});", false},
		{"match-float", "observe(match(2){2.0=>$v,default=>0});", false},
		{"match-first", "observe(match(2){2=>0,2=>$v,default=>0});", false},
		{"match-dynamic", "observe(match($n){1=>$v,default=>3});", true},
		{"match-nested", "observe(match(2){2=>match(1){1=>$v},default=>3});", true},
		{"yield", "$x=(yield observe($v));", true},
		{"yield-key", "$x=(yield observe($v)=>3);", true},
		{"yield-value", "$x=(yield 1=>observe($v));", true},
		{"yield-from", "$x=(yield from observe($v));", true},
		{"yield-separate", "$x=(yield $v); observe($x);", false},
		{"octal-match", "observe(match(0_124){84=>$v,default=>2});", true},
		{"octal-decimal", "observe(match(0_124){124=>$v,default=>2});", false},
		{"unicode", "$élément=$v;observe($élément);", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := `<?php
function origin(){return 42;}
function observe($v){return [$v];}
function run($n) {
    $v=origin();
` + tc.body + "\n}\n"
			flow.CheckQueries(t, ssaconfig.PHP, "sample.php", code, tc.want, flow.Backward, flow.Forward)
		})
	}
}
