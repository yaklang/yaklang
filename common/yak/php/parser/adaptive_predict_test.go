package phpparser

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "<?php function f() { return 1; }", predictionDispatch, 1, NewPHPLexer, NewPHPParser, (*PHPParser).HtmlDocument)
}
