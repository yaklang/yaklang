// Package ssa2source renders YakSSA as source-like text.
//
// The output is inspection-oriented pseudocode, not compilable source. It keeps
// SSA values, block labels, implicit calls and effects visible so that an
// analyst can compare the reconstructed program with the original machine code.
package ssa2source

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// RenderText converts a YakSSA program into source-like text. It is an
// inspection format, not a target language; Render emits the source language.
func RenderText(ctx context.Context, program *ssa.Program) (string, error) {
	if program == nil {
		return "", fmt.Errorf("ssa2source: nil program")
	}
	var output strings.Builder
	if err := RenderTo(ctx, &output, program); err != nil {
		return "", err
	}
	return output.String(), nil
}

// RenderTo streams source-like pseudocode for every non-extern function in program into w.
func RenderTo(ctx context.Context, w io.Writer, program *ssa.Program) (err error) {
	if program == nil {
		return fmt.Errorf("ssa2source: nil program")
	}
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		// Rendering is diagnostic output. A malformed program must produce an
		// error the caller can print, not a crash of the whole process.
		err = fmt.Errorf("ssa2source: render panic: %v", recovered)
	}()
	var renderErr error
	var text strings.Builder
	var scratch strings.Builder
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if ctxErr := ctx.Err(); ctxErr != nil {
			renderErr = ctxErr
			return false
		}
		if err := renderOneFunction(w, &text, &scratch, function); err != nil {
			renderErr = err
			return false
		}
		return true
	})
	return renderErr
}

// RenderFunctionTo renders a single YakSSA function as source-like text into w.
func RenderFunctionTo(w io.Writer, function *ssa.Function) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("ssa2source: render panic: %v", recovered)
		}
	}()
	var text strings.Builder
	var scratch strings.Builder
	return renderOneFunction(w, &text, &scratch, function)
}

func renderOneFunction(w io.Writer, text, scratch *strings.Builder, function *ssa.Function) error {
	if function == nil || function.IsExtern() {
		return nil
	}
	if strings.Contains(function.GetBoundaryMeta(), "boundary: plt") {
		return nil
	}
	text.Reset()
	renderFunction(text, scratch, function)
	cleaned, err := cleanSource(function, text.String())
	if err != nil {
		return err
	}
	text.Reset()
	renumberSourceInto(text, function, cleaned)
	text.WriteByte('\n')
	_, err = io.WriteString(w, text.String())
	return err
}

func isSourceWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isSourceSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isASCIIIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isDeclTypeChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == ' ' || b == '*'
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// renumberSource maps program-global IDs to the same per-function sequence as
// SSAIR text: parameters, then phis and instructions in block order.
func renumberSource(function *ssa.Function, source string) string {
	var out strings.Builder
	renumberSourceInto(&out, function, source)
	return out.String()
}

func renumberSourceInto(out *strings.Builder, function *ssa.Function, source string) {
	next := int64(1)
	ids := make(map[int64]int64)
	add := func(id int64) {
		if id <= 0 {
			return
		}
		if _, ok := ids[id]; ok {
			return
		}
		ids[id] = next
		next++
	}
	for _, id := range function.Params {
		if value, ok := function.GetValueById(id); ok && value != nil && value.HasUsers() {
			add(id)
		}
	}
	for _, blockID := range function.Blocks {
		block, ok := function.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, id := range block.Phis {
			add(id)
		}
		for _, id := range block.Insts {
			add(id)
		}
	}
	out.Grow(len(source))
	var numBuf [24]byte
	lastCopied := 0
	for i := 0; i < len(source); {
		if source[i] == 'v' && (i == 0 || !isSourceWordByte(source[i-1])) && i+1 < len(source) && source[i+1] >= '0' && source[i+1] <= '9' {
			j := i + 1
			for j < len(source) && source[j] >= '0' && source[j] <= '9' {
				j++
			}
			if j == len(source) || !isSourceWordByte(source[j]) {
				if raw, err := strconv.ParseInt(source[i+1:j], 10, 64); err == nil {
					mapped, ok := ids[raw]
					if !ok {
						mapped = next
						next++
						ids[raw] = mapped
					}
					out.WriteString(source[lastCopied:i])
					out.WriteByte('v')
					out.Write(strconv.AppendInt(numBuf[:0], mapped, 10))
					lastCopied = j
					i = j
					continue
				}
			}
		}
		i++
	}
	if lastCopied < len(source) {
		out.WriteString(source[lastCopied:])
	}
}

func renderFunction(text, body *strings.Builder, function *ssa.Function) {
	params := make([]string, 0, len(function.Params))
	usesFrame := false
	for _, id := range function.Params {
		value, ok := function.GetValueById(id)
		if !ok || value == nil {
			continue
		}
		if value.GetName() == "frame" {
			// The stack pointer is an ABI register, not an argument.
			usesFrame = true
			continue
		}
		if !value.HasUsers() {
			continue
		}
		params = append(params, fmt.Sprintf("%s %s", paramTypeName(value.GetType()), value.GetName()))
	}
	if boundary := function.GetBoundaryMeta(); strings.HasPrefix(boundary, "boundary:") {
		if index := strings.Index(boundary, ";"); index >= 0 {
			boundary = boundary[:index]
		}
		fmt.Fprintf(text, "// boundary: %s\n", strings.TrimSpace(strings.TrimPrefix(boundary, "boundary:")))
	}
	signature := functionSignature(function.GetType())
	if len(params) == 0 {
		fmt.Fprintf(text, "%s %s(void) {\n", signature, function.GetName())
	} else {
		fmt.Fprintf(text, "%s %s(%s) {\n", signature, function.GetName(), strings.Join(params, ", "))
	}
	if body == nil {
		body = &strings.Builder{}
	} else {
		body.Reset()
	}
	rc := newRenderCtx(function)
	newStructurerWithCtx(function, rc).render(body)
	bodyText := body.String()
	if usesFrame || rc.usesFrame || strings.Contains(bodyText, "frame") {
		text.WriteString("    void *frame; /* stack frame base */\n")
	}
	text.WriteString(bodyText)
	text.WriteString("}\n")
}

func functionSignature(typ ssa.Type) string {
	if typ == nil {
		return "void"
	}
	functionType, ok := ssa.ToFunctionType(typ)
	if !ok || functionType == nil || functionType.ReturnType == nil {
		return "void"
	}
	name := cTypeName(functionType.ReturnType)
	if name == "" || name == "any" || name == "null" || name == "void" {
		return "void"
	}
	return name
}

func paramTypeName(typ ssa.Type) string {
	if typ == nil {
		return "uint64_t"
	}
	name := cTypeName(typ)
	switch name {
	case "", "any", "void", "null":
		return "uint64_t"
	default:
		return name
	}
}

// parseSourceAssignment parses lines matching `^\s*v(\d+)\s*=\s*(.*);\s*$`.
func parseSourceAssignment(line string) (id int64, rhs string, ok bool) {
	pos := 0
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	if pos >= len(line) || line[pos] != 'v' {
		return 0, "", false
	}
	pos++
	numStart := pos
	for pos < len(line) && line[pos] >= '0' && line[pos] <= '9' {
		pos++
	}
	if pos == numStart {
		return 0, "", false
	}
	parsedID, err := strconv.ParseInt(line[numStart:pos], 10, 64)
	if err != nil {
		return 0, "", false
	}
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	if pos >= len(line) || line[pos] != '=' {
		return 0, "", false
	}
	pos++
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	end := len(line)
	for end > pos && isSourceSpace(line[end-1]) {
		end--
	}
	if end <= pos || line[end-1] != ';' {
		return 0, "", false
	}
	return parsedID, line[pos : end-1], true
}

