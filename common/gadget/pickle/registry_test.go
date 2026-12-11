package pickle

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

func presetRequest(name string) *gadget.Request {
	switch name {
	case gadgetOSSystem, gadgetNTSystem:
		return &gadget.Request{Cmd: "id"}
	case gadgetExec, gadgetEval:
		return &gadget.Request{Code: "code()"}
	case gadgetPopen:
		return &gadget.Request{Args: []string{"id", "-a"}}
	case gadgetCustom:
		return &gadget.Request{Module: "os", Attr: "system", Args: []string{"id"}}
	default:
		return nil
	}
}

func TestProviderContract(t *testing.T) {
	p := NewProvider()
	if got := p.Lang(); got != "python" {
		t.Fatalf("Lang() = %q, want python", got)
	}
	aliases := p.Aliases()
	if len(aliases) != 1 || aliases[0] != "pickle" {
		t.Fatalf("Aliases() = %v, want [pickle]", aliases)
	}

	specs := p.List()
	wantNames := []string{
		gadgetOSSystem,
		gadgetNTSystem,
		gadgetExec,
		gadgetEval,
		gadgetPopen,
		gadgetCustom,
	}
	if len(specs) != len(wantNames) {
		t.Fatalf("List() len = %d, want %d", len(specs), len(wantNames))
	}
	for i, name := range wantNames {
		if specs[i].Name != name {
			t.Fatalf("List()[%d].Name = %q, want %q", i, specs[i].Name, name)
		}
		if specs[i].Desc == "" || specs[i].Family == "" {
			t.Fatalf("spec %q missing Desc/Family: %+v", name, specs[i])
		}
	}

	// List must hand out a deep copy so callers cannot mutate provider state.
	specs[0].Name = "mutated"
	specs[0].Aliases[0] = "mutated-alias"
	specs[0].Params[0].Name = "mutated-param"
	fresh := p.List()[0]
	if fresh.Name != gadgetOSSystem || fresh.Aliases[0] == "mutated-alias" || fresh.Params[0].Name == "mutated-param" {
		t.Fatalf("List() shares mutable metadata: %+v", fresh)
	}
	if spec, _ := p.Get(gadgetOSSystem); spec.Aliases[0] == "mutated-alias" || spec.Params[0].Name == "mutated-param" {
		t.Fatalf("Get() shares mutable metadata: %+v", spec)
	}

	if _, ok := p.(gadget.Disassembler); !ok {
		t.Fatal("NewProvider() does not implement gadget.Disassembler")
	}
	if got := gadget.FormatChainList(p); !strings.Contains(got, "python: 6 gadgets") {
		t.Fatalf("FormatChainList missing header:\n%s", got)
	}
}

func TestProviderLookup(t *testing.T) {
	p := NewProvider()
	cases := map[string]string{
		"ossystem":              gadgetOSSystem,
		"OS.system":             gadgetOSSystem,
		"os-system":             gadgetOSSystem,
		"os_system":             gadgetOSSystem,
		"CreateOSSystem":        gadgetOSSystem,
		"createossystem":        gadgetOSSystem,
		"ntsystem":              gadgetNTSystem,
		"CreateNTSystem":        gadgetNTSystem,
		"exec":                  gadgetExec,
		"CreateExec":            gadgetExec,
		"builtins.exec":         gadgetExec,
		"eval":                  gadgetEval,
		"CreateEval":            gadgetEval,
		"subprocess.popen":      gadgetPopen,
		"Subprocess.Popen":      gadgetPopen,
		"subprocess_popen":      gadgetPopen,
		"CreateSubprocessPopen": gadgetPopen,
		"custom":                gadgetCustom,
		"call":                  gadgetCustom,
		"  CUSTOM  ":            gadgetCustom,
	}
	for input, want := range cases {
		spec, ok := p.Get(input)
		if !ok {
			t.Fatalf("Get(%q) not found", input)
		}
		if spec.Name != want {
			t.Fatalf("Get(%q).Name = %q, want %q", input, spec.Name, want)
		}
	}

	for _, unknown := range []string{"", "nope", "os", "system"} {
		if _, ok := p.Get(unknown); ok {
			t.Fatalf("Get(%q) unexpectedly found", unknown)
		}
	}
}

