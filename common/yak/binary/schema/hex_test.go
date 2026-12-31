package schema

import (
	"encoding/json"
	"math"
	"testing"
)

func TestHexAddressesIsExactAndFieldAware(t *testing.T) {
	max := uint64(math.MaxUint64)
	r := New("table")
	r.EntryPoint = max
	r.Stats.Boundaries = &BoundaryStats{PLT: 7}
	r.JumpTables = []JumpTable{{TableAddress: max, Count: 2, Targets: []uint64{0, max}}}
	r.Stack = []StackVar{{Offset: -16, Size: 8}}
	r.Extracts = []ExtractedData{{PointerValue: &max, Value: max}, {UintValue: &max, Value: max}}
	r.Table = &TableResult{Fields: []TableField{{Name: "p", Type: "ptr"}, {Name: "address", Type: "u64"}}, Rows: []map[string]any{{"p": max, "address": 17}, {"p": "text"}}}
	value, err := OutputValue(r)
	if err != nil {
		t.Fatal(err)
	}
	root := value.(map[string]any)
	HexAddresses(root)
	row := func(field string, i int) map[string]any { return root[field].([]any)[i].(map[string]any) }
	want := "0xffffffffffffffff"
	if root["entry_point"] != want || row("jump_tables", 0)["targets"].([]any)[1] != want || row("jump_tables", 0)["targets"].([]any)[0] != "0x0" || row("stack", 0)["offset"] != "-0x10" {
		t.Fatalf("wrong address or offset: %v %v %v", root["entry_point"], root["jump_tables"], root["stack"])
	}
	if root["stats"].(map[string]any)["boundaries"].(map[string]any)["plt"] != json.Number("7") || row("stack", 0)["size"] != json.Number("8") {
		t.Fatal("formatted a count or a size as an address")
	}
	if row("extracts", 0)["value"] != want || row("extracts", 0)["pointer_value"] != want || row("extracts", 1)["value"] != json.Number("18446744073709551615") {
		t.Fatalf("pointer vs integer aliases: %v", root["extracts"])
	}
	rows := root["table"].(map[string]any)["rows"].([]any)
	if rows[0].(map[string]any)["p"] != want || rows[0].(map[string]any)["address"] != json.Number("17") || rows[1].(map[string]any)["p"] != "text" {
		t.Fatalf("formatted table columns by name instead of type: %v", rows)
	}
}
