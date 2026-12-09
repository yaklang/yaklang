package gadget

import (
	"fmt"
	"sort"
	"strings"
)

// ParamKind describes the expected value type of a gadget parameter.
type ParamKind string

const (
	ParamString  ParamKind = "string"
	ParamStrings ParamKind = "strings"
	ParamBytes   ParamKind = "bytes"
	ParamInt64   ParamKind = "int64"
)

// ParamSpec describes one parameter accepted by a gadget chain.
type ParamSpec struct {
	Name     string
	Desc     string
	Kind     ParamKind
	Required bool
	Default  string
}

// ChainSpec describes metadata for a single gadget chain or preset.
type ChainSpec struct {
	Name       string
	Aliases    []string
	Family     string
	Desc       string
	Params     []ParamSpec
	Formatters []string
}

// Request carries parameters for generating a deserialization payload.
// Callers may populate named fields (preferred for CLI flags) and/or positional Args.
type Request struct {
	Func       string            // PHP callback function name
	Param      string            // PHP callback argument
	Cmd        string            // OS command (PHP command chains, Python os.system/nt.system)
	Code       string            // Language code/expression (PHP code chains, Python exec/eval)
	Program    string            // .NET executable name
	ProgramArg string            // .NET executable argument string
	Args       []string          // Positional or multi-value arguments
	RemotePath string            // Remote file path (PHP FD/FW)
	URL        string            // Remote URL (.NET ObjectRef / VeeamCryptoKeyInfo)
	Module     string            // Python module name (custom pickle call)
	Attr       string            // Python attribute/callable name (custom pickle call)
	Data       []byte            // Raw bytes (PHP file data, .NET DLL bytes, inner DiffGram payload)
	Formatter  string            // .NET serializer formatter name
	Timestamp  int64             // Optional Unix timestamp (0 => time.Now())
	Extra      map[string]string // Optional extension key/value parameters
}

// ViewStateRequest carries parameters for ASP.NET ViewState signing or Protect encryption.
type ViewStateRequest struct {
	Payload       []byte
	ValidationKey string // Hex-encoded validation key (required)
	DecryptionKey string // Hex-encoded decryption key (non-empty => modern Protect mode; empty => legacy MAC mode)
	ValidationAlg string // "sha256" (default) or "sha1"
	EncryptionAlg string // "aes" (default)
	Generator     string // 8-char hex __VIEWSTATEGENERATOR (legacy MAC mode)
	WebPath       string // Target web path for SP800-108 derivation (Protect mode, e.g. "/default.aspx")
}

// Provider is implemented by each language's deserialization package (php, pickle, dotnet).
type Provider interface {
	Lang() string
	Aliases() []string
	List() []ChainSpec
	Get(name string) (ChainSpec, bool)
	Generate(name string, req *Request) ([]byte, error)
}

// Disassembler is optionally implemented by providers that can disassemble serialized streams (e.g. pickle).
type Disassembler interface {
	Disassemble(data []byte) ([]string, error)
}

// ViewStateWrapper is optionally implemented by providers supporting ASP.NET ViewState signing/encryption (dotnet).
type ViewStateWrapper interface {
	WrapViewState(req *ViewStateRequest) (string, error)
}

// NormalizeName strips common separators and lowercases s for forgiving chain lookup.
func NormalizeName(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	replacer := strings.NewReplacer("/", "", "_", "", "-", "", ".", "")
	return replacer.Replace(s)
}

// FormatChainList renders a human-readable, family-grouped listing of a Provider's chains.
func FormatChainList(p Provider) string {
	if p == nil {
		return ""
	}
	specs := p.List()
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d gadgets\n", p.Lang(), len(specs))

	groups := make(map[string][]ChainSpec)
	var families []string
	for _, s := range specs {
		fam := s.Family
		if fam == "" {
			fam = "General"
		}
		if _, ok := groups[fam]; !ok {
			families = append(families, fam)
		}
		groups[fam] = append(groups[fam], s)
	}
	sort.Strings(families)

	for _, fam := range families {
		fmt.Fprintf(&b, "\n[%s]\n", fam)
		items := groups[fam]
		for _, s := range items {
			params := make([]string, 0, len(s.Params))
			for _, ps := range s.Params {
				label := ps.Name
				if !ps.Required {
					label = "[" + label + "]"
				}
				params = append(params, label)
			}
			line := fmt.Sprintf("  %-32s (%s)", s.Name, strings.Join(params, ", "))
			if len(s.Formatters) > 0 {
				line += fmt.Sprintf("  formatters: %s", strings.Join(s.Formatters, "|"))
			}
			if s.Desc != "" {
				line += "  - " + s.Desc
			}
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}