func TestProviderPresetRoundTrip(t *testing.T) {
	p := NewProvider()
	cases := []struct {
		name   string
		req    *gadget.Request
		module string
		attr   string
		scalar string
		extras []string
	}{
		{name: gadgetOSSystem, req: &gadget.Request{Cmd: "id"}, module: "posix", attr: "system", scalar: "id"},
		{name: gadgetOSSystem, req: &gadget.Request{Args: []string{"whoami"}}, module: "posix", attr: "system", scalar: "whoami"},
		{name: gadgetNTSystem, req: &gadget.Request{Cmd: "whoami"}, module: "nt", attr: "system", scalar: "whoami"},
		{name: gadgetExec, req: &gadget.Request{Code: "print(1)"}, module: "builtins", attr: "exec", scalar: "print(1)"},
		{name: gadgetExec, req: &gadget.Request{Args: []string{"print(2)"}}, module: "builtins", attr: "exec", scalar: "print(2)"},
		{name: gadgetEval, req: &gadget.Request{Code: "1+1"}, module: "builtins", attr: "eval", scalar: "1+1"},
		{
			name: gadgetPopen, req: &gadget.Request{Args: []string{"id", "-a"}},
			module: "subprocess", attr: "Popen", scalar: "id",
			extras: []string{"BINUNICODE", "EMPTY_LIST", "MARK", "APPENDS"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/"+tc.scalar, func(t *testing.T) {
			payload, err := p.Generate(tc.name, tc.req)
			if err != nil {
				t.Fatalf("Generate(%q) error = %v", tc.name, err)
			}
			if len(payload) < 2 || payload[0] != OpProto || payload[1] != Protocol {
				t.Fatalf("payload header = % x, want PROTO %d", payload[:minInt(2, len(payload))], Protocol)
			}

			ops := mustDisassemble(t, payload)
			if ops[0].Name != "PROTO" {
				t.Fatalf("first opcode = %q, want PROTO", ops[0].Name)
			}
			if last := ops[len(ops)-1]; last.Name != "STOP" {
				t.Fatalf("last opcode = %q, want STOP", last.Name)
			}
			requireGlobal(t, ops, tc.module, tc.attr)
			if len(opsByName(ops, "REDUCE")) == 0 {
				t.Fatalf("no REDUCE in %v", opNames(ops))
			}
			if !hasStringArg(ops, tc.scalar) {
				t.Fatalf("no BINUNICODE %q in %v", tc.scalar, opNames(ops))
			}
			for _, extra := range tc.extras {
				if len(opsByName(ops, extra)) == 0 {
					t.Fatalf("missing %s in %v", extra, opNames(ops))
				}
			}
			if tc.name == gadgetPopen && !hasStringArg(ops, "-a") {
				t.Fatalf("second argv missing from %v", opNames(ops))
			}

			// Generation must be deterministic.
			again, err := p.Generate(tc.name, tc.req)
			if err != nil {
				t.Fatalf("second Generate error = %v", err)
			}
			if !bytes.Equal(payload, again) {
				t.Fatal("Generate is not deterministic")
			}
		})
	}
}

