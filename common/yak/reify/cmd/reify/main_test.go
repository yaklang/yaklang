package main

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func runCLI(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestCLIHelpAndUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}} {
		code, out, errOut := runCLI(args...)
		if code != 0 || !strings.Contains(out, "COMMANDS:") || !strings.Contains(out, "loaders") || errOut != "" {
			t.Fatalf("help %v: %d %q %q", args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"analyze"}, {"inspect"}, {"check"}, {"lift"}, {"loaders", "extra"}, {"parsers", "extra"}, {"inspect", "--unknown"}, {"inspect", "a", "b"}, {"lift", "a", "b"}, {"lift", "--mode", "bogus", "a"}, {"lift", "--mode", "1asm", "a"}} {
		code, _, errOut := runCLI(args...)
		if code != 2 || errOut == "" {
			t.Fatalf("usage %v: %d %q", args, code, errOut)
		}
	}
	if code, _, _ := runCLI("inspect", "--help"); code != 0 {
		t.Fatalf("subcommand help exited %d", code)
	}
}

func TestCLIListsLoadersAndParsers(t *testing.T) {
	code, out, errOut := runCLI("loaders", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("loaders: %d %s", code, errOut)
	}
	var loaders []core.LoaderInfo
	if err := json.Unmarshal([]byte(out), &loaders); err != nil {
		t.Fatal(err)
	}
	if len(loaders) != 10 {
		t.Fatalf("unexpected loaders: %+v", loaders)
	}
	seen := map[core.Format]bool{}
	for _, loader := range loaders {
		seen[loader.Kind] = true
	}
	for _, kind := range []core.Format{core.FormatArchive, core.FormatCOFF, core.FormatELF,
		core.FormatIntelHEX, core.FormatMachO, core.FormatMZ, core.FormatPE,
		core.FormatRaw, core.FormatSREC, core.FormatWASM} {
		if !seen[kind] {
			t.Fatalf("loader %s not listed: %+v", kind, loaders)
		}
	}
	if code, out, _ := runCLI("loaders"); code != 0 || !strings.Contains(out, "ELF") {
		t.Fatalf("text loaders: %d %q", code, out)
	}
	code, out, errOut = runCLI("parsers", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("parsers: %d %s", code, errOut)
	}
	var parsers []core.ParserInfo
	if err := json.Unmarshal([]byte(out), &parsers); err != nil {
		t.Fatal(err)
	}
	if len(parsers) != 25 || parsers[0].Kind != core.Arch386 {
		t.Fatalf("unexpected parsers: %+v", parsers)
	}
	for _, parser := range parsers {
		if !parser.Available {
			t.Fatalf("unexpected parser availability: %+v", parser)
		}
	}
	if code, out, _ := runCLI("parsers"); code != 0 || !strings.Contains(out, "available") {
		t.Fatalf("text parsers: %d %q", code, out)
	}
}

