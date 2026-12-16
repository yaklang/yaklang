package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	regexputils "github.com/yaklang/yaklang/common/utils/regexp-utils"
)

func decodeWebFuzzerJSON(value, target any, field string) error {
	if err := rejectWebFuzzerNull(value, field); err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", field, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid %s: %w", field, err)
	}
	return nil
}

type webFuzzerParam struct{ Key, Value, Type string }

func webFuzzerParamsOption() mcp.ToolOption {
	return mcp.WithStructArray("params", []mcp.PropertyOption{mcp.Description("Complete variable definitions. Omit to preserve; [] clears. Read includeParams=true before replacing. Reference Key with {{params(Key)}}; sequence inheritance is controlled separately on each step.")},
		mcp.WithString("Key", mcp.Required(), mcp.MinLength(1), mcp.Description("Unique variable name in this tab.")),
		mcp.WithString("Value", mcp.Required(), mcp.Description("Literal value or expression according to Type.")),
		mcp.WithString("Type", mcp.Enum("raw", "fuzztag", "nuclei-dsl"), mcp.Default("raw"), mcp.Description("raw is literal text; fuzztag expands tags; nuclei-dsl evaluates a variable expression.")))
}

func parseWebFuzzerParams(value any) ([]*webFuzzerParam, error) {
	var params []*webFuzzerParam
	if err := decodeWebFuzzerJSON(value, &params, "params"); err != nil {
		return nil, err
	}
	if params == nil {
		return nil, fmt.Errorf("params must be an array; use [] to clear")
	}
	seen := map[string]bool{}
	for i, p := range params {
		if p == nil {
			return nil, fmt.Errorf("params[%d] must be an object", i)
		}
		p.Key = strings.TrimSpace(p.Key)
		if p.Key == "" || seen[p.Key] {
			return nil, fmt.Errorf("params[%d].Key must be nonblank and unique", i)
		}
		seen[p.Key] = true
		if p.Type == "" {
			p.Type = "raw"
		}
		switch p.Type {
		case "raw", "fuzztag", "nuclei-dsl":
		default:
			return nil, fmt.Errorf("params[%d].Type is unsupported", i)
		}
	}
	return params, nil
}

// This is the editor DTO, including fields it accesses when opening a saved rule.
type webFuzzerMatcher struct {
	SubMatchers                   []*webFuzzerMatcher
	SubMatcherCondition           string
	MatcherType, Scope, Condition string
	Group                         []string
	GroupEncoding                 string
	Negative                      bool
	ExprType, HitColor, Action    string
	FilterMode                    string `json:"filterMode"`
}

func webFuzzerMatcherLeafOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithString("MatcherType", mcp.Required(), mcp.Enum("word", "regex", "status_code", "binary", "expr"), mcp.Description("How to interpret each Group entry.")),
		mcp.WithString("Scope", mcp.Enum("body", "all_headers", "raw", "status_code", "request_url", "request_header", "request_body", "request_raw"), mcp.Default("body"), mcp.Description("Packet section used for word/regex matching. status_code and expr derive their own material.")),
		mcp.WithStringArray("Group", mcp.Required(), webFuzzerNonEmptyArray, mcp.Description("Expressions or values to match. status_code uses numeric strings or ranges such as 200-299; binary uses hexadecimal; expr uses nuclei DSL.")),
		mcp.WithString("Condition", mcp.Enum("and", "or"), mcp.Default("and"), mcp.Description("Combine values within this condition with AND or OR.")),
		mcp.WithBool("Negative", mcp.Default(false), mcp.Description("Invert this condition result.")),
		mcp.WithString("GroupEncoding", mcp.Enum("", "hex", "base64"), mcp.Description("Decode pattern strings before matching; empty uses literal text.")),
		mcp.WithString("ExprType", mcp.Enum("nuclei-dsl"), mcp.Default("nuclei-dsl"), mcp.Description("Expression language for expr matchers.")),
	}
}

func webFuzzerMatchersOption() mcp.ToolOption {
	return mcp.WithStructArray("matchers", []mcp.PropertyOption{mcp.Description("Complete Yakit matcher groups. Omit to preserve; [] clears. Read includeMatchers=true before replacing. Groups contain SubMatchers; matching does not itself prove application-level success.")},
		mcp.WithStructArray("SubMatchers", []mcp.PropertyOption{mcp.Required(), webFuzzerNonEmptyArray, mcp.Description("Nonempty list of leaf conditions; mirrors the Yakit matcher editor.")}, webFuzzerMatcherLeafOptions()...),
		mcp.WithString("SubMatcherCondition", mcp.Enum("and", "or"), mcp.Default("and"), mcp.Description("Combine child conditions in this group with AND or OR.")),
		mcp.WithString("filterMode", mcp.Enum("onlyMatch", "drop", "match", "fail"), mcp.Default("onlyMatch"), mcp.Description("onlyMatch marks hits; drop discards hits; match retains only hits; fail marks matching responses failed. Filtering can cause later sequence steps to be skipped.")),
		mcp.WithString("HitColor", mcp.Description("Yakit response highlight color, e.g. red. Used only for onlyMatch.")))
}

