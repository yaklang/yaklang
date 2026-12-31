package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

var branchOperand = regexp.MustCompile(`(?i)^(call|jmp|j[a-z]{1,3})\s+([^,\s;]+)`)

// fillInstructions turns the rendered assembly text into the structured
// instructions[] array. The text renderer stays the source of truth for
// formatting; this parser only splits its fixed address/bytes/text columns.
func fillInstructions(report *schema.Report, artifact *core.Artifact, text, annotate string, annotateOnly bool) {
	fillInstructionsWithBoundaries(report, artifact, text, annotate, annotateOnly, nil)
}

// fillInstructionsWithBoundaries avoids re-running boundary discovery when the
// caller already has the discovered boundary table.
func fillInstructionsWithBoundaries(report *schema.Report, artifact *core.Artifact, text, annotate string, annotateOnly bool, boundaries []core.FunctionBoundary) {
	fillInstructionsWithContext(context.Background(), report, artifact, text, annotate, annotateOnly, boundaries)
}

func fillInstructionsWithContext(ctx context.Context, report *schema.Report, artifact *core.Artifact, text, annotate string, annotateOnly bool, boundaries []core.FunctionBoundary) {
	if report == nil || text == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	saved := len(report.Instructions)
	fillInstructionsCore(ctx, report, artifact, text, annotate, annotateOnly)
	if ctx.Err() != nil {
		return
	}
	if len(report.Instructions) > saved {
		fillInstructionFunctionsWithContext(ctx, report, artifact, boundaries)
	}
}