func TestCLIInspectsExecutableWithoutRunningIt(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCLI("inspect", "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("inspect: %d %s", code, errOut)
	}
	var report struct {
		Scope    string           `json:"scope"`
		Artifact *core.Artifact   `json:"artifact"`
		Parser   *core.ParserInfo `json:"parser"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.Scope != "metadata-only" || report.Artifact == nil || report.Artifact.Image == nil || report.Parser == nil {
		t.Fatalf("bad report: %+v", report)
	}
	artifact := report.Artifact
	wantFormat := core.FormatELF
	switch runtime.GOOS {
	case "windows":
		wantFormat = core.FormatPE
	case "darwin":
		wantFormat = core.FormatMachO
	}
	if artifact.Origin.Name != path || artifact.Format != wantFormat || artifact.Target.Architecture == core.ArchUnknown {
		t.Fatalf("bad artifact: %+v", artifact)
	}
	if err := core.ValidateArtifact(artifact); err != nil {
		t.Fatal(err)
	}
	if report.Parser.Kind != artifact.Target.Architecture || !report.Parser.Available {
		t.Fatalf("bad parser report: %+v", report.Parser)
	}

	code, out, errOut = runCLI("check", "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("check: %d %s", code, errOut)
	}
	var checked struct {
		Scope string              `json:"scope"`
		Check *loader.CheckResult `json:"check"`
	}
	if err := json.Unmarshal([]byte(out), &checked); err != nil {
		t.Fatal(err)
	}
	if checked.Scope != "metadata-only" || checked.Check == nil || checked.Check.Parser == nil || checked.Check.Sections == 0 {
		t.Fatalf("bad check: %+v", checked)
	}
	for _, command := range []string{"inspect", "check"} {
		code, text, errOut := runCLI(command, path)
		if code != 0 || errOut != "" || !strings.Contains(text, "SSA") || !strings.Contains(text, "Parser:") {
			t.Fatalf("text %s: %d %q %q", command, code, text, errOut)
		}
	}
}

func TestCLIRejectsUnsupportedAndMalformed(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"script.py", []byte("print('not executed')")},
		{"Example.class", []byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 61}},
		{"broken.elf", []byte{0x7f, 'E', 'L', 'F'}},
		{"fat.macho", []byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 2}},
	} {
		path := filepath.Join(dir, tc.name)
		if err := os.WriteFile(path, tc.data, 0600); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := runCLI("check", "--json", path)
		if code != 1 || out != "" || errOut == "" {
			t.Fatalf("%s: %d %q %q", tc.name, code, out, errOut)
		}
	}
	if code, _, _ := runCLI("inspect", dir); code != 1 {
		t.Fatalf("directory accepted: %d", code)
	}
}

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestCLIWriterErrorAndCancellation(t *testing.T) {
	var errOut bytes.Buffer
	if code := run(context.Background(), []string{"loaders", "--json"}, errorWriter{}, &errOut); code != 1 || !strings.Contains(errOut.String(), "write failed") {
		t.Fatalf("write error: %d %q", code, errOut.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	errOut.Reset()
	if code := run(ctx, []string{"inspect", "missing"}, io.Discard, &errOut); code != 1 || !strings.Contains(errOut.String(), "context canceled") {
		t.Fatalf("cancellation: %d %q", code, errOut.String())
	}
}

func TestCLILiftsAMD64Region(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	file, err := elf.Open(path)
	if err != nil {
		t.Skipf("test binary is not ELF: %v", err)
	}
	defer file.Close()
	if file.Machine != elf.EM_X86_64 {
		t.Skipf("test binary is not x86-64")
	}
	text := file.Section(".text")
	if text == nil || text.Size == 0 {
		t.Skip("test binary has no .text")
	}
	size := uint64(64)
	if size > text.Size {
		size = text.Size
	}
	code, out, errOut := runCLI("lift", "--json", "--mode", "lowir", "--address", strconv.FormatUint(text.Addr, 10), "--size", strconv.FormatUint(size, 10), path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift: %d %s", code, errOut)
	}
	var report struct {
		Scope       string            `json:"scope"`
		Region      core.Region       `json:"region"`
		IR          *core.LowIR       `json:"ir"`
		Diagnostics []core.Diagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.Scope != "amd64-lowir" || report.IR == nil || report.IR.Target.Architecture != core.ArchAMD64 {
		t.Fatalf("bad lift report: %+v", report)
	}
	if report.Region.Address != text.Addr || report.Region.Size != size || len(report.IR.Functions) == 0 || len(report.IR.Functions[0].Blocks) == 0 {
		t.Fatalf("bad region or blocks: %+v", report)
	}
}

func TestCLILiftsBinTrue(t *testing.T) {
	path := "/bin/true"
	file, err := elf.Open(path)
	if err != nil {
		t.Skipf("%s unavailable: %v", path, err)
	}
	defer file.Close()
	if file.Machine != elf.EM_X86_64 {
		t.Skipf("%s is not x86-64", path)
	}
	code, out, errOut := runCLI("lift", "--json", "--mode", "lowir", "--address", strconv.FormatUint(file.Entry, 10), "--size", "16", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift /bin/true: %d %s", code, errOut)
	}
	var report struct {
		IR *core.LowIR `json:"ir"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.IR == nil || len(report.IR.Functions) == 0 || len(report.IR.Functions[0].Blocks) == 0 || report.IR.Target.Architecture != core.ArchAMD64 {
		t.Fatalf("bad /bin/true lift: %+v", report)
	}

	code, out, errOut = runCLI("lift", path, "--json", "--mode", "lowir", "--address", strconv.FormatUint(file.Entry, 10), "--size", "16")
	if code != 0 || errOut != "" {
		t.Fatalf("lift with flags after file: %d %s", code, errOut)
	}
	report.IR = nil
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.IR == nil || len(report.IR.Functions) == 0 || len(report.IR.Functions[0].Blocks) == 0 {
		t.Fatalf("bad /bin/true lift after file: %+v", report)
	}
}

func TestCLILiftNeedsAddressAndSizeTogether(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI("lift", "--address", "1", path); code != 1 {
		t.Fatalf("missing size accepted: %d", code)
	}
	if code, _, _ := runCLI("lift", "--size", "1", path); code != 1 {
		t.Fatalf("missing address accepted: %d", code)
	}
	if code, _, _ := runCLI("lift", "--section", ".missing", path); code != 1 {
		t.Fatalf("missing section accepted: %d", code)
	}
}

func TestCLILiftsAssembly(t *testing.T) {
	path := "/bin/true"
	file, err := elf.Open(path)
	if err != nil {
		t.Skipf("%s unavailable: %v", path, err)
	}
	defer file.Close()
	if file.Machine != elf.EM_X86_64 {
		t.Skipf("%s is not x86-64", path)
	}
	code, out, errOut := runCLI("lift", "--mode", "asm", "--address", strconv.FormatUint(file.Entry, 10), "--size", "16", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift asm: %d %s", code, errOut)
	}
	for _, fragment := range []string{"Scope: amd64 assembly", "Region: address=", "Instructions:", "0x"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("asm output lacks %q: %s", fragment, out)
		}
	}

	code, out, errOut = runCLI("lift", "--json", "--mode", "asm", "--address", strconv.FormatUint(file.Entry, 10), "--size", "16", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift asm json: %d %s", code, errOut)
	}
	var report struct {
		Scope        string `json:"scope"`
		Mode         string `json:"mode"`
		Assembly     string `json:"assembly"`
		Instructions int    `json:"instructions"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.Scope != "amd64-assembly" || report.Mode != "asm" || report.Assembly == "" || report.Instructions == 0 {
		t.Fatalf("bad asm report: %+v", report)
	}
}

func executableEntryPoint(t *testing.T, path string) uint64 {
	t.Helper()
	artifact, _, err := reify.Inspect(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = artifact.Close() }()
	if entry, ok := artifact.Image.EntryPoint(); ok {
		return entry
	}
	t.Skip("executable has no entry point")
	return 0
}

func TestCLILiftsSSAIRAndSource(t *testing.T) {
	path := assembleAddressFixture(t, "x86_64-linux-gnu", ".o", `.text
.globl lift_entry
.type lift_entry, @function
lift_entry:
    movl $42, %eax
    ret
.size lift_entry, . - lift_entry
`)
	for _, tc := range []struct {
		mode     string
		scope    string
		fragment string
	}{
		{"ssair", "Scope: amd64 SSair", "ret"},
		{"source", "Scope: amd64 source (C)", "0x2aULL"},
	} {
		code, out, errOut := runCLI("lift", "--mode", tc.mode, "--func", "lift_entry", path)
		if code != 0 || errOut != "" {
			t.Fatalf("mode %s: %d %q", tc.mode, code, errOut)
		}
		if !strings.Contains(out, tc.scope) || !strings.Contains(out, tc.fragment) {
			t.Fatalf("mode %s output lacks %q/%q: %s", tc.mode, tc.scope, tc.fragment, out)
		}
	}
}

// Cross the parallel rendering threshold. A single machine division
// produces a quotient and an unused remainder for each function.
func TestCLIRawSourceMatchesReport(t *testing.T) {
	var asm strings.Builder
	asm.WriteString(".text\n")
	for i := 0; i < 36; i++ {
		fmt.Fprintf(&asm, `.globl divide_%[1]d
.type divide_%[1]d,@function
divide_%[1]d:
 movq %%rdi, %%rax
 xorl %%edx, %%edx
 divq %%rsi
 ret
.size divide_%[1]d, .-divide_%[1]d
`, i)
	}
	path := assembleAddressFixture(t, "x86_64-linux-gnu", ".o", asm.String())
	lift := func(flags ...string) string {
		t.Helper()
		args := append([]string{"lift", "--mode", "source", "--workers", "1"}, flags...)
		code, out, stderr := runCLI(append(args, path)...)
		require.Zero(t, code, "%s", stderr)
		return out
	}
	var report liftReport
	require.NoError(t, json.Unmarshal([]byte(lift("--raw", "--json")), &report))
	require.GreaterOrEqual(t, strings.Count(report.Source, " / "), 32)
	require.NotContains(t, report.Source, " % ")
	require.Equal(t, report.Source, lift("--raw"))
	require.Equal(t, lift("--c"), lift("--raw", "--c"))
}

func TestCLILiftsSSAIRAndSourceJSON(t *testing.T) {
	path := "/bin/true"
	file, err := elf.Open(path)
	if err != nil {
		t.Skipf("%s unavailable: %v", path, err)
	}
	defer file.Close()
	if file.Machine != elf.EM_X86_64 {
		t.Skipf("%s is not x86-64", path)
	}
	for _, tc := range []struct {
		mode     string
		field    string
		scope    string
		fragment string
	}{
		{"ssair", "ssair", "amd64-ssair", "ret"},
		{"source", "source", "amd64-source", "sub_0x"},
	} {
		code, out, errOut := runCLI("lift", "--json", "--mode", tc.mode, "--address", strconv.FormatUint(file.Entry, 10), "--size", "48", path)
		if code != 0 || errOut != "" {
			t.Fatalf("mode %s: %d %s", tc.mode, code, errOut)
		}
		var report struct {
			Scope       string            `json:"scope"`
			SSAIR       string            `json:"ssair"`
			Source      string            `json:"source"`
			IR          *core.LowIR       `json:"ir"`
			Diagnostics []core.Diagnostic `json:"diagnostics"`
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		body := report.SSAIR
		if tc.field == "source" {
			body = report.Source
		}
		if report.Scope != tc.scope || report.IR == nil || !strings.Contains(body, tc.fragment) {
			t.Fatalf("bad %s report: %+v", tc.mode, report)
		}
	}
}

func TestCLIDecodesCString(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "string.c")
	if err := os.WriteFile(source, []byte("const char greeting[] = \"reify-string\";\nint main(void) { return greeting[0]; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "string")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	compile := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", binary, source)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Skipf("cannot build fixture: %v\n%s", err, output)
	}
	code, out, errOut := runCLI("strings", "--at", "greeting", binary)
	if code != 0 || errOut != "" {
		t.Fatalf("strings: %d %s", code, errOut)
	}
	if !strings.Contains(out, `Value: "reify-string"`) || !strings.Contains(out, "nul-terminated") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	code, out, errOut = runCLI("strings", "--json", "--at", "greeting", binary)
	if code != 0 || errOut != "" {
		t.Fatalf("strings --json: %d %s", code, errOut)
	}
	var report struct {
		Address uint64 `json:"address"`
		Layout  string `json:"layout"`
		Value   string `json:"value"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.Value != "reify-string" || report.Layout != "nul-terminated" || report.Address == 0 {
		t.Fatalf("report = %+v", report)
	}
}

func TestCLILiftsControlFlowExample(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	binary := filepath.Join(directory, "control_flow")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	source := filepath.Join("..", "..", "test", "examples", "control_flow.c")
	compile := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", binary, source)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Skipf("cannot build example: %v\n%s", err, output)
	}
	artifact, _, err := reify.Inspect(context.Background(), binary)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = artifact.Close() }()
	lift := func(name string) string {
		sym, ok := artifact.Image.SymbolByName(name)
		if !ok {
			t.Skip("symbol is unavailable")
		}
		size := artifact.Image.InferredSymbolSize(sym)
		if size == 0 {
			t.Skip("symbol is unavailable")
		}
		code, out, errOut := runCLI("lift", "--json", "--mode", "source",
			"--address", strconv.FormatUint(sym.Address, 10),
			"--size", strconv.FormatUint(size, 10),
			binary)
		if code != 0 || errOut != "" {
			t.Fatalf("lift %s: %d %s", sym.Name, code, errOut)
		}
		var report struct {
			Source string `json:"source"`
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		return report.Source
	}

	classify := lift("classify")
	for _, fragment := range []string{"reify_classify(", "if (", "return ", "0x1ULL", "0xffffffffULL"} {
		if !strings.Contains(classify, fragment) {
			t.Fatalf("classify lacks %q:\n%s", fragment, classify)
		}
	}
	accumulate := lift("accumulate")
	for _, fragment := range []string{"reify_accumulate(", "classify(", "return "} {
		if !strings.Contains(accumulate, fragment) {
			t.Fatalf("accumulate lacks %q:\n%s", fragment, accumulate)
		}
	}
	// The loop may be structured (while/for/do) or, for irreducible shapes,
	// kept as labels and gotos; either way it must be present.
	if !strings.Contains(accumulate, "while (") && !strings.Contains(accumulate, "for (") &&
		!strings.Contains(accumulate, "do {") && !strings.Contains(accumulate, "L_") {
		t.Fatalf("accumulate lacks a loop:\n%s", accumulate)
	}
	if !strings.Contains(accumulate, "<= 0x4") && !strings.Contains(accumulate, "<= 4") &&
		!strings.Contains(accumulate, "< 0x5") && !strings.Contains(accumulate, "< 5") {
		// Clang on arm64 can subtract five and compare the signed result to zero.
		diff := regexp.MustCompile(`(?m)^\s*(v\d+) = v\d+ - 0x5;`).FindStringSubmatch(accumulate)
		if len(diff) != 2 || !strings.Contains(accumulate, "while ((int32_t)"+diff[1]+" < 0x0)") {
			t.Fatalf("accumulate lacks a loop bound of five:\n%s", accumulate)
		}
	}
	for _, source := range []string{classify, accumulate} {
		if strings.Contains(source, "phi(") {
			t.Fatalf("source keeps phi(:\n%s", source)
		}
	}
	// Check the loop bound, arguments and returned sum without requiring
	// a particular loop layout or spelling of its exit predicate.
	const driver = `
#include <stdlib.h>
static unsigned calls;
uint64_t classify(uint64_t x) {
    if (calls >= 5 || x != calls * 4) exit(1);
    ++calls;
    return reify_classify(x);
}
int main(void) {
    int32_t total = (int32_t)reify_accumulate();
    return calls == 5 && total == -1 ? 0 : 2;
}
`
	check := filepath.Join(directory, "check")
	build := exec.Command("gcc", "-std=gnu11", "-O2", "-x", "c", "-", "-o", check)
	build.Stdin = strings.NewReader(classify + "\n" + accumulate + "\n" + driver)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile emitted C: %v\n%s\n%s\n%s", err, out, classify, accumulate)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, check).CombinedOutput(); err != nil {
		t.Fatalf("execute emitted C: %v\n%s\n%s\n%s", err, out, classify, accumulate)
	}
}

