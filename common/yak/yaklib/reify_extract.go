package yaklib

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify"
)

// ReifyExports exposes the binary data extractor to yak scripts as reify.*.
// The numeric constants are the same values the CLI and MCP schema use, and
// ExtractKindByName is the single name table.
var ReifyExports = map[string]interface{}{
	"ExtractKindStringC":     int(reify.ExtractKindStringC),
	"ExtractKindStringFixed": int(reify.ExtractKindStringFixed),
	"ExtractKindBytes":       int(reify.ExtractKindBytes),
	"ExtractKindU8":          int(reify.ExtractKindU8),
	"ExtractKindU16":         int(reify.ExtractKindU16),
	"ExtractKindU32":         int(reify.ExtractKindU32),
	"ExtractKindU64":         int(reify.ExtractKindU64),
	"ExtractKindI8":          int(reify.ExtractKindI8),
	"ExtractKindI16":         int(reify.ExtractKindI16),
	"ExtractKindI32":         int(reify.ExtractKindI32),
	"ExtractKindI64":         int(reify.ExtractKindI64),
	"ExtractKindF32":         int(reify.ExtractKindF32),
	"ExtractKindF64":         int(reify.ExtractKindF64),
	"ExtractKindPtr":         int(reify.ExtractKindPtr),
	"ExtractKindCStrPtr":     int(reify.ExtractKindCStrPtr),

	"ExtractKindByName": reifyExtractKindByName(),

	"ParseExtractKind": func(name string) (int, error) {
		kind, err := reify.ParseExtractKind(name)
		if err != nil {
			return 0, err
		}
		return int(kind), nil
	},

	"Extract": yakReifyExtract,
}

// reifyExtractKindByName returns a plain map[string]int. The yak VM converts
// interface{} values by reflection, so a map with a custom key type is not
// exported directly.
func reifyExtractKindByName() map[string]int {
	result := make(map[string]int, len(reify.ExtractKindByName))
	for name, kind := range reify.ExtractKindByName {
		result[name] = int(kind)
	}
	return result
}

// yakReifyExtract reads one typed value. options accepts size, max_bytes,
// file_offset and endian; address and kind accept a number or a name.
func yakReifyExtract(path string, address interface{}, kind interface{}, options ...map[string]interface{}) map[string]interface{} {
	offset, err := yakUint64(address)
	if err != nil {
		panic(fmt.Errorf("reify.Extract: address: %w", err))
	}
	extractKind, err := yakExtractKind(kind)
	if err != nil {
		panic(err)
	}
	request := reify.ExtractRequest{Address: offset, Kind: extractKind}
	if len(options) > 0 {
		for key, value := range options[0] {
			switch key {
			case "size":
				request.Size, err = yakUint64(value)
			case "max_bytes":
				request.MaxBytes, err = yakUint64(value)
			case "file_offset":
				request.FileOffset, err = yakBool(value)
			case "endian":
				request.Endian, err = reify.ParseExtractEndian(fmt.Sprint(value))
			}
			if err != nil {
				panic(fmt.Errorf("reify.Extract: option %s: %w", key, err))
			}
		}
	}
	extracted, err := reify.Extract(context.Background(), path, request)
	if err != nil {
		panic(err)
	}
	raw, err := json.Marshal(extracted)
	if err != nil {
		panic(err)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(raw, &result); err != nil {
		panic(err)
	}
	return result
}

func yakExtractKind(value interface{}) (reify.ExtractKind, error) {
	switch item := value.(type) {
	case string:
		return reify.ParseExtractKind(item)
	default:
		number, err := yakUint64(item)
		if err != nil {
			return 0, fmt.Errorf("reify.Extract: kind: %w", err)
		}
		kind := reify.ExtractKind(number)
		if !kind.Valid() {
			return 0, fmt.Errorf("reify.Extract: unknown kind %d", number)
		}
		return kind, nil
	}
}

func yakUint64(value interface{}) (uint64, error) {
	if value == nil {
		return 0, fmt.Errorf("nil value")
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return rv.Uint(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number := rv.Int()
		if number < 0 {
			return 0, fmt.Errorf("negative value %d", number)
		}
		return uint64(number), nil
	case reflect.Float32, reflect.Float64:
		number := rv.Float()
		if number < 0 {
			return 0, fmt.Errorf("negative value %v", number)
		}
		return uint64(number), nil
	case reflect.String:
		text := strings.TrimSpace(rv.String())
		var parsed uint64
		if _, err := fmt.Sscanf(text, "%v", &parsed); err != nil {
			return 0, fmt.Errorf("not a number: %q", text)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("unsupported numeric type %T", value)
	}
}

func yakBool(value interface{}) (bool, error) {
	switch item := value.(type) {
	case bool:
		return item, nil
	case int:
		return item != 0, nil
	case int64:
		return item != 0, nil
	case float64:
		return item != 0, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(item)) {
		case "true", "1", "yes":
			return true, nil
		case "false", "0", "no", "":
			return false, nil
		}
	}
	return false, fmt.Errorf("not a boolean: %v", value)
}
