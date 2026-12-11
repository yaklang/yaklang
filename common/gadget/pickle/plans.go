package pickle

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/gadget"
)

// planSchema is the version of the declarative pickle plan document stored
// in static/plans.json. The Go assembler understands exactly this version;
// anything else is a packaging error and panics during provider setup.
const planSchema = "pickle-plan/v1"

// planDocument is the fixed, versioned plan/IR schema. Plans are bounded
// opcode sequences; there is no control flow and no arbitrary Go callback.
//
//	{
//	  "schema": "pickle-plan/v1",
//	  "protocol": 2,
//	  "method": {"global": "<key in globals>"},
//	  "globals": {"name": {"module": "...", "attr": "..."}},
//	  "plans": {"opaque-id": {"ops": [{"op": "...", ...}]}}
//	}
type planDocument struct {
	Schema   string               `json:"schema"`
	Protocol int                  `json:"protocol"`
	Method   methodDefinition     `json:"method"`
	Globals  map[string]globalDef `json:"globals"`
	Plans    map[string]planDef   `json:"plans"`
}

// methodDefinition points Method() at a GLOBAL in the static archive so the
// callable used for method-call forwarding never appears in Go source.
type methodDefinition struct {
	Global string `json:"global"`
}

// globalDef is one fixed GLOBAL module/attribute pair.
type globalDef struct {
	Module string `json:"module"`
	Attr   string `json:"attr"`
}

// planDef is one concrete payload plan: an ordered opcode sequence.
type planDef struct {
	Ops []planStep `json:"ops"`
}

// planStep is one declarative assembly step. Op names the pickle opcode (or
// one of the generic composition ops TUPLE_OF / LIST_OF). The remaining
// fields carry operands and are validated per op.
type planStep struct {
	Op     string       `json:"op"`
	Int    *int         `json:"int,omitempty"`
	Value  *planOperand `json:"value,omitempty"`
	Global string       `json:"global,omitempty"`
	Module *planOperand `json:"module,omitempty"`
	Attr   *planOperand `json:"attr,omitempty"`
	Param  string       `json:"param,omitempty"`
}

// planOperand is a slot in a plan. Exactly one source may be set:
//
//	{"literal": ...}          string, number, bool, null
//	{"param": "cmd"}          bound request parameter
//	{"template": "${a}-${b}"} string interpolation over bound parameters
//	{"bytes": "<base64>"}     raw bytes value
type planOperand struct {
	Literal    any
	HasLiteral bool
	Param      string
	Template   string
	Bytes      []byte
	HasBytes   bool
}

// UnmarshalJSON accepts the tagged operand object form and rejects unknown
// keys so a typo in the static archive fails loudly instead of silently
// producing a different payload.
func (o *planOperand) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fmt.Errorf("operand must be an object: %w", err)
	}
	for key, value := range fields {
		switch key {
		case "literal":
			o.HasLiteral = true
			if err := json.Unmarshal(value, &o.Literal); err != nil {
				return fmt.Errorf("literal: %w", err)
			}
		case "param":
			if err := json.Unmarshal(value, &o.Param); err != nil {
				return fmt.Errorf("param: %w", err)
			}
		case "template":
			if err := json.Unmarshal(value, &o.Template); err != nil {
				return fmt.Errorf("template: %w", err)
			}
		case "bytes":
			var encoded string
			if err := json.Unmarshal(value, &encoded); err != nil {
				return fmt.Errorf("bytes must be a base64 string: %w", err)
			}
			decoded, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return fmt.Errorf("bytes: %w", err)
			}
			o.HasBytes = true
			o.Bytes = decoded
		default:
			return fmt.Errorf("unknown operand field %q", key)
		}
	}
	sources := 0
	if o.HasLiteral {
		sources++
	}
	if o.Param != "" {
		sources++
	}
	if o.Template != "" {
		sources++
	}
	if o.HasBytes {
		sources++
	}
	if sources != 1 {
		return fmt.Errorf("operand must set exactly one of literal/param/template/bytes")
	}

	return nil
}