func TestGeneratePresetMatchesProvider(t *testing.T) {
	p := NewProvider()
	cases := []struct {
		name   string
		values []string
		req    *gadget.Request
	}{
		{"CreateOSSystem", []string{"id"}, &gadget.Request{Cmd: "id"}},
		{"CreateNTSystem", []string{"id"}, &gadget.Request{Cmd: "id"}},
		{"CreateExec", []string{"x=1"}, &gadget.Request{Code: "x=1"}},
		{"CreateEval", []string{"1+1"}, &gadget.Request{Code: "1+1"}},
		{"CreateSubprocessPopen", []string{"id", "-a"}, &gadget.Request{Args: []string{"id", "-a"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := GeneratePreset(tc.name, tc.values...)
			if err != nil {
				t.Fatalf("GeneratePreset error = %v", err)
			}
			want, err := p.Generate(tc.name, tc.req)
			if err != nil {
				t.Fatalf("Generate error = %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("GeneratePreset(%q) differs from Generate(%q)", tc.name, tc.name)
			}
		})
	}
}

func TestProviderLegacyAliases(t *testing.T) {
	p := NewProvider()
	aliases := map[string]string{
		"CreateOSSystem":        gadgetOSSystem,
		"os.system":             gadgetOSSystem,
		"os_system":             gadgetOSSystem,
		"CreateNTSystem":        gadgetNTSystem,
		"CreateExec":            gadgetExec,
		"builtins.exec":         gadgetExec,
		"CreateEval":            gadgetEval,
		"CreateSubprocessPopen": gadgetPopen,
		"subprocess.Popen":      gadgetPopen,
	}
	for alias, canonical := range aliases {
		t.Run(alias, func(t *testing.T) {
			req := presetRequest(canonical)
			want, err := p.Generate(canonical, req)
			if err != nil {
				t.Fatalf("Generate(%q) error = %v", canonical, err)
			}
			got, err := p.Generate(alias, req)
			if err != nil {
				t.Fatalf("Generate(alias %q) error = %v", alias, err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("alias %q output differs from %q", alias, canonical)
			}
		})
	}
}

func TestProviderCustomCall(t *testing.T) {
	p := NewProvider()

	t.Run("basic", func(t *testing.T) {
		payload, err := p.Generate(gadgetCustom, &gadget.Request{
			Module: "os",
			Attr:   "system",
			Args:   []string{"id"},
		})
		if err != nil {
			t.Fatalf("Generate custom error = %v", err)
		}
		ops := mustDisassemble(t, payload)
		assertOpsEqual(t, ops, "PROTO", "GLOBAL", "BINUNICODE", "TUPLE1", "REDUCE", "STOP")
		requireGlobal(t, ops, "os", "system")
		if !hasStringArg(ops, "id") {
			t.Fatalf("missing arg id in %v", opNames(ops))
		}
	})

	t.Run("no args", func(t *testing.T) {
		payload, err := p.Generate(gadgetCustom, &gadget.Request{Module: "os", Attr: "getcwd"})
		if err != nil {
			t.Fatalf("Generate custom error = %v", err)
		}
		assertOpsEqual(t, mustDisassemble(t, payload), "PROTO", "GLOBAL", "EMPTY_TUPLE", "REDUCE", "STOP")
	})

	t.Run("alias call", func(t *testing.T) {
		req := &gadget.Request{Module: "os", Attr: "system", Args: []string{"id"}}
		want, err := p.Generate(gadgetCustom, req)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Generate("call", req)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatal("call alias output differs from custom")
		}
	})

	t.Run("repeated args preserved verbatim", func(t *testing.T) {
		payload, err := p.Generate(gadgetCustom, &gadget.Request{
			Module: "os",
			Attr:   "system",
			Args:   []string{"a,b", " c ", "", "d"},
		})
		if err != nil {
			t.Fatalf("Generate custom error = %v", err)
		}
		ops := mustDisassemble(t, payload)
		for _, value := range []string{"a,b", " c ", "", "d"} {
			if !hasStringArg(ops, value) {
				t.Fatalf("missing verbatim arg %q in %v", value, opNames(ops))
			}
		}
		for _, value := range []string{"a", "b", "c"} {
			if hasStringArg(ops, value) {
				t.Fatalf("arg %q was unexpectedly split/trimmed", value)
			}
		}
	})

	t.Run("ignores cmd and code", func(t *testing.T) {
		payload, err := p.Generate(gadgetCustom, &gadget.Request{
			Module: "os",
			Attr:   "system",
			Args:   []string{"id"},
			Cmd:    "ignored-cmd",
			Code:   "ignored-code",
		})
		if err != nil {
			t.Fatalf("Generate custom error = %v", err)
		}
		if bytes.Contains(payload, []byte("ignored")) {
			t.Fatalf("custom gadget leaked Cmd/Code into payload: % x", payload)
		}
	})
}

func TestProviderGenerateErrors(t *testing.T) {
	p := NewProvider()
	cases := []struct {
		name     string
		req      *gadget.Request
		wantSubs []string
	}{
		{"nope", &gadget.Request{}, []string{"unknown gadget", "available:", gadgetOSSystem}},
		{gadgetOSSystem, nil, []string{"missing required parameter", `"cmd"`, "Request.Cmd"}},
		{gadgetOSSystem, &gadget.Request{}, []string{"missing required parameter", `"cmd"`}},
		{gadgetNTSystem, &gadget.Request{}, []string{"missing required parameter", `"cmd"`}},
		{gadgetExec, &gadget.Request{}, []string{"missing required parameter", `"code"`}},
		{gadgetEval, &gadget.Request{}, []string{"missing required parameter", `"expr"`}},
		{gadgetPopen, &gadget.Request{}, []string{"missing required parameter", `"argv"`, "Request.Args"}},
		{gadgetCustom, &gadget.Request{Attr: "system"}, []string{"missing required parameter", `"module"`, "Request.Module"}},
		{gadgetCustom, &gadget.Request{Module: "os"}, []string{"missing required parameter", `"attr"`, "Request.Attr"}},
		{gadgetCustom, &gadget.Request{Module: "os\xff", Attr: "system"}, []string{"module", "invalid UTF-8"}},
		{gadgetCustom, &gadget.Request{Module: "os", Attr: "sys\ntem"}, []string{"attr", "contains newline"}},
		{gadgetCustom, &gadget.Request{Module: "os", Attr: "system", Args: []string{"ok", "bad\xff"}},
			[]string{`"args"[1]`, "invalid UTF-8"}},
		{gadgetOSSystem, &gadget.Request{Cmd: "bad\xff"}, []string{`parameter "cmd"`, "invalid UTF-8"}},
		{gadgetNTSystem, &gadget.Request{Cmd: "bad\xff"}, []string{`parameter "cmd"`, "invalid UTF-8"}},
		{gadgetExec, &gadget.Request{Code: "bad\xff"}, []string{`parameter "code"`, "invalid UTF-8"}},
		{gadgetEval, &gadget.Request{Code: "bad\xff"}, []string{`parameter "expr"`, "invalid UTF-8"}},
		{gadgetPopen, &gadget.Request{Args: []string{"ok", "bad\xff"}}, []string{`"argv"[1]`, "invalid UTF-8"}},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/"+strings.Join(tc.wantSubs, "_"), func(t *testing.T) {
			payload, err := p.Generate(tc.name, tc.req)
			if err == nil {
				t.Fatalf("Generate(%q) = % x, want error", tc.name, payload)
			}
			for _, sub := range tc.wantSubs {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("error %q missing %q", err, sub)
				}
			}
		})
	}
}