func TestCLILiftsIntelSyntax(t *testing.T) {
	path := assembleAddressFixture(t, "x86_64-linux-gnu", ".o", `.text
.globl intel_entry
.type intel_entry, @function
intel_entry:
    movq %rsp, %rax
    ret
.size intel_entry, . - intel_entry
`)
	code, out, errOut := runCLI("lift", "--mode", "asm", "--asm-syntax", "intel",
		"--func", "intel_entry", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift Intel asm: %d %s", code, errOut)
	}
	if !strings.Contains(out, "Scope: amd64 assembly") {
		t.Fatalf("unexpected Intel header: %s", out)
	}
	if !strings.Contains(out, "mov rax, rsp") || strings.Contains(out, "%rsp") {
		t.Fatalf("expected Intel register syntax: %s", out)
	}
}

func TestCLILiftsDefaultTextSection(t *testing.T) {
	path := "/bin/true"
	file, err := elf.Open(path)
	if err != nil {
		t.Skipf("%s unavailable: %v", path, err)
	}
	_ = file.Close()
	if file.Machine != elf.EM_X86_64 {
		t.Skipf("%s is not x86-64", path)
	}
	code, out, errOut := runCLI("lift", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift default section: %d %s", code, errOut)
	}
	for _, fragment := range []string{"Scope: amd64 assembly", "Region: address=", "Instructions:", "Diagnostics:"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("lift output lacks %q: %s", fragment, out)
		}
	}
	code, out, errOut = runCLI("lift", "--mode", "lowir", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift lowir default section: %d %s", code, errOut)
	}
	for _, fragment := range []string{"Scope: amd64 LowIR", "Functions:", "Blocks:", "target:"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("lowir output lacks %q", fragment)
		}
	}
	if code, out, errOut := runCLI("lift", "--mode", "lowir", "--section", ".text", path); code != 0 || errOut != "" || !strings.Contains(out, "Blocks:") {
		t.Fatalf("lift lowir .text: %d %s %s", code, errOut, out)
	}
}