func parseWebFuzzerMatchers(value any) ([]*webFuzzerMatcher, error) {
	var groups []*webFuzzerMatcher
	if err := decodeWebFuzzerJSON(value, &groups, "matchers"); err != nil {
		return nil, err
	}
	if groups == nil {
		return nil, fmt.Errorf("matchers must be an array; use [] to clear")
	}
	for i, g := range groups {
		if g == nil || len(g.SubMatchers) == 0 {
			return nil, fmt.Errorf("matchers[%d].SubMatchers must be nonempty", i)
		}
		if g.MatcherType != "" {
			return nil, fmt.Errorf("matchers[%d]: put matching conditions in SubMatchers", i)
		}
		if g.SubMatcherCondition == "" {
			g.SubMatcherCondition = "and"
		}
		if g.SubMatcherCondition != "and" && g.SubMatcherCondition != "or" {
			return nil, fmt.Errorf("matchers[%d].SubMatcherCondition must be and or or", i)
		}
		if g.FilterMode == "" {
			g.FilterMode = "onlyMatch"
		}
		switch g.FilterMode {
		case "onlyMatch", "drop", "match", "fail":
		default:
			return nil, fmt.Errorf("matchers[%d].filterMode is unsupported", i)
		}
		g.Action = map[string]string{"drop": "discard", "match": "retain", "fail": "fail"}[g.FilterMode]
		if g.Group == nil {
			g.Group = []string{}
		}
		for j, leaf := range g.SubMatchers {
			if err := normalizeWebFuzzerMatcherLeaf(leaf); err != nil {
				return nil, fmt.Errorf("matchers[%d].SubMatchers[%d]: %w", i, j, err)
			}
		}
	}
	return groups, nil
}

func normalizeWebFuzzerMatcherLeaf(m *webFuzzerMatcher) error {
	if m == nil || len(m.Group) == 0 {
		return fmt.Errorf("Group must be nonempty")
	}
	if len(m.SubMatchers) != 0 {
		return fmt.Errorf("nested groups are not supported by the Yakit editor")
	}
	m.SubMatchers = []*webFuzzerMatcher{}
	if m.Scope == "" {
		m.Scope = "body"
	}
	switch m.Scope {
	case "body", "all_headers", "raw", "status_code", "request_url", "request_header", "request_body", "request_raw":
	default:
		return fmt.Errorf("unsupported Scope")
	}
	if m.Condition == "" {
		m.Condition = "and"
	}
	if m.Condition != "and" && m.Condition != "or" {
		return fmt.Errorf("Condition must be and or or")
	}
	if m.ExprType == "" {
		m.ExprType = "nuclei-dsl"
	}
	if m.ExprType != "nuclei-dsl" {
		return fmt.Errorf("unsupported ExprType")
	}
	if m.FilterMode == "" {
		m.FilterMode = "onlyMatch"
	}
	if m.GroupEncoding != "" && m.GroupEncoding != "hex" && m.GroupEncoding != "base64" {
		return fmt.Errorf("unsupported GroupEncoding")
	}
	for _, expression := range m.Group {
		if strings.TrimSpace(expression) == "" {
			return fmt.Errorf("Group entries must be nonblank")
		}

		encoding := m.GroupEncoding
		if m.MatcherType == "binary" {
			encoding = "hex"
		}
		switch encoding {
		case "hex":
			decoded, err := hex.DecodeString(expression)
			if err != nil {
				return fmt.Errorf("invalid hexadecimal pattern: %w", err)
			}
			expression = string(decoded)
		case "base64":
			decoded, err := base64.StdEncoding.DecodeString(expression)
			if err != nil {
				return fmt.Errorf("invalid base64 pattern: %w", err)
			}
			expression = string(decoded)
		}
		switch m.MatcherType {
		case "word", "expr":
		case "regex":
			if !regexputils.NewYakRegexpUtils(expression).CanUse() {
				return fmt.Errorf("invalid regex")
			}
		case "status_code":
			for _, token := range strings.Split(expression, ",") {
				bounds := strings.Split(strings.TrimSpace(token), "-")
				if len(bounds) > 2 {
					return fmt.Errorf("invalid status code range")
				}
				previous := 0
				for _, bound := range bounds {
					code, err := strconv.Atoi(strings.TrimSpace(bound))
					if err != nil || code < 100 || code > 999 || code < previous {
						return fmt.Errorf("invalid status code or range")
					}
					previous = code
				}
			}
		case "binary": // Hex was validated before decoding.
		default:
			return fmt.Errorf("unsupported MatcherType")
		}
	}
	return nil
}

func applyWebFuzzerConfiguration(params map[string]any, args map[string]any) error {
	for _, key := range []string{"params", "extractors", "matchers", "settings"} {
		value, exists := args[key]
		if !exists {
			continue
		}
		var parsed any
		var err error
		switch key {
		case "params":
			parsed, err = parseWebFuzzerParams(value)
		case "extractors":
			parsed, err = parseWebFuzzerExtractors(value)
		case "matchers":
			parsed, err = parseWebFuzzerMatchers(value)
		case "settings":
			if err := applyWebFuzzerSettings(params, value); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		params[key] = parsed
	}
	return nil
}