var (
	planOnce sync.Once
	planDoc  *planDocument
)

// loadPlanDocument lazily reads and validates static/plans.json from the
// XOR+gzip archive. The document is immutable after loading.
func loadPlanDocument() *planDocument {
	planOnce.Do(func() {
		var doc planDocument
		if err := json.Unmarshal([]byte(mustResource("plans.json")), &doc); err != nil {
			panic(fmt.Sprintf("unmarshal plans.json failed: %v", err))
		}
		if doc.Schema != planSchema {
			panic(fmt.Sprintf("plans.json schema %q is not %q", doc.Schema, planSchema))
		}
		if doc.Protocol < 0 || doc.Protocol > 0xff {
			panic(fmt.Sprintf("plans.json protocol %d is out of range", doc.Protocol))
		}
		if len(doc.Plans) == 0 {
			panic("plans.json contains no plans")
		}
		if doc.Method.Global == "" {
			panic("plans.json does not declare a method global")
		}
		if _, ok := doc.Globals[doc.Method.Global]; !ok {
			panic(fmt.Sprintf("plans.json method global %q is missing", doc.Method.Global))
		}
		for name, global := range doc.Globals {
			if global.Module == "" || global.Attr == "" {
				panic(fmt.Sprintf("plans.json global %q is missing module/attr", name))
			}
		}
		for id, plan := range doc.Plans {
			if len(plan.Ops) == 0 {
				panic(fmt.Sprintf("plans.json plan %q has no opcodes", id))
			}
		}
		planDoc = &doc
	})

	return planDoc
}

// staticGlobal resolves a named GLOBAL pair from the static document.
func staticGlobal(name string) (globalDef, bool) {
	global, ok := loadPlanDocument().Globals[name]

	return global, ok
}

// mustMethodGlobal returns the GLOBAL that Method() uses for method-call
// forwarding. The archive is packaged with the binary, so a missing entry is a
// build/packaging error rather than a user error.
func mustMethodGlobal() globalDef {
	doc := loadPlanDocument()
	global, ok := doc.Globals[doc.Method.Global]
	if !ok {
		panic(fmt.Sprintf("pickle method global %q is missing from plans.json", doc.Method.Global))
	}

	return global
}

// boundParam is a request parameter after static binding. Values is always a
// slice so single-value and repeatable (ParamStrings) parameters share one
// representation. Multi reports whether the plan may consume every value.
type boundParam struct {
	Name   string
	Values []string
	Multi  bool
}

// paramBindings maps the plan's parameter names to bound request values.
type paramBindings map[string]boundParam

// paramBinding is the static declaration that ties one plan parameter to a
// generic gadget.Request field and/or positional Args slot. Field names are
// spec.go field names; they are not chain-specific.
type paramBinding struct {
	Field    string `json:"field,omitempty"`
	ArgIndex *int   `json:"arg_index,omitempty"`
	Multi    bool   `json:"multi,omitempty"`
}

// requestStringFields exposes string-valued gadget.Request fields to the
// generic binder. Keys are lower-case field names from spec.go; the table is
// protocol-neutral and contains no chain-specific names.
var requestStringFields = map[string]func(*gadget.Request) string{
	"func":       func(r *gadget.Request) string { return r.Func },
	"param":      func(r *gadget.Request) string { return r.Param },
	"cmd":        func(r *gadget.Request) string { return r.Cmd },
	"code":       func(r *gadget.Request) string { return r.Code },
	"program":    func(r *gadget.Request) string { return r.Program },
	"programarg": func(r *gadget.Request) string { return r.ProgramArg },
	"remotepath": func(r *gadget.Request) string { return r.RemotePath },
	"url":        func(r *gadget.Request) string { return r.URL },
	"module":     func(r *gadget.Request) string { return r.Module },
	"attr":       func(r *gadget.Request) string { return r.Attr },
	"formatter":  func(r *gadget.Request) string { return r.Formatter },
}

