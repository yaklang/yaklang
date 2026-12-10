package yak

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/yaklang"
)

// TestScriptEnginePayloadExports verifies the yso library exposes the new
// language-specific payload entries (yso.php / yso.pickle / yso.dotnet) and
// that positional arguments flow through to the providers.
func TestScriptEnginePayloadExports(t *testing.T) {
	engine := yaklang.New()
	code := `
b1, err1 = yso.php("LaravelRCE1", "system", "id")
b2, err2 = yso.pickle("CreateOSSystem", "id")
b3, err3 = yso.dotnet("CreateTypeConfuseDelegate", "cmd", "/c calc")
names, err4 = yso.payloadList("php")
help, err5 = yso.payloadHelp("php", "MonologFW1")
`
	if err := engine.Eval(context.Background(), code); err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	for _, name := range []string{"err1", "err2", "err3", "err4", "err5"} {
		if v, ok := engine.GetVar(name); ok && v != nil {
			t.Fatalf("%s = %v", name, v)
		}
	}
	for _, name := range []string{"b1", "b2", "b3"} {
		v, ok := engine.GetVar(name)
		if !ok {
			t.Fatalf("%s is not set", name)
		}
		switch payload := v.(type) {
		case []byte:
			if len(payload) == 0 {
				t.Fatalf("%s is empty", name)
			}
		case string:
			if payload == "" {
				t.Fatalf("%s is empty", name)
			}
		default:
			t.Fatalf("%s has unexpected type %T", name, v)
		}
	}

	names, ok := engine.GetVar("names")
	if !ok {
		t.Fatal("names is not set")
	}
	switch v := names.(type) {
	case []string:
		if len(v) != 56 {
			t.Fatalf("payloadList returned %d names, want 56", len(v))
		}
	case []any:
		if len(v) != 56 {
			t.Fatalf("payloadList returned %d names, want 56", len(v))
		}
	default:
		t.Fatalf("names has unexpected type %T", names)
	}

	help, ok := engine.GetVar("help")
	if !ok {
		t.Fatal("help is not set")
	}
	helpText, ok := help.(string)
	if !ok || !strings.Contains(helpText, "MonologFW1") {
		t.Fatalf("payloadHelp unexpected value: %#v", help)
	}
}