// parseSourceDeclaration parses lines matching `^\s*[A-Za-z_][A-Za-z0-9_ *]*\s+v(\d+);`.
func parseSourceDeclaration(line string) (id int64, ok bool) {
	pos := 0
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	if pos >= len(line) || !isASCIIIdentStart(line[pos]) {
		return 0, false
	}
	typeStart := pos
	pos++
	for pos < len(line) {
		if isSourceSpace(line[pos]) {
			if line[typeStart:pos] == "return" || line[typeStart:pos] == "goto" {
				return 0, false
			}
			q := pos + 1
			for q < len(line) && isSourceSpace(line[q]) {
				q++
			}
			if q < len(line) && line[q] == 'v' {
				numStart := q + 1
				numEnd := numStart
				for numEnd < len(line) && line[numEnd] >= '0' && line[numEnd] <= '9' {
					numEnd++
				}
				if numEnd > numStart && numEnd < len(line) && line[numEnd] == ';' {
					if parsedID, err := strconv.ParseInt(line[numStart:numEnd], 10, 64); err == nil {
						return parsedID, true
					}
				}
			}
		}
		if !isDeclTypeChar(line[pos]) {
			break
		}
		pos++
	}
	return 0, false
}

// parseFrameBaseAlias parses lines matching `^\s*v(\d+)\s*=\s*(entry_rsp|entry_rbp)\s*-\s*0x[0-9a-fA-F]+;\s*$`.
func parseFrameBaseAlias(line string) (idStr, reg string, ok bool) {
	pos := 0
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	if pos >= len(line) || line[pos] != 'v' {
		return "", "", false
	}
	pos++
	numStart := pos
	for pos < len(line) && line[pos] >= '0' && line[pos] <= '9' {
		pos++
	}
	if pos == numStart {
		return "", "", false
	}
	digits := line[numStart:pos]
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	if pos >= len(line) || line[pos] != '=' {
		return "", "", false
	}
	pos++
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	switch {
	case strings.HasPrefix(line[pos:], "entry_rsp"):
		reg = "entry_rsp"
	case strings.HasPrefix(line[pos:], "entry_rbp"):
		reg = "entry_rbp"
	default:
		return "", "", false
	}
	pos += len(reg)
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	if pos >= len(line) || line[pos] != '-' {
		return "", "", false
	}
	pos++
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	if pos+2 >= len(line) || line[pos] != '0' || line[pos+1] != 'x' {
		return "", "", false
	}
	pos += 2
	hexStart := pos
	for pos < len(line) && isHexDigit(line[pos]) {
		pos++
	}
	if pos == hexStart || pos >= len(line) || line[pos] != ';' {
		return "", "", false
	}
	pos++
	for pos < len(line) && isSourceSpace(line[pos]) {
		pos++
	}
	if pos != len(line) {
		return "", "", false
	}
	return digits, reg, true
}

func forEachSourceValue(s string, fn func(id int64) bool) {
	for i := 0; i < len(s); {
		if s[i] == 'v' && (i == 0 || !isSourceWordByte(s[i-1])) && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
			j := i + 1
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			if j == len(s) || !isSourceWordByte(s[j]) {
				if id, err := strconv.ParseInt(s[i+1:j], 10, 64); err == nil {
					if !fn(id) {
						return
					}
				}
				i = j
				continue
			}
		}
		i++
	}
}

func replaceSourceValues(line string, replacements map[string]string) string {
	var out strings.Builder
	lastCopied := 0
	for i := 0; i < len(line); {
		if line[i] == 'v' && (i == 0 || !isSourceWordByte(line[i-1])) && i+1 < len(line) && line[i+1] >= '0' && line[i+1] <= '9' {
			j := i + 1
			for j < len(line) && line[j] >= '0' && line[j] <= '9' {
				j++
			}
			if j == len(line) || !isSourceWordByte(line[j]) {
				if to, ok := replacements[line[i:j]]; ok {
					if out.Len() == 0 {
						out.Grow(len(line))
					}
					out.WriteString(line[lastCopied:i])
					out.WriteString(to)
					lastCopied = j
				}
				i = j
				continue
			}
		}
		i++
	}
	if lastCopied == 0 {
		return line
	}
	if lastCopied < len(line) {
		out.WriteString(line[lastCopied:])
	}
	return out.String()
}

func cleanSource(function *ssa.Function, text string) (string, error) {
	lines := strings.Split(text, "\n")
	if strings.Contains(text, "entry_r") {
		lines = inlineFrameBaseAliases(lines)
	}
	if !strings.Contains(function.GetBoundaryMeta(), "frame-kept") {
		lines = pruneDeadAssignments(function, lines)
	}
	lines = pruneUnusedParameters(lines)
	definitions := make(map[int64]int, len(lines))
	for index, line := range lines {
		if id, _, ok := parseSourceAssignment(line); ok {
			if _, exists := definitions[id]; !exists {
				definitions[id] = index
			}
		}
	}
	filtered := make([]string, 0, len(lines))
	for index, line := range lines {
		if id, rhs, ok := parseSourceAssignment(line); ok {
			value, _ := function.GetValueById(id)
			if value == nil || !value.HasUsers() {
				forward := false
				forEachSourceValue(rhs, func(refID int64) bool {
					if defIndex, exists := definitions[refID]; exists && defIndex > index {
						forward = true
						return false
					}
					return true
				})
				if forward {
					continue
				}
			}
		}
		filtered = append(filtered, line)
	}
	lines = filtered
	// A value that is referenced before its defining block is declared up front.
	// This keeps the textual source well-formed when an irreducible/loop-heavy
	// CFG cannot be printed in strict definition order.
	declaredIDs := make(map[int64]bool)
	insertAt := 0
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasSuffix(trimmed, "{") && (strings.HasPrefix(trimmed, "function ") || strings.HasSuffix(trimmed, ") {")) {
			insertAt = index + 1
			break
		}
	}
	for round := 0; round < 4; round++ {
		definitions = make(map[int64]int, len(lines))
		for index, line := range lines {
			if id, _, ok := parseSourceAssignment(line); ok {
				if _, exists := definitions[id]; !exists {
					definitions[id] = index
				}
			}
			if id, ok := parseSourceDeclaration(line); ok {
				if _, exists := definitions[id]; !exists {
					definitions[id] = index
				}
			}
		}
		missing := make(map[int64]bool)
		for index, line := range lines {
			forEachSourceValue(line, func(id int64) bool {
				if declaredIDs[id] {
					return true
				}
				if defIndex, ok := definitions[id]; ok && defIndex > index {
					missing[id] = true
				}
				return true
			})
		}
		if len(missing) == 0 {
			break
		}
		declarations := make([]string, 0, len(missing))
		for id := range missing {
			typ := "uint64_t"
			if value, ok := function.GetValueById(id); ok && value != nil && value.GetType() != nil {
				typ = cTypeName(value.GetType())
				if typ == "any" || typ == "null" || typ == "void" || typ == "" {
					typ = "uint64_t"
				}
			}
			declarations = append(declarations, fmt.Sprintf("    %s v%d; /* forward declaration */", typ, id))
			declaredIDs[id] = true
		}
		sort.Strings(declarations)
		lines = append(lines[:insertAt], append(declarations, lines[insertAt:]...)...)
		insertAt += len(declarations)
	}
	filteredText := strings.Join(lines, "\n")
	params := make(map[int64]bool, len(function.Params))
	for _, id := range function.Params {
		params[id] = true
	}
	var forwardErr error
	for index, line := range lines {
		lhs, _, isAssign := parseSourceAssignment(line)
		forEachSourceValue(line, func(id int64) bool {
			if params[id] || (isAssign && lhs == id) || declaredIDs[id] {
				return true
			}
			if defIndex, ok := definitions[id]; ok && defIndex > index {
				forwardErr = fmt.Errorf("ssa2source: forward reference in function %s: v%d", function.GetName(), id)
				return false
			}
			return true
		})
		if forwardErr != nil {
			return "", forwardErr
		}
	}
	filteredText = strings.ReplaceAll(filteredText, "entry_rsp - 0x8", "entry_rsp")
	filteredText = strings.ReplaceAll(filteredText, "entry_rbp - 0x8", "entry_rbp")
	return filteredText, nil
}

