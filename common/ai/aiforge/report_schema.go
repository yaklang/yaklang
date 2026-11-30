package aiforge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/coordinator"
)

const reportSchemaMarker = "<!-- yaklang-report-schema:v1"
const reportSchemaMarkerEnd = "-->"

// Add this HTML comment to a Forge's result_prompt to opt into structural
// validation, for example:
//
//	<!-- yaklang-report-schema:v1
//	{"version":1,"heading_level":2,"required_headings":["一、概览","二、结论"],"required_tables":[{"under_heading":"二、结论","columns":["对象","建议"]}]}
//	-->
//
// The marker is removed before the result prompt reaches the model.
// reportSchema is a small, declarative Markdown structure check. Keeping it in
// result_prompt avoids adding another persisted Forge/DAO field for each agent.
type reportSchema struct {
	Version             int                 `json:"version"`
	HeadingLevel        int                 `json:"heading_level,omitempty"`
	RequiredHeadings    []string            `json:"required_headings,omitempty"`
	RequiredTables      []reportSchemaTable `json:"required_tables,omitempty"`
	ForbidExtraSections bool                `json:"forbid_extra_sections,omitempty"`
}

type reportSchemaTable struct {
	UnderHeading string   `json:"under_heading"`
	Columns      []string `json:"columns"`
}

func parseReportSchemaPrompt(prompt string) (string, coordinator.ReportValidator, error) {
	start := strings.Index(prompt, reportSchemaMarker)
	if start < 0 {
		return prompt, nil, nil
	}
	if strings.Index(prompt[start+len(reportSchemaMarker):], reportSchemaMarker) >= 0 {
		return "", nil, fmt.Errorf("multiple report schema markers")
	}
	relativeEnd := strings.Index(prompt[start+len(reportSchemaMarker):], reportSchemaMarkerEnd)
	if relativeEnd < 0 {
		return "", nil, fmt.Errorf("report schema marker is not closed")
	}
	dataStart := start + len(reportSchemaMarker)
	dataEnd := dataStart + relativeEnd
	var schema reportSchema
	decoder := json.NewDecoder(bytes.NewBufferString(strings.TrimSpace(prompt[dataStart:dataEnd])))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&schema); err != nil {
		return "", nil, fmt.Errorf("decode report schema: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return "", nil, fmt.Errorf("report schema contains trailing JSON data")
		}
		return "", nil, fmt.Errorf("decode report schema trailing data: %w", err)
	}
	if err := schema.validateDefinition(); err != nil {
		return "", nil, err
	}
	cleanPrompt := strings.TrimSpace(prompt[:start] + prompt[dataEnd+len(reportSchemaMarkerEnd):])
	if cleanPrompt == "" {
		return "", nil, fmt.Errorf("report schema marker requires a nonempty result prompt")
	}
	return cleanPrompt, schema.validate, nil
}

func (s reportSchema) validateDefinition() error {
	if s.Version != 1 {
		return fmt.Errorf("unsupported report schema version %d", s.Version)
	}
	if len(s.RequiredHeadings) == 0 && len(s.RequiredTables) == 0 {
		return fmt.Errorf("report schema must define required headings or tables")
	}
	if s.HeadingLevel < 0 || s.HeadingLevel > 6 {
		return fmt.Errorf("report schema heading_level must be between 1 and 6")
	}
	knownHeadings := make(map[string]struct{}, len(s.RequiredHeadings))
	for _, heading := range s.RequiredHeadings {
		heading = strings.TrimSpace(heading)
		if heading == "" {
			return fmt.Errorf("report schema contains an empty heading")
		}
		if _, exists := knownHeadings[heading]; exists {
			return fmt.Errorf("report schema repeats heading %q", heading)
		}
		knownHeadings[heading] = struct{}{}
	}
	for _, table := range s.RequiredTables {
		if _, exists := knownHeadings[strings.TrimSpace(table.UnderHeading)]; !exists {
			return fmt.Errorf("report table section %q must also be listed in required_headings", table.UnderHeading)
		}
		if len(table.Columns) == 0 {
			return fmt.Errorf("report table under %q has no required columns", table.UnderHeading)
		}
		seen := make(map[string]struct{}, len(table.Columns))
		for _, column := range table.Columns {
			normalized := normalizeReportCell(column)
			if normalized == "" {
				return fmt.Errorf("report table under %q contains an empty column", table.UnderHeading)
			}
			if _, exists := seen[normalized]; exists {
				return fmt.Errorf("report table under %q repeats column %q", table.UnderHeading, column)
			}
			seen[normalized] = struct{}{}
		}
	}
	return nil
}

type reportHeading struct {
	text  string
	level int
	line  int
}

