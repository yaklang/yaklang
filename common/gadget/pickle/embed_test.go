package pickle

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

// TestStaticArchiveMatchesSources guarantees that static.tar.gz never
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
			t.Errorf("static.tar.gz is stale: %s is missing from the archive", name)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("static.tar.gz is stale: %s differs (embedded %d bytes, disk %d bytes)", name, len(got), len(want))
		}
		delete(embeddedFiles, name)
	}
	for name := range embeddedFiles {
		t.Errorf("static.tar.gz is stale: %s exists only in the archive", name)
	}
}

// TestStaticArchiveObfuscated asserts that the raw archive bytes do not
// expose the preset module names or callables.
func TestStaticArchiveObfuscated(t *testing.T) {
	raw, err := os.ReadFile("static.tar.gz")
	if err != nil {
		t.Fatalf("read static.tar.gz failed: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("static.tar.gz is empty")
	}
	if bytes.HasPrefix(raw, []byte{0x1f, 0x8b, 0x08}) {
		t.Error("static.tar.gz is not XOR-encoded (starts with gzip magic 1f 8b 08)")
	}
	for _, marker := range []string{"subprocess", "Popen", "builtins", "posix"} {
		if bytes.Contains(raw, []byte(marker)) {
			t.Errorf("static.tar.gz raw bytes contain plaintext marker %q", marker)
		}
	}
}

// TestGadgetPresetsFromStatic verifies the loaded preset map matches
// the expected GLOBAL module/attr pairs.
func TestGadgetPresetsFromStatic(t *testing.T) {
	cases := []struct {
		chainKey string
		jsonKey  string
		preset   gadgetPreset
	}{
		{gadgetOSSystem, "ossystem", gadgetPreset{Module: "posix", Attr: "system", Kind: "cmd"}},
		{gadgetNTSystem, "ntsystem", gadgetPreset{Module: "nt", Attr: "system", Kind: "cmd"}},
		{gadgetExec, "exec", gadgetPreset{Module: "builtins", Attr: "exec", Kind: "code"}},
		{gadgetEval, "eval", gadgetPreset{Module: "builtins", Attr: "eval", Kind: "code"}},
		{gadgetPopen, "popen", gadgetPreset{Module: "subprocess", Attr: "Popen", Kind: "args"}},
		{gadgetMethod, "method", gadgetPreset{Module: "builtins", Attr: "getattr", Kind: "method"}},
	}
	got := loadGadgetPresets()
	if len(got) != len(cases) {
		t.Fatalf("gadgets.json loaded %d presets, want %d: %+v", len(got), len(cases), got)
	}
	for _, tc := range cases {
		if got[tc.jsonKey] != tc.preset {
			t.Errorf("preset %q = %+v, want %+v", tc.jsonKey, got[tc.jsonKey], tc.preset)
		}
		module, attr := presetModuleAttr(tc.chainKey)
		if module != tc.preset.Module || attr != tc.preset.Attr {
			t.Errorf("presetModuleAttr(%q) = (%q, %q), want (%q, %q)", tc.chainKey, module, attr, tc.preset.Module, tc.preset.Attr)
		}
	}
}

// TestConstructorsUseExternalPresets proves the legacy constructors
// resolve their GLOBAL through gadgets.json instead of hardcoded
// module/attr literals.
func TestConstructorsUseExternalPresets(t *testing.T) {
	cases := []struct {
		key     string
		jsonKey string
		module  string
		attr    string
		build   func() ([]byte, error)
	}{
		{gadgetOSSystem, "ossystem", "custom_posix", "system", func() ([]byte, error) { return CreateOSSystem("id") }},
		{gadgetNTSystem, "ntsystem", "custom_nt", "system", func() ([]byte, error) { return CreateNTSystem("id") }},
		{gadgetExec, "exec", "custom_builtins", "exec", func() ([]byte, error) { return CreateExec("x=1") }},
		{gadgetEval, "eval", "custom_builtins", "eval", func() ([]byte, error) { return CreateEval("1+1") }},
		{gadgetPopen, "popen", "custom_subprocess", "Popen", func() ([]byte, error) { return CreateSubprocessPopen([]string{"id"}) }},
	}
	presets := loadGadgetPresets()
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			old, existed := presets[tc.jsonKey]
			presets[tc.jsonKey] = gadgetPreset{Module: tc.module, Attr: tc.attr, Kind: old.Kind}
			defer func() {
				if existed {
					presets[tc.jsonKey] = old
				} else {
					delete(presets, tc.jsonKey)
				}
			}()

			payload, err := tc.build()
			if err != nil {
				t.Fatalf("build payload: %v", err)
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
	if len(popen.Params) != 1 || popen.Params[0].Name != "args" ||
		popen.Params[0].Kind != gadget.ParamStrings || !popen.Params[0].Required {
		t.Errorf("subprocess.popen params = %+v, want required strings args", popen.Params)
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