func TestParseLiftModeAndAsmSyntaxAliases(t *testing.T) {
	for raw, want := range map[string]reify.Mode{
		"asm":    reify.ModeASM,
		"lowir":  reify.ModeLowIR,
		"ssair":  reify.ModeSSAIR,
		"source": reify.ModeSource,
		"all":    reify.ModeAll,
	} {
		got, err := reify.ParseMode(raw)
		if err != nil || got != want {
			t.Fatalf("ParseMode(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for raw, want := range map[string]core.AsmSyntax{
		"att": core.AsmSyntaxATT, "gnu": core.AsmSyntaxATT,
		"intel": core.AsmSyntaxIntel, "": core.AsmSyntaxIntel,
	} {
		got, err := reify.ParseAsmSyntax(raw)
		if err != nil || got != want {
			t.Fatalf("ParseAsmSyntax(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := reify.ParseAsmSyntax("nasm"); err == nil {
		t.Fatal("unknown assembly syntax was accepted")
	}
}

func TestCLILiftsAllMode(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	entry := executableEntryPoint(t, path)
	code, out, errOut := runCLI("lift", "--mode", "all", "--address", strconv.FormatUint(entry, 10), "--size", "16", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift all: %d %s", code, errOut)
	}
	for _, marker := range []string{"===== 1asm =====", "===== 2lowir =====", "===== 3ssair =====", "===== 4source ====="} {
		if !strings.Contains(out, marker) {
			t.Fatalf("all output lacks %q:\n%s", marker, out)
		}
	}
}

func TestCLISaveReplaceKeepsOldProgramOnFailure(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "tiny.c")
	require.NoError(t, os.WriteFile(source, []byte(`
int helper(int x) { return x + 1; }
int main(void) { return helper(1); }
`), 0o644))
	binary := filepath.Join(directory, "tiny")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("cannot build tiny program: %v\n%s", err, output)
	}

	db, cleanup := isolatedCLIDB(t)
	defer cleanup()
	section := ".text"
	if runtime.GOOS == "darwin" {
		section = "__TEXT,__text"
	}
	name := "cli-replace-" + uuid.NewString()
	code, out, errOut := runCLI("save", "--name", name, "--section", section, binary)
	require.Zero(t, code, "save failed: %s\n%s", errOut, out)
	oldCodes, oldMax := programCodeStats(t, db, name)
	require.NotZero(t, oldCodes)

	corrupt := filepath.Join(directory, "corrupt.bin")
	require.NoError(t, os.WriteFile(corrupt, []byte("not an executable"), 0o644))
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"invalid flag", []string{"save", "--name", name, "--replace", "--asm-syntax", "invalid", "--section", section, binary}},
		{"missing file", []string{"save", "--name", name, "--replace", "--section", section, filepath.Join(directory, "missing")}},
		{"invalid file", []string{"save", "--name", name, "--replace", "--section", section, corrupt}},
		{"unknown SSA pass", []string{"save", "--name", name, "--replace", "--ssa-pass", "unknown-pass", "--section", section, binary}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, _, errOut := runCLI(tc.args...)
			require.NotZero(t, code, "failure case succeeded")
			require.NotEmpty(t, errOut)
			codes, maxID := programCodeStats(t, db, name)
			require.Equal(t, oldCodes, codes, "old program rows changed")
			require.Equal(t, oldMax, maxID, "old program was replaced")
			require.Zero(t, stagingProgramCount(t, db), "staging rows were left behind")
			_, err := ssadb.GetProgram(name, "")
			require.NoError(t, err, "old program disappeared")
		})
	}

	code, out, errOut = runCLI("save", "--name", name, "--replace", "--section", section, binary)
	require.Zero(t, code, "replace failed: %s\n%s", errOut, out)
	require.Contains(t, out, "Program: "+name)
	require.Zero(t, stagingProgramCount(t, db), "staging rows were left behind")
	codes, maxID := programCodeStats(t, db, name)
	require.NotZero(t, codes)
	require.NotEqual(t, oldMax, maxID, "replace did not write new instructions")
	_, err := ssadb.GetProgram(name, "")
	require.NoError(t, err)
	code, out, errOut = runCLI("audit", "--program", name, "helper(* as $args) as $call")
	require.Zero(t, code, "audit after replace failed: %s\n%s", errOut, out)
	require.Contains(t, out, "helper")
}