// noArgPlanOps maps the argument-free pickle opcodes the assembler accepts.
var noArgPlanOps = map[string]byte{
	"STOP":        OpStop,
	"MARK":        OpMark,
	"REDUCE":      OpReduce,
	"BUILD":       OpBuild,
	"EMPTY_TUPLE": OpEmptyTuple,
	"TUPLE":       OpTuple,
	"TUPLE1":      OpTuple1,
	"TUPLE2":      OpTuple2,
	"TUPLE3":      OpTuple3,
	"EMPTY_LIST":  OpEmptyList,
	"EMPTY_DICT":  OpEmptyDict,
	"APPEND":      OpAppend,
	"APPENDS":     OpAppends,
	"SETITEM":     OpSetItem,
	"SETITEMS":    OpSetItems,
	"NEWTRUE":     OpNewTrue,
	"NEWFALSE":    OpNewFalse,
	"NONE":        OpNone,
	"POP":         OpPop,
	"POP_MARK":    OpPopMark,
	"DUP":         OpDup,
	"DICT":        OpDict,
}

// assemblePlan executes a plan and returns the complete pickle stream. Every
// step is one of the bounded opcode/composition kinds below; there is no
// branching and no unbounded recursion.
func assemblePlan(doc *planDocument, plan planDef, params paramBindings) ([]byte, error) {
	out := make([]byte, 0, 64)
	for index, step := range plan.Ops {
		chunk, err := assembleStep(doc, step, params)
		if err != nil {
			return nil, fmt.Errorf("op %d (%s): %w", index, step.Op, err)
		}
		out = append(out, chunk...)
	}

	return out, nil
}

// assembleStep emits the bytes for a single plan step.
func assembleStep(doc *planDocument, step planStep, params paramBindings) ([]byte, error) {
	if opcode, ok := noArgPlanOps[step.Op]; ok {
		return []byte{opcode}, nil
	}

	switch step.Op {
	case "PROTO":
		version := doc.Protocol
		if step.Int != nil {
			version = *step.Int
		}
		if version < 0 || version > 0xff {
			return nil, fmt.Errorf("protocol %d is out of range", version)
		}

		return Proto(byte(version)), nil
	case "GLOBAL":
		module, attr, err := assembleGlobalOperand(doc, step, params)
		if err != nil {
			return nil, err
		}

		return Global(module, attr), nil
	case "BINUNICODE":
		value, label, err := operandString(step.Value, params)
		if err != nil {
			return nil, err
		}
		frag, err := encodeString(label, value)
		if err != nil {
			return nil, err
		}

		return frag, nil
	case "SHORT_BINUNICODE":
		value, label, err := operandString(step.Value, params)
		if err != nil {
			return nil, err
		}
		if !utf8.ValidString(value) {
			return nil, fmt.Errorf("cannot encode %s as SHORT_BINUNICODE: invalid UTF-8", label)
		}
		encoded, ok := ShortBinUnicode(value)
		if !ok {
			return nil, fmt.Errorf("string exceeds the SHORT_BINUNICODE length cap")
		}

		return encoded, nil
	case "BINUNICODE8":
		value, label, err := operandString(step.Value, params)
		if err != nil {
			return nil, err
		}
		if !utf8.ValidString(value) {
			return nil, fmt.Errorf("cannot encode %s as BINUNICODE8: invalid UTF-8", label)
		}
		encoded, _ := BinUnicode8(value)

		return encoded, nil
	case "BINBYTES":
		value, _, err := operandBytes(step.Value, params)
		if err != nil {
			return nil, err
		}
		encoded, ok := BinBytes(value)
		if !ok {
			return nil, fmt.Errorf("bytes exceed the BINBYTES length cap")
		}

		return encoded, nil
	case "SHORT_BINBYTES":
		value, _, err := operandBytes(step.Value, params)
		if err != nil {
			return nil, err
		}
		encoded, ok := ShortBinBytes(value)
		if !ok {
			return nil, fmt.Errorf("bytes exceed the SHORT_BINBYTES length cap")
		}

		return encoded, nil
	case "BINBYTES8":
		value, _, err := operandBytes(step.Value, params)
		if err != nil {
			return nil, err
		}
		encoded, _ := BinBytes8(value)

		return encoded, nil
	case "BININT":
		value, err := operandInt(step.Value, params)
		if err != nil {
			return nil, err
		}
		if value < -0x80000000 || value > 0x7fffffff {
			return nil, fmt.Errorf("integer %d does not fit BININT", value)
		}

		return Int(int32(value)), nil
	case "BININT1":
		value, err := operandInt(step.Value, params)
		if err != nil {
			return nil, err
		}
		if value < 0 || value > 0xff {
			return nil, fmt.Errorf("integer %d does not fit BININT1", value)
		}

		return BinInt1(uint8(value)), nil
	case "BININT2":
		value, err := operandInt(step.Value, params)
		if err != nil {
			return nil, err
		}
		if value < 0 || value > 0xffff {
			return nil, fmt.Errorf("integer %d does not fit BININT2", value)
		}

		return BinInt2(uint16(value)), nil
	case "TUPLE_OF":
		frags, err := paramFragments(step.Param, params)
		if err != nil {
			return nil, err
		}

		return TupleOf(frags...), nil
	case "LIST_OF":
		frags, err := paramFragments(step.Param, params)
		if err != nil {
			return nil, err
		}

		return ListOf(frags...), nil
	default:
		return nil, fmt.Errorf("unsupported opcode %q", step.Op)
	}
}