func inlineFrameBaseAliases(lines []string) []string {
	var replacements map[string]string
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		if digits, reg, ok := parseFrameBaseAlias(line); ok {
			if replacements == nil {
				replacements = make(map[string]string)
			}
			replacements["v"+digits] = reg
			continue
		}
		filtered = append(filtered, line)
	}
	if len(replacements) == 0 {
		return lines
	}
	for index, line := range filtered {
		filtered[index] = replaceSourceValues(line, replacements)
	}
	return filtered
}

// pruneUnusedParameters removes the parameters the body never mentions. A phi that
// merges a register the function never wrote can name an entry register, and that
// register is not a parameter of the recovered function.
func pruneUnusedParameters(lines []string) []string {
	headerIndex := -1
	for index, line := range lines {
		if strings.Contains(line, ") {") {
			headerIndex = index
			break
		}
	}
	if headerIndex < 0 {
		return lines
	}
	header := lines[headerIndex]
	closing := strings.LastIndex(header, ") {")
	if closing < 0 {
		return lines
	}
	open := matchingOpenParen(header, closing)
	if open < 0 {
		return lines
	}
	params := strings.Split(header[open+1:closing], ", ")
	if len(params) == 1 && strings.TrimSpace(params[0]) == "void" {
		return lines
	}
	usedIdents := collectIdentifiersFromLines(lines[headerIndex+1:])
	var body string
	kept := make([]string, 0, len(params))
	for _, param := range params {
		fields := strings.Fields(param)
		if len(fields) == 0 {
			continue
		}
		name := fields[len(fields)-1]
		if usedIdents[name] {
			kept = append(kept, param)
		} else if !isWordString(name) {
			if body == "" {
				body = strings.Join(lines[headerIndex+1:], "\n")
			}
			if regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).MatchString(body) {
				kept = append(kept, param)
			}
		}
	}
	if len(kept) == 0 {
		kept = []string{"void"}
	}
	lines[headerIndex] = header[:open+1] + strings.Join(kept, ", ") + header[closing:]
	return lines
}

