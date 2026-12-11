// Package exports exposes the non-Java payload providers to the Yak script
// engine. The exported functions are merged into the existing "yso" library,
// so callers use yso.php / yso.pickle / yso.dotnet without occupying the
// top-level php, python or dotnet namespaces.
package exports

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/gadget"
	"github.com/yaklang/yaklang/common/gadget/dotnet"
	"github.com/yaklang/yaklang/common/gadget/php"
	"github.com/yaklang/yaklang/common/gadget/pickle"
)

var (
	phpProvider    = php.NewProvider()
	pickleProvider = pickle.NewProvider()
	dotnetProvider = dotnet.NewProvider()

	providers = []gadget.Provider{
		phpProvider,
		pickleProvider,
		dotnetProvider,
	}
)

// Exports is merged into the existing Yak "yso" library. Keep this surface
// intentionally small: three generators plus two read-only helpers.
var Exports = map[string]interface{}{
	"php":         phpPayload,
	"pickle":      picklePayload,
	"dotnet":      dotnetPayload,
	"payloadList": payloadList,
	"payloadHelp": payloadHelp,
}

func phpPayload(chain string, args ...any) ([]byte, error) {
	return generate(phpProvider, chain, args)
}

func picklePayload(chain string, args ...any) ([]byte, error) {
	return generate(pickleProvider, chain, args)
}

func dotnetPayload(chain string, args ...any) ([]byte, error) {
	return generate(dotnetProvider, chain, args)
}

func generate(p gadget.Provider, chain string, args []any) ([]byte, error) {
	spec, ok := p.Get(chain)
	if !ok {
		return nil, fmt.Errorf("%s: unknown chain %q; use yso.payloadList(%q) to inspect available names",
			scriptLang(p), chain, scriptLang(p))
	}
	req, err := buildRequest(spec, args)
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", scriptLang(p), spec.Name, err)
	}
	data, err := p.Generate(spec.Name, req)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// buildRequest maps positional values onto a ChainSpec's Params in declaration
// order. Values beyond the declared params are appended to Request.Args so
// repeatable Python/custom arguments keep working.
func buildRequest(spec gadget.ChainSpec, args []any) (*gadget.Request, error) {
	req := &gadget.Request{}
	paramIndex := 0
	for _, value := range args {
		if paramIndex < len(spec.Params) {
			param := spec.Params[paramIndex]
			paramIndex++
			if err := applyParam(req, param, value); err != nil {
				return nil, fmt.Errorf("argument %d (%s): %w", paramIndex, param.Name, err)
			}
			continue
		}
		if err := appendArgs(req, value); err != nil {
			return nil, fmt.Errorf("extra argument %d: %w", len(req.Args)+1, err)
		}
	}
	return req, nil
}

func applyParam(req *gadget.Request, param gadget.ParamSpec, value any) error {
	name := gadget.NormalizeName(param.Name)
	switch name {
	case "function", "func", "callback", "call":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.Func = v
	case "parameter", "param":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.Param = v
	case "command", "cmd":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.Cmd = v
	case "code", "expr", "expression":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.Code = v
	case "remotepath", "remote", "path", "filepath":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.RemotePath = v
	case "data", "content", "payload", "file":
		v, err := asBytes(value)
		if err != nil {
			return err
		}
		req.Data = v
	case "timestamp", "time":
		v, err := asInt64(value)
		if err != nil {
			return err
		}
		req.Timestamp = v
	case "program", "exe", "process":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.Program = v
	case "programarg":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.ProgramArg = v
	case "url", "uri":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.URL = v
	case "module", "mod":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.Module = v
	case "attr", "attribute", "method":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.Attr = v
	case "formatter", "format":
		v, err := asString(value)
		if err != nil {
			return err
		}
		req.Formatter = v
	case "args", "arg":
		return appendArgs(req, value)
	default:
		return appendArgs(req, value)
	}
	return nil
}

func appendArgs(req *gadget.Request, value any) error {
	switch v := value.(type) {
	case string:
		req.Args = append(req.Args, v)
	case []string:
		req.Args = append(req.Args, v...)
	case []any:
		for _, item := range v {
			s, err := asString(item)
			if err != nil {
				return err
			}
			req.Args = append(req.Args, s)
		}
	case []byte:
		req.Args = append(req.Args, string(v))
	default:
		return fmt.Errorf("expected string or string list, got %T", value)
	}
	return nil
}

