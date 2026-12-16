package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/antchfx/xpath"
	"github.com/itchyny/gojq"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	regexputils "github.com/yaklang/yaklang/common/utils/regexp-utils"
)

// Keep the editor's field names and all six fields on disk, including empty arrays.
// In particular, the renderer indexes RegexpMatchGroup when editing a regex rule.
type webFuzzerExtractor struct {
	Name             string
	Type             string
	Scope            string
	Groups           []string
	RegexpMatchGroup []int64
	XPathAttribute   string
}

func webFuzzerExtractorsOption() mcp.ToolOption {
	return mcp.WithStructArray("extractors", []mcp.PropertyOption{mcp.Description(
		"Complete replacement list of this tab's extraction rules, using Yakit field names. " +
			"Omit to preserve existing rules on update. [] clears them. New tabs default to no rules. " +
			"Rules run when the tab executes. Use get_web_fuzzer_tab with includeExtractors=true before editing.")},
		mcp.WithString("Name", mcp.Required(), mcp.MinLength(1), mcp.Description("Unique nonblank variable name within this tab. Later steps reference it as {{params(name)}}.")),
		mcp.WithString("Type", mcp.Required(), mcp.Enum("regex", "json", "xpath", "kval", "nuclei-dsl"), mcp.Description("Extraction method. json uses JQ expressions, such as .token.")),
		mcp.WithString("Scope", mcp.Enum("body", "header", "raw", "request_body", "request_header", "request_raw", "request_url"), mcp.Default("body"), mcp.Description("Source to inspect. Defaults to response body. request_* scopes inspect the current request.")),
		mcp.WithStringArray("Groups", mcp.Required(), webFuzzerNonEmptyArray, mcp.Description("Nonempty expressions or keys, in evaluation order. JSON example [.token], regex example token=([^&]+).")),
		mcp.WithNumberArray("RegexpMatchGroup", func(schema map[string]any) { schema["items"] = map[string]any{"type": "integer", "minimum": 0} }, mcp.Description("Regex capture indices. Omit or [] selects the entire match (0). Use [1] for the first capture.")),
		mcp.WithString("XPathAttribute", mcp.Description("For XPath rules, the HTML attribute to extract. Omit or empty selects node text.")),
	)
}

func parseWebFuzzerExtractors(value any) ([]*webFuzzerExtractor, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("invalid extractors: %w", err)
	}
	var rules []*webFuzzerExtractor
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rules); err != nil {
		return nil, fmt.Errorf("invalid extractors: %w", err)
	}
	if rules == nil {
		return nil, fmt.Errorf("extractors must be an array; use [] to clear")
	}
	names := make(map[string]bool)
	for i, rule := range rules {
		if rule == nil {
			return nil, fmt.Errorf("extractors[%d] must be an object", i)
		}
		rule.Name = strings.TrimSpace(rule.Name)
		if rule.Name == "" || names[rule.Name] {
			return nil, fmt.Errorf("extractors[%d].Name must be nonblank and unique", i)
		}
		names[rule.Name] = true
		switch rule.Type {
		case "regex", "json", "xpath", "kval", "nuclei-dsl":
		default:
			return nil, fmt.Errorf("extractors[%d].Type is unsupported", i)
		}
		if rule.Scope == "" {
			rule.Scope = "body"
		}
		switch rule.Scope {
		case "body", "header", "raw", "request_body", "request_header", "request_raw", "request_url":
		default:
			return nil, fmt.Errorf("extractors[%d].Scope is unsupported", i)
		}
		if len(rule.Groups) == 0 {
			return nil, fmt.Errorf("extractors[%d].Groups must be nonempty", i)
		}
		for j, group := range rule.Groups {
			if strings.TrimSpace(group) == "" {
				return nil, fmt.Errorf("extractors[%d].Groups[%d] must be nonblank", i, j)
			}
			var syntaxErr error
			switch rule.Type {
			case "regex":
				if !regexputils.NewYakRegexpUtils(group).CanUse() {
					syntaxErr = fmt.Errorf("invalid regex")
				}
			case "json":
				_, syntaxErr = gojq.Parse(group)
			case "xpath":
				_, syntaxErr = xpath.Compile(group)
			}
			if syntaxErr != nil {
				return nil, fmt.Errorf("extractors[%d].Groups[%d]: %w", i, j, syntaxErr)
			}
		}
		for _, index := range rule.RegexpMatchGroup {
			if index < 0 {
				return nil, fmt.Errorf("extractors[%d].RegexpMatchGroup must contain nonnegative integers", i)
			}
		}
		if rule.RegexpMatchGroup == nil {
			rule.RegexpMatchGroup = []int64{}
		}
	}
	return rules, nil
}
