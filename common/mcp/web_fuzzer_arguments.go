package mcp

import (
	"fmt"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/yaklang/yaklang/common/utils"
)

func decodeWebFuzzerArguments(arguments map[string]any, target any) error {
	if err := validateWebFuzzerConfigurationArguments(arguments); err != nil {
		return err
	}
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		DecodeHook:  decodeHook,
		Result:      target,
		ErrorUnused: true,
	})
	if err != nil {
		return utils.Wrap(err, "BUG: new map structure decoder error")
	}
	if err := decoder.Decode(arguments); err != nil {
		return utils.Wrap(err, "invalid argument")
	}
	return nil
}

func uniqueNonEmptyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func boolArgumentDefault(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

// Optional fields are omitted, never null. In particular, null must not silently
// erase or disable a setting while [] explicitly clears a rule list.
func rejectWebFuzzerNull(value any, path string) error {
	if value == nil {
		return fmt.Errorf("%s must not be null; omit optional fields", path)
	}
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if err := rejectWebFuzzerNull(item, path+"."+key); err != nil {
				return err
			}
		}
	case []any:
		for i, item := range v {
			if err := rejectWebFuzzerNull(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateWebFuzzerConfigurationArguments(arguments map[string]any) error {
	for _, key := range []string{"params", "extractors", "matchers", "settings"} {
		if value, exists := arguments[key]; exists {
			if err := rejectWebFuzzerNull(value, key); err != nil {
				return err
			}
		}
	}
	for _, key := range []string{"tabs", "initialTabs"} {
		if rows, ok := arguments[key].([]any); ok {
			for _, row := range rows {
				if fields, ok := row.(map[string]any); ok {
					if err := validateWebFuzzerConfigurationArguments(fields); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