func isolatedCLIDB(t *testing.T) (*gorm.DB, func()) {
	t.Helper()
	database, err := consts.CreateSSAProjectDatabase(consts.SQLiteExtend, filepath.Join(t.TempDir(), "ssa.db"))
	require.NoError(t, err)
	oldSSA := ssadb.GetDB()
	oldProject := consts.GetGormSSAProjectDataBase()
	ssadb.SetDB(database)
	consts.SetGormSSAProjectDatabase(database)
	return database, func() {
		ssadb.SetDB(oldSSA)
		consts.SetGormSSAProjectDatabase(oldProject)
		_ = database.Close()
	}
}

func programCodeStats(t *testing.T, db *gorm.DB, program string) (int, int64) {
	t.Helper()
	var count int
	var maxRowID int64
	require.NoError(t, db.Raw(`SELECT count(*), COALESCE(MAX(id), 0) FROM "`+ssadb.TableIrCodes+`" WHERE program_name = ?`, program).Row().Scan(&count, &maxRowID))
	return count, maxRowID
}

func stagingProgramCount(t *testing.T, db *gorm.DB) int {
	t.Helper()
	var count int
	require.NoError(t, db.Raw(`SELECT count(*) FROM "`+ssadb.TableIrPrograms+`" WHERE program_name LIKE 'reify-staging-%'`).Row().Scan(&count))
	return count
}

func TestCLIStructsFunctionIncludesFrameCallee(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "pair.c")
	code := "struct pair { int first; int second; };\n" +
		"__attribute__((noinline)) int consume(struct pair *p) { p->first = 1; p->second = 2; return p->first + p->second; }\n" +
		"int main(void) { struct pair p; return consume(&p) == 3 ? 0 : 1; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "pair")
	if output, err := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-o", binary, source).CombinedOutput(); err != nil {
		t.Skipf("cannot build example: %v\n%s", err, output)
	}
	status, out, errOut := runCLI("lift", "--mode", "ssair", "--func", "main", "--json", binary)
	if status != 0 || errOut != "" {
		t.Fatalf("lift: %d %s", status, errOut)
	}
	var report liftReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range report.Structs {
		if len(candidate.Fields) != 2 {
			continue
		}
		if candidate.Fields[0].Offset == 0 && candidate.Fields[0].Size == 4 &&
			candidate.Fields[1].Offset == 4 && candidate.Fields[1].Size == 4 {
			return
		}
	}
	t.Fatalf("callee pair layout missing:\n%s", out)
}