// assembleGlobalOperand resolves a GLOBAL step. Either the step references a
// fixed global key from the archive or it builds module/attr from operands.
func assembleGlobalOperand(doc *planDocument, step planStep, params paramBindings) (string, string, error) {
	if step.Global != "" {
		if step.Module != nil || step.Attr != nil {
			return "", "", fmt.Errorf("GLOBAL sets both global and module/attr")
		}
		global, ok := doc.Globals[step.Global]
		if !ok {
			return "", "", fmt.Errorf("global %q is missing", step.Global)
		}
		if err := encodeGlobalName(fmt.Sprintf("global %q module", step.Global), global.Module); err != nil {
			return "", "", err
		}
		if err := encodeGlobalName(fmt.Sprintf("global %q attr", step.Global), global.Attr); err != nil {
			return "", "", err
		}

		return global.Module, global.Attr, nil
	}
	if step.Module == nil || step.Attr == nil {
		return "", "", fmt.Errorf("GLOBAL requires either global or module+attr")
	}
	module, moduleLabel, err := operandString(step.Module, params)
	if err != nil {
		return "", "", fmt.Errorf("module: %w", err)
	}
	attr, attrLabel, err := operandString(step.Attr, params)
	if err != nil {
		return "", "", fmt.Errorf("attr: %w", err)
	}
	if err := encodeGlobalName(moduleLabel, module); err != nil {
		return "", "", err
	}
	if err := encodeGlobalName(attrLabel, attr); err != nil {
		return "", "", err
	}

	return module, attr, nil
}

// paramFragments encodes every bound value of a repeatable parameter as a
// BINUNICODE fragment, preserving empty strings and declaration order.
func paramFragments(name string, params paramBindings) ([]Fragment, error) {
	if name == "" {
		return nil, fmt.Errorf("composition op requires a parameter name")
	}
	param, ok := params[name]
	if !ok {
		return nil, fmt.Errorf("parameter %q is not bound", name)
	}
	frags := make([]Fragment, len(param.Values))
	for i, value := range param.Values {
		frag, err := encodeString(paramValueLabel(name, i, param.Multi), value)
		if err != nil {
			return nil, err
		}
		frags[i] = frag
	}

	return frags, nil
}

