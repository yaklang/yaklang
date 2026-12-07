package test

import (
	"context"
	"os"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
)

type expectedField struct {
	offset   int64
	size     int64
	kind     structrecover.Kind
	name     string
	pointee  string
	unsigned bool
	nested   []expectedField
}

type qualitySample struct {
	name          string
	binaryEnv     string
	function      string
	size          int64
	expectedTotal int
	fields        []expectedField
	// partial marks a type whose listed fields are the ones this method
	// exposes, not the whole type. Extra recovered fields are expected and are
	// not scored as mismatches.
	partial bool
	// maxRecovered bounds a partial view so a foreign class cannot enlarge it.
	maxRecovered int
}

func qualitySamples() []qualitySample {
	fileinfo := []expectedField{
		{offset: 0, size: 8, kind: structrecover.KindPointer, name: "name", pointee: "char"},
		{offset: 8, size: 8, kind: structrecover.KindPointer, name: "linkname", pointee: "char"},
		{offset: 16, size: 8, kind: structrecover.KindPointer, name: "absolute_name", pointee: "char"},
		{offset: 24, size: 144, kind: structrecover.KindStruct, name: "stat", nested: []expectedField{
			{offset: 0, size: 8, kind: structrecover.KindInt, name: "st_dev", unsigned: true},
			{offset: 8, size: 8, kind: structrecover.KindInt, name: "st_ino", unsigned: true},
			{offset: 16, size: 8, kind: structrecover.KindInt, name: "st_nlink", unsigned: true},
			{offset: 24, size: 4, kind: structrecover.KindInt, name: "st_mode", unsigned: true},
			{offset: 28, size: 4, kind: structrecover.KindInt, name: "st_uid", unsigned: true},
			{offset: 32, size: 4, kind: structrecover.KindInt, name: "st_gid", unsigned: true},
			{offset: 36, size: 4, kind: structrecover.KindInt, name: "__pad0"},
			{offset: 40, size: 8, kind: structrecover.KindInt, name: "st_rdev", unsigned: true},
			{offset: 48, size: 8, kind: structrecover.KindInt, name: "st_size"},
			{offset: 56, size: 8, kind: structrecover.KindInt, name: "st_blksize"},
			{offset: 64, size: 8, kind: structrecover.KindInt, name: "st_blocks"},
			{offset: 72, size: 16, kind: structrecover.KindStruct, name: "st_atim", nested: []expectedField{
				{offset: 0, size: 8, kind: structrecover.KindInt, name: "tv_sec"},
				{offset: 8, size: 8, kind: structrecover.KindInt, name: "tv_nsec"},
			}},
			{offset: 88, size: 16, kind: structrecover.KindStruct, name: "st_mtim", nested: []expectedField{
				{offset: 0, size: 8, kind: structrecover.KindInt, name: "tv_sec"},
				{offset: 8, size: 8, kind: structrecover.KindInt, name: "tv_nsec"},
			}},
			{offset: 104, size: 16, kind: structrecover.KindStruct, name: "st_ctim", nested: []expectedField{
				{offset: 0, size: 8, kind: structrecover.KindInt, name: "tv_sec"},
				{offset: 8, size: 8, kind: structrecover.KindInt, name: "tv_nsec"},
			}},
			{offset: 120, size: 8, kind: structrecover.KindArray, name: "__glibc_reserved", unsigned: true},
		}},
		{offset: 168, size: 4, kind: structrecover.KindInt, name: "filetype"},
		{offset: 196, size: 4, kind: structrecover.KindInt, name: "quoted"},
		{offset: 200, size: 8, kind: structrecover.KindInt, name: "width", unsigned: true},
	}
	commit := []expectedField{
		{offset: 0, size: 44, kind: structrecover.KindStruct, name: "object", nested: []expectedField{
			{offset: 0, size: 4, kind: structrecover.KindInt, name: "parsed_type", unsigned: true},
			{offset: 4, size: 4, kind: structrecover.KindInt, name: "flags", unsigned: true},
			{offset: 8, size: 1, kind: structrecover.KindArray, name: "hash", unsigned: true},
			{offset: 40, size: 4, kind: structrecover.KindInt, name: "algo", unsigned: true},
		}},
		{offset: 48, size: 8, kind: structrecover.KindInt, name: "date"},
		{offset: 56, size: 8, kind: structrecover.KindPointer, name: "parents", pointee: "struct commit_list"},
		{offset: 64, size: 8, kind: structrecover.KindPointer, name: "maybe_tree", pointee: "struct tree"},
		{offset: 72, size: 4, kind: structrecover.KindInt, name: "index", unsigned: true},
	}
	return []qualitySample{
		{name: "ls-fileinfo", binaryEnv: "REIFY_LS_BINARY", function: "print_dir", size: 208, expectedTotal: 28, fields: fileinfo},
		{name: "git-commit", binaryEnv: "REIFY_GIT_BINARY", function: "parse_commit_buffer", size: 80, expectedTotal: 9, fields: commit},
		// GetNow observes three Environment offsets. 1784 is Environment's
		// cpu_prof_interval_ in the class layout, but this call graph never
		// touches it; v8::internal::Heap::RecordStats does, and its view must
		// stay a separate type. maxRecovered catches a regression that merges
		// the Heap view back in.
		{name: "node-environment", binaryEnv: "REIFY_NODE_BINARY", function: "_ZN4node11Environment6GetNowEv", size: 3272, expectedTotal: 147, partial: true, maxRecovered: 4, fields: []expectedField{
			{offset: 200, size: 8, kind: structrecover.KindPointer, name: "isolate_", pointee: "v8::Isolate"},
			{offset: 208, size: 8, kind: structrecover.KindPointer, name: "isolate_data_", pointee: "node::IsolateData"},
			{offset: 1552, size: 8, kind: structrecover.KindInt, name: "timer_base_", unsigned: true},
		}},
	}
}