func (s reportSchema) validate(document string) error {
	lines := strings.Split(strings.ReplaceAll(document, "\r\n", "\n"), "\n")
	var headings []reportHeading
	inFence := false
	var fenceChar byte
	fenceLen := 0
	for i, line := range lines {
		if ch, length, ok := parseFenceDelimiter(line); ok {
			if !inFence {
				inFence = true
				fenceChar = ch
				fenceLen = length
			} else if ch == fenceChar && length >= fenceLen && isClosingFenceLine(line, ch, length) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
			continue
		}
		if inFence {
			continue
		}
		if text, level, ok := parseReportHeading(line); ok {
			headings = append(headings, reportHeading{text: text, level: level, line: i})
		}
	}

	var errs []string
	positions := make(map[string]int, len(s.RequiredHeadings))
	headingLevels := make(map[string]int, len(s.RequiredHeadings))
	for index, heading := range headings {
		for _, required := range s.RequiredHeadings {
			if heading.text != required {
				continue
			}
			if _, exists := positions[required]; exists {
				errs = append(errs, fmt.Sprintf("报告模板校验失败：章节 %q 重复", required))
				continue
			}
			positions[required] = index
			headingLevels[required] = heading.level
			if s.HeadingLevel > 0 && heading.level != s.HeadingLevel {
				errs = append(errs, fmt.Sprintf("报告模板校验失败：章节 %q 必须使用 %d 级 Markdown 标题", required, s.HeadingLevel))
			}
		}
	}
	lastPosition := -1
	for _, required := range s.RequiredHeadings {
		position, exists := positions[required]
		if !exists {
			errs = append(errs, fmt.Sprintf("报告模板校验失败：缺少章节 %q", required))
			continue
		}
		if position <= lastPosition {
			errs = append(errs, fmt.Sprintf("报告模板校验失败：章节 %q 顺序错误", required))
		}
		lastPosition = position
	}
	if s.ForbidExtraSections {
		sectionHeadingLevel := s.HeadingLevel
		if sectionHeadingLevel == 0 {
			for _, level := range headingLevels {
				if sectionHeadingLevel == 0 || level < sectionHeadingLevel {
					sectionHeadingLevel = level
				}
			}
		}
		firstRequiredIndex := len(headings)
		for _, pos := range positions {
			if pos < firstRequiredIndex {
				firstRequiredIndex = pos
			}
		}
		docTitleSeen := false
		for index, heading := range headings {
			if heading.level <= sectionHeadingLevel {
				if _, required := positions[heading.text]; required {
					continue
				}
				// Allow a single top-level "# Title" before the first required section when sections are level >= 2.
				if sectionHeadingLevel > 1 && heading.level == 1 && index < firstRequiredIndex && !docTitleSeen {
					docTitleSeen = true
					continue
				}
				errs = append(errs, fmt.Sprintf("报告模板校验失败：出现未定义章节 %q", heading.text))
			}
		}
	}
	for _, requiredTable := range s.RequiredTables {
		sectionIndex, exists := positions[requiredTable.UnderHeading]
		if !exists {
			continue
		}
		section := headings[sectionIndex]
		endLine := len(lines)
		for _, next := range headings[sectionIndex+1:] {
			if next.level <= section.level {
				endLine = next.line
				break
			}
		}
		if !hasReportTable(lines[section.line+1:endLine], requiredTable.Columns) {
			errs = append(errs, fmt.Sprintf("报告模板校验失败：章节 %q 缺少指定表头或 Markdown 分隔行", requiredTable.UnderHeading))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "；"))
	}
	return nil
}

func parseFenceDelimiter(line string) (byte, int, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	count := 0
	for count < len(trimmed) && trimmed[count] == ch {
		count++
	}
	if count < 3 {
		return 0, 0, false
	}
	// Backtick info strings cannot contain backticks per CommonMark.
	if ch == '`' && strings.ContainsRune(trimmed[count:], '`') {
		return 0, 0, false
	}
	return ch, count, true
}

func isClosingFenceLine(line string, ch byte, minLen int) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < minLen {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func parseReportHeading(line string) (string, int, bool) {
	line = strings.TrimSpace(line)
	level := 0
	for level < len(line) && line[level] == '#' && level < 6 {
		level++
	}
	if level == 0 || level == len(line) || line[level] != ' ' && line[level] != '\t' {
		return "", 0, false
	}
	text := strings.TrimSpace(line[level:])
	text = strings.TrimSpace(strings.TrimRight(text, "#"))
	return text, level, text != ""
}

func hasReportTable(lines []string, requiredColumns []string) bool {
	inFence := false
	var fenceChar byte
	fenceLen := 0
	for i := 0; i+1 < len(lines); i++ {
		if ch, length, ok := parseFenceDelimiter(lines[i]); ok {
			if !inFence {
				inFence = true
				fenceChar = ch
				fenceLen = length
			} else if ch == fenceChar && length >= fenceLen && isClosingFenceLine(lines[i], ch, length) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
			continue
		}
		if inFence {
			continue
		}
		header, ok := parseReportTableRow(lines[i])
		if !ok || len(header) != len(requiredColumns) {
			continue
		}
		matches := true
		for column := range requiredColumns {
			if normalizeReportCell(header[column]) != normalizeReportCell(requiredColumns[column]) {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		separator, ok := parseReportTableRow(lines[i+1])
		if !ok || len(separator) != len(requiredColumns) {
			continue
		}
		for _, cell := range separator {
			if !isReportTableSeparator(cell) {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}

func parseReportTableRow(line string) ([]string, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") {
		return nil, false
	}
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	cells := strings.Split(line, "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells, len(cells) > 0
}

func normalizeReportCell(cell string) string {
	cell = strings.ReplaceAll(cell, "`", "")
	cell = strings.NewReplacer(" ", "", "\t", "", "　", "").Replace(strings.TrimSpace(cell))
	return strings.ToLower(cell)
}

func isReportTableSeparator(cell string) bool {
	cell = strings.TrimSpace(cell)
	cell = strings.TrimPrefix(cell, ":")
	cell = strings.TrimSuffix(cell, ":")
	if len(cell) < 3 {
		return false
	}
	for _, char := range cell {
		if char != '-' {
			return false
		}
	}
	return true
}
