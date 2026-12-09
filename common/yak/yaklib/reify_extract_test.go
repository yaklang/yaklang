package yaklib

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

func TestReifyExportsConstants(t *testing.T) {
	if got := ReifyExports["ExtractKindCStrPtr"]; got != int(reify.ExtractKindCStrPtr) {
		t.Fatalf("ExtractKindCStrPtr=%v", got)
	}
	if got := ReifyExports["ExtractKindStringC"]; got != int(reify.ExtractKindStringC) {
		t.Fatalf("ExtractKindStringC=%v", got)
	}
	table, ok := ReifyExports["ExtractKindByName"].(map[string]int)
	if !ok || table["u32"] != int(reify.ExtractKindU32) {
		t.Fatalf("name table: %T %v", ReifyExports["ExtractKindByName"], table)
	}
}

func TestYakReifyExtractReadsBytes(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a system binary")
	}
	path := "/bin/ls"
	artifact, _, err := reify.Inspect(context.Background(), path)
	if err != nil {
		t.Skipf("no usable fixture: %v", err)
	}
	defer artifact.Close()
	var address uint64
	for _, section := range artifact.SectionInfos() {
		if section.Name == ".text" {
			address = section.VirtualAddress
			break
		}
	}
	if address == 0 {
		t.Skip("fixture has no .text")
	}
	result := yakReifyExtract(path, address, reify.ExtractKindU8Name)
	if result["kind"] != "u8" || result["error"] != nil {
		t.Fatalf("result: %+v", result)
	}
	if value, ok := result["uint_value"].(float64); !ok || value < 0 {
		t.Fatalf("uint_value: %+v", result["uint_value"])
	}
}
