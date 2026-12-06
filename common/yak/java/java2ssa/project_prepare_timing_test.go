package java2ssa

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMaterializeReportsSeparatePreparationPhases(t *testing.T) {
	root := t.TempDir()
	for name, source := range map[string]string{"A.java": "class A { int f() { return 7; } }", "view.jsp": `<p><%= request.getParameter("q") %></p>`} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := PrepareProjectSources(root, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Sources.Close()
	if result.Files != 2 || result.Errors != 0 {
		t.Fatalf("result: %+v", result)
	}
	m := result.Timings
	if m.SourceCount != 1 || m.TemplateCount != 1 || m.WalkErrors != 0 || m.TemplateErrors != 0 {
		t.Fatalf("phase counts: %+v", m)
	}
	for _, seconds := range []float64{m.WalkSeconds, m.ArchivePrepareSeconds, m.TemplatePrepareSeconds, m.TemplateTranslationWorkerSeconds, m.TemplateJavaWorkerSeconds, m.StoreWorkerSeconds, m.ReleaseSeconds} {
		if seconds < 0 {
			t.Fatalf("negative phase duration: %+v", m)
		}
	}
	// Archive and template preparation overlap. A short phase may measure
	// as zero when it starts and ends within one clock tick.
	if total := m.WalkSeconds + max(m.ArchivePrepareSeconds, m.TemplatePrepareSeconds) + m.ReleaseSeconds; total > result.Elapsed.Seconds() {
		t.Fatalf("serial phase durations %.6f exceed total %.6f", total, result.Elapsed.Seconds())
	}
}