func TestCLIRecoversStructs(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "pair.c")
	code := "struct pair { int first; int second; };\n" +
		"int sum(struct pair *p) { p->second = 2; return p->first + p->second; }\n" +
		"int main(void) { struct pair p = {1, 2}; return sum(&p); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "pair")
	if output, err := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-o", binary, source).CombinedOutput(); err != nil {
		t.Skipf("cannot build example: %v\n%s", err, output)
	}
	status, out, errOut := runCLI("lift", "--mode", "ssair", "--json", binary)
	if status != 0 || errOut != "" {
		t.Fatalf("lift: %d %s", status, errOut)
	}
	var report liftReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Structs) == 0 {
		t.Fatalf("no structures recovered:\n%s", out)
	}
	if !strings.Contains(report.StructCSource, "struct recovered_") {
		t.Fatalf("C declarations are missing:\n%s", report.StructCSource)
	}
}

// TestCLILiftIncludesStructures checks that one lift call carries the recovered
// layouts in both text and JSON, and that --c prints only the declarations.
func TestCLILiftIncludesStructures(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "pair.c")
	code := "struct pair { int first; int second; };\n" +
		"int sum(struct pair *p) { p->first = 1; p->second = 2; return p->first + p->second; }\n" +
		"int main(void) { struct pair p = {1, 2}; return sum(&p); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "pair")
	if output, err := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-o", binary, source).CombinedOutput(); err != nil {
		t.Skipf("cannot build example: %v\n%s", err, output)
	}
	status, out, errOut := runCLI("lift", "--mode", "ssair", binary)
	if status != 0 || errOut != "" {
		t.Fatalf("lift: %d %s", status, errOut)
	}
	if !strings.Contains(out, "Structures:") || !strings.Contains(out, "CONFIDENCE") {
		t.Fatalf("text output lacks the structure table:\n%s", out)
	}
	status, out, errOut = runCLI("lift", "--c", binary)
	if status != 0 || errOut != "" {
		t.Fatalf("lift --c: %d %s", status, errOut)
	}
	if !strings.Contains(out, "struct recovered_") || strings.Contains(out, "Scope:") {
		t.Fatalf("--c output is not a declaration list:\n%s", out)
	}
	status, out, errOut = runCLI("lift", "--mode", "ssair", "--no-structs", binary)
	if status != 0 || errOut != "" {
		t.Fatalf("lift --no-structs: %d %s", status, errOut)
	}
	if strings.Contains(out, "Structures:") {
		t.Fatalf("--no-structs still printed a table:\n%s", out)
	}
	if status, _, _ := runCLI("structs", binary); status != 2 {
		t.Fatalf("structs command still exists: %d", status)
	}
}

// buildCallsFixture compiles a small non-PIE binary with a known call chain:
// main -> combine -> leaf_add/leaf_mul, which is enough to check one hop, two
// hops and the reverse direction.
func buildCallsFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "calls.c")
	err := os.WriteFile(src, []byte(`
#include <stdio.h>
int leaf_add(int a, int b) { return a + b; }
int leaf_mul(int a, int b) { return a * b; }
int combine(int x) { return leaf_add(leaf_mul(x, 2), 3); }
int main(void) { printf("%d\n", combine(5)); return 0; }
`), 0o644)
	require.NoError(t, err)
	bin := filepath.Join(dir, "calls")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", bin, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot compile test binary: %v\n%s", err, out)
	}
	return bin
}

type callsCLIReport struct {
	Scope   string           `json:"scope"`
	Focus   string           `json:"focus"`
	Depth   int              `json:"depth"`
	Reverse bool             `json:"reverse"`
	Edges   []reify.CallEdge `json:"edges"`
	Error   string           `json:"error"`
}

func decodeCalls(t *testing.T, out string) callsCLIReport {
	t.Helper()
	var report callsCLIReport
	require.NoError(t, json.Unmarshal([]byte(out), &report), out)
	return report
}

func calleeNames(edges []reify.CallEdge) []string {
	names := make([]string, 0, len(edges))
	for _, edge := range edges {
		names = append(names, edge.CalleeName)
	}
	return names
}

func TestCLICallsGraphDepthAllAndReverse(t *testing.T) {
	bin := buildCallsFixture(t)
	code, out, errOut := runCLI("calls", "--json", "--func", "main", bin)
	require.Equal(t, 0, code, errOut)
	one := decodeCalls(t, out)
	require.Equal(t, "calls", one.Scope)
	require.Equal(t, "main", one.Focus)
	require.Equal(t, 1, one.Depth)
	require.Contains(t, calleeNames(one.Edges), "combine")
	require.NotContains(t, calleeNames(one.Edges), "leaf_add", "one hop must not include grandchildren")

	code, out, errOut = runCLI("calls", "--json", "--func", "main", "--depth", "2", bin)
	require.Equal(t, 0, code, errOut)
	two := decodeCalls(t, out)
	require.Contains(t, calleeNames(two.Edges), "leaf_add")
	require.Contains(t, calleeNames(two.Edges), "leaf_mul")

	code, out, errOut = runCLI("calls", "--json", "--all", bin)
	require.Equal(t, 0, code, errOut)
	all := decodeCalls(t, out)
	require.Greater(t, len(all.Edges), len(two.Edges))
	require.Contains(t, calleeNames(all.Edges), "leaf_add")

	code, out, errOut = runCLI("calls", "--json", "--func", "combine", "--reverse", bin)
	require.Equal(t, 0, code, errOut)
	reverse := decodeCalls(t, out)
	require.True(t, reverse.Reverse)
	require.Len(t, reverse.Edges, 1)
	require.Equal(t, "main", reverse.Edges[0].CallerName)

	// An empty result is a list, not null.
	code, out, errOut = runCLI("calls", "--json", "--func", "leaf_add", bin)
	require.Equal(t, 0, code, errOut)
	require.Contains(t, out, "\"edges\": []")
}

