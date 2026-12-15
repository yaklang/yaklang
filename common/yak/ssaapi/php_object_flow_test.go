package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestPHPConstructorPromotion(t *testing.T) {
	for _, tc := range []struct{ name, ctor, read, init string }{
		{"explicit", "public $x;public $y;public function __construct($a,$b){$this->x=$a;$this->y=$b;}", "$point->x", "new Pair($a,$b)"},
		{"promoted", "public function __construct(public int $x, public int $y){}", "$point->x", "new Pair($a,$b)"},
		{"second", "public function __construct(public int $x, public int $y){}", "$point->y", "new Pair($b,$a)"},
		{"default", "public function __construct(public int $x, public int $y=4){}", "$reader->pick($point)", "new Pair($a)"},
		{"overwritten", "public function __construct(public int $x,public int $y){$this->x=$y;}", "$reader->pick($point)", "new Pair($b,$a)"},
		{"private", "public function __construct(private int $x,public int $y){} public function value(){return $this->x;}", "$point->value()", "new Pair($a,$b)"},
		{"ordered", "public function __construct(public int $x, public int $y){}", "$reader->pick($point)", "new Pair(y:$b,x:$a)"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				inputs := "$a=origin();$b=2;"
				if !want {
					inputs = "$a=2;$b=origin();"
				}
				checkObservedFiles(t, ssaconfig.PHP, map[string]string{
					"src/App.php": `<?php
namespace Library;
use Library\Data\Pair;
use Library\Readers\Reader;
function origin(){return 9;}
function observe($x){}
function run(){` + inputs + "$point=" + tc.init + ";$reader=new Reader();observe(" + tc.read + ");}",
					"src/Data/Pair.php":      `<?php namespace Library\Data; class Pair{` + tc.ctor + "}",
					"src/Readers/Reader.php": `<?php namespace Library\Readers; use Library\Data\Pair; class Reader{public function pick(Pair $p){return $p->x;}}`,
					"src/Others/Reader.php":  `<?php namespace Library\Others; use Library\Data\Pair; class Reader{public function pick(Pair $p){return $p->y;}}`,
				}, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestPHPTraitSelection(t *testing.T) {
	for _, tc := range []struct{ name, body, method string }{
		{"single", "use Left;", "choose"},
		{"precedence", "use Left, Right {Left::choose insteadof Right;}", "choose"},
		{"reversed", "use Right, Left {Left::choose insteadof Right;}", "choose"},
		{"alias", "use Left, Right {Right::choose insteadof Left; Left::choose as other;}", "other"},
		{"local override", "use Right;public function choose($x,$y){return $x;}", "choose"},
		{"unqualified alias", "use Left {choose as alias;}", "alias"},
	} {
		for _, want := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, want), func(t *testing.T) {
				args := "origin(),4"
				if !want {
					args = "4,origin()"
				}
				code := strings.NewReplacer("BODY", tc.body, "METHOD", tc.method, "ARGS", args).Replace(`<?php
namespace Example;
trait Left {public function choose($x,$y){return $x;}}
trait Right {public function choose($x,$y){return $y;}}
class Choice { BODY }
function origin(){return 9;}
function observe($x){}
function run(){$p=new Choice();observe($p->METHOD(ARGS));}`)
				checkObservedQueries(t, ssaconfig.PHP, "pick.php", code, want, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

// A fresh instance exposes the reaching definition of each field. A write
// before a join, an early copy and a later overwrite have different effects.
func TestReturnedConstructorFields(t *testing.T) {
	for _, tc := range []struct {
		name, body, read string
		left, right      bool
	}{
		{"overwrite", "$this->x=$y;", "$p->x", false, true},
		{"temporary", "$tmp=$y;$this->x=$tmp;", "$p->get()", false, true},
		{"copied before overwrite", "$this->y=$this->x;$this->x=3;", "$p->y", true, false},
		{"write on one path", "if($flag){$this->x=$y;}", "$p->x", true, true},
		{"write on both paths", "if($flag){$this->x=$y;}else{$this->x=3;}", "$p->get()", false, true},
		{"second overwrite", "$this->x=$y;$this->x=3;", "$p->get()", false, false},
	} {
		for _, decl := range []struct{ name, prefix string }{
			{"promoted", `public function __construct(public int $x,public int $y,$flag){`},
			{"explicit", `public $x; public $y; public function __construct($x,$y,$flag){$this->x=$x;$this->y=$y;`},
		} {
			for _, src := range []struct {
				name, args string
				want       bool
			}{
				{"first", "$s,3", tc.left}, {"second", "2,$s", tc.right}, {"both", "$s,$s", tc.left || tc.right},
			} {
				t.Run(tc.name+"/"+decl.name+"/"+src.name, func(t *testing.T) {
					checkObservedFiles(t, ssaconfig.PHP, map[string]string{
						"Pair.php": `<?php namespace Data;class Pair{` + decl.prefix + tc.body + `} public function get(){return $this->x;}}`,
						"App.php": `<?php namespace App;use Data\Pair; function origin(){return 8;}function observe($x){}
 function run($flag){$s=origin();$p=new Pair(` + src.args + `,$flag);observe(` + tc.read + `);}`,
					}, src.want, observedFlowQuery, forwardObservedQuery)
				})
			}
		}
	}
}

func TestShortCircuitAssignmentFlow(t *testing.T) {
	for _, tc := range []struct {
		expr string
		want bool
	}{
		{"false && ($x=$s)", false}, {"true || ($x=$s)", false},
		{"1 and ($x=$s)", true}, {"0 or ($x=$s)", true},
		{"$cond && ($x=$s)", true}, {"$cond || ($x=$s)", true},
		{"$cond xor ($x=$s)", true},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			code := `<?php function origin(){return 5;}function observe($v){}
 function run($cond){$x=3;$s=origin();$flag=(` + tc.expr + `);observe($x);}`
			checkObservedQueries(t, ssaconfig.PHP, "input.php", code, tc.want, observedFlowQuery, forwardObservedQuery)
		})
	}
}