func paramValueLabel(name string, index int, multi bool) string {
	if !multi && index == 0 {
		return fmt.Sprintf("parameter %q", name)
	}

	return fmt.Sprintf("parameter %q[%d]", name, index)
}

// operandString resolves an operand to a string value and a diagnostic label.
func operandString(operand *planOperand, params paramBindings) (string, string, error) {
	if operand == nil {
		return "", "", fmt.Errorf("missing operand")
	}
	switch {
	case operand.Param != "":
		value, err := paramValue(operand.Param, params)
		if err != nil {
			return "", "", err
		}

		return value, fmt.Sprintf("parameter %q", operand.Param), nil
	case operand.Template != "":
		value, err := expandTemplate(operand.Template, params)
		if err != nil {
			return "", "", err
		}

		return value, "template", nil
	case operand.HasLiteral:
		value, ok := operand.Literal.(string)
		if !ok {
			return "", "", fmt.Errorf("literal %T is not a string", operand.Literal)
		}

		return value, "literal", nil
	case operand.HasBytes:
		return string(operand.Bytes), "bytes literal", nil
	default:
		return "", "", fmt.Errorf("operand has no value source")
	}
}

// operandBytes resolves an operand to raw bytes.
func operandBytes(operand *planOperand, params paramBindings) ([]byte, string, error) {
	if operand != nil && operand.HasBytes {
		return operand.Bytes, "bytes literal", nil
	}
	value, label, err := operandString(operand, params)
	if err != nil {
		return nil, "", err
	}

	return []byte(value), label, nil
}

// operandInt resolves an operand to an int64. Literals may be JSON numbers
// (float64 after unmarshalling) or numeric strings; parameters/templates are
// parsed with base 10.
func operandInt(operand *planOperand, params paramBindings) (int64, error) {
	if operand == nil {
		return 0, fmt.Errorf("missing operand")
	}
	if operand.HasLiteral {
		switch value := operand.Literal.(type) {
		case float64:
			if value != float64(int64(value)) {
				return 0, fmt.Errorf("literal %v is not an integer", value)
			}

			return int64(value), nil
		case string:
			parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil {
				return 0, fmt.Errorf("literal %q is not an integer", value)
			}

			return parsed, nil
		default:
			return 0, fmt.Errorf("literal %T is not an integer", value)
		}
	}
	value, _, err := operandString(operand, params)
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an integer", value)
	}

	return parsed, nil
}

// paramValue returns the first bound value for a single-valued parameter.
func paramValue(name string, params paramBindings) (string, error) {
	param, ok := params[name]
	if !ok {
		return "", fmt.Errorf("parameter %q is not bound", name)
	}
	if len(param.Values) == 0 {
		return "", fmt.Errorf("parameter %q has no value", name)
	}

	return param.Values[0], nil
}

// expandTemplate substitutes ${name} placeholders with the first bound value
// of each parameter. It is deliberately limited to plain parameter names.
func expandTemplate(template string, params paramBindings) (string, error) {
	var out strings.Builder
	rest := template
	for {
		start := strings.Index(rest, "${")
		if start < 0 {
			out.WriteString(rest)

			return out.String(), nil
		}
		out.WriteString(rest[:start])
		end := strings.Index(rest[start+2:], "}")
		if end < 0 {
			return "", fmt.Errorf("template has unterminated placeholder")
		}
		name := rest[start+2 : start+2+end]
		if name == "" {
			return "", fmt.Errorf("template has empty placeholder")
		}
		value, err := paramValue(name, params)
		if err != nil {
			return "", fmt.Errorf("template: %w", err)
		}
		out.WriteString(value)
		rest = rest[start+2+end+1:]
	}
}