func TestCLIDynamicReachability(t *testing.T) {
	bin := buildCallsFixture(t)
	code, out, errOut := runCLI("dynamic", "--json", "--reachability", bin)
	require.Equal(t, 0, code, errOut)
	var report struct {
		Scope   string                     `json:"scope"`
		Imports []reify.ImportReachability `json:"imports"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &report), out)
	require.Equal(t, "dynamic", report.Scope)
	require.NotEmpty(t, report.Imports)
	reached := ""
	for _, entry := range report.Imports {
		if entry.Name == "printf" {
			require.True(t, entry.Reachable, "printf is called by the fixture")
			require.NotZero(t, entry.PLT)
			require.NotZero(t, entry.Caller)
			reached = entry.CallerName
		}
	}
	require.NotEmpty(t, reached, "printf must be in the import table")
	code, out, errOut = runCLI("dynamic", "--json", "--reachability", "--unreachable", bin)
	require.Equal(t, 0, code, errOut)
	require.NotContains(t, out, "\"name\": \"printf\"", "printf is filtered out")
}

func TestCLILiftSourceDataMode(t *testing.T) {
	bin := buildCallsFixture(t)
	for _, tc := range []struct{ mode, decl string }{{"auto", "static"}, {"inline", "static"}, {"external", "extern"}} {
		code, out, errOut := runCLI("lift", "--raw", "--mode", "source", "--func", "main", "--data", tc.mode, bin)
		require.Equal(t, 0, code, errOut)
		require.Contains(t, out, tc.decl+" uint8_t __reify_data_")
	}
	code, _, _ := runCLI("lift", "--mode", "source", "--data", "invalid", bin)
	require.Equal(t, 2, code)
}

func TestCLILiftCodeOnly(t *testing.T) {
	bin := buildCallsFixture(t)
	code, out, errOut := runCLI("lift", "--raw", "--mode", "source", "--func", "main", "--code-only", bin)
	require.Equal(t, 0, code, errOut)
	require.Contains(t, out, "data omitted")
	require.NotContains(t, out, "__reify_data_")
	code, out, errOut = runCLI("lift", "--raw", "--mode", "source", "--func", "main", bin)
	require.Equal(t, 0, code, errOut)
	require.Contains(t, out, "__reify_data_", "the default render still carries data bytes")
	require.Greater(t, len(out), 0)
}

func buildSwitchFixture(t *testing.T, flags ...string) string {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "switch.c")
	err := os.WriteFile(src, []byte(`
#include <stdio.h>
__attribute__((noinline)) static int f0(int x){ return x*3; }
__attribute__((noinline)) static int f1(int x){ return x+7; }
__attribute__((noinline)) static int f2(int x){ return x-9; }
__attribute__((noinline)) static int f3(int x){ return x^5; }
__attribute__((noinline)) static int f4(int x){ return x*11; }
__attribute__((noinline)) static int f5(int x){ return x/2; }
int pick(int x) {
    switch (x) {
    case 0: return f0(x);
    case 1: return f1(x);
    case 2: return f2(x);
    case 3: return f3(x);
    case 4: return f4(x);
    case 5: return f5(x);
    default: return -1;
    }
}
int main(int argc, char **argv) { printf("%d\n", pick(argc)); return 0; }
`), 0o644)
	require.NoError(t, err)
	bin := filepath.Join(dir, "switch")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	args := append(append([]string{"-O2"}, flags...), "-o", bin, src)
	if out, err := exec.Command("gcc", args...).CombinedOutput(); err != nil {
		t.Skipf("cannot compile test binary: %v\n%s", err, out)
	}
	return bin
}

// TestCLITablesCommand checks the table command end to end: the JSON envelope
// must carry the base and every target, not just a count.
func TestCLITablesCommand(t *testing.T) {
	bin := buildSwitchFixture(t, "-fno-pie", "-no-pie")
	code, out, errOut := runCLI("tables", "--json", "--func", "pick", bin)
	require.Equal(t, 0, code, errOut)
	var report struct {
		Scope  string `json:"scope"`
		Tables []struct {
			Site      uint64   `json:"site"`
			Base      uint64   `json:"base"`
			EntrySize int      `json:"entry_size"`
			Relative  bool     `json:"relative"`
			Entries   []uint64 `json:"entries"`
		} `json:"tables"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &report))
	require.Equal(t, "tables", report.Scope)
	require.Len(t, report.Tables, 1)
	require.NotZero(t, report.Tables[0].Base)
	require.Equal(t, 8, report.Tables[0].EntrySize)
	require.False(t, report.Tables[0].Relative)
	require.Len(t, report.Tables[0].Entries, 6)

	code, out, errOut = runCLI("tables", "--json", bin)
	require.Equal(t, 0, code, errOut)
	require.NoError(t, json.Unmarshal([]byte(out), &report))
	require.NotEmpty(t, report.Tables, "the whole-image scan finds the same table")
}

func buildFormatFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "format.c")
	err := os.WriteFile(src, []byte(`
#include <stdio.h>
int main(void) {
    char buf[64];
    snprintf(buf, sizeof buf, "%s=%d", "alpha", 42);
    printf("hello %s\n", "alpha");
    return 0;
}
`), 0o644)
	require.NoError(t, err)
	bin := filepath.Join(dir, "format")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", bin, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot compile test binary: %v\n%s", err, out)
	}
	return bin
}

