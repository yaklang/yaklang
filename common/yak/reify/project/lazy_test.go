package project

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestFunctionDetailParsesOnceAndCaches(t *testing.T) {
	counter := &countingAnalyzer{}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestFunctionDetailParsesOnceAndCaches")
	ref := fmt.Sprintf("0x%x", function.Address)

	first, err := project.FunctionDetail(ctx, ref)
	if err != nil {
		t.Fatalf("first detail: %v", err)
	}
	if counter.Calls() != 1 {
		t.Fatalf("first detail parsed %d time(s), want 1", counter.Calls())
	}
	if first.Assembly == nil || first.Assembly.Text == "" {
		t.Fatal("assembly layer is empty")
	}
	if len(first.Assembly.Instructions) == 0 {
		t.Fatal("assembly address index is empty")
	}
	if first.LowIR == nil || len(first.LowIR.Instructions) == 0 {
		t.Fatal("lowir layer is empty")
	}
	if first.LowIR.Function.Name == "" {
		t.Fatal("lowir function has no name")
	}

	second, err := project.FunctionDetail(ctx, ref)
	if err != nil {
		t.Fatalf("second detail: %v", err)
	}
	if counter.Calls() != 1 {
		t.Fatalf("second detail parsed %d time(s), want 1", counter.Calls())
	}
	if second.Assembly.InstructionCount != first.Assembly.InstructionCount {
		t.Fatalf("cached instruction count changed: %d -> %d", first.Assembly.InstructionCount, second.Assembly.InstructionCount)
	}

	assembly, err := project.Assembly(ctx, ref)
	if err != nil {
		t.Fatalf("assembly: %v", err)
	}
	if !assembly.CacheHit || counter.Calls() != 1 {
		t.Fatalf("assembly after lowir: hit=%v calls=%d, want hit=true calls=1", assembly.CacheHit, counter.Calls())
	}

	stats, err := project.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.AssemblyArtifacts != 1 || stats.LowIRArtifacts != 1 {
		t.Fatalf("stored artifacts: %d asm, %d lowir", stats.AssemblyArtifacts, stats.LowIRArtifacts)
	}

	line := first.Assembly.Instructions[0]
	mapping, err := project.AddressMap(ctx, line.Address)
	if err != nil {
		t.Fatalf("address map: %v", err)
	}
	if mapping.Instruction == nil || mapping.Instruction.Address != line.Address {
		t.Fatalf("address map did not resolve the cached instruction: %+v", mapping.Instruction)
	}
	if mapping.Function == nil || mapping.Function.ID != function.ID {
		t.Fatalf("address map did not resolve the function: %+v", mapping.Function)
	}
	if mapping.Section == nil || !mapping.Section.Executable {
		t.Fatalf("address map did not resolve an executable section: %+v", mapping.Section)
	}
}

func TestConcurrentSameFunctionParsesOnce(t *testing.T) {
	counter := &countingAnalyzer{delay: 100 * time.Millisecond}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestConcurrentSameFunctionParsesOnce")
	ref := fmt.Sprintf("0x%x", function.Address)

	const workers = 8
	var wait sync.WaitGroup
	results := make([]*LowIRView, workers)
	errs := make([]error, workers)
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(slot int) {
			defer wait.Done()
			results[slot], errs[slot] = project.LowIR(ctx, ref)
		}(index)
	}
	wait.Wait()
	if counter.Calls() != 1 {
		t.Fatalf("concurrent queries parsed %d time(s), want 1", counter.Calls())
	}
	for index := range results {
		if errs[index] != nil {
			t.Fatalf("worker %d: %v", index, errs[index])
		}
		if results[index].InstructionCount != results[0].InstructionCount {
			t.Fatalf("worker %d saw %d instructions, worker 0 saw %d", index, results[index].InstructionCount, results[0].InstructionCount)
		}
	}
}

func TestVersionChangeInvalidatesDerivedLayers(t *testing.T) {
	counter := &countingAnalyzer{}
	dir, id := copyFixtureDatabase(t)
	project := openFixtureProject(t, dir, id, WithAnalyzer(counter))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestVersionChangeInvalidatesDerivedLayers")
	ref := fmt.Sprintf("0x%x", function.Address)
	if _, err := project.FunctionDetail(ctx, ref); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := project.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	upgraded := &countingAnalyzer{}
	project = openFixtureProject(t, dir, id, WithAnalyzerVersion("test-version-2"), WithAnalyzer(upgraded))
	stats, err := project.Stats(ctx)
	if err != nil {
		t.Fatalf("stats after upgrade: %v", err)
	}
	if stats.AssemblyArtifacts != 0 || stats.LowIRArtifacts != 0 {
		t.Fatalf("version change kept derived rows: %+v", stats)
	}
	view, err := project.FunctionDetail(ctx, ref)
	if err != nil {
		t.Fatalf("parse after upgrade: %v", err)
	}
	if upgraded.Calls() != 1 {
		t.Fatalf("upgraded analyzer ran %d time(s)", upgraded.Calls())
	}
	if view.Assembly == nil || view.Assembly.Text == "" {
		t.Fatal("upgraded view has no assembly")
	}
	stats, err = project.Stats(ctx)
	if err != nil {
		t.Fatalf("stats after reparse: %v", err)
	}
	if stats.AssemblyArtifacts != 1 || stats.AnalyzerVersion != "test-version-2" {
		t.Fatalf("reparse did not store the new version: %+v", stats)
	}
}

