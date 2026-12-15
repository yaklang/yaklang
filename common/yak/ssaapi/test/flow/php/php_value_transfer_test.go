package php_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func checkPHPTransfers(t *testing.T, decl, stmt string, libs map[string]string) {
	t.Helper()
	checkPHPTransferInputs(t, decl, stmt, libs, "7")
}
func checkPHPTransferInputs(t *testing.T, decl, stmt string, libs map[string]string, other string) {
	t.Helper()
	for _, want := range []bool{true, false} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			x, y := "origin()", other
			if !want {
				x, y = y, x
			}
			files := map[string]string{"main.php": fmt.Sprintf("<?php\n%s\n$x=%s;$y=%s;\n%s\n", decl, x, y, stmt)}
			for name, body := range libs {
				files[name] = "<?php\n" + body + "\n"
			}
			flow.CheckFiles(t, ssaconfig.PHP, files, want, flow.Backward, flow.Forward)
		})
	}
}

const phpTransferProbes = `function origin(){return 11;}
function observe($n){}`

func TestPHPArrayTransfer(t *testing.T) {
	const mutate = `function update($a,$b){$old=$a[0];$a[0]=$b;return $a;}`
	const mutateRef = `function update(&$a,$b){$old=$a[0];$a[0]=$b;return $a;}`
	for _, tc := range []struct{ name, decl, body string }{
		{"foreach indexed", "", `$a=array($x);foreach($a as $item){observe($item);}`},
		{"foreach overwrite", "", `$a=array($y);$a[0]=$x;foreach($a as $item){observe($item);}`},
		{"foreach copy", "", `$a=array($x);$b=$a;$a[0]=$y;foreach($b as $item){observe($item);}`},
		{"assignment", "", `$a=[$x];$b=$a;$a[0]=$y;observe($b[0]);`},
		{"nested", "", `$a=[$x];$b=["k"=>$a];$a[0]=$y;observe($b["k"][0]);`},
		{"nestedStore", "", `$a=[$x];$b=[];$b[0]=$a;$a[0]=$y;observe($b[0][0]);`},
		{"reference", "", `$old=$y;$a=[&$old];$b=$a;$b[0]=$x;observe($a[0]);`},
		{"legacy", "", `$old=$y;$a=array(&$old);$b=$a;$a[0]=$x;observe($b[0]);`},
		{"unsetElement", "", `$old=$x;$a=[&$old];$b=$a;unset($b[0]);$b[0]=$y;observe($a[0]);`},
		{"unsetName", "", `$old=$x;$a=[&$old];unset($old);$b=$a;$old=$y;observe($b[0]);`},
		{"formal", mutate, `$a=[$x];update($a,$y);observe($a[0]);`},
		{"return", mutate, `$a=[$y];$b=update($a,$x);observe($b[0]);`},
		{"referenceParameter", mutateRef, `$a=[$y];update($a,$x);observe($a[0]);`},
		{"namedParameter", mutateRef, `$a=[$y];update(b:$x,a:$a);observe($a[0]);`},
		{"sibling", mutate, `$a=[$y,$x];$b=update($a,$y);observe($b[1]);`},
		{"prior", `function update(&$a,$b){$old=$a[0];$a[0]=$b;return $old;}`, `$a=[$x];observe(update($a,$y));`},
		{"shared", mutate, `$k=$y;$a=[&$k];update($a,$x);observe($k);`},
		{"scope", `function localValue($a,$b){$k=$b;$s=$a;return $s;}`, `$k=$y;$s=&$k;observe(localValue($x,$y));`},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPHPTransfers(t, phpTransferProbes+"\n"+tc.decl, tc.body, nil) })
	}
}