// TestCLIFormatsCommand checks the format view end to end: the expansion and
// the built command must reach the JSON envelope.
func TestCLIFormatsCommand(t *testing.T) {
	bin := buildFormatFixture(t)
	code, out, errOut := runCLI("formats", "--json", "--func", "main", bin)
	require.Equal(t, 0, code, errOut)
	var report struct {
		Scope string `json:"scope"`
		Calls []struct {
			CalleeName   string `json:"callee_name"`
			Format       string `json:"format"`
			Expansion    string `json:"format_expansion"`
			BuiltCommand string `json:"built_command"`
			Arguments    []struct {
				Directive string `json:"directive"`
				Text      string `json:"text"`
				Value     uint64 `json:"value"`
				Resolved  bool   `json:"resolved"`
			} `json:"arguments"`
		} `json:"calls"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &report))
	require.Equal(t, "formats", report.Scope)
	require.Len(t, report.Calls, 2)
	var snprintfCall int = -1
	for index, call := range report.Calls {
		if call.CalleeName == "snprintf" {
			snprintfCall = index
		}
	}
	require.GreaterOrEqual(t, snprintfCall, 0)
	call := report.Calls[snprintfCall]
	require.Equal(t, "%s=%d", call.Format)
	require.Equal(t, "alpha=42", call.Expansion)
	require.Equal(t, "alpha=42", call.BuiltCommand)
	require.Len(t, call.Arguments, 2)
	require.Equal(t, "alpha", call.Arguments[0].Text)
	require.True(t, call.Arguments[0].Resolved)
	require.Equal(t, uint64(42), call.Arguments[1].Value)

	code, out, errOut = runCLI("formats", bin)
	require.Equal(t, 0, code, errOut)
	require.Contains(t, out, "alpha=42")
}

func buildConfigFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "config.c")
	err := os.WriteFile(src, []byte(`
#include <stdio.h>
#include <stdlib.h>
static int load_file(const char *path) {
    FILE *fp = fopen(path, "r");
    if (!fp) return -1;
    fclose(fp);
    return 0;
}
int config_system(void) {
    const char *override = getenv("APP_CONFIG_SYSTEM");
    if (override) return load_file(override);
    return load_file("/etc/app.conf");
}
int config_global(void) {
    const char *override = getenv("APP_CONFIG_GLOBAL");
    if (override) return load_file(override);
    return load_file("~/.apprc");
}
int main(void) { config_system(); config_global(); return 0; }
`), 0o644)
	require.NoError(t, err)
	bin := filepath.Join(dir, "config")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", bin, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot compile test binary: %v\n%s", err, out)
	}
	return bin
}

// TestCLIConfigStack checks the configuration stack view: the file, the
// function that reads it and the overriding variable all reach the output.
func TestCLIConfigStack(t *testing.T) {
	bin := buildConfigFixture(t)
	code, out, errOut := runCLI("config", "--stack", "--json", bin)
	require.Equal(t, 0, code, errOut)
	var report struct {
		Scope   string `json:"scope"`
		Sources []struct {
			Rank         int      `json:"rank"`
			Path         string   `json:"path"`
			Scope        string   `json:"scope"`
			FunctionName string   `json:"function_name"`
			Env          []string `json:"env"`
		} `json:"sources"`
		Note string `json:"note"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &report))
	require.Equal(t, "config", report.Scope)
	require.Len(t, report.Sources, 2)
	require.Equal(t, "/etc/app.conf", report.Sources[0].Path)
	require.Equal(t, "system", report.Sources[0].Scope)
	require.Equal(t, "config_system", report.Sources[0].FunctionName)
	require.Equal(t, []string{"APP_CONFIG_SYSTEM"}, report.Sources[0].Env)
	require.Equal(t, "~/.apprc", report.Sources[1].Path)
	require.Equal(t, []string{"APP_CONFIG_GLOBAL"}, report.Sources[1].Env)
	require.NotEmpty(t, report.Note)

	code, out, errOut = runCLI("config", "--stack", bin)
	require.Equal(t, 0, code, errOut)
	require.Contains(t, out, "/etc/app.conf")
	require.Contains(t, out, "APP_CONFIG_SYSTEM")
}

// TestCLICallsFocusByBareAddress pins round-5 G1: a focused query by bare
// address must resolve the enclosing function and return its calls, not an
// empty list. The address comes from the fixture's own symbol table; a system
// binary moves between distributions, which made a pinned address empty on CI.
func TestCLICallsFocusByBareAddress(t *testing.T) {
	bin := buildCallsFixture(t)
	artifact, _, err := reify.Inspect(context.Background(), bin)
	require.NoError(t, err)
	address := uint64(0)
	for _, symbol := range artifact.Image.Symbols {
		if symbol.Name == "combine" && symbol.Address != 0 {
			address = symbol.Address
			break
		}
	}
	artifact.Close()
	require.NotZero(t, address, "the fixture must carry a combine symbol")

	code, out, errOut := runCLI("calls", "--func", fmt.Sprintf("0x%x", address), "--json", bin)
	require.Equal(t, 0, code, errOut)
	report := decodeCalls(t, out)
	require.NotNil(t, report.Edges)
	require.Len(t, report.Edges, 2)
	names := make(map[string]bool, len(report.Edges))
	for _, edge := range report.Edges {
		require.Equal(t, address, edge.Caller)
		require.False(t, edge.Indirect)
		names[edge.CalleeName] = true
	}
	require.Equal(t, map[string]bool{"leaf_add": true, "leaf_mul": true}, names)
}

// TestCLICallsEmptyResultIsList checks that a function without direct calls
// returns an empty list and still reports coverage.
func TestCLICallsEmptyResultIsList(t *testing.T) {
	bin := buildFormatFixture(t)
	code, out, errOut := runCLI("calls", "--func", "main", "--json", bin)
	require.Equal(t, 0, code, errOut)
	var report struct {
		Edges    []json.RawMessage `json:"edges"`
		Coverage struct {
			Refs      int  `json:"refs"`
			Truncated bool `json:"truncated"`
		} `json:"coverage"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &report))
	require.NotNil(t, report.Edges)
	require.Greater(t, report.Coverage.Refs, 0)
	require.False(t, report.Coverage.Truncated)
}
