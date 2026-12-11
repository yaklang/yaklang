package structrecover

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Namer assigns names to recovered layouts. The deterministic heuristic is the
// default; an LLM-backed namer returns the same shapes with semantic names.
type Namer interface {
	Name(ctx context.Context, structs []*Struct) error
}

// HeuristicNamer names structures and fields after their offsets. It is the
// default and never fails: the names are stable and valid C identifiers.
type HeuristicNamer struct{}

// Name implements Namer.
func (HeuristicNamer) Name(_ context.Context, structs []*Struct) error {
	used := make(map[string]bool, len(structs))
	for _, candidate := range structs {
		if candidate.Name == "" {
			base := fmt.Sprintf("recovered_0x%x", candidate.Size)
			name := base
			for suffix := 2; used[name]; suffix++ {
				name = fmt.Sprintf("%s_%d", base, suffix)
			}
			used[name] = true
			candidate.Name = name
		} else {
			used[candidate.Name] = true
		}
		nameHeuristicFields(candidate)
	}
	return nil
}

func nameHeuristicFields(candidate *Struct) {
	if candidate == nil {
		return
	}
	for fieldIndex := range candidate.Fields {
		field := &candidate.Fields[fieldIndex]
		if field.Name == "" {
			field.Name = fmt.Sprintf("field_0x%x_%s", field.Offset, heuristicFieldSuffix(field))
		}
		nameHeuristicFields(field.Nested)
	}
	for fieldIndex := range candidate.UnionMembers {
		field := &candidate.UnionMembers[fieldIndex]
		if field.Name == "" {
			field.Name = fmt.Sprintf("field_0x%x_%s", field.Offset, heuristicFieldSuffix(field))
		}
		nameHeuristicFields(field.Nested)
	}
}

// heuristicFieldSuffix encodes the storage class in a generated field name.
// It uses the same vocabulary as the pseudo-C renderer: u32, i64, ptr,
// char_ptr, arr, sub, f32 or v.
func heuristicFieldSuffix(field *Field) string {
	if field == nil {
		return "v"
	}
	bits := field.Size * 8
	switch field.Kind {
	case KindPointer:
		if field.CharPointer {
			return "char_ptr"
		}
		return "ptr"
	case KindArray:
		if field.Char {
			return "char"
		}
		return "arr"
	case KindStruct:
		return "sub"
	case KindFloat:
		if bits > 0 {
			return fmt.Sprintf("f%d", bits)
		}
		return "float"
	case KindUInt:
		return fmt.Sprintf("u%d", bits)
	case KindInt:
		return fmt.Sprintf("i%d", bits)
	default:
		return "v"
	}
}

// ChatFunc sends a prompt and returns the model answer.
type ChatFunc func(ctx context.Context, prompt string) (string, error)

// LLMNamer asks a model to name structures and fields from the recovered
// layout. The model only selects names; the layout and field boundaries stay
// exactly as recovered.
type LLMNamer struct {
	Chat ChatFunc
}

// NewLLMNamer builds a namer that uses chat.
func NewLLMNamer(chat ChatFunc) *LLMNamer { return &LLMNamer{Chat: chat} }

type llmAnswer struct {
	Structs []struct {
		Index  int    `json:"index"`
		Name   string `json:"name"`
		Fields []struct {
			Offset int64  `json:"offset"`
			Name   string `json:"name"`
		} `json:"fields"`
	} `json:"structs"`
}

// Name implements Namer.
func (namer *LLMNamer) Name(ctx context.Context, structs []*Struct) error {
	if namer == nil || namer.Chat == nil {
		return fmt.Errorf("structrecover: nil LLM chat function")
	}
	answer, err := namer.Chat(ctx, BuildPrompt(structs))
	if err != nil {
		return err
	}
	var parsed llmAnswer
	if err := json.Unmarshal([]byte(extractJSON(answer)), &parsed); err != nil {
		return fmt.Errorf("structrecover: parse LLM answer: %w", err)
	}
	for _, entry := range parsed.Structs {
		if entry.Index < 0 || entry.Index >= len(structs) {
			continue
		}
		candidate := structs[entry.Index]
		if name := sanitizeName(entry.Name); name != "" {
			candidate.Name = name
		}
		for _, named := range entry.Fields {
			for index := range candidate.Fields {
				field := &candidate.Fields[index]
				if field.Offset != named.Offset {
					continue
				}
				if name := sanitizeName(named.Name); name != "" {
					field.Name = name
				}
			}
		}
	}
	return nil
}

// BuildPrompt renders the candidates as the compact JSON an LLM needs.
func BuildPrompt(structs []*Struct) string {
	type fieldView struct {
		Offset int64  `json:"offset"`
		Size   int64  `json:"size"`
		Kind   string `json:"kind"`
		Stride int64  `json:"stride,omitempty"`
		Count  int64  `json:"count,omitempty"`
		Read   bool   `json:"read,omitempty"`
		Write  bool   `json:"write,omitempty"`
	}
	type structView struct {
		Index   int         `json:"index"`
		Size    int64       `json:"size"`
		Members int         `json:"members"`
		Fields  []fieldView `json:"fields"`
	}
	view := make([]structView, 0, len(structs))
	for index, candidate := range structs {
		fields := make([]fieldView, 0, len(candidate.Fields))
		for _, field := range candidate.Fields {
			fields = append(fields, fieldView{
				Offset: field.Offset, Size: field.Size, Kind: field.Kind.String(),
				Stride: field.Stride, Count: field.Count, Read: field.Read, Write: field.Write,
			})
		}
		view = append(view, structView{Index: index, Size: candidate.Size, Members: len(candidate.Members), Fields: fields})
	}
	raw, _ := json.MarshalIndent(view, "", "  ")
	return "You name recovered C structures from binary access facts.\n" +
		"Keep every offset and size unchanged. Suggest one name per structure and one field name per offset.\n" +
		"Answer with JSON only: {\"structs\":[{\"index\":0,\"name\":\"...\",\"fields\":[{\"offset\":0,\"name\":\"...\"}]}]}\n" +
		"Layouts:\n" + string(raw)
}

var jsonBlock = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)```")

func extractJSON(answer string) string {
	if match := jsonBlock.FindStringSubmatch(answer); len(match) == 2 {
		return strings.TrimSpace(match[1])
	}
	start := strings.Index(answer, "{")
	end := strings.LastIndex(answer, "}")
	if start >= 0 && end > start {
		return answer[start : end+1]
	}
	return strings.TrimSpace(answer)
}

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func sanitizeName(name string) string {
	name = strings.TrimSpace(name)
	if identifier.MatchString(name) {
		return name
	}
	return ""
}
