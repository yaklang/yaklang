// Package jq is the one place that compiles and runs a jq expression for the
// CLI. It wraps gojq so callers do not learn a second query language.
package jq

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/itchyny/gojq"
)

var compiled sync.Map // map[string]*gojq.Query

// Apply runs expr against input and returns every result. A syntax error keeps
// the parser's byte offset so a caller can point at the bad token.
func Apply(expr string, input any) ([]any, error) {
	query, err := compile(expr)
	if err != nil {
		return nil, err
	}
	iterator := query.Run(input)
	var result []any
	for {
		value, ok := iterator.Next()
		if !ok {
			break
		}
		if err, ok := value.(error); ok {
			return nil, fmt.Errorf("jq: %w", err)
		}
		result = append(result, value)
	}
	return result, nil
}

// ApplyJSON decodes raw, applies expr, and encodes the result. One result is
// emitted as itself; zero results become null; several become an array.
func ApplyJSON(expr string, raw []byte) ([]byte, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var input any
	if err := decoder.Decode(&input); err != nil {
		return nil, fmt.Errorf("jq: input JSON: %w", err)
	}
	values, err := Apply(expr, input)
	if err != nil {
		return nil, err
	}
	var output any
	switch len(values) {
	case 0:
		output = nil
	case 1:
		output = values[0]
	default:
		output = values
	}
	return json.Marshal(output)
}

func compile(expr string) (*gojq.Query, error) {
	if cached, ok := compiled.Load(expr); ok {
		return cached.(*gojq.Query), nil
	}
	query, err := gojq.Parse(expr)
	if err != nil {
		if positioned, ok := err.(interface{ Token() (string, int) }); ok {
			token, offset := positioned.Token()
			return nil, fmt.Errorf("jq: %v at offset %d (token %q)", err, offset, token)
		}
		return nil, fmt.Errorf("jq: %w", err)
	}
	compiled.Store(expr, query)
	return query, nil
}