func isWordString(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

func collectIdentifiersFromLines(lines []string) map[string]bool {
	found := make(map[string]bool)
	for _, text := range lines {
		start := -1
		for i := 0; i <= len(text); i++ {
			word := false
			if i < len(text) {
				c := text[i]
				word = (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
			}
			if word {
				if start < 0 {
					start = i
				}
			} else if start >= 0 {
				found[text[start:i]] = true
				start = -1
			}
		}
	}
	return found
}

// matchingOpenParen returns the '(' that matches the ')' at close. A function
// name may itself contain parentheses (a Go pointer-receiver method is
// main.(*Box[int]).Get), so the parameter list is the last balanced group, not
// the first '(' in the line.
func matchingOpenParen(text string, close int) int {
	depth := 0
	for index := close; index >= 0; index-- {
		switch text[index] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

func pruneDeadAssignments(function *ssa.Function, lines []string) []string {
	if len(lines) == 0 {
		return lines
	}
	// A phi that names the first edge still depends on every other edge: dropping
	// them would hide the value the other path supplies.
	kept := phiEdgeValues(function)
	lhs := make([]int64, len(lines))
	refs := make([][]int64, len(lines))
	defLines := make(map[int64][]int, len(lines))
	uses := make(map[int64]int, len(lines))
	sideEffects := make(map[int64]bool)
	hasSideEffect := func(id int64) bool {
		if cached, ok := sideEffects[id]; ok {
			return cached
		}
		res := assignmentHasSideEffect(function, id)
		sideEffects[id] = res
		return res
	}
	for i, line := range lines {
		lineLHS, _, isAssign := parseSourceAssignment(line)
		if isAssign {
			lhs[i] = lineLHS
			defLines[lineLHS] = append(defLines[lineLHS], i)
		}
		forEachSourceValue(line, func(id int64) bool {
			if isAssign && id == lineLHS {
				return true
			}
			uses[id]++
			refs[i] = append(refs[i], id)
			return true
		})
	}

	dead := make([]bool, len(lines))
	var queue []int
	for i := range lines {
		id := lhs[i]
		if id != 0 && uses[id] == 0 && kept[id] == 0 && !hasSideEffect(id) {
			queue = append(queue, i)
		}
	}
	for head := 0; head < len(queue); head++ {
		i := queue[head]
		if dead[i] {
			continue
		}
		dead[i] = true
		for _, r := range refs[i] {
			uses[r]--
			if uses[r] == 0 && kept[r] == 0 && !hasSideEffect(r) {
				for _, defIdx := range defLines[r] {
					if !dead[defIdx] {
						queue = append(queue, defIdx)
					}
				}
			}
		}
	}
	if len(queue) == 0 {
		return lines
	}
	filtered := make([]string, 0, len(lines)-len(queue))
	for i, line := range lines {
		if !dead[i] {
			filtered = append(filtered, line)
		}
	}
	return filtered
}

// phiEdgeValues counts the values a phi names on its edges.
func phiEdgeValues(function *ssa.Function) map[int64]int {
	counts := make(map[int64]int)
	if function == nil {
		return counts
	}
	for _, blockID := range function.Blocks {
		block, ok := function.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, phiID := range block.Phis {
			instruction, ok := function.GetInstructionById(phiID)
			if !ok || instruction == nil {
				continue
			}
			phi, ok := ssa.ToPhi(instruction)
			if !ok || phi == nil {
				continue
			}
			for _, value := range phi.GetValues() {
				if value == nil {
					continue
				}
				counts[value.GetId()]++
			}
		}
	}
	return counts
}

func assignmentHasSideEffect(function *ssa.Function, id int64) bool {
	if function == nil {
		return false
	}
	value, ok := function.GetValueById(id)
	if !ok || value == nil {
		return false
	}
	switch value.(type) {
	case *ssa.Call, *ssa.Panic:
		return true
	default:
		return false
	}
}

type renderCtx struct {
	function     *ssa.Function
	usedCache    map[int64]bool
	usedVisited  map[int64]bool
	phiRefs      map[int64]int
	inlinedExpr  map[int64]string
	memOpsBySite map[int64][]*ssadb.IrMemOp
	usesFrame    bool
}

func newRenderCtx(function *ssa.Function) *renderCtx {
	if function == nil {
		return nil
	}
	rc := &renderCtx{
		function:     function,
		usedCache:    make(map[int64]bool, 64),
		usedVisited:  make(map[int64]bool, 16),
		phiRefs:      phiEdgeValues(function),
		inlinedExpr:  make(map[int64]string),
		memOpsBySite: make(map[int64][]*ssadb.IrMemOp, 16),
	}
	if prog := function.GetProgram(); prog != nil {
		// Keep pointers into the store instead of copying every operation.
		// Rendering only reads them and the store is not mutated during a batch.
		prog.MemFacts().ForEachOpByFunc(function.GetId(), func(op *ssadb.IrMemOp) bool {
			if op != nil && op.SiteID > 0 && ssadb.MemOpFlags(op.Flags)&ssadb.MemOpFlagRawAddress == 0 {
				rc.memOpsBySite[op.SiteID] = append(rc.memOpsBySite[op.SiteID], op)
			}
			return true
		})
	}
	rc.computeInlinedPointerExprs()
	return rc
}

func (rc *renderCtx) isValueUsed(value ssa.Value) bool {
	if rc == nil {
		return valueUsed(value)
	}
	if value == nil {
		return false
	}
	if _, ok := rc.memoryReadExpression(value); ok {
		return true
	}
	id := value.GetId()
	if cached, ok := rc.usedCache[id]; ok {
		return cached
	}
	clear(rc.usedVisited)
	res := valueUsedSeen(value, rc.usedVisited)
	rc.usedCache[id] = res
	return res
}

func (rc *renderCtx) exprForValue(value ssa.Value) string {
	if value == nil {
		return "nil"
	}
	if rc != nil {
		if s, ok := rc.inlinedExpr[value.GetId()]; ok {
			return s
		}
	}
	if constant, ok := ssa.ToConstInst(value); ok && constant != nil {
		return constText(constant)
	}
	if parameter, ok := ssa.ToParameter(value); ok && parameter != nil {
		name := parameter.GetName()
		if rc != nil && name == "frame" {
			rc.usesFrame = true
		}
		return name
	}
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		return rc.castExpr(cast)
	}
	if block, ok := ssa.ToBasicBlock(value); ok && block != nil {
		return block.GetName()
	}
	if function, ok := ssa.ToFunction(value); ok && function != nil {
		return function.GetName()
	}
	return assignName(value)
}

func (rc *renderCtx) exprByID(instruction ssa.Instruction, id int64) string {
	if instruction == nil || id == 0 {
		return "nil"
	}
	if rc != nil {
		if s, ok := rc.inlinedExpr[id]; ok {
			return s
		}
	}
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return fmt.Sprintf("v%d", id)
	}
	return rc.exprForValue(value)
}

func (rc *renderCtx) binaryExpr(value *ssa.BinOp) string {
	if value == nil {
		return "0x0"
	}
	left := rc.exprByID(value, value.X)
	right := rc.exprByID(value, value.Y)
	if sameRootValue(value, value.X, value.Y) {
		switch value.Op {
		case ssa.OpXor, ssa.OpSub:
			return "0x0"
		case ssa.OpAnd, ssa.OpOr:
			return left
		}
	}
	switch value.Op {
	case ssa.OpAdd:
		if isIntegerConstant(value, value.Y, 0) {
			return left
		}
		if isIntegerConstant(value, value.X, 0) {
			return right
		}
		if signed, ok := signedIntegerConstant(value, value.Y); ok && signed < 0 {
			return left + " - 0x" + strconv.FormatUint(uint64(-signed), 16)
		}
		if signed, ok := signedIntegerConstant(value, value.X); ok && signed < 0 {
			return right + " - 0x" + strconv.FormatUint(uint64(-signed), 16)
		}
	case ssa.OpSub:
		if isIntegerConstant(value, value.Y, 0) {
			return left
		}
		if strings.ContainsAny(right, "+-") && rc != nil && rc.inlinedExpr[rootValueID(value, value.Y)] != "" {
			right = "(" + right + ")"
		}
	case ssa.OpMul:
		if isIntegerConstant(value, value.Y, 1) {
			return left
		}
		if isIntegerConstant(value, value.X, 1) {
			return right
		}
	case ssa.OpShl, ssa.OpShr:
		if isIntegerConstant(value, value.Y, 0) {
			return left
		}
	}
	symbol := binarySymbol(value.Op)
	return left + " " + symbol + " " + right
}

func (rc *renderCtx) castExpr(cast *ssa.TypeCast) string {
	if cast == nil {
		return "0x0"
	}
	if constant, ok := constantSource(cast, cast.Value); ok {
		return castConstantText(cast, constant)
	}
	innerValue, ok := cast.GetValueById(cast.Value)
	if !ok || innerValue == nil {
		return cCast(cast.GetType(), rc.exprByID(cast, cast.Value))
	}
	// If the inner cast expression was inlined as a complex pointer expression,
	// apply identity pointer elimination directly.
	if rc != nil && rc.inlinedExpr[cast.Value] != "" {
		if isPointerType(cast.GetType()) && sameType(cast.GetType(), innerValue.GetType()) {
			return rc.inlinedExpr[cast.Value]
		}
		return cCast(cast.GetType(), rc.inlinedExpr[cast.Value])
	}
	if bin, isBin := innerValue.(*ssa.BinOp); isBin && binaryFoldsAway(bin) {
		if isPointerType(cast.GetType()) {
			return "NULL"
		}
		if isBooleanType(cast.GetType()) {
			return "false"
		}
		return "0x0"
	}
	// Identity pointer casts (e.g., (void *)frame where frame is already ptr64) carry no information.
	if isPointerType(cast.GetType()) && sameType(cast.GetType(), innerValue.GetType()) {
		return rc.exprForValue(innerValue)
	}
	// Collapse multi-step widening chains when they cleanly return to the underlying type.
	outerName := cTypeName(cast.GetType())
	outerBits := typeBits(cast.GetType())
	cur := innerValue
	for depth := 0; depth < 4; depth++ {
		innerCast, isCast := ssa.ToTypeCast(cur)
		if !isCast || innerCast == nil {
			break
		}
		src, srcOK := innerCast.GetValueById(innerCast.Value)
		if !srcOK || src == nil {
			break
		}
		if sameType(cast.GetType(), innerCast.GetType()) {
			return rc.exprForValue(innerCast)
		}
		srcBits := typeBits(src.GetType())
		curBits := typeBits(innerCast.GetType())
		if depth == 0 && sameType(cast.GetType(), src.GetType()) {
			return rc.exprForValue(src)
		}
		if depth > 0 && outerBits > 0 && outerBits <= srcBits && cTypeName(src.GetType()) == outerName &&
			sameIntegerSignedness(cast.GetType(), src.GetType()) {
			return rc.exprForValue(src)
		}
		if depth == 0 && srcBits > 0 && curBits >= srcBits && outerBits >= curBits &&
			sameIntegerSignedness(innerCast.GetType(), src.GetType()) {
			return cCast(cast.GetType(), rc.exprForValue(src))
		}
		if srcBits > 0 && curBits >= srcBits && (outerBits == 0 || curBits >= outerBits) &&
			sameIntegerSignedness(innerCast.GetType(), src.GetType()) {
			cur = src
			continue
		}
		break
	}
	return cCast(cast.GetType(), rc.exprForValue(innerValue))
}

func (rc *renderCtx) memoryReadExpression(value ssa.Value) (string, bool) {
	if rc == nil || rc.function == nil || value == nil {
		return "", false
	}
	prog := rc.function.GetProgram()
	if prog == nil {
		return "", false
	}
	for _, op := range rc.memOpsBySite[value.GetId()] {
		if op == nil || op.OpKind != int64(ssadb.MemOpLoad) || op.TargetID <= 0 {
			continue
		}
		return fmt.Sprintf("*(%s *)(%s)", cTypeName(value.GetType()), rc.memoryAddressExpr(value, op.TargetID)), true
	}
	return "", false
}

// memoryStoreExpressions renders the stores recorded at a value's site. A
// store has no result value of its own, so its statement is emitted when the
// stored value is reached in program order.
func (rc *renderCtx) memoryStoreExpressions(value ssa.Value) []string {
	if rc == nil || rc.function == nil || value == nil {
		return nil
	}
	prog := rc.function.GetProgram()
	if prog == nil {
		return nil
	}
	var out []string
	for _, op := range rc.memOpsBySite[value.GetId()] {
		if op == nil || op.OpKind != int64(ssadb.MemOpStore) || op.TargetID <= 0 {
			continue
		}
		stored := rc.exprByID(value, op.AuxValueID)
		address := rc.exprByID(value, op.TargetID)
		out = append(out, fmt.Sprintf("*(%s *)(%s) = %s;", cTypeName(value.GetType()), address, stored))
	}
	return out
}

func (rc *renderCtx) memoryAddressExpr(site ssa.Value, id int64) string {
	if site != nil {
		if target, ok := site.GetValueById(id); ok {
			if bin, isBin := target.(*ssa.BinOp); isBin && bin != nil && (bin.Op == ssa.OpAdd || bin.Op == ssa.OpSub) && len(bin.GetUsers()) <= 1 {
				return rc.binaryExpr(bin)
			}
		}
	}
	return rc.exprByID(site, id)
}

func (rc *renderCtx) callExpr(call *ssa.Call) string {
	if call == nil {
		return "call()"
	}
	target := rc.exprByID(call, call.Method)
	args := call.GetValuesByIDs(call.Args)
	if target == "select" && len(args) == 3 {
		return fmt.Sprintf("(%s ? %s : %s)", rc.exprForValue(args[0]), rc.exprForValue(args[1]), rc.exprForValue(args[2]))
	}
	parts := make([]string, 0, len(args))
	for _, value := range args {
		parts = append(parts, rc.exprForValue(value))
	}
	return fmt.Sprintf("%s(%s)", target, strings.Join(parts, ", "))
}

func (rc *renderCtx) conditionExpr(instruction ssa.Instruction, id int64) string {
	if instruction == nil || id == 0 {
		return "true"
	}
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return fmt.Sprintf("v%d", id)
	}
	switch typed := value.(type) {
	case *ssa.BinOp:
		return rc.binaryExpr(typed)
	case *ssa.UnOp:
		if typed.Op == ssa.OpNot {
			if inverted, ok := rc.invertedCmp(typed); ok {
				return inverted
			}
		}
		return unarySymbol(typed.Op) + rc.exprByID(typed, typed.X)
	case *ssa.TypeCast:
		return cCast(typed.GetType(), rc.conditionExpr(typed, typed.Value))
	default:
		return rc.exprForValue(value)
	}
}

func (rc *renderCtx) negatedCond(instruction ssa.Instruction, id int64) string {
	if instruction != nil {
		if value, ok := instruction.GetValueById(id); ok && value != nil {
			if inverted, ok := rc.invertVal(value); ok {
				return inverted
			}
		}
	}
	return "!(" + rc.conditionExpr(instruction, id) + ")"
}

func (rc *renderCtx) invertedCmp(value *ssa.UnOp) (string, bool) {
	if value == nil {
		return "", false
	}
	inner, ok := value.GetValueById(value.X)
	if !ok || inner == nil {
		return "", false
	}
	comparison, ok := inner.(*ssa.BinOp)
	if !ok || comparison == nil {
		return "", false
	}
	op, ok := oppositeComparison(comparison.Op)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%s %s %s", rc.exprByID(comparison, comparison.X), op, rc.exprByID(comparison, comparison.Y)), true
}

func (rc *renderCtx) invertVal(value ssa.Value) (string, bool) {
	switch typed := value.(type) {
	case *ssa.BinOp:
		op, ok := oppositeComparison(typed.Op)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("%s %s %s", rc.exprByID(typed, typed.X), op, rc.exprByID(typed, typed.Y)), true
	case *ssa.TypeCast:
		inner, ok := typed.GetValueById(typed.Value)
		if !ok || inner == nil {
			return "", false
		}
		return rc.invertVal(inner)
	}
	return "", false
}

// computeInlinedPointerExprs marks single-use same-block pointer-offset additions
// and subtractions to fold directly into Load/Store/pointer chains instead of
// emitting transient vN = ptr + 0x10; lines.
func (rc *renderCtx) computeInlinedPointerExprs() {
	if rc == nil || rc.function == nil {
		return
	}
	for _, blockID := range rc.function.Blocks {
		block, ok := rc.function.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, instID := range block.Insts {
			inst, ok := rc.function.GetInstructionById(instID)
			if !ok || inst == nil {
				continue
			}
			bin, ok := inst.(*ssa.BinOp)
			if !ok || bin == nil || (bin.Op != ssa.OpAdd && bin.Op != ssa.OpSub) {
				continue
			}
			if !isPointerType(bin.GetType()) || binaryFoldsAway(bin) {
				continue
			}
			if rc.phiRefs[bin.GetId()] > 0 {
				continue
			}
			if usesEntryBaseParam(bin, bin.X) || usesEntryBaseParam(bin, bin.Y) {
				continue
			}
			if !rc.canInlinePointerBinOp(bin, blockID) {
				continue
			}
			rc.inlinedExpr[bin.GetId()] = rc.binaryExpr(bin)
		}
	}
}

func usesEntryBaseParam(ref ssa.Instruction, id int64) bool {
	val, ok := ref.GetValueById(id)
	for depth := 0; depth < 4 && ok && val != nil; depth++ {
		if cast, isCast := ssa.ToTypeCast(val); isCast && cast != nil {
			val, ok = ref.GetValueById(cast.Value)
			continue
		}
		if p, isParam := ssa.ToParameter(val); isParam && p != nil {
			return strings.HasPrefix(p.GetName(), "entry_")
		}
		break
	}
	return false
}

func (rc *renderCtx) canInlinePointerBinOp(bin *ssa.BinOp, blockID int64) bool {
	cur := ssa.Node(bin)
	var finalUser ssa.Instruction
	for depth := 0; depth < 6; depth++ {
		users := cur.GetUsers()
		if len(users) != 1 {
			return false
		}
		u := users[0]
		if u == nil || u.GetBlock() == nil || u.GetBlock().GetId() != blockID {
			return false
		}
		if cast, isCast := u.(*ssa.TypeCast); isCast && cast != nil {
			if !isPointerType(cast.GetType()) || !sameType(cast.GetType(), cur.(ssa.Value).GetType()) {
				return false
			}
			if rc.phiRefs[cast.GetId()] > 0 {
				return false
			}
			cur = cast
			continue
		}
		finalUser = u
		break
	}
	if finalUser == nil {
		return false
	}
	curID := cur.(ssa.Value).GetId()
	switch typed := finalUser.(type) {
	case *ssa.BinOp:
		if (typed.Op == ssa.OpAdd || typed.Op == ssa.OpSub) && isPointerType(typed.GetType()) {
			return rootValueID(typed, typed.X) != rootValueID(typed, typed.Y)
		}
		return false
	case *ssa.Call:
		count := 0
		for _, a := range typed.Args {
			if a == curID {
				count++
			}
		}
		return count == 1
	default:
		return false
	}
}

func renderInstructionAt(text *strings.Builder, instruction ssa.Instruction, indent string, rc *renderCtx) {
	switch value := instruction.(type) {
	case *ssa.ConstInst:
		// Constants are rendered at their use sites.
	case *ssa.BinOp:
		if rc != nil && rc.inlinedExpr[value.GetId()] != "" {
			break
		}
		if !rc.isValueUsed(value) {
			break
		}
		fmt.Fprintf(text, "%s%s = %s;\n", indent, assignName(value), rc.binaryExpr(value))
	case *ssa.UnOp:
		if expression, ok := rc.memoryReadExpression(value); ok {
			fmt.Fprintf(text, "%s%s = %s;\n", indent, assignName(value), expression)
			break
		}
		if !rc.isValueUsed(value) {
			break
		}
		fmt.Fprintf(text, "%s%s = %s%s;\n", indent, assignName(value), unarySymbol(value.Op), rc.exprByID(value, value.X))
	case *ssa.Call:
		expression := rc.callExpr(value)
		if isVoidType(value.GetType()) {
			fmt.Fprintf(text, "%s%s;\n", indent, expression)
		} else if rc.isValueUsed(value) {
			fmt.Fprintf(text, "%s%s = %s;\n", indent, assignName(value), expression)
		} else {
			fmt.Fprintf(text, "%s%s;\n", indent, expression)
		}
	case *ssa.TypeCast:
		// A cast is inlined at its use sites, so it needs no statement of its own.
	case *ssa.SideEffect:
		// reify models no cross-procedure side effects, so the conversion has no
		// path that emits one. A node here means an invariant broke, so the node
		// is reported and the rest of the function keeps rendering.
		log.Errorf("ssa2source: unexpected side effect %q in %s", value.GetName(), functionOf(value))
		fmt.Fprintf(text, "%s/* unexpected side effect: %s */\n", indent, sanitizeComment(value.GetName()))
	case *ssa.Undefined:
		if expression, ok := rc.memoryReadExpression(value); ok {
			fmt.Fprintf(text, "%s%s = %s;\n", indent, assignName(value), expression)
			break
		}
		if !rc.isValueUsed(value) {
			break
		}
		fmt.Fprintf(text, "%s%s = undefined; /* undefined source */\n", indent, assignName(value))
	case *ssa.Parameter:
		fmt.Fprintf(text, "%s%s = parameter;\n", indent, assignName(value))
	case *ssa.Panic:
		fmt.Fprintf(text, "%spanic(%s);\n", indent, rc.exprByID(value, value.Info))
	case *ssa.Return:
		if len(value.GetValues()) > 0 {
			vals := value.GetValues()
			parts := make([]string, 0, len(vals))
			for _, v := range vals {
				parts = append(parts, rc.exprForValue(v))
			}
			fmt.Fprintf(text, "%sreturn %s;\n", indent, strings.Join(parts, ", "))
		} else {
			text.WriteString(indent + "return;\n")
		}
	case *ssa.Phi, *ssa.Jump, *ssa.If, *ssa.Switch:
		// Structured rendering handles phis and terminators.
	default:
		fmt.Fprintf(text, "%s%s = %s;\n", indent, assignNameIfValue(instruction), instruction.String())
	}
	if value, ok := instruction.(ssa.Value); ok {
		for _, store := range rc.memoryStoreExpressions(value) {
			fmt.Fprintf(text, "%s%s\n", indent, store)
		}
	}
}

func conditionExpression(instruction ssa.Instruction, id int64) string {
	var castPrefix []ssa.Type
	curInst := instruction
	curID := id
	for depth := 0; depth < 64; depth++ {
		if curInst == nil || curID == 0 {
			return wrapCasts(castPrefix, "true")
		}
		value, ok := curInst.GetValueById(curID)
		if !ok || value == nil {
			return wrapCasts(castPrefix, fmt.Sprintf("v%d", curID))
		}
		switch typed := value.(type) {
		case *ssa.BinOp:
			return wrapCasts(castPrefix, binaryExpression(typed))
		case *ssa.UnOp:
			if typed.Op == ssa.OpNot {
				if inverted, ok := invertedComparison(typed); ok {
					return wrapCasts(castPrefix, inverted)
				}
			}
			return wrapCasts(castPrefix, unarySymbol(typed.Op)+valueNameByID(typed, typed.X))
		case *ssa.TypeCast:
			castPrefix = append(castPrefix, typed.GetType())
			curInst = typed
			curID = typed.Value
		default:
			return wrapCasts(castPrefix, valueName(value))
		}
	}
	return wrapCasts(castPrefix, fmt.Sprintf("v%d", curID))
}

func wrapCasts(casts []ssa.Type, expr string) string {
	for i := len(casts) - 1; i >= 0; i-- {
		expr = cCast(casts[i], expr)
	}
	return expr
}

func valueUsed(value ssa.Value) bool {
	return valueUsedSeen(value, make(map[int64]bool))
}

func valueUsedSeen(value ssa.Value, seen map[int64]bool) bool {
	if value == nil {
		return false
	}
	if seen == nil {
		seen = make(map[int64]bool)
	}
	stack := []ssa.Value{value}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == nil {
			continue
		}
		if holder, ok := cur.(interface {
			GetAllVariables() map[string]*ssa.Variable
		}); ok && len(holder.GetAllVariables()) > 0 {
			return true
		}
		node, ok := cur.(ssa.Node)
		if !ok || !node.HasUsers() {
			continue
		}
		id := cur.GetId()
		if seen[id] {
			continue
		}
		seen[id] = true
		for _, user := range node.GetUsers() {
			switch typed := user.(type) {
			case *ssa.BinOp:
				if binaryFoldsAway(typed) {
					continue
				}
				stack = append(stack, typed)
			case *ssa.UnOp:
				stack = append(stack, typed)
			case *ssa.TypeCast:
				stack = append(stack, typed)
			case *ssa.Phi:
				stack = append(stack, typed)
			default:
				return true
			}
		}
	}
	return false
}

