package schema

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestAuditPageInstructionsNoPanicOnSummaryOrError guards PAN-05:
// PageInstructions must use safe type assertions and never panic when invoked on
// summary, missing-instructions, or error envelopes.
func TestAuditPageInstructionsNoPanicOnSummaryOrError(t *testing.T) {
	cases := []map[string]any{
		nil,
		{"ok": false},
		{"ok": true},
		{"ok": true, "instructions": "not-a-slice"},
		{"ok": true, "instructions": []any{"a", "b", "c"}}, // missing stats/truncated/diagnostics
	}
	for i, obj := range cases {
		PageInstructions(obj, 1, 0)
		if i == len(cases)-1 {
			rows, _ := obj["instructions"].([]any)
			if len(rows) != 1 {
				t.Fatalf("case %d: got %d rows, want 1", i, len(rows))
			}
		}
	}
}

// TestZeroAddressMarshalsExplicitlyWhereRequired guards G10: Function, Symbol,
// and RelatedFunction must explicitly serialize `"address":0` (for relocatable
// Mach-O .o, COFF .obj, and 16-bit MZ entries at 0x0), while ImportRecord
// with an unknown address omits `"address"`.
func TestZeroAddressMarshalsExplicitlyWhereRequired(t *testing.T) {
	fnRaw, err := json.Marshal(Function{Name: "sub_0x0", Address: 0})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fnRaw), `"address":0`) {
		t.Fatalf("Function{Address:0} omitted address field: %s", fnRaw)
	}

	symRaw, err := json.Marshal(Symbol{Name: "_entry", Address: 0})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(symRaw), `"address":0`) {
		t.Fatalf("Symbol{Address:0} omitted address field: %s", symRaw)
	}

	relRaw, err := json.Marshal(RelatedFunction{Address: 0, Name: "helper", Relation: "callee"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(relRaw), `"address":0`) {
		t.Fatalf("RelatedFunction{Address:0} omitted address field: %s", relRaw)
	}

	impRaw, err := json.Marshal(ImportRecord{Name: "puts", Library: "libc.so.6"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(impRaw), `"address"`) {
		t.Fatalf("ImportRecord{Address:0} unexpectedly serialized address field: %s", impRaw)
	}

	repRaw, err := json.Marshal(Report{SchemaVersion: 1, OK: true, Command: "detect"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(repRaw), `"address"`) {
		t.Fatalf("Report{} unexpectedly serialized address field: %s", repRaw)
	}
}