func asString(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return v, nil
	case []byte:
		return string(v), nil
	default:
		return "", fmt.Errorf("expected string, got %T", value)
	}
}

func asBytes(value any) ([]byte, error) {
	switch v := value.(type) {
	case string:
		return []byte(v), nil
	case []byte:
		return append([]byte(nil), v...), nil
	default:
		return nil, fmt.Errorf("expected string or []byte, got %T", value)
	}
}

func asInt64(value any) (int64, error) {
	switch v := value.(type) {
	case int:
		return int64(v), nil
	case int8:
		return int64(v), nil
	case int16:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case int64:
		return v, nil
	case uint:
		return int64(v), nil
	case uint8:
		return int64(v), nil
	case uint16:
		return int64(v), nil
	case uint32:
		return int64(v), nil
	case uint64:
		if v > uint64(^uint64(0)>>1) {
			return 0, fmt.Errorf("integer %d overflows int64", v)
		}
		return int64(v), nil
	case float64:
		if v != float64(int64(v)) {
			return 0, fmt.Errorf("expected integer, got %v", v)
		}
		return int64(v), nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("expected integer, got %q", v)
		}
		return n, nil
	default:
		return 0, fmt.Errorf("expected integer, got %T", value)
	}
}

func payloadList(lang string) ([]string, error) {
	p, err := resolveProvider(lang)
	if err != nil {
		return nil, err
	}
	specs := p.List()
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	sort.Strings(names)
	return names, nil
}

func payloadHelp(lang, chain string) (string, error) {
	p, err := resolveProvider(lang)
	if err != nil {
		return "", err
	}
	spec, ok := p.Get(chain)
	if !ok {
		return "", fmt.Errorf("%s: unknown chain %q; use yso.payloadList(%q) to inspect available names",
			scriptLang(p), chain, scriptLang(p))
	}
	return formatHelp(p, spec, chain), nil
}

func formatHelp(p gadget.Provider, spec gadget.ChainSpec, requested string) string {
	params := make([]string, 0, len(spec.Params))
	for _, param := range spec.Params {
		label := param.Name
		if param.Kind != "" {
			label += ":" + string(param.Kind)
		}
		if !param.Required {
			label = "[" + label + "]"
		}
		params = append(params, label)
	}
	var b strings.Builder
	name := spec.Name
	if requested != "" {
		name = requested
	}
	fmt.Fprintf(&b, "%s %s(%s)", scriptLang(p), name, strings.Join(params, ", "))
	if name != spec.Name {
		fmt.Fprintf(&b, "\n  canonical: %s", spec.Name)
	}
	if spec.Desc != "" {
		b.WriteString("\n  ")
		b.WriteString(spec.Desc)
	}
	if len(spec.Aliases) > 0 {
		b.WriteString("\n  aliases: ")
		b.WriteString(strings.Join(spec.Aliases, ", "))
	}
	if len(spec.Formatters) > 0 {
		b.WriteString("\n  formatters: ")
		b.WriteString(strings.Join(spec.Formatters, ", "))
	}
	return b.String()
}

func resolveProvider(lang string) (gadget.Provider, error) {
	want := gadget.NormalizeName(lang)
	for _, p := range providers {
		if gadget.NormalizeName(scriptLang(p)) == want || gadget.NormalizeName(p.Lang()) == want {
			return p, nil
		}
		for _, alias := range p.Aliases() {
			if gadget.NormalizeName(alias) == want {
				return p, nil
			}
		}
	}
	return nil, fmt.Errorf("unknown payload language %q (supported: php, pickle, dotnet)", lang)
}

func scriptLang(p gadget.Provider) string {
	if p.Lang() == "python" {
		return "pickle"
	}
	return p.Lang()
}

// Merge copies Exports over base and returns a new map. The script engine calls
// this to merge these functions into the existing yso library. Duplicate keys
// are rejected so a future yso export cannot silently shadow a payload entry.
func Merge(base map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(base)+len(Exports))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range Exports {
		if _, exists := out[k]; exists {
			panic(fmt.Sprintf("gadgetexports: duplicate yso export %q", k))
		}
		out[k] = v
	}
	return out
}
