package pickle

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

func intPtr(v int) *int { return &v }

func testPlanParams(values map[string][]string) paramBindings {
	out := make(paramBindings, len(values))
	for name, items := range values {
		out[name] = boundParam{Name: name, Values: items, Multi: len(items) > 1}
	}

	return out
}

func TestAssemblePlanGenericOperands(t *testing.T) {
	doc := &planDocument{
		Schema:   planSchema,
		Protocol: 2,
		Globals: map[string]globalDef{
			"demo.call": {Module: "demo", Attr: "call"},
		},
	}
	plan := planDef{Ops: []planStep{
		{Op: "PROTO", Int: intPtr(2)},
		{Op: "GLOBAL", Global: "demo.call"},
		{Op: "BINUNICODE", Value: &planOperand{Param: "text"}},
		{Op: "BINUNICODE", Value: &planOperand{Template: "pre-${text}-${n}"}},
		{Op: "BININT", Value: &planOperand{HasLiteral: true, Literal: float64(100000)}},
		{Op: "BININT1", Value: &planOperand{HasLiteral: true, Literal: float64(255)}},
		{Op: "BININT2", Value: &planOperand{HasLiteral: true, Literal: float64(65535)}},
		{Op: "NEWTRUE"},
		{Op: "NEWFALSE"},
		{Op: "NONE"},
		{Op: "BINBYTES", Value: &planOperand{HasBytes: true, Bytes: []byte("hi")}},
		{Op: "TUPLE_OF", Param: "many"},
		{Op: "LIST_OF", Param: "many"},
		{Op: "STOP"},
	}}
	params := testPlanParams(map[string][]string{
		"text": {"id"},
		"n":    {"3"},
		"many": {"a", "", "b"},
	})

	payload, err := assemblePlan(doc, plan, params)
	if err != nil {
		t.Fatalf("assemblePlan: %v", err)
	}
	ops := mustDisassemble(t, payload)
	names := opNames(ops)
	for _, want := range []string{"PROTO", "GLOBAL", "BINUNICODE", "BININT", "BININT1", "BININT2",
		"NEWTRUE", "NEWFALSE", "NONE", "BINBYTES", "TUPLE3", "EMPTY_LIST", "APPENDS", "STOP"} {
		if !containsString(names, want) {
			t.Errorf("assembled stream missing %s: %v", want, names)
		}
	}
	requireGlobal(t, ops, "demo", "call")
	if !hasStringArg(ops, "pre-id-3") {
		t.Errorf("template operand was not expanded: %v", names)
	}
	bytesOps := opsByName(ops, "BINBYTES")
	if len(bytesOps) != 1 || string(bytesOps[0].Arg.([]byte)) != "hi" {
		t.Errorf("BINBYTES = %#v", bytesOps)
	}
}

func TestAssemblePlanPreservesEmptyRepeatableValues(t *testing.T) {
	doc := &planDocument{Schema: planSchema, Protocol: 2}
	plan := planDef{Ops: []planStep{
		{Op: "TUPLE_OF", Param: "args"},
	}}
	payload, err := assemblePlan(doc, plan, testPlanParams(map[string][]string{"args": {"", "x", ""}}))
	if err != nil {
		t.Fatalf("assemblePlan: %v", err)
	}
	ops := mustDisassemble(t, payload)
	if got := len(opsByName(ops, "BINUNICODE")); got != 3 {
		t.Fatalf("BINUNICODE count = %d, want 3: %v", got, opNames(ops))
	}
}

