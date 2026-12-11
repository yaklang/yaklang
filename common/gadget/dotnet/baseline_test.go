package dotnet

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

type baselinePayloadCase struct {
	Name             string         `json:"name"`
	Args             map[string]any `json:"args"`
	Size             int            `json:"size,omitempty"`
	SHA256           string         `json:"sha256,omitempty"`
	NormalizedSize   int            `json:"normalized_size,omitempty"`
	NormalizedSHA256 string         `json:"normalized_sha256,omitempty"`
}

type baselinePayloadDocument struct {
	Language     string                `json:"language"`
	SourceCommit string                `json:"source_commit"`
	Cases        []baselinePayloadCase `json:"cases"`
}

type baselineExportRecord struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Type       string   `json:"type,omitempty"`
	Params     []string `json:"params,omitempty"`
	ParamNames []string `json:"param_names,omitempty"`
	Results    []string `json:"results,omitempty"`
	Value      string   `json:"value,omitempty"`
}

type baselineExportsDocument struct {
	Languages map[string][]baselineExportRecord `json:"languages"`
}

func readBaselinePayload(t *testing.T) baselinePayloadDocument {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "baseline", "dotnet.json"))
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	var doc baselinePayloadDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse baseline: %v", err)
	}
	return doc
}

func baselineRequest(t *testing.T, args map[string]any) *gadget.Request {
	t.Helper()
	req := &gadget.Request{}
	for key, raw := range args {
		switch key {
		case "program":
			req.Program = fmt.Sprint(raw)
		case "program_arg":
			req.ProgramArg = fmt.Sprint(raw)
		case "url":
			req.URL = fmt.Sprint(raw)
		case "formatter":
			req.Formatter = fmt.Sprint(raw)
		case "data":
			text := fmt.Sprint(raw)
			decoded, err := hex.DecodeString(text)
			if err != nil {
				t.Fatalf("baseline data %q is not hex: %v", text, err)
			}
			req.Data = decoded
		case "payload":
			req.Data = []byte(fmt.Sprint(raw))
		}
	}
	return req
}

// TestBaselinePayloadHashes replays all 26 frozen .NET cases. All cases except
// DataSetXMLDiffGram must be byte-for-byte identical; DataSetXMLDiffGram uses
// random XML element names, so only its normalized form is compared.
func TestBaselinePayloadHashes(t *testing.T) {
	doc := readBaselinePayload(t)
	if doc.Language != "dotnet" {
		t.Fatalf("baseline language = %q", doc.Language)
	}
	if len(doc.Cases) != 26 {
		t.Fatalf("baseline case count = %d, want 26", len(doc.Cases))
	}

	p := NewProvider()
	seen := make(map[string]bool, len(doc.Cases))
	generated := make(map[string]string, len(doc.Cases))

	for _, tc := range doc.Cases {
		tc := tc
		if seen[tc.Name] {
			t.Fatalf("duplicate baseline case %q", tc.Name)
		}
		seen[tc.Name] = true

		switch tc.Name {
		case "ViewState/legacy":
			payload, err := p.(gadget.ViewStateWrapper).WrapViewState(&gadget.ViewStateRequest{
				Payload:       []byte(fmt.Sprint(tc.Args["payload"])),
				ValidationKey: fmt.Sprint(tc.Args["validation_key"]),
				Generator:     fmt.Sprint(tc.Args["generator"]),
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.Name, err)
			}
			if tc.SHA256 == "" {
				t.Fatalf("%s: baseline has no sha256", tc.Name)
			}
			sum := sha256.Sum256([]byte(payload))
			if got := hex.EncodeToString(sum[:]); got != tc.SHA256 {
				t.Errorf("%s: sha256 = %s, want %s", tc.Name, got, tc.SHA256)
			}
			if tc.Size > 0 && len(payload) != tc.Size {
				t.Errorf("%s: size = %d, want %d", tc.Name, len(payload), tc.Size)
			}
			generated[tc.Name] = hex.EncodeToString(sum[:])

		case "DataSetXMLDiffGram":
			// Pin the random identifier primitive to a deterministic sequence so
			// the normalizer can replace the generated names with N0/N1/N2.
			original := planRandomLetters
			calls := 0
			names := []string{"aaaaaaa", "bbbbb", "ccccc"}
			planRandomLetters = func(minLen, maxLen int) string {
				if calls >= len(names) {
					t.Fatalf("unexpected extra random identifier request")
				}
				name := names[calls]
				calls++
				return name
			}
			payload, err := p.Generate("CreateDataSetXMLDiffGram", baselineRequest(t, tc.Args))
			planRandomLetters = original
			if err != nil {
				t.Fatalf("%s: %v", tc.Name, err)
			}
			if calls != len(names) {
				t.Fatalf("%s: random identifier count = %d, want %d", tc.Name, calls, len(names))
			}
			normalized := strings.NewReplacer(
				names[0], "N0",
				names[1], "N1",
				names[2], "N2",
			).Replace(string(payload))
			if tc.NormalizedSize > 0 && len(normalized) != tc.NormalizedSize {
				t.Errorf("%s: normalized size = %d, want %d", tc.Name, len(normalized), tc.NormalizedSize)
			}
			sum := sha256.Sum256([]byte(normalized))
			got := hex.EncodeToString(sum[:])
			if tc.NormalizedSHA256 == "" {
				t.Fatalf("%s: baseline has no normalized_sha256", tc.Name)
			}
			if got != tc.NormalizedSHA256 {
				t.Errorf("%s: normalized sha256 = %s, want %s", tc.Name, got, tc.NormalizedSHA256)
			}
			generated[tc.Name] = got

		default:
			if tc.SHA256 == "" {
				t.Fatalf("%s: baseline has no sha256", tc.Name)
			}
			payload, err := p.Generate("Create"+strings.SplitN(tc.Name, "/", 2)[0], baselineRequest(t, tc.Args))
			if err != nil {
				t.Fatalf("%s: %v", tc.Name, err)
			}
			if tc.Size > 0 && len(payload) != tc.Size {
				t.Errorf("%s: size = %d, want %d", tc.Name, len(payload), tc.Size)
			}
			sum := sha256.Sum256(payload)
			got := hex.EncodeToString(sum[:])
			if got != tc.SHA256 {
				t.Errorf("%s: sha256 = %s, want %s", tc.Name, got, tc.SHA256)
			}
			generated[tc.Name] = got
		}
	}

	if len(generated) != len(doc.Cases) {
		t.Fatalf("generated %d cases, want %d", len(generated), len(doc.Cases))
	}
}