type qualityCounts struct {
	recovered int
	matched   int
	names     int
	types     int
	pointers  int
	expectedP int
	// strict marks a sample whose expected list is the whole type, so a field
	// outside the list is a mismatch.
	strict bool
}

func scoreFields(t *testing.T, recovered []structrecover.Field, expected []expectedField, counts *qualityCounts) {
	t.Helper()
	for _, got := range recovered {
		counts.recovered++
		var want *expectedField
		for index := range expected {
			if expected[index].offset == got.Offset && expected[index].size == got.Size {
				want = &expected[index]
				break
			}
		}
		if want == nil {
			if counts.strict {
				t.Errorf("unexpected field %+v", got)
			}
			continue
		}
		counts.matched++
		if got.Name == want.name {
			counts.names++
		} else {
			t.Errorf("field %d name = %q, want %q", got.Offset, got.Name, want.name)
		}
		typeOK := got.Kind == want.kind && got.Unsigned == want.unsigned
		if want.kind == structrecover.KindArray {
			typeOK = typeOK && got.Count > 0
		}
		if typeOK {
			counts.types++
		} else {
			t.Errorf("field %d type = %+v, want kind=%v unsigned=%v", got.Offset, got, want.kind, want.unsigned)
		}
		if want.kind == structrecover.KindPointer {
			counts.expectedP++
			if got.Kind == structrecover.KindPointer {
				counts.pointers++
			}
			if want.pointee != "" && got.Pointee != want.pointee {
				t.Errorf("field %d pointee = %q, want %q", got.Offset, got.Pointee, want.pointee)
			}
		}
		if want.nested != nil {
			if got.Nested == nil {
				t.Errorf("field %d has no nested layout", got.Offset)
				continue
			}
			scoreFields(t, got.Nested.Fields, want.nested, counts)
		}
	}
}

func countExpectedFields(fields []expectedField) int {
	total := len(fields)
	for _, field := range fields {
		total += countExpectedFields(field.nested)
	}
	return total
}

func TestSemanticQualitySamples(t *testing.T) {
	samples := qualitySamples()
	for _, sample := range samples {
		if os.Getenv(sample.binaryEnv) == "" {
			t.Skipf("%s is not set", sample.binaryEnv)
		}
	}
	total := qualityCounts{}
	for _, sample := range samples {
		binary := os.Getenv(sample.binaryEnv)
		result, err := reify.Lift(context.Background(), binary,
			reify.WithMode(reify.ModeAll),
			reify.WithFunction(sample.function),
			reify.WithCallees(true),
		)
		if err != nil {
			t.Fatalf("%s: lift: %v", sample.name, err)
		}
		recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
		_ = result.Close()
		if err != nil {
			t.Fatalf("%s: recover: %v", sample.name, err)
		}
		var layout *structrecover.Struct
		for _, candidate := range recovered.Structs {
			if candidate.Size == sample.size {
				layout = candidate
				break
			}
		}
		if layout == nil {
			t.Fatalf("%s: no %d-byte layout: %+v", sample.name, sample.size, recovered.Structs)
		}
		counts := qualityCounts{strict: !sample.partial}
		scoreFields(t, layout.Fields, sample.fields, &counts)
		coverage := float64(counts.matched) / float64(sample.expectedTotal)
		nameRate := float64(counts.names) / float64(counts.matched)
		typeRate := float64(counts.types) / float64(counts.matched)
		pointerRate := 1.0
		if counts.expectedP > 0 {
			pointerRate = float64(counts.pointers) / float64(counts.expectedP)
		}
		t.Logf("%s: recovered=%d matched=%d expected=%d shape=%.1f%% coverage=%.1f%% name=%.1f%% type=%.1f%% pointer=%.1f%%",
			sample.name, counts.recovered, counts.matched, sample.expectedTotal,
			100*float64(counts.matched)/float64(counts.recovered), 100*coverage,
			100*nameRate, 100*typeRate, 100*pointerRate)
		expectedKnown := countExpectedFields(sample.fields)
		if sample.partial {
			if sample.maxRecovered > 0 && counts.recovered > sample.maxRecovered {
				t.Fatalf("%s: recovered %d fields, want at most %d: the focused method pulled in another class", sample.name, counts.recovered, sample.maxRecovered)
			}
			if counts.matched != expectedKnown {
				t.Fatalf("%s: only %d/%d listed fields match", sample.name, counts.matched, expectedKnown)
			}
		} else if counts.matched != counts.recovered {
			t.Fatalf("%s: only %d/%d recovered fields match", sample.name, counts.matched, counts.recovered)
		}
		if counts.names != counts.matched || counts.types != counts.matched || counts.pointers != counts.expectedP {
			t.Fatalf("%s: semantic counters = %+v", sample.name, counts)
		}
		total.recovered += counts.recovered
		total.matched += counts.matched
		total.names += counts.names
		total.types += counts.types
		total.pointers += counts.pointers
		total.expectedP += counts.expectedP
	}
	t.Logf("aggregate: recovered=%d matched=%d names=%d types=%d pointers=%d/%d shape=%.1f%% name=%.1f%% type=%.1f%% pointer=%.1f%%",
		total.recovered, total.matched, total.names, total.types, total.pointers, total.expectedP,
		100*float64(total.matched)/float64(total.recovered), 100*float64(total.names)/float64(total.matched),
		100*float64(total.types)/float64(total.matched), 100*float64(total.pointers)/float64(total.expectedP))
}
