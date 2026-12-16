package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/google/uuid"
)

// Only display metadata crosses the MCP boundary. Retain the editor's original
// fields when changing a label, including fields a newer Yakit may have added.
type sequenceFields map[string]json.RawMessage

type savedSequence struct {
	groupID string
	fields  sequenceFields
	steps   []sequenceFields
}

func sequenceString(fields sequenceFields, key string) string {
	var value string
	_ = json.Unmarshal(fields[key], &value)
	return value
}

func savedSequences(raw string) ([]savedSequence, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var rows []sequenceFields
	if err := json.Unmarshal([]byte(raw), &rows); err != nil || rows == nil {
		return nil, fmt.Errorf("invalid Web Fuzzer sequence cache")
	}
	sequences := make([]savedSequence, len(rows))
	seen := make(map[string]bool)
	for i, row := range rows {
		id := sequenceString(row, "groupId")
		if id == "" || seen[id] {
			return nil, fmt.Errorf("missing or duplicate sequence groupId at index %d", i)
		}
		seen[id] = true
		var steps []sequenceFields
		if err := json.Unmarshal(row["cacheData"], &steps); err != nil || steps == nil {
			return nil, fmt.Errorf("invalid sequence steps in group %q", id)
		}
		sequences[i] = savedSequence{groupID: id, fields: row, steps: steps}
	}
	return sequences, nil
}

func (seq *savedSequence) index(stepID string) (int, error) {
	if strings.TrimSpace(stepID) == "" {
		return -1, fmt.Errorf("stepId is required")
	}
	index := -1
	for i, step := range seq.steps {
		if sequenceString(step, "id") != stepID {
			continue
		}
		if index >= 0 {
			return -1, fmt.Errorf("ambiguous sequence stepId %q", stepID)
		}
		index = i
	}
	if index < 0 {
		return -1, fmt.Errorf("sequence stepId %q not found", stepID)
	}
	return index, nil
}

func sequenceLabel(label string) (json.RawMessage, error) {
	label = strings.TrimSpace(label)
	if label == "" || len(utf16.Encode([]rune(label))) > 20 || strings.ContainsAny(label, "\r\n") {
		return nil, fmt.Errorf("name must be a single line of 1 to 20 UTF-16 code units")
	}
	return json.Marshal(label)
}

func (seq *savedSequence) rename(stepID, label string) error {
	i, err := seq.index(stepID)
	if err != nil {
		return err
	}
	name, err := sequenceLabel(label)
	if err != nil {
		return err
	}
	seq.steps[i]["name"] = name
	return nil
}

func (seq *savedSequence) insertionIndex(beforeID string) (int, error) {
	if beforeID == "" {
		return len(seq.steps), nil
	}
	return seq.index(beforeID)
}

// A named, unbound row survives reload. Yakit's automatic empty row does not.
// Never accept raw configuration, references or client-supplied IDs for a draft.
func (seq *savedSequence) addDraft(label, beforeID string) (string, error) {
	name, err := sequenceLabel(label)
	if err != nil {
		return "", err
	}
	at, err := seq.insertionIndex(beforeID)
	if err != nil {
		return "", err
	}
	id := uuid.NewString()
	rawID, _ := json.Marshal(id)
	group, _ := json.Marshal(seq.groupID)
	seq.steps = slices.Insert(seq.steps, at, sequenceFields{
		"id": rawID, "name": name, "pageGroupId": group,
		"pageId": json.RawMessage("\"\""), "pageName": json.RawMessage("\"\""),
		"draft":          json.RawMessage("true"),
		"inheritCookies": json.RawMessage("false"), "inheritVariables": json.RawMessage("false"),
	})
	return id, nil
}

func isSequenceDraft(step sequenceFields) bool {
	return string(step["draft"]) == "true" && string(step["pageId"]) == "\"\""
}

func (seq *savedSequence) moveDraft(stepID, beforeID string) error {
	from, err := seq.index(stepID)
	if err != nil {
		return err
	}
	if !isSequenceDraft(seq.steps[from]) {
		return fmt.Errorf("only unbound drafts can be moved")
	}
	to, err := seq.insertionIndex(beforeID)
	if err != nil {
		return err
	}
	if from == to || from+1 == to {
		return nil
	}
	step := seq.steps[from]
	if from < to {
		to--
	}
	seq.steps = slices.Delete(seq.steps, from, from+1)
	seq.steps = slices.Insert(seq.steps, to, step)
	return nil
}

// Serialize only the edited group's steps. Preserve unknown fields in both the
// group and its steps and leave the tab cache and all other groups untouched.
func marshalSequenceEdit(sequences []savedSequence, edited int) ([]byte, error) {
	rows := make([]sequenceFields, 0, len(sequences))
	for i, seq := range sequences {
		if i == edited {
			if len(seq.steps) == 0 {
				continue
			}
			data, err := json.Marshal(seq.steps)
			if err != nil {
				return nil, err
			}
			seq.fields["cacheData"] = data
		}
		rows = append(rows, seq.fields)
	}
	return json.Marshal(rows)
}
