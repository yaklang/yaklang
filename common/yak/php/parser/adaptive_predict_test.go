package phpparser

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "<?php function f() { return 1; }", predictionDispatch, 1, NewPHPLexer, NewPHPParser, (*PHPParser).HtmlDocument)
}

func TestModernDeclarationsAndExpressions(t *testing.T) {
	for _, source := range []string{
		`#[A] enum Status { #[B] case Ready; }`,
		`function f(){enum V { case X; }}`,
		`use Foo\{const VALUE, function read, Item as Other,};`,
		`function f((A&B)|C|null $arg){}`,
		`$id = #[Attrib(1),] fn&(&$x) => $x;`,
		`$closure = #[A] static function($v) {return $v;};`,
		`$empty = match($x){};`,
		`function f(){ $x = yield from g(); $y=(yield $x => 2); }`,
		`class C{function use(){} function throw(){}} $g->throw($e);`,
		`class W{ const FUNCTION = 1, INCLUDE = 2; function include(){} function function(){} } echo W::FUNCTION; $w->function();`,
		`class C{ public static function require_once($p){return $p;} } C::require_once(2);`,
		`$x=foo()->bar[0]++; --foo()->x; foo()->y--; ++foo()[1];`,
		`class M{const USE=2; function méthode(){return 0_10;}}`,
	} {
		antlrdifftest.Check(t, "<?php "+source, true, NewPHPLexer, NewPHPParser, (*PHPParser).HtmlDocument)
	}
	for _, source := range []string{
		`const INCLUDE = 1;`,
		`function function(){}`,
		`f()++;`,
		`++$f();`,
		`++factory();`,
		`++foo()->;`,
		`use const Package\{A, function B};`,
		`use function Package\{const C, f};`,
		`$id = #[A] fn&(&$a) => ;`,
		`function f((A&)|B $arg){}`,
		`$x=0__12;`,
		`$v=match(1){1=>};`,
		`$v = #[A,,] function () {};`,
	} {
		antlrdifftest.Check(t, "<?php "+source, false, NewPHPLexer, NewPHPParser, (*PHPParser).HtmlDocument)
	}
}
