package pickle

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

// TestStaticArchiveMatchesSources guarantees that static.xor never
// goes stale: every file under ./static must exist in the embedded
// archive with byte-for-byte identical contents. Regenerate with:
//
//	go generate ./common/gadget/pickle
func TestStaticArchiveMatchesSources(t *testing.T) {
	const sourceDir = "static"

	diskFiles := map[string][]byte{}
	err := filepath.WalkDir(sourceDir, func(filePath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(sourceDir, filePath)
		if err != nil {
			return err
		}
		diskFiles[filepath.ToSlash(rel)] = content

		return nil
	})
	if err != nil {
		t.Fatalf("walk %s failed: %v", sourceDir, err)
	}
	if len(diskFiles) == 0 {
		t.Fatalf("no source files found under %s", sourceDir)
	}

	embeddedFiles := map[string][]byte{}
	err = fs.WalkDir(resourceFS, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, err := resourceFS.ReadFile(name)
		if err != nil {
			return err
		}
		embeddedFiles[name] = content

		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded fs failed: %v", err)
	}

	for name, want := range diskFiles {
		got, ok := embeddedFiles[name]
		if !ok {
			t.Errorf("static.xor is stale: %s is missing from the archive", name)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("static.xor is stale: %s differs (embedded %d bytes, disk %d bytes)", name, len(got), len(want))
		}
		delete(embeddedFiles, name)
	}
	for name := range embeddedFiles {
		t.Errorf("static.xor is stale: %s exists only in the archive", name)
	}
}

// TestStaticArchiveObfuscated asserts that the raw archive bytes do not
// expose the preset module names or callables.
func TestStaticArchiveObfuscated(t *testing.T) {
	raw, err := os.ReadFile("static.xor")
	if err != nil {
		t.Fatalf("read static.xor failed: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("static.xor is empty")
	}
	if bytes.HasPrefix(raw, []byte{0x1f, 0x8b, 0x08}) {
		t.Error("static.xor is not XOR-encoded (starts with gzip magic 1f 8b 08)")
	}
	for _, marker := range []string{"subprocess", "Popen", "builtins", "posix", "getattr"} {
		if bytes.Contains(raw, []byte(marker)) {
			t.Errorf("static.xor raw bytes contain plaintext marker %q", marker)
		}
	}
}

// TestPlanDocumentFromStatic verifies the versioned plan schema, fixed
// GLOBAL table and opaque plan IDs are loaded from the static archive.
func TestPlanDocumentFromStatic(t *testing.T) {
	doc := loadPlanDocument()
	if doc.Schema != planSchema {
		t.Fatalf("schema = %q, want %q", doc.Schema, planSchema)
	}
	if doc.Protocol != int(Protocol) {
		t.Fatalf("protocol = %d, want %d", doc.Protocol, Protocol)
	}
	if global, ok := staticGlobal(doc.Method.Global); !ok {
		t.Fatalf("method global %q missing", doc.Method.Global)
	} else if global.Module == "" || global.Attr == "" {
		t.Fatalf("method global = %+v", global)
	}

	wantGlobals := map[string]globalDef{
		"posix.system":     {Module: "posix", Attr: "system"},
		"nt.system":        {Module: "nt", Attr: "system"},
		"builtins.exec":    {Module: "builtins", Attr: "exec"},
		"builtins.eval":    {Module: "builtins", Attr: "eval"},
		"subprocess.Popen": {Module: "subprocess", Attr: "Popen"},
		"builtins.getattr": {Module: "builtins", Attr: "getattr"},
	}
	if len(doc.Globals) != len(wantGlobals) {
		t.Fatalf("loaded %d globals, want %d", len(doc.Globals), len(wantGlobals))
	}
	for name, want := range wantGlobals {
		if got, ok := staticGlobal(name); !ok || got != want {
			t.Errorf("global %q = %+v, want %+v", name, got, want)
		}
	}

	if len(doc.Plans) != 6 {
		t.Fatalf("loaded %d plans, want 6", len(doc.Plans))
	}
	for _, meta := range loadChainMetadata() {
		plan, ok := doc.Plans[meta.Plan]
		if !ok {
			t.Fatalf("chain %q references missing plan %q", meta.Name, meta.Plan)
		}
		if len(plan.Ops) == 0 {
			t.Fatalf("plan %q has no ops", meta.Plan)
		}
		if len(meta.Bindings) != len(meta.Params) {
			t.Fatalf("chain %q bindings = %d, params = %d", meta.Name, len(meta.Bindings), len(meta.Params))
		}
	}
}

// TestPlansDrivePresetGlobals proves the compatibility entry point reads the
// GLOBAL pair from the static document rather than hardcoded Go literals.
func TestPlansDrivePresetGlobals(t *testing.T) {
	cases := []struct {
		name   string
		global string
		module string
		attr   string
		values []string
	}{
		{"CreateOSSystem", "posix.system", "custom_posix", "system", []string{"id"}},
		{"CreateNTSystem", "nt.system", "custom_nt", "system", []string{"id"}},
		{"CreateExec", "builtins.exec", "custom_builtins", "exec", []string{"x=1"}},
		{"CreateEval", "builtins.eval", "custom_builtins", "eval", []string{"1+1"}},
		{"CreateSubprocessPopen", "subprocess.Popen", "custom_subprocess", "Popen", []string{"id"}},
	}
	doc := loadPlanDocument()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			old := doc.Globals[tc.global]
			doc.Globals[tc.global] = globalDef{Module: tc.module, Attr: tc.attr}
			defer func() { doc.Globals[tc.global] = old }()

			payload, err := GeneratePreset(tc.name, tc.values...)
			if err != nil {
				t.Fatalf("GeneratePreset(%q): %v", tc.name, err)
			}
			requireGlobal(t, mustDisassemble(t, payload), tc.module, tc.attr)
		})
	}
}

