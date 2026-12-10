package exports

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
	"github.com/yaklang/yaklang/common/gadget/dotnet"
	"github.com/yaklang/yaklang/common/gadget/php"
	"github.com/yaklang/yaklang/common/gadget/pickle"
)

func TestExportsShape(t *testing.T) {
	want := []string{"php", "pickle", "dotnet", "payloadList", "payloadHelp"}
	if len(Exports) != len(want) {
		t.Fatalf("exports has %d symbols, want %d", len(Exports), len(want))
	}
	for _, name := range want {
		if _, ok := Exports[name]; !ok {
			t.Errorf("missing export %q", name)
		}
	}
}

func TestPHPGenerateMatchesProvider(t *testing.T) {
	got, err := phpPayload("LaravelRCE1", "system", "id")
	if err != nil {
		t.Fatalf("phpPayload: %v", err)
	}
	want, err := php.NewProvider().Generate("LaravelRCE1", &gadget.Request{Func: "system", Param: "id"})
	if err != nil {
		t.Fatalf("provider Generate: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("php payload differs from provider output")
	}

	// Alias lookup is handled by the provider.
	alias, err := phpPayload("Laravel/RCE1", "system", "id")
	if err != nil {
		t.Fatalf("php alias: %v", err)
	}
	if !bytes.Equal(alias, got) {
		t.Fatal("php alias output differs")
	}
}

func TestPHPOptionalTimestamp(t *testing.T) {
	args := []any{"/tmp/x", "hello", int64(1700000000)}
	got, err := phpPayload("MonologFW1", args...)
	if err != nil {
		t.Fatalf("phpPayload MonologFW1: %v", err)
	}
	want, err := php.NewProvider().Generate("MonologFW1", &gadget.Request{
		RemotePath: "/tmp/x", Data: []byte("hello"), Timestamp: 1700000000,
	})
	if err != nil {
		t.Fatalf("provider Generate: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("MonologFW1 output differs from provider")
	}
	again, err := phpPayload("MonologFW1", args...)
	if err != nil {
		t.Fatalf("phpPayload MonologFW1 second run: %v", err)
	}
	if !bytes.Equal(got, again) {
		t.Fatal("fixed timestamp output is not deterministic")
	}
}

func TestPickleGenerateMatchesProvider(t *testing.T) {
	cases := []struct {
		name string
		args []any
		req  *gadget.Request
	}{
		{"CreateOSSystem", []any{"id"}, &gadget.Request{Cmd: "id"}},
		{"CreateExec", []any{"import os;os.system('id')"}, &gadget.Request{Code: "import os;os.system('id')"}},
		{"subprocess.popen", []any{"id", "-a"}, &gadget.Request{Args: []string{"id", "-a"}}},
		{"custom", []any{"os", "system", "id", "whoami"}, &gadget.Request{Module: "os", Attr: "system", Args: []string{"id", "whoami"}}},
	}
	p := pickle.NewProvider()
	for _, tc := range cases {
		got, err := picklePayload(tc.name, tc.args...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		want, err := p.Generate(tc.name, tc.req)
		if err != nil {
			t.Fatalf("%s provider: %v", tc.name, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s output differs from provider", tc.name)
		}
	}
}

func TestDotnetGenerateMatchesProvider(t *testing.T) {
	p := dotnet.NewProvider()
	cases := []struct {
		name string
		args []any
		req  *gadget.Request
	}{
		{"CreateTypeConfuseDelegate", []any{"cmd", "/c calc"}, &gadget.Request{Program: "cmd", ProgramArg: "/c calc"}},
		{"CreateDataSet", []any{"cmd", "/c whoami", "SOAPFormatter"}, &gadget.Request{Program: "cmd", ProgramArg: "/c whoami", Formatter: "SOAPFormatter"}},
		{"CreateDataSetXMLDiffGram", []any{"inner-payload"}, &gadget.Request{Data: []byte("inner-payload")}},
	}
	for _, tc := range cases {
		got, err := dotnetPayload(tc.name, tc.args...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.name == "CreateDataSetXMLDiffGram" {
			// Random XML identifiers make exact comparison impossible; the inner
			// payload is embedded as base64 in the diffgram.
			if !bytes.Contains(got, []byte(base64.StdEncoding.EncodeToString([]byte("inner-payload")))) {
				t.Errorf("%s output missing base64 inner payload", tc.name)
			}
			continue
		}
		want, err := p.Generate(tc.name, tc.req)
		if err != nil {
			t.Fatalf("%s provider: %v", tc.name, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s output differs from provider", tc.name)
		}
	}
}

func TestPayloadList(t *testing.T) {
	cases := map[string]int{
		"php":    56,
		"phpggc": 56,
		"pickle": 6,
		"python": 6,
		"dotnet": 12,
		"net":    12,
	}
	for lang, want := range cases {
		names, err := payloadList(lang)
		if err != nil {
			t.Fatalf("payloadList(%q): %v", lang, err)
		}
		if len(names) != want {
			t.Errorf("payloadList(%q) returned %d names, want %d", lang, len(names), want)
		}
		for i := 1; i < len(names); i++ {
			if names[i-1] > names[i] {
				t.Errorf("payloadList(%q) is not sorted", lang)
				break
			}
		}
	}
}

func TestPayloadHelp(t *testing.T) {
	help, err := payloadHelp("php", "MonologFW1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"MonologFW1", "remote-path:string", "data:bytes", "[timestamp:int64]"} {
		if !strings.Contains(help, want) {
			t.Errorf("payloadHelp missing %q:\n%s", want, help)
		}
	}

	help, err = payloadHelp("dotnet", "CreateDataSet")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CreateDataSet", "Program:string", "[ProgramArg:string]", "[Formatter:string]", "formatters:"} {
		if !strings.Contains(help, want) {
			t.Errorf("dotnet payloadHelp missing %q:\n%s", want, help)
		}
	}
}

func TestExportsErrors(t *testing.T) {
	if _, err := phpPayload("NoSuchChain", "x"); err == nil || !strings.Contains(err.Error(), "payloadList") {
		t.Fatalf("unknown chain error = %v", err)
	}
	if _, err := payloadList("java"); err == nil || !strings.Contains(err.Error(), "supported") {
		t.Fatalf("unknown language error = %v", err)
	}
	if _, err := phpPayload("MonologFW1", "/tmp/x", "hello", "not-a-timestamp"); err == nil {
		t.Fatal("expected timestamp conversion error")
	}
	if _, err := dotnetPayload("CreateDataSet", 123); err == nil {
		t.Fatal("expected program type error")
	}
}

func TestMerge(t *testing.T) {
	base := map[string]interface{}{"ToBytes": func() {}}
	merged := Merge(base)
	if _, ok := merged["ToBytes"]; !ok {
		t.Fatal("Merge dropped base exports")
	}
	for name := range Exports {
		if _, ok := merged[name]; !ok {
			t.Errorf("Merge dropped payload export %q", name)
		}
	}
	if _, ok := base["php"]; ok {
		t.Fatal("Merge mutated the base map")
	}

	defer func() {
		if recover() == nil {
			t.Fatal("Merge should panic on duplicate keys")
		}
	}()
	Merge(map[string]interface{}{"php": func() {}})
}
