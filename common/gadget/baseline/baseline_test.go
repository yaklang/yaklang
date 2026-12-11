package baseline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const sourceCommit = "149b9aefa7128da5e71f339aa1e5a34d64d7060d"

type payloadCase struct {
	Name             string         `json:"name"`
	Args             map[string]any `json:"args"`
	Size             int            `json:"size,omitempty"`
	SHA256           string         `json:"sha256,omitempty"`
	NormalizedSize   int            `json:"normalized_size,omitempty"`
	NormalizedSHA256 string         `json:"normalized_sha256,omitempty"`
}

type payloadBaseline struct {
	Language     string        `json:"language"`
	SourceCommit string        `json:"source_commit"`
	GoVersion    string        `json:"go_version"`
	GeneratedAt  string        `json:"generated_at"`
	Cases        []payloadCase `json:"cases"`
}

type exportRecord struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Type       string   `json:"type,omitempty"`
	Params     []string `json:"params,omitempty"`
	ParamNames []string `json:"param_names,omitempty"`
	Results    []string `json:"results,omitempty"`
	Value      string   `json:"value,omitempty"`
}

type exportsBaseline struct {
	SourceCommit string                    `json:"source_commit"`
	GoVersion    string                    `json:"go_version"`
	GeneratedAt  string                    `json:"generated_at"`
	Languages    map[string][]exportRecord `json:"languages"`
}

func TestPayloadBaselineIsComplete(t *testing.T) {
	want := map[string]int{"php": 56, "pickle": 6, "dotnet": 26}
	for lang, count := range want {
		baseline := readPayloadBaseline(t, lang)
		if baseline.Language != lang {
			t.Errorf("%s: language = %q", lang, baseline.Language)
		}
		if baseline.SourceCommit != sourceCommit {
			t.Errorf("%s: source commit = %q", lang, baseline.SourceCommit)
		}
		if len(baseline.Cases) != count {
			t.Errorf("%s: got %d cases, want %d", lang, len(baseline.Cases), count)
		}

		seen := make(map[string]bool, len(baseline.Cases))
		for _, c := range baseline.Cases {
			if c.Name == "" {
				t.Errorf("%s: empty case name", lang)
			}
			if seen[c.Name] {
				t.Errorf("%s: duplicate case %q", lang, c.Name)
			}
			seen[c.Name] = true

			if c.SHA256 == "" && c.NormalizedSHA256 == "" {
				t.Errorf("%s/%s: no hash", lang, c.Name)
			}
			if c.SHA256 != "" {
				assertHexSHA256(t, lang+"/"+c.Name, c.SHA256)
				if c.Size <= 0 {
					t.Errorf("%s/%s: invalid size %d", lang, c.Name, c.Size)
				}
			}
			if c.NormalizedSHA256 != "" {
				assertHexSHA256(t, lang+"/"+c.Name+" (normalized)", c.NormalizedSHA256)
				if c.NormalizedSize <= 0 {
					t.Errorf("%s/%s: invalid normalized size %d", lang, c.Name, c.NormalizedSize)
				}
			}
		}
	}
}

func TestExportsBaselineKeepsPublicSymbols(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(".", "exports.json"))
	if err != nil {
		t.Fatal(err)
	}
	var baseline exportsBaseline
	if err := json.Unmarshal(raw, &baseline); err != nil {
		t.Fatal(err)
	}
	if baseline.SourceCommit != sourceCommit {
		t.Fatalf("source commit = %q", baseline.SourceCommit)
	}

	required := map[string][]string{
		"php": {
			"ArrayOf", "Bool", "Custom", "DoctrineRCE1", "Enum", "Float",
			"GuzzleINFO1", "GuzzleRCE1", "Int", "LaravelRCE1", "Magento2FD1",
			"MonologFW1", "MonologRCE1", "Null", "Object", "Private",
			"Protected", "Ref", "RefBinding", "Str", "SymfonyRCE1",
			"WordPressRCE1", "WordPressRCE2",
		},
		"pickle": {
			"CreateOSSystem", "CreateNTSystem", "CreateExec", "CreateEval",
			"CreateSubprocessPopen", "Dump", "Disassemble", "Str", "Int",
			"Bool", "None", "TupleOf", "ListOf", "DictOf", "Call", "Method",
			"Build", "Global", "BinUnicode", "ShortBinUnicode", "BinBytes",
			"ShortBinBytes",
		},
		"dotnet": {
			"BinaryFormatter", "LOSFormatter", "SOAPFormatter",
			"SOAPFormatterWithExceptions", "CreateTypeConfuseDelegate",
			"CreateTextFormattingRunProperties", "CreateWindowsIdentity",
			"CreateClaimsPrincipal", "CreateObjectDataProvider", "CreateDataSet",
			"CreateDataSetTypeSpoof", "CreateDataSetXMLDiffGram",
			"CreateObjectRef", "CreateVeeamCryptoKeyInfo", "CreateDLLReflection",
			"CreateAxHostStateDLL", "CreateViewstatePayload",
			"GenerateViewstateHMAC", "EncryptViewState", "Protect", "DeriveKeys",
			"FormatLOS", "ReadGadget",
		},
	}

	for lang, names := range required {
		records := baseline.Languages[lang]
		if len(records) == 0 {
			t.Fatalf("%s: no exported records", lang)
		}
		byName := make(map[string]exportRecord, len(records))
		for _, rec := range records {
			byName[rec.Name] = rec
		}
		for _, name := range names {
			rec, ok := byName[name]
			if !ok {
				t.Errorf("%s: missing export %q", lang, name)
				continue
			}
			if rec.Kind == "func" && len(rec.ParamNames) != len(rec.Params) {
				t.Errorf("%s/%s: %d param names for %d params", lang, name, len(rec.ParamNames), len(rec.Params))
			}
		}
	}
}

func readPayloadBaseline(t *testing.T, lang string) payloadBaseline {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(".", lang+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var baseline payloadBaseline
	if err := json.Unmarshal(raw, &baseline); err != nil {
		t.Fatal(err)
	}
	return baseline
}

func assertHexSHA256(t *testing.T, label, value string) {
	t.Helper()
	if len(value) != sha256.Size*2 {
		t.Errorf("%s: hash length %d", label, len(value))
		return
	}
	if _, err := hex.DecodeString(value); err != nil {
		t.Errorf("%s: invalid hex: %v", label, err)
	}
}