func TestPHPCloneTransfer(t *testing.T) {
	const box = `class Box{ public $item; function __construct($v){$this->item=$v;} }`
	const linked = `class Box{public $item;function __construct(&$v){$this->item=&$v;} }`
	for _, tc := range []struct{ name, decl, body string }{
		{"original", box, `$a=new Box($x);$b=clone $a;$a->item=$y;observe($b->item);`},
		{"copy", box, `$a=new Box($x);$b=clone $a;$b->item=$y;observe($a->item);`},
		{"nestedObject", box, `$a=new Box(new Box($y));$b=clone $a;$b->item->item=$x;observe($a->item->item);`},
		{"array", box, `$a=new Box([$x]);$b=clone $a;$b->item[0]=$y;observe($a->item[0]);`},
		{"viaFunction", box + `function duplicate($v){return clone $v;}`, `$a=new Box($x);$b=duplicate($a);$a->item=$y;observe($b->item);`},
		{"selected", box, `$a=new Box($x);$b=false?$a:clone $a;$b->item=$y;observe($a->item);`},
		{"reference", linked, `$v=$y;$a=new Box($v);$b=clone $a;$b->item=$x;observe($v);`},
		{"otherReference", linked, `$v=$x;$w=$y;$a=new Box($v);$b=clone $a;$b->item=&$w;$b->item=9;observe($v);`},
		{"promoted", `class Box{function __construct(public &$item){}}`, `$v=$y;$a=new Box($v);$b=clone $a;$b->item=$x;observe($v);`},
		{"hook", `class Box{public $item,$other;function __construct($a,$b){$this->item=$a;$this->other=$b;}function __clone(){$this->item=$this->other;}}`, `$a=new Box($y,$x);$b=clone $a;observe($b->item);`},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPHPTransfers(t, phpTransferProbes+"\n"+tc.decl, tc.body, nil) })
	}
	t.Run("wholeResult", func(t *testing.T) {
		checkPHPTransferInputs(t, box+`function origin(){return new Box(11);}function observe($n){}`, `$b=clone $x;observe($b->item);`, nil, "new Box(7)")
	})
}