func canonicalParamName(name string) string {
	switch gadget.NormalizeName(name) {
	case "program", "exe":
		return "program"
	case "programarg", "args", "arg":
		return "program_arg"
	case "url", "uri":
		return "url"
	case "data", "dllbytes", "payloadin", "payload":
		return "data"
	case "formatter", "format":
		return "formatter"
	default:
		return gadget.NormalizeName(name)
	}
}

// TestBaselineExportsResolvable guarantees the original public surface is not
// silently dropped: constants still exist with their values, non-chain helpers
// remain Go symbols, and every Create<Name> chain resolves through the static
// metadata registry with compatible parameter metadata.
func TestBaselineExportsResolvable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "baseline", "exports.json"))
	if err != nil {
		t.Fatalf("read exports baseline: %v", err)
	}
	var doc baselineExportsDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse exports baseline: %v", err)
	}
	records := doc.Languages["dotnet"]
	if len(records) == 0 {
		t.Fatal("no dotnet exports recorded")
	}

	p := NewProvider()
	formatterValues := map[string]string{
		"BinaryFormatter":             BinaryFormatter,
		"LOSFormatter":                LOSFormatter,
		"SOAPFormatter":               SOAPFormatter,
		"SOAPFormatterWithExceptions": SOAPFormatterWithExceptions,
		"JSONFormatter":               JSONFormatter,
	}
	goSymbols := map[string]any{
		"CreateViewstatePayload": CreateViewstatePayload,
		"DeriveKeys":             DeriveKeys,
		"EncryptViewState":       EncryptViewState,
		"FormatLOS":              FormatLOS,
		"GenerateViewstateHMAC":  GenerateViewstateHMAC,
		"Protect":                Protect,
		"ReadGadget":             ReadGadget,
	}

	for _, record := range records {
		switch record.Kind {
		case "value":
			got, ok := formatterValues[record.Name]
			if !ok {
				t.Errorf("formatter constant %q is missing", record.Name)
				continue
			}
			if got != record.Value {
				t.Errorf("formatter %q = %q, want %q", record.Name, got, record.Value)
			}

		case "func":
			if _, ok := goSymbols[record.Name]; ok {
				continue
			}
			spec, ok := p.Get(record.Name)
			if !ok {
				t.Errorf("exported chain %q is not resolvable from metadata", record.Name)
				continue
			}
			if len(record.ParamNames) == 0 {
				continue
			}
			gotParams := make([]string, 0, len(spec.Params))
			for _, param := range spec.Params {
				gotParams = append(gotParams, canonicalParamName(param.Name))
			}
			wantParams := make([]string, 0, len(record.ParamNames))
			for _, name := range record.ParamNames {
				wantParams = append(wantParams, canonicalParamName(name))
			}
			// The provider appends an optional trailing Formatter parameter to
			// every formatter-capable chain, so the original signature must be
			// a prefix of the metadata-driven signature.
			if len(wantParams) > len(gotParams) {
				t.Errorf("%s: metadata has %d params, want at least %d", record.Name, len(gotParams), len(wantParams))
				continue
			}
			for i, want := range wantParams {
				if gotParams[i] != want {
					t.Errorf("%s: param %d = %q, want %q", record.Name, i, gotParams[i], want)
				}
			}

		default:
			t.Errorf("unexpected export record kind %q for %s", record.Kind, record.Name)
		}
	}

	// Legacy Create<Name> spellings and canonical names both resolve.
	for _, spec := range p.List() {
		for _, name := range []string{spec.Name, "Create" + spec.Name} {
			resolved, ok := p.Get(name)
			if !ok {
				t.Errorf("Get(%q) failed", name)
				continue
			}
			if resolved.Name != spec.Name {
				t.Errorf("Get(%q) = %q, want %q", name, resolved.Name, spec.Name)
			}
		}
		if len(spec.Formatters) == 0 {
			t.Errorf("%s: formatter metadata is empty", spec.Name)
		}
	}

	// Every chain/formatter combination frozen by the payload baseline must
	// still be advertised by chain metadata.
	payloadDoc := readBaselinePayload(t)
	for _, tc := range payloadDoc.Cases {
		parts := strings.SplitN(tc.Name, "/", 2)
		if len(parts) != 2 || parts[0] == "ViewState" {
			continue
		}
		formatter := parts[1]
		spec, ok := p.Get("Create" + parts[0])
		if !ok {
			t.Errorf("baseline chain %q is not resolvable", parts[0])
			continue
		}
		found := false
		for _, supported := range spec.Formatters {
			if supported == formatter {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: metadata no longer advertises formatter %q (have %v)", spec.Name, formatter, spec.Formatters)
		}
	}
}