func assignName(value ssa.Value) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprintf("v%d", value.GetId())
}

func assignNameIfValue(instruction ssa.Instruction) string {
	if value, ok := ssa.ToValue(instruction); ok && value != nil {
		return assignName(value)
	}
	return "value"
}

func valueNameByID(instruction ssa.Instruction, id int64) string {
	if instruction == nil || id == 0 {
		return "nil"
	}
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return fmt.Sprintf("v%d", id)
	}
	return valueName(value)
}

func valueName(value ssa.Value) string {
	if value == nil {
		return "nil"
	}
	if constant, ok := ssa.ToConstInst(value); ok && constant != nil {
		return constText(constant)
	}
	if parameter, ok := ssa.ToParameter(value); ok && parameter != nil {
		return parameter.GetName()
	}
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		return castExpression(cast)
	}
	if block, ok := ssa.ToBasicBlock(value); ok && block != nil {
		return block.GetName()
	}
	if function, ok := ssa.ToFunction(value); ok && function != nil {
		return function.GetName()
	}
	return assignName(value)
}

func constantSource(instruction ssa.Instruction, id int64) (*ssa.ConstInst, bool) {
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return nil, false
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok || constant == nil {
		return nil, false
	}
	return constant, true
}

func castConstantText(cast *ssa.TypeCast, constant *ssa.ConstInst) string {
	if constant == nil || constant.Const == nil {
		return "nil"
	}
	if marker, ok := constant.GetRawValue().(string); ok {
		if isBooleanType(cast.GetType()) {
			return "false /* " + sanitizeComment(marker) + " */"
		}
		return "0x0 /* " + sanitizeComment(marker) + " */"
	}
	return constTextAs(constant, cast.GetType())
}