func TestAssemblePlanErrors(t *testing.T) {
	doc := &planDocument{
		Schema:   planSchema,
		Protocol: 2,
		Globals:  map[string]globalDef{"demo.call": {Module: "demo", Attr: "call"}},
	}
	cases := []struct {
		name string
		step planStep
		want string
	}{
		{"unsupported", planStep{Op: "NOPE"}, "unsupported opcode"},
		{"missing global", planStep{Op: "GLOBAL", Global: "missing"}, "global \"missing\" is missing"},
		{"global mixed", planStep{Op: "GLOBAL", Global: "demo.call", Module: &planOperand{Param: "x"}}, "both global and module/attr"},
		{"global incomplete", planStep{Op: "GLOBAL", Module: &planOperand{Param: "x"}}, "module+attr"},
		{"missing operand", planStep{Op: "BINUNICODE"}, "missing operand"},
		{"wrong literal", planStep{Op: "BINUNICODE", Value: &planOperand{HasLiteral: true, Literal: float64(1)}}, "not a string"},
		{"missing param", planStep{Op: "BINUNICODE", Value: &planOperand{Param: "nope"}}, "not bound"},
		{"int overflow", planStep{Op: "BININT", Value: &planOperand{HasLiteral: true, Literal: float64(1 << 40)}}, "does not fit BININT"},
		{"int1 overflow", planStep{Op: "BININT1", Value: &planOperand{HasLiteral: true, Literal: float64(300)}}, "does not fit BININT1"},
		{"int2 overflow", planStep{Op: "BININT2", Value: &planOperand{HasLiteral: true, Literal: float64(70000)}}, "does not fit BININT2"},
		{"bad template", planStep{Op: "BINUNICODE", Value: &planOperand{Template: "${x"}}, "unterminated"},
		{"unknown template param", planStep{Op: "BINUNICODE", Value: &planOperand{Template: "${nope}"}}, "not bound"},
		{"composition without param", planStep{Op: "LIST_OF"}, "requires a parameter name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := assemblePlan(doc, planDef{Ops: []planStep{tc.step}}, testPlanParams(map[string][]string{"x": {"v"}}))
			if err == nil {
				t.Fatal("assemblePlan succeeded, want error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestPlanOperandUnmarshalValidation(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"unknown field", `{"literal":"x","nope":1}`, "unknown operand field"},
		{"two sources", `{"literal":"x","param":"p"}`, "exactly one"},
		{"no source", `{}`, "exactly one"},
		{"bad bytes", `{"bytes":"%%%"}`, "bytes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var operand planOperand
			err := json.Unmarshal([]byte(tc.raw), &operand)
			if err == nil {
				t.Fatalf("Unmarshal(%s) succeeded, want error", tc.raw)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}

	var literalNull planOperand
	if err := json.Unmarshal([]byte(`{"literal":null}`), &literalNull); err != nil {
		t.Fatalf("literal null: %v", err)
	}
	if !literalNull.HasLiteral || literalNull.Literal != nil {
		t.Fatalf("literal null = %+v", literalNull)
	}
}

func TestBindPlanParametersFallbackAndErrors(t *testing.T) {
	spec := gadget.ChainSpec{
		Name: "demo",
		Params: []gadget.ParamSpec{
			{Name: "cmd", Kind: gadget.ParamString, Required: true},
			{Name: "args", Kind: gadget.ParamStrings},
		},
	}
	bindings := map[string]paramBinding{
		"cmd":  {Field: "Cmd", ArgIndex: intPtr(0)},
		"args": {Field: "Args", Multi: true},
	}

	bound, err := bindPlanParameters(spec, bindings, &gadget.Request{Args: []string{"from-args"}})
	if err != nil {
		t.Fatalf("bindPlanParameters: %v", err)
	}
	if got := bound["cmd"].Values; len(got) != 1 || got[0] != "from-args" {
		t.Fatalf("cmd binding = %v, want [from-args]", got)
	}
	if got := bound["args"].Values; len(got) != 1 || got[0] != "from-args" {
		t.Fatalf("args binding = %v", got)
	}

	if _, err := bindPlanParameters(spec, bindings, &gadget.Request{Cmd: "id"}); err != nil {
		t.Fatalf("binding with empty repeatable args should succeed: %v", err)
	}
	if _, err := bindPlanParameters(spec, bindings, &gadget.Request{}); err == nil {
		t.Fatal("missing required cmd succeeded, want error")
	}

	missingBinding := map[string]paramBinding{"cmd": {Field: "Cmd"}}
	if _, err := bindPlanParameters(spec, missingBinding, &gadget.Request{Cmd: "id"}); err == nil {
		t.Fatal("missing parameter binding succeeded, want error")
	}
	badField := map[string]paramBinding{
		"cmd":  {Field: "Nope"},
		"args": {Field: "Args", Multi: true},
	}
	if _, err := bindPlanParameters(spec, badField, &gadget.Request{Cmd: "id"}); err == nil {
		t.Fatal("unknown request field succeeded, want error")
	}
}

func TestGeneratePresetUnknown(t *testing.T) {
	if _, err := GeneratePreset("nope", "id"); err == nil {
		t.Fatal("GeneratePreset(nope) succeeded, want error")
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}

	return false
}
