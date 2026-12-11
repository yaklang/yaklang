package php

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sync"
)

// The PHP package ships a small, versioned plan/IR schema instead of one Go
// function per gadget chain. A plan is a bounded declarative tree that the
// generic assembler in assemble.go turns into PHP-serialized bytes.
//
// The schema is intentionally limited to the composition primitives PHP
// serialization needs:
//
//	values      null, bool, int, float, string, array, map, object, ref,
//	            refbinding, enum, custom, raw
//	composition array/map entries, properties (public/protected/private/
//	            indexed), object/custom class names
//	slots       request parameter substitution (function, parameter, command,
//	            code, remote path, data, timestamp) with a few fixed
//	            transformations (datetime formatting, CRLF stripping)
//	strings     literal text, identifier-table lookups, concatenation and
//	            template expansion
//
// Plans never embed a whole chain in a raw blob. Raw nodes exist only for
// protocol fragments that cannot be expressed compositionally.
const (
	planSchema   = "php-gadget-plan-ir"
	planVersion  = 1
	maxPlanDepth = 200
)

// planArchive is the on-disk shape of static/plans.json. The plan IDs are
// opaque; the mapping from public chain names to plan IDs lives in
// static/chains.json (both files are gzip+XOR encoded in static.xor).
type planArchive struct {
	Schema  string               `json:"schema"`
	Version int                  `json:"version"`
	Plans   map[string]*planNode `json:"plans"`
}

// planNode is one executable IR node.
type planNode struct {
	Kind    string      `json:"kind"`
	Bool    *bool       `json:"bool,omitempty"`
	Int     *int64      `json:"int,omitempty"`
	Float   *float64    `json:"float,omitempty"`
	String  *planStr    `json:"string,omitempty"`
	Entries []planEntry `json:"entries,omitempty"`
	Class   *planStr    `json:"class,omitempty"`
	Props   []planProp  `json:"props,omitempty"`
	Index   *int        `json:"index,omitempty"`
	Case    *planStr    `json:"case,omitempty"`
	Payload *planNode   `json:"payload,omitempty"`
	Raw     string      `json:"raw,omitempty"`
}

// planEntry is one array key/value pair.
type planEntry struct {
	Key   *planNode `json:"key"`
	Value *planNode `json:"value"`
}

// planProp is one object property. Visibility selects the PHP property-name
// mangling rule:
//
//	public/protected use Name as-is or NUL "*" NUL <name>
//	private needs Scope (the declaring class) and emits NUL <scope> NUL <name>
//	indexed emits an integer slot name (ArrayObject/ArrayIterator style)
type planProp struct {
	Visibility string    `json:"visibility"`
	Scope      *planStr  `json:"scope,omitempty"`
	Name       *planStr  `json:"name,omitempty"`
	Index      *int      `json:"index,omitempty"`
	Value      *planNode `json:"value"`
}

// planStr is a string expression. Exactly one mode is used:
//
//	Template  render a template from static/templates with Of as {{code}}
//	Concat    concatenate every part
//	Ident     look up "class:Key", "property:Key", "function:Key" or
//	          "literal:Key" in the externalized identifier tables
//	Slot      read a gadget.Request field; Format/StripCRLF transform it
//	Literal   literal text (also the zero value)
type planStr struct {
	Literal   string     `json:"literal,omitempty"`
	Ident     string     `json:"ident,omitempty"`
	Slot      string     `json:"slot,omitempty"`
	Format    string     `json:"format,omitempty"`
	StripCRLF bool       `json:"strip_crlf,omitempty"`
	Concat    []*planStr `json:"concat,omitempty"`
	Template  string     `json:"template,omitempty"`
	Of        *planStr   `json:"of,omitempty"`
}

var (
	planOnce  sync.Once
	planCache map[string]*planNode
)

func loadPlans() map[string]*planNode {
	planOnce.Do(func() {
		var archive planArchive
		if err := json.Unmarshal([]byte(mustResource("plans.json")), &archive); err != nil {
			panic(fmt.Sprintf("parse php plans failed: %v", err))
		}
		if archive.Schema != planSchema {
			panic(fmt.Sprintf("php plans: unsupported schema %q", archive.Schema))
		}
		if archive.Version != planVersion {
			panic(fmt.Sprintf("php plans: unsupported version %d", archive.Version))
		}
		if len(archive.Plans) == 0 {
			panic("php plans: archive is empty")
		}
		for id, root := range archive.Plans {
			if err := validatePlan(root, 0); err != nil {
				panic(fmt.Sprintf("php plans: plan %q is invalid: %v", id, err))
			}
		}
		planCache = archive.Plans
	})
	return planCache
}