// derefExpression renders a memory read as a C dereference of its address
// operand. The load and spill instructions carry the address themselves, so the
// expression names exactly the value the machine instruction read from.
func derefExpression(read *ssa.UnOp) string {
	if read == nil {
		return "*(void *)(unknown)"
	}
	return fmt.Sprintf("*(%s *)(%s)", cTypeName(read.GetType()), valueNameByID(read, read.X))
}

// storeExpression renders a memory write. Its operands are the address and the
// value written there, in that order.
func storeExpression(store *ssa.BinOp) string {
	if store == nil {
		return "*(void *)(unknown) = unknown"
	}
	return fmt.Sprintf("*(%s *)(%s) = %s", cTypeName(store.GetType()), valueNameByID(store, store.X), valueNameByID(store, store.Y))
}

func binaryExpression(value *ssa.BinOp) string {
	if value == nil {
		return "0x0"
	}
	left := valueNameByID(value, value.X)
	right := valueNameByID(value, value.Y)
	if sameRootValue(value, value.X, value.Y) {
		switch value.Op {
		case ssa.OpXor, ssa.OpSub:
			return "0x0"
		case ssa.OpAnd, ssa.OpOr:
			return left
		}
	}
	switch value.Op {
	case ssa.OpAdd:
		if isIntegerConstant(value, value.Y, 0) {
			return left
		}
		if isIntegerConstant(value, value.X, 0) {
			return right
		}
		if signed, ok := signedIntegerConstant(value, value.Y); ok && signed < 0 {
			return left + " - 0x" + strconv.FormatUint(uint64(-signed), 16)
		}
		if signed, ok := signedIntegerConstant(value, value.X); ok && signed < 0 {
			return right + " - 0x" + strconv.FormatUint(uint64(-signed), 16)
		}
	case ssa.OpMul:
		if isIntegerConstant(value, value.Y, 1) {
			return left
		}
		if isIntegerConstant(value, value.X, 1) {
			return right
		}
	case ssa.OpShl, ssa.OpShr:
		if isIntegerConstant(value, value.Y, 0) {
			return left
		}
	}
	symbol := binarySymbol(value.Op)
	if value.Op == ssa.OpAndNot {
		// The complement binds to the right operand only: a & ~b.
		return left + " " + symbol + " " + right
	}
	return left + " " + symbol + " " + right
}