func TestPHPCallableTransfer(t *testing.T) {
	const take = `function SelectValue($a,$b){return $a;}`
	const other = `function SelectValue($a,$b){return $b;}`
	const cb = `function apply($f,$a,$b){return $f($a,$b);}`
	const chain = `function relay($f,$a,$b){return apply($f,$a,$b);}`
	const local = `namespace {` + other + `} namespace Shop {` + take + phpTransferProbes + cb
	const root = `namespace {` + take + `} namespace Shop {` + other + phpTransferProbes + cb
	for _, tc := range []struct{ name, decl, body string }{
		{"local", local, `observe(namespace\SELECTVALUE($x,$y));}`},
		{"qualified", local, `observe(apply('Shop\selectVALUE',$x,$y));}`},
		{"root", root, `observe(\selectvalue($x,$y));}`},
		{"dynamic", root, `$op='SelectValue';observe($op($x,$y));}`},
		{"callback", root, `observe(apply('selectvalue',$x,$y));}`},
		{"nested", phpTransferProbes + take + cb + chain, `observe(relay('SelectValue',$x,$y));`},
		{"forwarded", phpTransferProbes + take + cb + `function identityName($s){return $s;}`, `observe(apply(identityName('SelectValue'),$x,$y));`},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPHPTransfers(t, tc.decl, tc.body, nil) })
	}
	for _, tc := range []struct{ name, path string }{
		{"directory", `__DIR__ . "/policy.php"`},
		{"filename", `dirname(__FILE__) . "/policy.php"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			libs := map[string]string{"lib/start.php": "require_once " + tc.path + ";", "lib/policy.php": take, "other/policy.php": other}
			checkPHPTransfers(t, phpTransferProbes+cb+`require_once __DIR__ . "/lib/start.php";`, `observe(apply('SelectValue',$x,$y));`, libs)
		})
	}
}

func TestPHPReferenceCells(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"detachRoot", `$a=$x;$b=&$a;unset($a);$a=$y;observe($b);`},
		{"rebindRoot", `$a=$x;$b=&$a;$a=&$y;observe($b);`},
		{"thirdName", `$a=$y;$b=&$a;$c=&$a;unset($a);$b=$x;observe($c);`},
		{"memberAfterUnset", `$a=$y;$b=&$a;$c=[&$a];unset($a);$c[0]=$x;observe($b);`},
		{"element", `$a=[$y,$y];$b=&$a[1];$b=$x;observe($a[1]);`},
		{"sibling", `$a=[$x,$x];$b=&$a[0];$b=$y;observe($a[1]);`},
		{"readThrough", `$a=[$y];$b=&$a[0];$a[0]=$x;observe($b);`},
		{"slotAlias", `$a=[$y];$b=[0];$b[0]=&$a[0];$b[0]=$x;observe($a[0]);`},
		{"literal", `$a=[$y];$b=[&$a[0]];$b[0]=$x;observe($a[0]);`},
		{"legacy", `$a=[$y];$b=array(&$a[0]);$a[0]=$x;observe($b[0]);`},
		{"object", `$a=new Box();$a->v=$y;$b=&$a->v;$b=$x;observe($a->v);`},
		{"copyReference", `$a=[$y];$b=&$a[0];$c=$a;$c[0]=$x;observe($b);`},
		{"unshared", `$a=[$x];$b=&$a[0];unset($b);$c=$a;$c[0]=$y;observe($a[0]);`},
		{"twoSlots", `$a=$y;$b=[&$a,&$a];unset($a);$c=$b;$c[1]=$x;observe($b[0]);`},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPHPTransfers(t, phpTransferProbes+"\nclass Box{public $v;}", tc.body, nil) })
	}
}

func TestPHPDestructuring(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"literal", `[$a,$b]=[$x,$y];observe($a);`},
		{"classic", `$arr=array($y,$x);[$a,$b]=$arr;observe($b);`},
		{"omission", `[,$b,]=[$y,$x];observe($b);`},
		{"index", `[1=>$b,0=>$a]=[$x,$y];observe($a);`},
		{"names", `["new"=>$a,"old"=>$b]=["old"=>$y,"new"=>$x];observe($a);`},
		{"list", `list($a,,$b)=[$y,$y,$x];observe($b);`},
		{"nestedShort", `[,$a,,[$b,$c],]=[1,2,3,[$x,$y]];observe($b);`},
		{"nestedKeys", `["group"=>["a"=>$v]]=["group"=>["a"=>$x,"b"=>$y]];observe($v);`},
		{"nestedReferences", `$v=[[$y,$y]];[[0=>&$a,1=>&$b]]=$v;$b=$x;observe($v[0][1]);`},
		{"foreach", `$rows=[[$y,[$x,$y]]];foreach($rows as [$a,[$b,$c]]){observe($b);}`},
		{"foreachKey", `foreach([["nested"=>[$x,$y]]] as $k=>["nested"=>[$a,$b]]){observe($a);}`},
		{"foreachList", `$rows=[[$y,[$y,$x]]];foreach($rows as list($a,list($b,$c))){observe($c);}`},
		{"foreachReference", `foreach([[[$y,$x]]] as [[&$a,&$b]]){observe($b);}`},
		{"nestedList", `list($a,list($b,$c))=[$y,[$x,$y]];observe($b);`},
		{"keyedList", `list("b"=>$v)=["a"=>$y,"b"=>$x];observe($v);`},
		{"reference", `$arr=[$y,$y];[&$a,$b]=$arr;$a=$x;observe($arr[0]);`},
		{"readBack", `$arr=[$y,$y];list($a,&$b)=$arr;$arr[1]=$x;observe($b);`},
		{"copy", `$arr=array([$x],$y);[$a,$b]=$arr;$arr[0][0]=$y;observe($a[0]);`},
		{"alias", `$a=&$y;[$a,$b]=[$x,7];observe($y);`},
		{"swap", `$arr=[$x,$y];[$arr[1],$arr[0]]=$arr;observe($arr[1]);`},
		{"swapBack", `$arr=[$y,$x];[$arr[1],$arr[0]]=$arr;observe($arr[0]);`},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPHPTransfers(t, phpTransferProbes, tc.body, nil) })
	}
}

func TestPHPNamespaceImports(t *testing.T) {
	const sources = `namespace Shop\Items{function pick($a,$b){return $a;} function other($a,$b){return $b;}}
 namespace Shop\Other{function pick($a,$b){return $b;}}
 namespace Region\Items{function pick($a,$b){return $b;}}
 namespace Region{`
	for _, tc := range []struct{ name, imports, callee string }{
		{"namespace", `use Shop\Items;`, `Items\pick`},
		{"alias", `use Shop\Items as Stock;`, `stock\PICK`},
		{"group", `use Shop\{Other,Items as Stock};`, `Stock\pick`},
		{"nested", `use Shop as Site;`, `Site\Items\pick`},
		{"function", `use function Shop\Items\pick as getItem;`, `GETITEM`},
		{"functions", `use function Shop\Items\{other,pick as readItem};`, `readItem`},
		{"absolute", `use Shop\Other as Shop;`, `\Shop\Items\pick`},
		{"dynamic", `use Shop\Other as Shop;`, `("Shop\\Items\\pick")`},
		{"singleQuoted", `use Shop\Other as Shop;`, `('Shop\\Items\\pick')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkPHPTransfers(t, sources+tc.imports+phpTransferProbes, "observe("+tc.callee+"($x,$y));}", nil)
		})
	}
}

