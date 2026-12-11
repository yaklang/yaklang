package php

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/gadget"
)

// executePlan runs a declarative plan against a request. It is the only
// chain-rendering entry point: the Go code knows the generic PHP serialization
// primitives and this evaluator, never a concrete gadget chain.
func executePlan(root *planNode, req *gadget.Request, when time.Time) ([]byte, error) {
	if root == nil {
		return nil, fmt.Errorf("php: empty plan")
	}
	if req == nil {
		req = &gadget.Request{}
	}
	a := &assembler{req: req, when: when}
	node, err := a.value(root)
	if err != nil {
		return nil, err
	}
	return Dump(node), nil
}

type assembler struct {
	req   *gadget.Request
	when  time.Time
	depth int
}

func (a *assembler) value(n *planNode) (Node, error) {
	if n == nil {
		return nil, fmt.Errorf("php: plan contains a nil node")
	}
	if a.depth >= maxPlanDepth {
		return nil, fmt.Errorf("php: plan nesting exceeds %d", maxPlanDepth)
	}
	a.depth++
	defer func() { a.depth-- }()

	switch n.Kind {
	case "null":
		return Null(), nil
	case "bool":
		return Bool(*n.Bool), nil
	case "int":
		return Int(int(*n.Int)), nil
	case "float":
		return Float(*n.Float), nil
	case "string":
		s, err := a.str(n.String)
		if err != nil {
			return nil, err
		}
		return Str(s), nil
	case "array", "map":
		entries := make([]ArrayEntry, 0, len(n.Entries))
		for _, e := range n.Entries {
			key, err := a.value(e.Key)
			if err != nil {
				return nil, err
			}
			value, err := a.value(e.Value)
			if err != nil {
				return nil, err
			}
			entries = append(entries, Entry(key, value))
		}
		return ArrayOf(entries...), nil
	case "object":
		class, err := a.str(n.Class)
		if err != nil {
			return nil, err
		}
		props := make([]Prop, 0, len(n.Props))
		for i := range n.Props {
			prop, err := a.prop(&n.Props[i])
			if err != nil {
				return nil, err
			}
			props = append(props, prop)
		}
		return Object(class, props...), nil
	case "ref":
		return Ref(*n.Index), nil
	case "refbinding":
		return RefBinding(*n.Index), nil
	case "enum":
		class, err := a.str(n.Class)
		if err != nil {
			return nil, err
		}
		kase, err := a.str(n.Case)
		if err != nil {
			return nil, err
		}
		return Enum(class, kase), nil
	case "custom":
		class, err := a.str(n.Class)
		if err != nil {
			return nil, err
		}
		payload, err := a.value(n.Payload)
		if err != nil {
			return nil, err
		}
		return Custom(class, []byte(payload)), nil
	case "raw":
		raw, err := base64.StdEncoding.DecodeString(n.Raw)
		if err != nil {
			return nil, fmt.Errorf("php: invalid raw plan bytes: %w", err)
		}
		return Node(raw), nil
	default:
		return nil, fmt.Errorf("php: unsupported plan node kind %q", n.Kind)
	}
}

func (a *assembler) prop(p *planProp) (Prop, error) {
	if p == nil || p.Value == nil {
		return Prop{}, fmt.Errorf("php: plan contains an empty property")
	}
	switch p.Visibility {
	case "public":
		name, err := a.str(p.Name)
		if err != nil {
			return Prop{}, err
		}
		value, err := a.value(p.Value)
		if err != nil {
			return Prop{}, err
		}
		return Pub(name, value), nil
	case "protected":
		name, err := a.str(p.Name)
		if err != nil {
			return Prop{}, err
		}
		value, err := a.value(p.Value)
		if err != nil {
			return Prop{}, err
		}
		return Prot(name, value), nil
	case "private":
		scope, err := a.str(p.Scope)
		if err != nil {
			return Prop{}, err
		}
		name, err := a.str(p.Name)
		if err != nil {
			return Prop{}, err
		}
		value, err := a.value(p.Value)
		if err != nil {
			return Prop{}, err
		}
		return Priv(scope, name, value), nil
	case "indexed":
		if p.Index == nil {
			return Prop{}, fmt.Errorf("php: indexed property is missing its index")
		}
		value, err := a.value(p.Value)
		if err != nil {
			return Prop{}, err
		}
		return IndexedProp(*p.Index, value), nil
	default:
		return Prop{}, fmt.Errorf("php: unsupported property visibility %q", p.Visibility)
	}
}

func (a *assembler) str(s *planStr) (string, error) {
	if s == nil {
		return "", fmt.Errorf("php: plan contains an empty string expression")
	}
	switch {
	case s.Template != "":
		input := ""
		if s.Of != nil {
			v, err := a.str(s.Of)
			if err != nil {
				return "", err
			}
			input = v
		}
		return renderTemplate(s.Template, input)
	case len(s.Concat) > 0:
		var b strings.Builder
		for _, part := range s.Concat {
			v, err := a.str(part)
			if err != nil {
				return "", err
			}
			b.WriteString(v)
		}
		return b.String(), nil
	case s.Ident != "":
		return resolvePlanIdentifier(s.Ident)
	case s.Slot != "":
		return a.slot(s)
	default:
		return s.Literal, nil
	}
}

func (a *assembler) slot(s *planStr) (string, error) {
	switch s.Slot {
	case "function":
		return s.transform(a.req.Func)
	case "parameter":
		return s.transform(a.req.Param)
	case "command":
		return s.transform(a.req.Cmd)
	case "code":
		return s.transform(a.req.Code)
	case "remote-path":
		return s.transform(a.req.RemotePath)
	case "data":
		return s.transform(string(a.req.Data))
	case "timestamp":
		if s.Format == "datetime" {
			return a.when.UTC().Format("2006-01-02 15:04:05.000000"), nil
		}
		if s.StripCRLF {
			return "", fmt.Errorf("php: strip_crlf does not apply to timestamp")
		}
		return strconv.FormatInt(a.req.Timestamp, 10), nil
	default:
		return "", fmt.Errorf("php: unsupported plan slot %q", s.Slot)
	}
}

func (s *planStr) transform(value string) (string, error) {
	if s.Format != "" {
		return "", fmt.Errorf("php: slot format %q only applies to timestamp", s.Format)
	}
	if s.StripCRLF {
		return stripCRLF(value), nil
	}
	return value, nil
}

// stripCRLF mirrors phpggc's preg_replace('/[\r\n]/', ' ', $data) applied to
// line-oriented file-write payloads.
func stripCRLF(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c == '\r' || c == '\n' {
			b[i] = ' '
		}
	}
	return string(b)
}

// resolvePlanIdentifier resolves "table:key" against the externalized
// identifier tables. The plan never contains full class/property names that
// could be duplicated by hand.
func resolvePlanIdentifier(ident string) (string, error) {
	table, key, ok := strings.Cut(ident, ":")
	if !ok || table == "" || key == "" {
		return "", fmt.Errorf("php: malformed plan identifier %q", ident)
	}
	ensureIdentifiers()
	var source map[string]string
	switch table {
	case "class":
		source = classIDs
	case "property":
		source = propertyIDs
	case "function":
		source = functionIDs
	case "literal":
		source = literalIDs
	default:
		return "", fmt.Errorf("php: unsupported plan identifier table %q", table)
	}
	value, ok := source[key]
	if !ok {
		return "", fmt.Errorf("php: %s identifier %q is missing from static resources", table, key)
	}
	return value, nil
}