func binaryFoldsAway(value *ssa.BinOp) bool {
	if value == nil {
		return false
	}
	if sameRootValue(value, value.X, value.Y) && (value.Op == ssa.OpXor || value.Op == ssa.OpSub) {
		return true
	}
	return false
}

func sameRootValue(instruction ssa.Instruction, left, right int64) bool {
	return rootValueID(instruction, left) == rootValueID(instruction, right)
}

func rootValueID(instruction ssa.Instruction, id int64) int64 {
	for depth := 0; depth < 16; depth++ {
		value, ok := instruction.GetValueById(id)
		if !ok || value == nil {
			return id
		}
		cast, ok := ssa.ToTypeCast(value)
		if !ok || cast == nil {
			return id
		}
		id = cast.Value
	}
	return id
}

func signedIntegerConstant(instruction ssa.Instruction, id int64) (int64, bool) {
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return 0, false
	}
	for depth := 0; depth < 8; depth++ {
		if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
			next, ok := cast.GetValueById(cast.Value)
			if !ok || next == nil {
				return 0, false
			}
			value = next
			continue
		}
		break
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok || constant == nil {
		return 0, false
	}
	switch raw := constant.GetRawValue().(type) {
	case int:
		return int64(raw), true
	case int64:
		return raw, true
	case uint64:
		return int64(raw), true
	case uint32:
		return int64(int32(raw)), true
	default:
		return 0, false
	}
}

func isIntegerConstant(instruction ssa.Instruction, id int64, want int64) bool {
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return false
	}
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		value, ok = cast.GetValueById(cast.Value)
		if !ok || value == nil {
			return false
		}
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok || constant == nil {
		return false
	}
	switch raw := constant.GetRawValue().(type) {
	case int:
		return int64(raw) == want
	case int64:
		return raw == want
	case uint64:
		return raw == uint64(want)
	case uint32:
		return uint64(raw) == uint64(want)
	default:
		return false
	}
}

func castExpression(cast *ssa.TypeCast) string {
	if cast == nil {
		return "0x0"
	}
	if constant, ok := constantSource(cast, cast.Value); ok {
		return castConstantText(cast, constant)
	}
	innerValue, ok := cast.GetValueById(cast.Value)
	if ok && innerValue != nil {
		if inner, ok := ssa.ToTypeCast(innerValue); ok && inner != nil {
			if sameType(cast.GetType(), inner.GetType()) {
				return valueName(inner)
			}
			sourceValue, sourceOK := inner.GetValueById(inner.Value)
			if sourceOK && sourceValue != nil && sameType(cast.GetType(), sourceValue.GetType()) {
				return valueName(sourceValue)
			}
			if sourceOK && sourceValue != nil {
				sourceBits := typeBits(sourceValue.GetType())
				innerBits := typeBits(inner.GetType())
				outerBits := typeBits(cast.GetType())
				// Widening can only drop the intermediate cast when it preserves the
				// source's signedness: (uint64_t)(int32_t)x sign-extends, while
				// (uint64_t)x on a uint32_t does not.
				if sourceBits > 0 && innerBits >= sourceBits && outerBits >= innerBits &&
					sameIntegerSignedness(inner.GetType(), sourceValue.GetType()) {
					return cCast(cast.GetType(), valueName(sourceValue))
				}
			}
		}
	}
	return cCast(cast.GetType(), valueNameByID(cast, cast.Value))
}

func sameType(left, right ssa.Type) bool {
	if left == nil || right == nil {
		return false
	}
	return left.String() == right.String()
}

// sameIntegerSignedness reports whether two types carry the same sign. A
// non-integer type counts as matching, so the caller keeps the previous
// reduction for casts that do not convert an integer.
func sameIntegerSignedness(left, right ssa.Type) bool {
	leftSigned, leftOK := integerTypeSignedness(left)
	rightSigned, rightOK := integerTypeSignedness(right)
	if !leftOK || !rightOK {
		return true
	}
	return leftSigned == rightSigned
}

func integerTypeSignedness(typ ssa.Type) (bool, bool) {
	if typ == nil {
		return false, false
	}
	name := typ.String()
	switch {
	case strings.HasPrefix(name, "int"):
		return true, true
	case strings.HasPrefix(name, "uint"):
		return false, true
	case len(name) > 1 && name[0] == 'i' && name[1] >= '0' && name[1] <= '9':
		return false, true
	}
	return false, false
}

func typeBits(typ ssa.Type) int {
	if typ == nil {
		return 0
	}
	name := typ.String()
	index := strings.LastIndexAny(name, "0123456789")
	end := len(name)
	for index >= 0 && index < end {
		if name[index] < '0' || name[index] > '9' {
			break
		}
		index--
	}
	if index+1 >= end {
		return 0
	}
	value := 0
	for _, digit := range name[index+1:] {
		value = value*10 + int(digit-'0')
	}
	return value
}

func constText(constant *ssa.ConstInst) string {
	if constant == nil || constant.Const == nil {
		return "nil"
	}
	return constTextAs(constant, constant.GetType())
}

func constTextAs(constant *ssa.ConstInst, typ ssa.Type) string {
	if constant == nil || constant.Const == nil {
		return "nil"
	}
	raw := constant.GetRawValue()
	if isPointerType(typ) && zeroConstant(raw) {
		return "NULL"
	}
	var text string
	switch value := raw.(type) {
	case string:
		text = strconv.Quote(value)
	case []byte:
		text = fmt.Sprintf("%#v", value)
	case nil:
		text = "nil"
	case bool:
		text = strconv.FormatBool(value)
	case int64:
		text = formatInteger(value, typ)
	case uint64:
		text = formatUnsigned(value, typ)
	case int:
		text = formatInteger(int64(value), typ)
	case uint32:
		text = formatUnsigned(uint64(value), typ)
	case float32, float64:
		text = fmt.Sprintf("%v", value)
	default:
		text = fmt.Sprintf("%v", value)
	}
	if comment := constant.GetVerboseName(); strings.HasPrefix(comment, "/*") {
		text += " " + comment
	}
	return text
}