func TestPHPDocumentFlow(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"plain", `observe(<<<DOC
$x
DOC);`},
		{"escaped", `observe(<<<DOC
\$y{$x}
DOC);`},
		{"literal", `observe(<<<'DOC'
$y
DOC
 . $x);`},
		{"element", `$a=[$y,$x];observe(<<<"DOC"
    $a[1]
    DOC);`},
		{"expression", `$a=["right"=>$x,"left"=>$y];observe(<<<DOC
{$a["right"]}
DOC);`},
		{"nested label", `observe(<<<DOC
${<<<DOC
x
DOC
}
DOC);`},
		{"data after halt", `observe($x);__HALT_COMPILER /* end */ ();not source code!`},
		{"string resembling halt", `$s="__halt_compiler();";observe($x);`},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPHPTransfers(t, phpTransferProbes, tc.body, nil) })
	}
}

func TestPHPDocumentValues(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"prefix", "<<<ABC\nABCword!\nABC", "ABCword!"},
		{"crlf", "<<<TAG\r\n\t1\r\n\t2\r\n\tTAG", "1\r\n2"},
		{"escape", "<<<X\n\\\\\\$\\n\\r\\x41\\101\\u{20AC}\\\"Z!\nX", "\\$\n\rAA€\\\"Z!"},
		{"raw", "<<<'S'\n  $no \\n\\101\\x21 {$xy}\n  S", "$no \\n\\101\\x21 {$xy}"},
		{"empty", "<<<T\nT", ""},
		{"whitespace", "<<<T\n  a\n \n  b\n  T", "a\n\nb"},
		{"blank", "<<<T\n \n  T", ""},
		{"extra", "<<<L\n  x\n   \n  y\n  L", "x\n \ny"},
		{"emptyline", "<<<T\n     123\n\n   T", "  123\n"},
		{"emptyquote", "<<<'Q'\n  Q", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.WithProgram(t, ssaconfig.PHP, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
				return ssaapi.Parse("<?php function observe($n){} observe("+tc.body+");", opts...)
			}, func(t *testing.T, p *ssaapi.Program) {
				r, err := p.SyntaxFlowWithError(`observe(* as $value)`)
				require.NoError(t, err)
				require.Empty(t, r.GetErrors())
				require.False(t, r.IsIncomplete())
				values := r.GetValues("value")
				require.Len(t, values, 1)
				require.Equal(t, tc.want, values[0].GetConstValue())
			})
		})
	}
}

func TestPHPDocumentAcrossFiles(t *testing.T) {
	checkPHPTransfers(t, phpTransferProbes, `require 'helper.php';observe(render($x,$y));`,
		map[string]string{"helper.php": `function render($a,$b){[$other,[$v]]=[$b,[$a]];return <<<DOC
  {$v}
  DOC;
}`})
}

func TestSharedFieldProvenance(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		shared    bool
	}{
		{"single", `$v=$_GET[1];println($v);`, false},
		{"shared", `$v=$_GET[1];if($flag){$r=alpha($v);}else{$r=beta($v);}println($r);`, true},
		{"swapped", `$v=$_GET[2];if($flag){$r=beta($v);}else{$r=alpha($v);}println($r);`, true},
		{"distinct", `$v=$_GET[1];$w=$_GET[2];if($flag){$r=beta($w);}else{$r=alpha($v);}println($r);`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.WithProgram(t, ssaconfig.PHP, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
				return ssaapi.Parse("<?php "+tc.src, opts...)
			}, func(t *testing.T, p *ssaapi.Program) {
				result, err := p.SyntaxFlowWithError(`println(* #-> * as $defs)`)
				require.NoError(t, err)
				require.Empty(t, result.GetErrors())
				require.False(t, result.IsIncomplete())
				defs := result.GetValues("defs")
				names := make([]string, 0, len(defs))
				for _, v := range defs {
					names = append(names, v.String())
				}
				require.Contains(t, names, "Undefined-_GET")
				if tc.shared {
					require.Contains(t, names, "Undefined-$v(valid)")
				} else {
					require.NotContains(t, names, "Undefined-$v(valid)")
				}
			})
		})
	}
}
