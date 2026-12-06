package antlr4util

import (
	"testing"

	"github.com/yaklang/antlr/v4"
)

func TestAntlrDiagnosticListenerObservesPredictionReports(t *testing.T) {
	if !NewErrorListener().IgnoresPredictionReports() {
		t.Fatal("syntax error listener did not opt out of prediction reports")
	}
	var diagnostic antlr.ErrorListener = newLoggingDiagnosticErrorListener(false, 1)
	if listener, ok := diagnostic.(antlr.PredictionReportIgnorer); ok && listener.IgnoresPredictionReports() {
		t.Fatal("diagnostic listener opted out of prediction reports")
	}
}
