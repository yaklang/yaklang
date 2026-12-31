package service

import (
	"archive/zip"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

func writeJavaFixture(t *testing.T) (classPath string, jarPath string) {
	t.Helper()
	javac, err := exec.LookPath("javac")
	if err != nil {
		t.Skip("javac not available")
	}
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "src", "demo")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir java source: %v", err)
	}
	alphaSrc := filepath.Join(srcDir, "Alpha.java")
	betaSrc := filepath.Join(srcDir, "Beta.java")
	if err := os.WriteFile(alphaSrc, []byte("package demo;\npublic class Alpha {\n    public int alphaMethod() { return 1; }\n}\n"), 0o644); err != nil {
		t.Fatalf("write Alpha.java: %v", err)
	}
	if err := os.WriteFile(betaSrc, []byte("package demo;\npublic class Beta {\n    public int betaMethod() { return 2; }\n}\n"), 0o644); err != nil {
		t.Fatalf("write Beta.java: %v", err)
	}
	classesDir := filepath.Join(dir, "classes")
	if err := os.MkdirAll(classesDir, 0o755); err != nil {
		t.Fatalf("mkdir classes: %v", err)
	}
	if out, err := exec.Command(javac, "--release", "8", "-d", classesDir, alphaSrc, betaSrc).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	classPath = filepath.Join(classesDir, "demo", "Alpha.class")
	if _, err := os.Stat(classPath); err != nil {
		t.Fatalf("missing compiled class: %v", err)
	}
	jarPath = filepath.Join(dir, "sample.jar")
	jarFile, err := os.Create(jarPath)
	if err != nil {
		t.Fatalf("create jar: %v", err)
	}
	writer := zip.NewWriter(jarFile)
	for _, name := range []string{"demo/Alpha.class", "demo/Beta.class"} {
		data, readErr := os.ReadFile(filepath.Join(classesDir, filepath.FromSlash(name)))
		if readErr != nil {
			t.Fatalf("read class %s: %v", name, readErr)
		}
		entry, createErr := writer.Create(name)
		if createErr != nil {
			t.Fatalf("create jar entry %s: %v", name, createErr)
		}
		if _, writeErr := entry.Write(data); writeErr != nil {
			t.Fatalf("write jar entry %s: %v", name, writeErr)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close jar writer: %v", err)
	}
	if err := jarFile.Close(); err != nil {
		t.Fatalf("close jar: %v", err)
	}
	return classPath, jarPath
}

func javaOutputParts(t *testing.T, output map[string]any) ([]any, string, map[string]any) {
	t.Helper()
	java, _ := output["java"].(map[string]any)
	classes, _ := java["classes"].([]any)
	source, _ := java["source"].(string)
	stats, _ := output["stats"].(map[string]any)
	return classes, source, stats
}

func TestJavaEnumerationAndRunAnalyze(t *testing.T) {
	classPath, jarPath := writeJavaFixture(t)
	ctx := context.Background()

	classReport := Java(ctx, classPath, Options{Deterministic: true})
	if !classReport.OK || classReport.Kind != schema.KindJava || classReport.Format != "class" {
		t.Fatalf("java class report = %+v", classReport)
	}
	if classReport.Java == nil || classReport.Java.TotalClasses != 1 || len(classReport.Java.Classes) != 1 {
		t.Fatalf("java class result = %+v", classReport.Java)
	}
	if classReport.Java.Classes[0].Name != "demo.Alpha" {
		t.Fatalf("class name = %q, want demo.Alpha", classReport.Java.Classes[0].Name)
	}
	classOutput, classToolReport, err := RunAnalyze(ctx, AnalyzeParams{
		Path: classPath, Action: "java", Detail: "full", Deterministic: true,
	})
	if err != nil || classToolReport == nil || !classToolReport.OK {
		t.Fatalf("RunAnalyze java class: err=%v report=%+v", err, classToolReport)
	}
	classRows, _, classStats := javaOutputParts(t, classOutput)
	if len(classRows) != 1 || classStats == nil || toolNumber(t, classStats["classes_total"]) != 1 {
		t.Fatalf("RunAnalyze java class output = %+v", classOutput)
	}

	jarReport := Java(ctx, jarPath, Options{Deterministic: true})
	if !jarReport.OK || jarReport.Format != "jar" || jarReport.Java == nil {
		t.Fatalf("java jar report = %+v", jarReport)
	}
	if jarReport.Java.TotalClasses != 2 || len(jarReport.Java.Classes) != 2 {
		t.Fatalf("java jar result = %+v", jarReport.Java)
	}
	jarOutput, jarToolReport, err := RunAnalyze(ctx, AnalyzeParams{
		Path: jarPath, Action: "java", Detail: "full", Deterministic: true,
	})
	if err != nil || jarToolReport == nil || !jarToolReport.OK {
		t.Fatalf("RunAnalyze java jar: err=%v report=%+v", err, jarToolReport)
	}
	jarRows, _, jarStats := javaOutputParts(t, jarOutput)
	if len(jarRows) != 2 || jarStats == nil || toolNumber(t, jarStats["classes_total"]) != 2 {
		t.Fatalf("RunAnalyze java jar output = %+v", jarOutput)
	}
}