func formatInteger(value int64, typ ssa.Type) string {
	if isBooleanType(typ) {
		return strconv.FormatBool(value != 0)
	}
	return fmt.Sprintf("0x%x", uint64(value))
}

func formatUnsigned(value uint64, typ ssa.Type) string {
	if isBooleanType(typ) {
		return strconv.FormatBool(value != 0)
	}
	return fmt.Sprintf("0x%x", value)
}

func isVoidType(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	name := typ.String()
	return name == "null" || name == "void"
}

func isPointerType(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	name := typ.String()
	return strings.Contains(name, "ptr") || strings.Contains(name, "*")
}

func zeroConstant(raw any) bool {
	switch value := raw.(type) {
	case int:
		return value == 0
	case int64:
		return value == 0
	case uint64:
		return value == 0
	case uint32:
		return value == 0
	default:
		return false
	}
}

func isBooleanType(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	name := typ.String()
	return name == "i1" || name == "boolean" || name == "bool"
}

func callExpression(call *ssa.Call) string {
	if call == nil {
		return "call()"
	}
	target := valueNameByID(call, call.Method)
	args := call.GetValuesByIDs(call.Args)
	if target == "select" && len(args) == 3 {
		// A conditional move carries no function: print it as the conditional
		// expression it stands for.
		return fmt.Sprintf("(%s ? %s : %s)", valueName(args[0]), valueName(args[1]), valueName(args[2]))
	}
	return fmt.Sprintf("%s(%s)", target, joinValues(args))
}

func joinValues(values ssa.Values) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, valueName(value))
	}
	return strings.Join(parts, ", ")
}

func stringConstant(instruction ssa.Instruction, id int64) (string, bool) {
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return "", false
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok || constant == nil {
		return "", false
	}
	text, ok := constant.GetRawValue().(string)
	if !ok || text == "" {
		return "", false
	}
	return text, true
}

func sanitizeComment(text string) string {
	return strings.ReplaceAll(text, "*/", "* /")
}

func cCast(typ ssa.Type, expression string) string {
	name := cTypeName(typ)
	suffix := ""
	if index := strings.Index(expression, " /*"); index >= 0 {
		suffix = expression[index:]
		expression = expression[:index]
	}
	if cNeedsParens(expression) {
		return fmt.Sprintf("(%s)(%s)%s", name, expression, suffix)
	}
	return fmt.Sprintf("(%s)%s%s", name, expression, suffix)
}

func cNeedsParens(expression string) bool {
	if expression == "" {
		return false
	}
	for _, r := range expression {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' || r == '$' {
			continue
		}
		return true
	}
	return false
}

func cTypeName(typ ssa.Type) string {
	if typ == nil {
		return "void"
	}
	switch typ.String() {
	case "null", "void":
		return "void"
	case "i1":
		return "bool"
	case "i8":
		return "uint8_t"
	case "i16":
		return "uint16_t"
	case "i32":
		return "uint32_t"
	case "i64":
		return "uint64_t"
	case "int8":
		return "int8_t"
	case "int16":
		return "int16_t"
	case "int32":
		return "int32_t"
	case "int64":
		return "int64_t"
	case "uint8":
		return "uint8_t"
	case "uint16":
		return "uint16_t"
	case "uint32":
		return "uint32_t"
	case "uint64":
		return "uint64_t"
	case "size_t":
		return "size_t"
	case "char *":
		return "char *"
	case "string":
		return "const char *"
	case "i128":
		return "unsigned __int128"
	case "ptr64", "ptr32":
		return "void *"
	case "f32":
		return "float"
	case "f64":
		return "double"
	default:
		return typ.String()
	}
}

func binarySymbol(op ssa.BinaryOpcode) string {
	switch op {
	case ssa.OpAdd:
		return "+"
	case ssa.OpSub:
		return "-"
	case ssa.OpMul:
		return "*"
	case ssa.OpDiv:
		return "/"
	case ssa.OpMod:
		return "%"
	case ssa.OpAnd:
		return "&"
	case ssa.OpAndNot:
		return "& ~"
	case ssa.OpOr:
		return "|"
	case ssa.OpXor:
		return "^"
	case ssa.OpShl:
		return "<<"
	case ssa.OpShr:
		return ">>"
	case ssa.OpEq:
		return "=="
	case ssa.OpNotEq:
		return "!="
	case ssa.OpLt:
		return "<"
	case ssa.OpLtEq:
		return "<="
	case ssa.OpGt:
		return ">"
	case ssa.OpGtEq:
		return ">="
	default:
		return string(op)
	}
}

func unarySymbol(op ssa.UnaryOpcode) string {
	switch op {
	case ssa.OpNeg:
		return "-"
	case ssa.OpNot:
		return "!"
	case ssa.OpBitwiseNot:
		return "~"
	default:
		return string(op) + " "
	}
}

// invertedComparison turns the negation of a comparison into the comparison that
// says the same thing. A loop condition is often the negated test, and
// !(i >= 3) reads worse than i < 3.
func invertedComparison(value *ssa.UnOp) (string, bool) {
	if value == nil {
		return "", false
	}
	inner, ok := value.GetValueById(value.X)
	if !ok || inner == nil {
		return "", false
	}
	comparison, ok := inner.(*ssa.BinOp)
	if !ok || comparison == nil {
		return "", false
	}
	op, ok := oppositeComparison(comparison.Op)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%s %s %s", valueNameByID(comparison, comparison.X), op, valueNameByID(comparison, comparison.Y)), true
}

// oppositeComparison returns the comparison that holds when the given one does not.
func oppositeComparison(op ssa.BinaryOpcode) (string, bool) {
	switch op {
	case ssa.OpGt:
		return "<=", true
	case ssa.OpGtEq:
		return "<", true
	case ssa.OpLt:
		return ">=", true
	case ssa.OpLtEq:
		return ">", true
	case ssa.OpEq:
		return "!=", true
	case ssa.OpNotEq:
		return "==", true
	}
	return "", false
}

// negatedCondition renders the condition of the arm that the block does not take.
// A comparison inverts into the opposite comparison, which reads better than
// wrapping it in a logical not.
func negatedCondition(instruction ssa.Instruction, id int64) string {
	if instruction != nil {
		if value, ok := instruction.GetValueById(id); ok && value != nil {
			if inverted, ok := invertValue(value); ok {
				return inverted
			}
		}
	}
	return "!(" + conditionExpression(instruction, id) + ")"
}

func invertValue(value ssa.Value) (string, bool) {
	switch typed := value.(type) {
	case *ssa.BinOp:
		op, ok := oppositeComparison(typed.Op)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("%s %s %s", valueNameByID(typed, typed.X), op, valueNameByID(typed, typed.Y)), true
	case *ssa.TypeCast:
		inner, ok := typed.GetValueById(typed.Value)
		if !ok || inner == nil {
			return "", false
		}
		return invertValue(inner)
	}
	return "", false
}

// functionOf names the function an instruction belongs to, so a diagnostic can
// point at the function that produced it.
func functionOf(instruction ssa.Instruction) string {
	function := instruction.GetFunc()
	if function == nil {
		return "<unknown>"
	}
	if name := function.GetVerboseName(); name != "" {
		return name
	}
	return function.GetName()
}
