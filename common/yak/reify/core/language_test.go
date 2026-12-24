package core

import (
	"encoding/json"
	"fmt"
	"io"
	"testing"
)

type testReportDetail struct {
	Value int `json:"value"`
}

func (testReportDetail) ReportKey() string { return "sample" }

func (d *testReportDetail) WriteText(w io.Writer) {
	fmt.Fprintf(w, "Sample: %d\n", d.Value)
}

func TestLanguageReportDetailAbstraction(t *testing.T) {
	report := &LanguageReport{Language: LanguageC, Confidence: ConfidenceCertain}
	report.AddDetail(&testReportDetail{Value: 1})
	report.AddDetail(&testReportDetail{Value: 2})
	if got, ok := report.Detail("sample").(*testReportDetail); !ok || got.Value != 2 {
		t.Fatalf("detail lookup = %+v, want replacement value 2", report.Detail("sample"))
	}
	if got := report.Detail("missing"); got != nil {
		t.Fatalf("missing detail = %+v", got)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	sample, ok := decoded["sample"].(map[string]any)
	if !ok || sample["value"] != float64(2) {
		t.Fatalf("JSON detail = %s", raw)
	}
	if _, present := decoded["Details"]; present {
		t.Fatalf("Details leaked into JSON: %s", raw)
	}
}