func TestJavaPaging(t *testing.T) {
	_, jarPath := writeJavaFixture(t)
	ctx := context.Background()

	paged := Java(ctx, jarPath, Options{MaxClasses: 1, Offset: 1, Deterministic: true})
	if !paged.OK || paged.Java == nil || len(paged.Java.Classes) != 1 {
		t.Fatalf("paged Java result = %+v", paged.Java)
	}
	if paged.Java.TotalClasses != 2 || paged.Java.Classes[0].Name != "demo.Beta" {
		t.Fatalf("paged Java classes = %+v total=%d", paged.Java.Classes, paged.Java.TotalClasses)
	}
	if paged.Stats == nil || paged.Stats.ClassesTotal != 2 {
		t.Fatalf("paged Java stats = %+v", paged.Stats)
	}
	output, report, err := RunAnalyze(ctx, AnalyzeParams{
		Path: jarPath, Action: "java", MaxClasses: 1, Offset: 1, Detail: "full", Deterministic: true,
	})
	if err != nil || report == nil || !report.OK {
		t.Fatalf("RunAnalyze java paging: err=%v report=%+v", err, report)
	}
	rows, _, stats := javaOutputParts(t, output)
	if len(rows) != 1 || stats == nil || toolNumber(t, stats["classes_total"]) != 2 {
		t.Fatalf("RunAnalyze java paging output = %+v", output)
	}
	item, _ := rows[0].(map[string]any)
	if item["name"] != "demo.Beta" {
		t.Fatalf("RunAnalyze paged class = %v, want demo.Beta", item["name"])
	}
}

func TestJavaDecompile(t *testing.T) {
	_, jarPath := writeJavaFixture(t)
	ctx := context.Background()
	output, report, err := RunAnalyze(ctx, AnalyzeParams{
		Path: jarPath, Action: "java", ClassName: "demo.Alpha", Decompile: true,
		Detail: "full", Deterministic: true,
	})
	if err != nil || report == nil || !report.OK {
		t.Fatalf("RunAnalyze java decompile: err=%v report=%+v", err, report)
	}
	_, source, _ := javaOutputParts(t, output)
	if !strings.Contains(source, "alphaMethod") {
		t.Fatalf("decompiled source does not contain alphaMethod: %q", source)
	}
	if report.Java == nil || report.Java.SourceClass != "demo.Alpha" || !strings.Contains(report.Java.Source, "alphaMethod") {
		t.Fatalf("report java source = %+v", report.Java)
	}
	direct := Java(ctx, jarPath, Options{Class: "demo.Alpha", Source: true, Deterministic: true})
	if !direct.OK || direct.Java == nil || !strings.Contains(direct.Java.Source, "alphaMethod") {
		t.Fatalf("direct Java decompile = %+v", direct.Java)
	}
}

func TestJavaMissingClassIsStructuredFailure(t *testing.T) {
	_, jarPath := writeJavaFixture(t)
	ctx := context.Background()
	output, report, err := RunAnalyze(ctx, AnalyzeParams{
		Path: jarPath, Action: "java", ClassName: "demo.Missing", Detail: "full", Deterministic: true,
	})
	if err != nil {
		t.Fatalf("missing class should not return an error: %v", err)
	}
	if report == nil || report.OK || report.Error == nil || report.Error.Code != schema.CodeClassNotFound {
		t.Fatalf("missing class report = %+v", report)
	}
	if output["ok"] != false {
		t.Fatalf("missing class output = %+v", output)
	}
	errObj, _ := output["error"].(map[string]any)
	if errObj["code"] != "class_not_found" {
		t.Fatalf("missing class error = %+v", output["error"])
	}
	direct := Java(ctx, jarPath, Options{Class: "demo.Missing", Deterministic: true})
	if direct.OK || direct.Error == nil || direct.Error.Code != schema.CodeClassNotFound {
		t.Fatalf("direct missing class report = %+v", direct)
	}
}
