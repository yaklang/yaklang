package csource

import (
	"regexp"
	"sort"
	"strings"
)

var lowMaskCopy = regexp.MustCompile(`^\((v[0-9]+) & 0x(ff|ffff|ffffffff)ULL\)$`)

// A bitwise AND with a numeric literal cannot take a local's address.
func mayTakeAddress(line string) bool {
	for {
		_, rest, ok := strings.Cut(line, "&")
		if !ok {
			return false
		}
		if !strings.HasPrefix(rest, " 0x") {
			return true
		}
		line = rest
	}
}

// A saved result can go straight to its final destination if both variables
// are ordinary scalar temporaries. Use the actual declaration spellings:
// inlining, type selection and phi coalescing have all finished by now.
func (e *ssaEmitter) copyTemporaries(lines []string) (map[string]string, map[string][]int) {
	types := make(map[string]string)
	for _, name := range e.written {
		t := e.declNameTypes[name]
		if _, ok := parseValueName(name); ok && copyScalar(t) && !e.isParamName(name) {
			types[name] = Declare(t, "")
		}
	}
	for _, local := range e.locals {
		delete(types, local.Name)
	}
	// Do not touch names whose address might escape. Treat wrapped expressions,
	// comments, fields and quoted text conservatively, even outside the interval.
	uses := make(map[string][]int)
	start := 0
	wrapped := false
	for _, line := range lines {
		text := strings.TrimSpace(line)
		continuation := wrapped
		wrapped = !strings.HasSuffix(text, ";") && !strings.HasSuffix(text, "{") && !strings.HasSuffix(text, "}") && !strings.HasSuffix(text, "*/")
		ambiguous := continuation || wrapped || mayTakeAddress(line) || strings.ContainsAny(line, "\"'") || strings.Contains(line, "/*") || strings.Contains(line, "//")
		var match valueNameScanner
		for match.next(line) {
			name := line[match.start:match.end]
			if types[name] == "" {
				continue
			}
			if ambiguous || strings.HasSuffix(line[:match.start], ".") || strings.HasSuffix(line[:match.start], "->") {
				delete(types, name)
				continue
			}
			uses[name] = append(uses[name], start+match.start)
		}
		start += len(line)
	}
	return types, uses
}

func straightStatement(text string) bool {
	first, _, _ := strings.Cut(text, " ")
	switch first {
	case "if", "while", "for", "switch", "goto", "return", "return;", "break;", "continue;":
		return false
	}
	return strings.HasSuffix(text, ";") && !strings.ContainsAny(text[:len(text)-1], ";{}:")
}

// directPhiWrites retains the definition and the evaluation order. Rewrite
// intermediate readers only if the entire lifetime is straight-line code and
// the destination does not appear before the final copy in that interval.
func (e *ssaEmitter) directPhiWrites(firstRange int) {
	if len(e.copySites) == 0 {
		return
	}
	body := e.body.String()
	lines := strings.SplitAfter(body, "\n")
	types, uses := e.copyTemporaries(lines)
	var edits []textEdit
	targets := map[string]bool{}
	start, segment := 0, 0
	for _, line := range lines {
		off := start
		start += len(line)
		text := strings.TrimSpace(line)
		if strings.HasPrefix(text, "/*") && strings.HasSuffix(text, "*/") {
			continue
		}
		if !straightStatement(text) {
			segment = start
			continue
		}
		dst, src, ok := strings.Cut(text[:len(text)-1], " = ")
		masked := false
		if match := lowMaskCopy.FindStringSubmatch(src); match != nil {
			src, masked = match[1], true
		}
		if !ok || dst == src || types[src] == "" || types[src] != types[dst] || targets[src] {
			continue
		}
		locs := uses[src]
		if len(locs) < 2 || locs[0] < segment || locs[len(locs)-1] >= start {
			continue
		}
		// First use must be the complete left-hand side, with no self read.
		left := body[segment:locs[0]]
		if strings.TrimSpace(left[strings.LastIndexByte(left, '\n')+1:]) != "" || !strings.HasPrefix(body[locs[0]:], src+" = ") || !strings.Contains(body[locs[0]:locs[1]], "\n") {
			continue
		}
		idx := sort.SearchInts(uses[dst], locs[0])
		if idx == len(uses[dst]) || uses[dst][idx] < off {
			continue
		}
		for _, pos := range locs[:len(locs)-1] {
			edits = append(edits, textEdit{start: pos, end: pos + len(src), text: dst})
		}
		if masked {
			// Keep the truncation at the original statement. Earlier
			// readers still need the unmasked value.
			pos := locs[len(locs)-1]
			edits = append(edits, textEdit{start: pos, end: pos + len(src), text: dst})
		} else {
			// The definition now performs the copy. Keep its instruction
			// together with the original value on that statement.
			for i := firstRange; i < len(e.sourceRanges); i++ {
				r := &e.sourceRanges[i]
				if r.origin.ID != 0 && r.start >= off && r.end <= start && r.start < r.end {
					r.start, r.end = locs[0], locs[0]+len(src)
				}
			}
			edits = append(edits, textEdit{start: off, end: start})
		}
		// No later copy may rename a destination or introduce a removed source.
		targets[dst] = true
		delete(types, src)
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	e.editBody(firstRange, edits)
}
