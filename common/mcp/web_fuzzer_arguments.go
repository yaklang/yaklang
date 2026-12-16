package mcp

import (
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/yaklang/yaklang/common/utils"
)

func decodeWebFuzzerArguments(arguments map[string]any, target any) error {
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