// TestChainSpecsFromStatic checks that provider metadata comes from
// chains.json with the original names, parameter kinds and required
// flags.
func TestChainSpecsFromStatic(t *testing.T) {
	specs := loadChainSpecs()
	wantNames := []string{
		gadgetOSSystem,
		gadgetNTSystem,
		gadgetExec,
		gadgetEval,
		gadgetPopen,
		gadgetCustom,
	}
	if len(specs) != len(wantNames) {
		t.Fatalf("chains.json loaded %d chains, want %d", len(specs), len(wantNames))
	}
	for i, name := range wantNames {
		if specs[i].Name != name {
			t.Errorf("chains[%d].Name = %q, want %q", i, specs[i].Name, name)
		}
		if specs[i].Family == "" || specs[i].Desc == "" {
			t.Errorf("chains[%d] (%q) missing Family/Desc: %+v", i, name, specs[i])
		}
	}

	popen := specs[4]
	if len(popen.Params) != 1 || popen.Params[0].Name != "argv" ||
		popen.Params[0].Kind != gadget.ParamStrings || !popen.Params[0].Required {
		t.Errorf("subprocess.popen params = %+v, want required strings argv", popen.Params)
	}

	eval := specs[3]
	if len(eval.Params) != 1 || eval.Params[0].Name != "expr" ||
		eval.Params[0].Kind != gadget.ParamString || !eval.Params[0].Required {
		t.Errorf("eval params = %+v, want required string expr", eval.Params)
	}

	custom := specs[5]
	params := map[string]gadget.ParamSpec{}
	for _, param := range custom.Params {
		params[param.Name] = param
	}
	for _, required := range []string{"module", "attr"} {
		if param, ok := params[required]; !ok || !param.Required || param.Kind != gadget.ParamString {
			t.Errorf("custom param %q = %+v, want required string", required, param)
		}
	}
	if param, ok := params[customArgsField]; !ok || param.Required || param.Kind != gadget.ParamStrings {
		t.Errorf("custom param %q = %+v, want optional strings", customArgsField, param)
	}
}