func TestProviderDisassemble(t *testing.T) {
	p := NewProvider()
	d := p.(gadget.Disassembler)

	payload, err := p.Generate(gadgetOSSystem, &gadget.Request{Cmd: "id"})
	if err != nil {
		t.Fatalf("Generate error = %v", err)
	}
	lines, err := d.Disassemble(payload)
	if err != nil {
		t.Fatalf("Disassemble error = %v", err)
	}
	if len(lines) == 0 {
		t.Fatal("Disassemble returned no lines")
	}
	if lines[0] != "PROTO 2" {
		t.Fatalf("first line = %q, want PROTO 2", lines[0])
	}
	if last := lines[len(lines)-1]; last != "STOP" {
		t.Fatalf("last line = %q, want STOP", last)
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{`GLOBAL "posix" "system"`, `BINUNICODE "id"`, "REDUCE"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("disassembly missing %q:\n%s", want, joined)
		}
	}

	empty, err := d.Disassemble(nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("Disassemble(nil) = (%v, %v)", empty, err)
	}

	if _, err := d.Disassemble([]byte{0xff}); !errors.Is(err, ErrUnknownOpcode) {
		t.Fatalf("unknown opcode error = %v, want ErrUnknownOpcode", err)
	}
	if _, err := d.Disassemble([]byte{OpBinUnicode, 1}); !errors.Is(err, ErrTruncated) {
		t.Fatalf("truncated error = %v, want ErrTruncated", err)
	}
}

func TestProviderSpecParams(t *testing.T) {
	p := NewProvider()
	spec, ok := p.Get(gadgetCustom)
	if !ok {
		t.Fatal("custom spec missing")
	}
	params := map[string]gadget.ParamSpec{}
	for _, param := range spec.Params {
		params[param.Name] = param
	}
	for _, required := range []string{"module", "attr"} {
		param, ok := params[required]
		if !ok || !param.Required {
			t.Fatalf("custom param %q = %+v, want required", required, param)
		}
	}
	if param, ok := params["args"]; !ok || param.Required {
		t.Fatalf("custom param args = %+v, want optional", param)
	}
}

// hasStringArg reports whether ops contains a string-argument opcode
// (BINUNICODE / SHORT_BINUNICODE) carrying value.
func hasStringArg(ops []Op, value string) bool {
	for _, op := range ops {
		if op.Name != "BINUNICODE" && op.Name != "SHORT_BINUNICODE" {
			continue
		}
		if s, ok := op.Arg.(string); ok && s == value {
			return true
		}
	}

	return false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}

	return b
}