func fillInstructionsCore(ctx context.Context, report *schema.Report, artifact *core.Artifact, text, annotate string, annotateOnly bool) {
	selected := make(map[string]bool)
	for _, item := range strings.Split(annotate, ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item != "" {
			selected[item] = true
		}
	}
	if len(selected) == 0 {
		selected["calls"] = true
	}
	names := instructionNames(report)
	symbols := make(map[uint64]coreSymbol)
	relocsByAddr := make(map[uint64]core.Relocation)
	if artifact != nil && artifact.Image != nil {
		symbols = make(map[uint64]coreSymbol, len(artifact.Image.Symbols))
		for _, item := range artifact.Image.Symbols {
			if item.Address != 0 && item.Name != "" {
				if _, exists := symbols[item.Address]; !exists {
					symbols[item.Address] = coreSymbol{Address: item.Address, Name: item.Name, Imported: item.Imported}
				}
			}
		}
		relocsByAddr = make(map[uint64]core.Relocation, len(artifact.Image.Relocations))
		for _, relocation := range artifact.Image.Relocations {
			if relocation.Address != 0 {
				if _, exists := relocsByAddr[relocation.Address]; !exists {
					relocsByAddr[relocation.Address] = relocation
				}
			}
		}
	}
	for lineIdx, line := range strings.Split(text, "\n") {
		if lineIdx&255 == 0 && ctx.Err() != nil {
			return
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.HasPrefix(strings.ToLower(fields[0]), "0x") {
			continue
		}
		address, err := strconv.ParseUint(fields[0][2:], 16, 64)
		if err != nil {
			continue
		}
		index := 1
		bytes := make([]string, 0, 8)
		for index < len(fields) && len(fields[index]) == 2 && isHex(fields[index]) {
			bytes = append(bytes, fields[index])
			index++
		}
		if len(bytes) == 0 {
			continue
		}
		insnText := strings.TrimSpace(strings.Join(fields[index:], " "))
		instruction := schema.Instruction{Address: address, Bytes: strings.Join(bytes, " "), Text: insnText}
		if artifact != nil && artifact.Image != nil {
			if section, ok := artifact.Image.SectionAt(address); ok && address >= section.VirtualAddress {
				instruction.FileOffset = section.FileOffset + (address - section.VirtualAddress)
			}
		}
		if target, ok := ripTargetAddress(instruction, insnText); ok {
			instruction.TargetAddress = target
			instruction.TargetKind = "data"
			if item, found := symbols[target]; found {
				instruction.Target = item.Name
				instruction.TargetKind = "symbol"
			}
			if selected["strings"] && artifact != nil {
				if value, ok := artifact.StringAt(target, 80); ok && value != "" {
					instruction.String = value
					instruction.Annotations = append(instruction.Annotations, "string:"+strconv.Quote(value))
				}
			}
		}
		if match := branchOperand.FindStringSubmatch(insnText); match != nil {
			operand := strings.Trim(match[2], "[]()")
			instruction.TargetKind = strings.ToLower(match[1])
			switch {
			case strings.HasPrefix(operand, "0x") && !strings.Contains(insnText, "ptr ["):
				if target, err := strconv.ParseUint(operand[2:], 16, 64); err == nil {
					instruction.TargetAddress = target
					instruction.Target = operand
					if name := names[target]; name != "" {
						instruction.Target = name
					}
					if instruction.Target != "" && strings.HasPrefix(strings.ToLower(match[1]), "call") {
						instruction.Call = instruction.Target
						if selected["calls"] {
							instruction.Annotations = append(instruction.Annotations, "call:"+instruction.Target)
						}
					}
					if selected["strings"] && artifact != nil {
						if value, ok := artifact.StringAt(target, 80); ok && value != "" {
							instruction.String = value
							instruction.Annotations = append(instruction.Annotations, "string:"+strconv.Quote(value))
						}
					}
				}
			case strings.Contains(insnText, "[rip+") || strings.Contains(insnText, "[rip-"):
				if name, target, ok := indirectImportIndexed(relocsByAddr, symbols, instruction, insnText); ok {
					instruction.Target = name
					instruction.TargetAddress = target
					instruction.TargetKind = "import"
					if selected["imports"] {
						instruction.Annotations = append(instruction.Annotations, "relocation:"+name)
					}
				}
			case operand != "" && !strings.Contains(insnText, "ptr [") && !strings.ContainsAny(operand, "[]+*"):
				instruction.Target = operand
			}
		}
		if annotateOnly && len(instruction.Annotations) == 0 {
			continue
		}
		report.Instructions = append(report.Instructions, instruction)
	}
}

// fillAnnotationOnly replaces assembly text with one annotation row per hit.
// The instructions still carry address and function so a caller can join them
// back to disassembly, but no unannotated instruction is emitted.
func fillAnnotationOnly(report *schema.Report) {
	if report == nil {
		return
	}
	rows := make([]schema.Instruction, 0, len(report.Instructions))
	lines := make([]string, 0, len(report.Instructions))
	for _, instruction := range report.Instructions {
		if len(instruction.Annotations) == 0 {
			continue
		}
		parts := make([]string, 0, len(instruction.Annotations)+2)
		parts = append(parts, fmt.Sprintf("0x%x", instruction.Address))
		if instruction.FunctionName != "" {
			parts = append(parts, instruction.FunctionName)
		}
		parts = append(parts, instruction.Annotations...)
		lines = append(lines, strings.Join(parts, "\t"))
		instruction.Text = ""
		instruction.Bytes = ""
		rows = append(rows, instruction)
	}
	report.Instructions = rows
	report.Disassembly = strings.Join(lines, "\n")
}

func fillInstructionFunctions(report *schema.Report, artifact *core.Artifact) {
	fillInstructionFunctionsWithContext(context.Background(), report, artifact, nil)
}

func fillInstructionFunctionsWithContext(ctx context.Context, report *schema.Report, artifact *core.Artifact, provided []core.FunctionBoundary) {
	if report == nil || artifact == nil || len(report.Instructions) == 0 {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var boundaries []core.FunctionBoundary
	if len(provided) > 0 {
		boundaries = append([]core.FunctionBoundary(nil), provided...)
	} else {
		discovered, _, err := discoverBoundaries(ctx, artifact)
		if err != nil || len(discovered) == 0 {
			return
		}
		boundaries = discovered
	}
	if ctx.Err() != nil {
		return
	}
	sort.Slice(boundaries, func(i, j int) bool { return boundaries[i].Address < boundaries[j].Address })
	for index := range report.Instructions {
		if index&1023 == 0 && ctx.Err() != nil {
			return
		}
		instruction := &report.Instructions[index]
		pos := sort.Search(len(boundaries), func(i int) bool { return boundaries[i].Address > instruction.Address })
		for candidate := pos - 1; candidate >= 0; candidate-- {
			boundary := boundaries[candidate]
			if boundary.Size == 0 || instruction.Address >= boundary.Address+boundary.Size {
				break
			}
			name := boundary.Name
			if name == "" {
				name = fmt.Sprintf("sub_0x%x", boundary.Address)
			}
			instruction.Function = boundary.Address
			instruction.FunctionName = name
			break
		}
	}
}

func ripTargetAddress(instruction schema.Instruction, text string) (uint64, bool) {
	index := strings.Index(text, "[rip")
	if index < 0 {
		return 0, false
	}
	rest := text[index+len("[rip"):]
	end := strings.IndexAny(rest, "]")
	if end < 0 {
		return 0, false
	}
	disp, err := parseRIPDisplacement(strings.TrimSpace(rest[:end]))
	if err != nil {
		return 0, false
	}
	length := uint64(len(strings.ReplaceAll(instruction.Bytes, " ", "")) / 2)
	return uint64(int64(instruction.Address+length) + disp), true
}

func indirectImportIndexed(relocsByAddr map[uint64]core.Relocation, symbols map[uint64]coreSymbol, instruction schema.Instruction, text string) (string, uint64, bool) {
	if len(relocsByAddr) == 0 {
		return "", 0, false
	}
	slot, ok := ripTargetAddress(instruction, text)
	if !ok {
		return "", 0, false
	}
	relocation, found := relocsByAddr[slot]
	if !found {
		return "", 0, false
	}
	name := relocation.Symbol
	if name == "" && relocation.Value != 0 {
		if item, symFound := symbols[relocation.Value]; symFound {
			name = item.Name
		}
	}
	if name != "" {
		return name, relocation.Value, true
	}
	return "", 0, false
}

func indirectImport(artifact *core.Artifact, instruction schema.Instruction, text string) (string, uint64, bool) {
	if artifact == nil || artifact.Image == nil {
		return "", 0, false
	}
	slot, ok := ripTargetAddress(instruction, text)
	if !ok {
		return "", 0, false
	}
	for _, relocation := range artifact.Image.Relocations {
		if relocation.Address != slot {
			continue
		}
		name := relocation.Symbol
		if name == "" && relocation.Value != 0 {
			for _, item := range artifact.Image.Symbols {
				if item.Address == relocation.Value {
					name = item.Name
					break
				}
			}
		}
		if name != "" {
			return name, relocation.Value, true
		}
	}
	return "", 0, false
}

func instructionNames(report *schema.Report) map[uint64]string {
	names := make(map[uint64]string, len(report.CallTargets)+len(report.Functions)+len(report.Symbols))
	for raw, name := range report.CallTargets {
		if value, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(raw), "0x"), 16, 64); err == nil && name != "" {
			names[value] = name
		}
	}
	for _, function := range report.Functions {
		if function.Address != 0 {
			name := function.Name
			if name == "" {
				name = "sub_0x" + strconv.FormatUint(function.Address, 16)
			}
			names[function.Address] = name
		}
	}
	for _, symbol := range report.Symbols {
		if symbol.Address != 0 && symbol.Name != "" {
			if _, ok := names[symbol.Address]; !ok {
				names[symbol.Address] = symbol.Name
			}
		}
	}
	return names
}

type coreSymbol struct {
	Address  uint64
	Name     string
	Imported bool
}

func artifactSymbols(artifact *core.Artifact) []coreSymbol {
	if artifact == nil || artifact.Image == nil {
		return nil
	}
	result := make([]coreSymbol, 0, len(artifact.Image.Symbols))
	for _, item := range artifact.Image.Symbols {
		result = append(result, coreSymbol{Address: item.Address, Name: item.Name, Imported: item.Imported})
	}
	return result
}

func isHex(value string) bool {
	for _, char := range value {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

func parseRIPDisplacement(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, fmt.Errorf("empty displacement")
	}
	trimmed = strings.ReplaceAll(trimmed, " ", "")
	if strings.HasPrefix(trimmed, "-") {
		value, err := strconv.ParseInt(trimmed, 0, 64)
		if err != nil {
			return 0, err
		}
		return value, nil
	}
	value, err := strconv.ParseUint(strings.TrimPrefix(trimmed, "+"), 0, 64)
	if err != nil {
		return 0, err
	}
	if value > 0x7fffffff {
		return int64(int32(uint32(value))), nil
	}
	return int64(value), nil
}