func planByID(id string) (*planNode, bool) {
	root, ok := loadPlans()[id]
	return root, ok
}

// validatePlan enforces the bounded declarative subset at load time so a
// malformed archive fails fast instead of during payload generation.
func validatePlan(n *planNode, depth int) error {
	if n == nil {
		return fmt.Errorf("nil node")
	}
	if depth > maxPlanDepth {
		return fmt.Errorf("nesting deeper than %d", maxPlanDepth)
	}
	switch n.Kind {
	case "null":
		return nil
	case "bool":
		if n.Bool == nil {
			return fmt.Errorf("bool node is missing value")
		}
		return nil
	case "int":
		if n.Int == nil {
			return fmt.Errorf("int node is missing value")
		}
		return nil
	case "float":
		if n.Float == nil {
			return fmt.Errorf("float node is missing value")
		}
		return nil
	case "string":
		return validatePlanStr(n.String, depth)
	case "array", "map":
		for i := range n.Entries {
			if err := validatePlan(n.Entries[i].Key, depth+1); err != nil {
				return fmt.Errorf("array key %d: %w", i, err)
			}
			if err := validatePlan(n.Entries[i].Value, depth+1); err != nil {
				return fmt.Errorf("array value %d: %w", i, err)
			}
		}
		return nil
	case "object":
		if err := validatePlanStr(n.Class, depth); err != nil {
			return fmt.Errorf("object class: %w", err)
		}
		for i := range n.Props {
			if err := validatePlanProp(&n.Props[i], depth+1); err != nil {
				return fmt.Errorf("property %d: %w", i, err)
			}
		}
		return nil
	case "ref", "refbinding":
		if n.Index == nil || *n.Index <= 0 {
			return fmt.Errorf("%s node needs a positive index", n.Kind)
		}
		return nil
	case "enum":
		if err := validatePlanStr(n.Class, depth); err != nil {
			return fmt.Errorf("enum class: %w", err)
		}
		if err := validatePlanStr(n.Case, depth); err != nil {
			return fmt.Errorf("enum case: %w", err)
		}
		return nil
	case "custom":
		if err := validatePlanStr(n.Class, depth); err != nil {
			return fmt.Errorf("custom class: %w", err)
		}
		if n.Payload == nil {
			return fmt.Errorf("custom node is missing payload")
		}
		return validatePlan(n.Payload, depth+1)
	case "raw":
		if n.Raw == "" {
			return fmt.Errorf("raw node is missing bytes")
		}
		if _, err := base64.StdEncoding.DecodeString(n.Raw); err != nil {
			return fmt.Errorf("raw node is not base64: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unknown node kind %q", n.Kind)
	}
}

func validatePlanProp(p *planProp, depth int) error {
	switch p.Visibility {
	case "public", "protected":
		if err := validatePlanStr(p.Name, depth); err != nil {
			return err
		}
	case "private":
		if err := validatePlanStr(p.Scope, depth); err != nil {
			return fmt.Errorf("private scope: %w", err)
		}
		if err := validatePlanStr(p.Name, depth); err != nil {
			return err
		}
	case "indexed":
		if p.Index == nil {
			return fmt.Errorf("indexed property is missing index")
		}
	default:
		return fmt.Errorf("unknown visibility %q", p.Visibility)
	}
	if p.Value == nil {
		return fmt.Errorf("property is missing value")
	}
	return validatePlan(p.Value, depth+1)
}

func validatePlanStr(s *planStr, depth int) error {
	if depth > maxPlanDepth {
		return fmt.Errorf("string expression nests deeper than %d", maxPlanDepth)
	}
	if s == nil {
		return fmt.Errorf("nil string expression")
	}
	modes := 0
	if s.Template != "" {
		modes++
		if s.Of == nil {
			return fmt.Errorf("template %q is missing input", s.Template)
		}
		if err := validatePlanStr(s.Of, depth+1); err != nil {
			return err
		}
	}
	if len(s.Concat) > 0 {
		modes++
		for i := range s.Concat {
			if err := validatePlanStr(s.Concat[i], depth+1); err != nil {
				return fmt.Errorf("concat part %d: %w", i, err)
			}
		}
	}
	if s.Ident != "" {
		modes++
	}
	if s.Slot != "" {
		modes++
		switch s.Format {
		case "", "datetime":
		default:
			return fmt.Errorf("unsupported slot format %q", s.Format)
		}
		if s.Format != "" && s.Slot != "timestamp" {
			return fmt.Errorf("slot format %q only applies to timestamp", s.Format)
		}
	}
	if modes > 1 {
		return fmt.Errorf("string expression mixes modes")
	}
	return nil
}