func TestReimportClearsDerivedLayers(t *testing.T) {
	counter := &countingAnalyzer{}
	dir, id := copyFixtureDatabase(t)
	project := openFixtureProject(t, dir, id, WithAnalyzer(counter))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestReimportClearsDerivedLayers")
	if _, err := project.FunctionDetail(ctx, fmt.Sprintf("0x%x", function.Address)); err != nil {
		t.Fatalf("parse: %v", err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	reimported, err := store.Reimport(ctx, id, WithAnalyzer(counter))
	if err != nil {
		t.Fatalf("reimport: %v", err)
	}
	defer reimported.Close()
	stats, err := reimported.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.AssemblyArtifacts != 0 || stats.LowIRArtifacts != 0 {
		t.Fatalf("reimport kept derived rows: %+v", stats)
	}
	if stats.Functions == 0 {
		t.Fatal("reimport lost base metadata")
	}
}

func TestParseASMLinesAcrossRenderings(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		lines int
		bytes int
	}{
		{
			name:  "x86",
			text:  "0x1040  48 83 ec 08              sub rsp, 0x8\n0x1044  31 c0                    xor eax, eax\n",
			lines: 2,
			bytes: 2,
		},
		{
			name:  "arm64",
			text:  "0x1000  fd 7b bf a9 fd 03 00 91  ret\n",
			lines: 1,
			bytes: 8,
		},
		{
			name:  "loong64",
			text:  "0x1200  29 00 00 02  addi.d $sp, $sp, 0\n",
			lines: 1,
			bytes: 4,
		},
		{
			name:  "no-index",
			text:  "not a disassembly line\n0x1000  4e 75 6e  ret\n",
			lines: 1,
			bytes: 3,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			lines := parseASMLines(test.text)
			if len(lines) != test.lines {
				t.Fatalf("got %d lines, want %d", len(lines), test.lines)
			}
			if lines[len(lines)-1].byteLength != test.bytes {
				t.Fatalf("last line byte length %d, want %d", lines[len(lines)-1].byteLength, test.bytes)
			}
			for _, line := range lines {
				if line.lineOffset < 0 || line.lineOffset+line.lineLength > len(test.text) {
					t.Fatalf("line range out of bounds: %+v", line)
				}
			}
		})
	}
}

func TestPayloadRangeReadsAcrossChunks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "payload.sqlite")
	writer, err := createDatabase(path, false)
	if err != nil {
		t.Fatalf("create database: %v", err)
	}
	defer writer.Close()
	content := make([]byte, PayloadChunkSize*2+1234)
	for index := range content {
		content[index] = byte(index % 251)
	}
	tx, err := writer.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	digest, err := putPayload(context.Background(), tx, content)
	if err != nil {
		tx.Rollback()
		t.Fatalf("put payload: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	reader, err := openReader(path, true)
	if err != nil {
		t.Fatalf("open reader: %v", err)
	}
	defer reader.Close()
	offset := int64(PayloadChunkSize - 10)
	data, total, eof, err := readPayloadRange(context.Background(), reader, digest, offset, 32)
	if err != nil {
		t.Fatalf("range read: %v", err)
	}
	if total != int64(len(content)) || eof {
		t.Fatalf("total=%d eof=%v", total, eof)
	}
	for index, value := range data {
		if value != content[int(offset)+index] {
			t.Fatalf("byte %d = %d, want %d", index, value, content[int(offset)+index])
		}
	}
	tail, _, eof, err := readPayloadRange(context.Background(), reader, digest, int64(len(content)-4), 16)
	if err != nil {
		t.Fatalf("tail read: %v", err)
	}
	if !eof || len(tail) != 4 {
		t.Fatalf("tail read: eof=%v len=%d", eof, len(tail))
	}
	if _, _, _, err := readPayloadRange(context.Background(), reader, digest, 0, MaxByteReadLength+1); err == nil {
		t.Fatal("oversized range read did not fail")
	}
}
