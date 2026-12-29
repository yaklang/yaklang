package csource

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	loopFlagDeclRE   = regexp.MustCompile(`^(?:static\s+|const\s+|volatile\s+)*(?:u?int(?:8|16|32|64)_t|u?intptr_t|size_t|ssize_t|void|char|short|int|long|float|double|struct\s+\w+|union\s+\w+|__reify_\w+)\b`)
	loopFlagForRE    = regexp.MustCompile(`^(?:while|for|do)\b`)
	loopFlagWhileRE  = regexp.MustCompile(`^while\s*\(`)
	loopFlagFlagName = "__reify_goto_flag"
	loopFlagAssignRE = regexp.MustCompile(`^\s*goto\s+(L_[A-Za-z0-9_]+)\s*;`)
)

type loopFlagLine struct {
	start, end, nlEnd int
	raw               string
	maskedTrim        string
	indent            string
	startDepth        int
	endDepth          int
	minDepth          int
}

type loopFlagFrame struct {
	id        int
	kind      byte
	openLine  int
	openPos   int
	closeLine int
	closePos  int
}

type loopFlagGoto struct {
	line     int
	start    int
	end      int
	name     string
	topLS    int
	frameSet map[int]bool
}

type loopFlagGroup struct {
	frameID   int
	ol, cl    int
	dl        int
	indent    string
	targets   []loopFlagTarget
	converted int
}

type loopFlagTarget struct {
	name  string
	line  int
	index int
	gotos []loopFlagGoto
}

func loopFlagCloseSuffixOK(masked string, ln loopFlagLine, closePos int) bool {
	if closePos < ln.start || closePos >= ln.end {
		return false
	}
	rest := masked[closePos+1 : ln.end]
	st := strings.TrimSpace(rest)
	if st == "" {
		return true
	}
	if !strings.HasPrefix(st, "while") {
		return false
	}
	open := strings.IndexByte(st, '(')
	if open < 0 {
		return false
	}
	depth := 0
	close := -1
	for i := open; i < len(st); i++ {
		switch st[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				close = i
			}
		}
		if close >= 0 {
			break
		}
	}
	if close < 0 {
		return false
	}
	tail := strings.TrimSpace(st[close+1:])
	if tail == "" {
		return false
	}
	if tail[0] != ';' {
		return false
	}
	return strings.TrimSpace(tail[1:]) == ""
}

// loopFlagGotoCompact returns the replacement for a goto token. It only
// accepts lines where the jump is the controlled single statement of an
// if/else-if guard or a standalone statement at a statement boundary.
func loopFlagGotoCompact(maskedLine string, g loopFlagGoto, flagName string, idx int) (string, bool) {
	// offsets relative to line in maskedLine == global line slice passed by caller
	relStart := g.start
	relEnd := g.end
	if relStart < 0 || relEnd > len(maskedLine) || relStart >= relEnd {
		return "", false
	}
	pre := maskedLine[:relStart]
	trimmedPre := strings.TrimSpace(pre)
	tail := strings.TrimSpace(maskedLine[relEnd:])
	_ = tail
	setStmt := flagName + " = " + strconv.Itoa(idx) + "; break;"
	// Guard form: if (cond) goto L; [else ...]
	last := len(strings.TrimRight(pre, " \t"))
	if last > 0 && pre[last-1] == ')' {
		open := -1
		depth := 0
		for i := last - 1; i >= 0; i-- {
			if pre[i] == ')' {
				depth++
			} else if pre[i] == '(' {
				depth--
				if depth == 0 {
					open = i
					break
				}
			}
		}
		if open > 0 {
			kw := strings.TrimSpace(pre[:open])
			okPrefix := kw == "if" || kw == "else if" || kw == "} else if" || kw == "}else if"
			if okPrefix {
				return "{ " + setStmt + " }", true
			}
		}
	}
	// Standalone: previous statement boundary immediately before goto.
	if trimmedPre == "" {
		return setStmt, true
	}
	if strings.HasSuffix(trimmedPre, ";") || strings.HasSuffix(trimmedPre, "{") || strings.HasSuffix(trimmedPre, "}") {
		// Reject a brace-less control header earlier on the same line.
		stmtStart := 0
		for i := len(pre) - 1; i >= 0; i-- {
			if pre[i] == ';' || pre[i] == '{' || pre[i] == '}' {
				stmtStart = i + 1
				break
			}
		}
		head := strings.TrimSpace(pre[stmtStart:])
		if loopFlagForRE.MatchString(head) {
			return "", false
		}
		return setStmt, true
	}
	return "", false
}

func collectReadableGotoLoopFlagEdits(e *ssaEmitter, text string) []textEdit {
	if !strings.Contains(text, "goto L_") {
		return nil
	}
	masked := cleanupCodeMasked(text, e)
	if len(masked) != len(text) {
		return nil
	}
	spans := topLevelBraceSpans(masked)
	if len(spans) == 0 {
		return nil
	}
	var lines []loopFlagLine
	var lineStarts []int
	for start := 0; start < len(text); {
		nl := strings.IndexByte(text[start:], '\n')
		end := len(text)
		nlEnd := len(text)
		if nl >= 0 {
			end = start + nl
			nlEnd = end + 1
		}
		raw := text[start:end]
		mline := masked[start:end]
		il := cleanupLineIndent(raw)
		lineStarts = append(lineStarts, start)
		lines = append(lines, loopFlagLine{
			start: start, end: end, nlEnd: nlEnd, raw: raw,
			maskedTrim: strings.TrimSpace(mline),
			indent:     raw[:il],
		})
		start = nlEnd
	}
	lineOf := func(pos int) int {
		return sort.Search(len(lineStarts), func(i int) bool { return lineStarts[i] > pos }) - 1
	}
	var frames []loopFlagFrame
	var stack []int
	var gotos []loopFlagGoto
	type ev struct {
		pos  int
		kind byte
		m    []int
	}
	for li := range lines {
		ln := &lines[li]
		ln.startDepth = len(stack)
		ln.minDepth = len(stack)
		base := ln.start
		mline := masked[base:ln.end]
		var events []ev
		for i := 0; i < len(mline); i++ {
			switch mline[i] {
			case '{':
				events = append(events, ev{pos: i, kind: '{'})
			case '}':
				events = append(events, ev{pos: i, kind: '}'})
			}
		}
		for _, m := range gotoWrapGotoRE.FindAllStringSubmatchIndex(mline, -1) {
			events = append(events, ev{pos: m[0], kind: 'g', m: m})
		}
		sort.SliceStable(events, func(i, j int) bool { return events[i].pos < events[j].pos })
		for _, e := range events {
			switch e.kind {
			case '{':
				f := loopFlagFrame{
					id:       len(frames),
					kind:     gotoWrapBraceKind(masked, base+e.pos),
					openLine: li,
					openPos:  base + e.pos,
				}
				frames = append(frames, f)
				stack = append(stack, f.id)
			case '}':
				if len(stack) > 0 {
					id := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					frames[id].closeLine = li
					frames[id].closePos = base + e.pos
					if len(stack) < ln.minDepth {
						ln.minDepth = len(stack)
					}
				}
			case 'g':
				topLS := -1
				var fset map[int]bool
				for i := len(stack) - 1; i >= 0; i-- {
					fid := stack[i]
					k := frames[fid].kind
					if k == 'l' || k == 's' {
						topLS = fid
						break
					}
				}
				gotos = append(gotos, loopFlagGoto{
					line:  li,
					start: base + e.m[0],
					end:   base + e.m[1],
					name:  mline[e.m[2]:e.m[3]],
					topLS: topLS,
				})
				_ = fset
			}
		}
		ln.endDepth = len(stack)
	}
	if len(gotos) == 0 {
		return nil
	}
	lineGotoCount := make(map[int]int)
	for _, g := range gotos {
		lineGotoCount[g.line]++
	}
	labels := make(map[string]int)
	labelLines := make(map[int]string)
	for li := range lines {
		if m := gotoWrapLabelParseRE.FindStringSubmatch(lines[li].maskedTrim); m != nil {
			labels[m[1]] = li
			labelLines[li] = m[1]
		}
	}
	var allEdits []textEdit
	for _, sp := range spans {
		if !strings.Contains(masked[sp.start:sp.end], "goto L_") {
			continue
		}
		firstLine := lineOf(sp.start)
		lastLine := lineOf(sp.end - 1)
		if firstLine < 0 || lastLine >= len(lines) || lastLine < firstLine {
			continue
		}
		spanGotos := make([]loopFlagGoto, 0)
		for _, g := range gotos {
			if g.line >= firstLine && g.line <= lastLine {
				spanGotos = append(spanGotos, g)
			}
		}
		if len(spanGotos) == 0 {
			continue
		}
		// Fill per-goto frame membership once for external-reference checks.
		frameMembers := make(map[int]map[int]bool)
		for _, g := range spanGotos {
			if frameMembers[g.line] != nil {
				continue
			}
		}
		// Precompute frames containing each goto by line: re-scan stack
		// membership from frame ranges (open/close lines).
		gotoContains := func(g loopFlagGoto, fid int) bool {
			f := frames[fid]
			return f.openLine <= g.line && (f.closeLine == 0 || g.line <= f.closeLine)
		}
		refsByName := make(map[string][]loopFlagGoto)
		for _, g := range spanGotos {
			refsByName[g.name] = append(refsByName[g.name], g)
		}
		// Candidate loop frames touched by gotos in this span.
		frameTargets := make(map[int]map[string][]loopFlagGoto)
		for _, g := range spanGotos {
			if g.topLS < 0 || g.topLS >= len(frames) {
				continue
			}
			f := frames[g.topLS]
			if f.kind != 'l' || f.closeLine <= f.openLine || f.closeLine <= 0 {
				continue
			}
			ll, ok := labels[g.name]
			if !ok || ll <= f.closeLine || ll > lastLine {
				continue
			}
			if lineGotoCount[g.line] != 1 {
				continue
			}
			if _, ok := loopFlagGotoCompact(masked[lines[g.line].start:lines[g.line].end], loopFlagGoto{
				start: g.start - lines[g.line].start,
				end:   g.end - lines[g.line].start,
			}, loopFlagFlagName, 1); !ok {
				continue
			}
			if frameTargets[f.id] == nil {
				frameTargets[f.id] = make(map[string][]loopFlagGoto)
			}
			frameTargets[f.id][g.name] = append(frameTargets[f.id][g.name], g)
		}
		spanEdits := []textEdit{}
		convertedAny := false
		frameIDs := make([]int, 0, len(frameTargets))
		for fid := range frameTargets {
			frameIDs = append(frameIDs, fid)
		}
		sort.Slice(frameIDs, func(i, j int) bool {
			return frames[frameIDs[i]].openPos < frames[frameIDs[j]].openPos
		})
		for _, fid := range frameIDs {
			byTarget := frameTargets[fid]
			f := frames[fid]
			ol, cl := f.openLine, f.closeLine
			if ol < firstLine || cl > lastLine || ol >= len(lines) || cl >= len(lines) {
				continue
			}
			openTrim := lines[ol].maskedTrim
			if strings.HasPrefix(openTrim, "}") || strings.HasPrefix(openTrim, "else") || !loopFlagForRE.MatchString(openTrim) {
				continue
			}
			if lines[ol].endDepth != lines[ol].startDepth+1 {
				continue
			}
			dl := lines[ol].startDepth
			if !loopFlagCloseSuffixOK(masked, lines[cl], f.closePos) {
				continue
			}
			if lines[cl].endDepth != dl {
				continue
			}
			// Validate every target label context.
			var order []string
			for name := range byTarget {
				ll, ok := labels[name]
				if !ok || ll <= cl || ll > lastLine {
					delete(byTarget, name)
					continue
				}
				if lines[ll].startDepth != dl || lines[ll].endDepth != dl {
					delete(byTarget, name)
					continue
				}
				// Reject targets referenced from outside this loop.
				ext := false
				for _, ref := range refsByName[name] {
					if !gotoContains(ref, fid) {
						ext = true
						break
					}
				}
				if ext {
					delete(byTarget, name)
					continue
				}
				order = append(order, name)
			}
			if len(order) == 0 {
				continue
			}
			sort.Slice(order, func(i, j int) bool { return labels[order[i]] < labels[order[j]] })
			lastLL := labels[order[len(order)-1]]
			bad := false
			for k := cl; k < lastLL; k++ {
				if lines[k].minDepth < dl {
					bad = true
					break
				}
			}
			if bad {
				continue
			}
			for k := cl + 1; k < lastLL; k++ {
				t := lines[k].maskedTrim
				if t == "" {
					continue
				}
				if strings.HasPrefix(t, "case ") || strings.HasPrefix(t, "default:") || strings.HasPrefix(t, "#") {
					bad = true
					break
				}
				if loopFlagDeclRE.MatchString(t) {
					bad = true
					break
				}
				if strings.Contains(t, loopFlagFlagName) {
					bad = true
					break
				}
			}
			if bad {
				continue
			}
			// Build target list with indices and validate source lines once more.
			targets := make([]loopFlagTarget, 0, len(order))
			totalConv := 0
			for i, name := range order {
				gotosFor := byTarget[name]
				var conv []loopFlagGoto
				for _, g := range gotosFor {
					if _, ok := loopFlagGotoCompact(masked[lines[g.line].start:lines[g.line].end], loopFlagGoto{
						start: g.start - lines[g.line].start,
						end:   g.end - lines[g.line].start,
					}, loopFlagFlagName, i+1); !ok {
						continue
					}
					conv = append(conv, g)
				}
				if len(conv) == 0 {
					continue
				}
				targets = append(targets, loopFlagTarget{name: name, line: labels[name], index: len(targets) + 1, gotos: conv})
				totalConv += len(conv)
			}
			if len(targets) == 0 {
				continue
			}
			// Re-sort indexes after dropping empty targets.
			for i := range targets {
				targets[i].index = i + 1
			}
			g := loopFlagGroup{frameID: fid, ol: ol, cl: cl, dl: dl, indent: lines[ol].indent, targets: targets, converted: totalConv}
			_ = g
			// Edits for conversions and segment wrappers.
			for ti := range targets {
				tgt := &targets[ti]
				for _, gg := range tgt.gotos {
					rep, ok := loopFlagGotoCompact(masked[lines[gg.line].start:lines[gg.line].end], loopFlagGoto{
						start: gg.start - lines[gg.line].start,
						end:   gg.end - lines[gg.line].start,
					}, loopFlagFlagName, tgt.index)
					if !ok {
						continue
					}
					spanEdits = append(spanEdits, textEdit{start: gg.start, end: gg.end, text: rep})
				}
				segStart := cl + 1
				if ti > 0 {
					segStart = targets[ti-1].line + 1
				}
				segEnd := tgt.line
				hasCode := false
				minIndent := -1
				for k := segStart; k < segEnd; k++ {
					if lines[k].maskedTrim != "" {
						hasCode = true
						if ind := cleanupLineIndent(lines[k].raw); minIndent < 0 || ind < minIndent {
							minIndent = ind
						}
					}
				}
				if hasCode && segStart < segEnd {
					segIndent := lines[ol].indent
					if minIndent >= 0 && minIndent < len(segIndent) {
						segIndent = segIndent[:minIndent]
					}
					cond := segIndent + "if (" + loopFlagFlagName + " < " + strconv.Itoa(tgt.index) + ") {\n"
					spanEdits = append(spanEdits, textEdit{start: lines[segStart].start, end: lines[segStart].start, text: cond})
					for k := segStart; k < segEnd; k++ {
						if lines[k].maskedTrim == "" {
							continue
						}
						spanEdits = append(spanEdits, textEdit{start: lines[k].start, end: lines[k].start, text: "    "})
					}
					spanEdits = append(spanEdits, textEdit{start: lines[segEnd].start, end: lines[segEnd].start, text: segIndent + "}\n"})
				}
			}
			// Reset flag after the last target label.
			lastTarget := targets[len(targets)-1]
			resetAt := lines[lastTarget.line].nlEnd
			if resetAt > len(text) || resetAt < lines[lastTarget.line].end {
				resetAt = lines[lastTarget.line].end
			}
			spanEdits = append(spanEdits, textEdit{start: resetAt, end: resetAt, text: lines[ol].indent + loopFlagFlagName + " = 0;\n"})
			// Reset flag before entering the loop.
			spanEdits = append(spanEdits, textEdit{start: lines[ol].start, end: lines[ol].start, text: lines[ol].indent + loopFlagFlagName + " = 0;\n"})
			convertedAny = true
		}
		if !convertedAny {
			continue
		}
		if !strings.Contains(text[sp.start:sp.end], loopFlagFlagName) {
			decl := "\n    uint8_t " + loopFlagFlagName + " = 0;"
			if sp.start+1 < len(text) && text[sp.start+1] != '\n' {
				decl += "\n"
			}
			spanEdits = append(spanEdits, textEdit{start: sp.start + 1, end: sp.start + 1, text: decl})
		}
		allEdits = append(allEdits, spanEdits...)
	}
	return allEdits
}

// collectReadableGotoDirectBreakEdits replaces a goto that jumps to the label
// immediately after its innermost enclosing loop or switch with break. The
// closing line must not carry trailing code so the break lands at the label.
func collectReadableGotoDirectBreakEdits(e *ssaEmitter, text string) []textEdit {
	if !strings.Contains(text, "goto L_") {
		return nil
	}
	masked := cleanupCodeMasked(text, e)
	if len(masked) != len(text) {
		return nil
	}
	spans := topLevelBraceSpans(masked)
	if len(spans) == 0 {
		return nil
	}
	var lines []loopFlagLine
	var lineStarts []int
	for start := 0; start < len(text); {
		nl := strings.IndexByte(text[start:], '\n')
		end := len(text)
		nlEnd := len(text)
		if nl >= 0 {
			end = start + nl
			nlEnd = end + 1
		}
		raw := text[start:end]
		il := cleanupLineIndent(raw)
		lineStarts = append(lineStarts, start)
		lines = append(lines, loopFlagLine{
			start: start, end: end, nlEnd: nlEnd, raw: raw,
			maskedTrim: strings.TrimSpace(masked[start:end]),
			indent:     raw[:il],
		})
		start = nlEnd
	}
	var frames []loopFlagFrame
	var stack []int
	var gotos []loopFlagGoto
	type ev struct {
		pos  int
		kind byte
		m    []int
	}
	for li := range lines {
		ln := &lines[li]
		ln.startDepth = len(stack)
		base := ln.start
		mline := masked[base:ln.end]
		var events []ev
		for i := 0; i < len(mline); i++ {
			switch mline[i] {
			case '{':
				events = append(events, ev{pos: i, kind: '{'})
			case '}':
				events = append(events, ev{pos: i, kind: '}'})
			}
		}
		for _, m := range gotoWrapGotoRE.FindAllStringSubmatchIndex(mline, -1) {
			events = append(events, ev{pos: m[0], kind: 'g', m: m})
		}
		sort.SliceStable(events, func(i, j int) bool { return events[i].pos < events[j].pos })
		for _, e := range events {
			switch e.kind {
			case '{':
				f := loopFlagFrame{
					id:       len(frames),
					kind:     gotoWrapBraceKind(masked, base+e.pos),
					openLine: li,
					openPos:  base + e.pos,
				}
				frames = append(frames, f)
				stack = append(stack, f.id)
			case '}':
				if len(stack) > 0 {
					id := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					frames[id].closeLine = li
					frames[id].closePos = base + e.pos
				}
			case 'g':
				topLS := -1
				for i := len(stack) - 1; i >= 0; i-- {
					fid := stack[i]
					k := frames[fid].kind
					if k == 'l' || k == 's' {
						topLS = fid
						break
					}
				}
				gotos = append(gotos, loopFlagGoto{
					line:  li,
					start: base + e.m[0],
					end:   base + e.m[1],
					name:  mline[e.m[2]:e.m[3]],
					topLS: topLS,
				})
			}
		}
		ln.endDepth = len(stack)
	}
	if len(gotos) == 0 {
		return nil
	}
	labels := make(map[string]int)
	for li := range lines {
		if m := gotoWrapLabelParseRE.FindStringSubmatch(lines[li].maskedTrim); m != nil {
			labels[m[1]] = li
		}
	}
	lineGotos := make(map[int]int)
	for _, g := range gotos {
		lineGotos[g.line]++
	}
	var edits []textEdit
	for _, g := range gotos {
		if lineGotos[g.line] != 1 || g.topLS < 0 || g.topLS >= len(frames) {
			continue
		}
		f := frames[g.topLS]
		if (f.kind != 'l' && f.kind != 's') || f.closeLine <= f.openLine || f.closeLine <= 0 {
			continue
		}
		ll, ok := labels[g.name]
		if !ok || ll <= f.closeLine || ll >= len(lines) {
			continue
		}
		// Only blank/comment lines may separate the closing brace and label.
		blankBetween := true
		for k := f.closeLine + 1; k < ll; k++ {
			if lines[k].maskedTrim != "" {
				blankBetween = false
				break
			}
		}
		if !blankBetween {
			continue
		}
		dl := lines[f.openLine].startDepth
		if lines[f.closeLine].endDepth != dl {
			continue
		}
		if lines[ll].startDepth != dl || lines[ll].endDepth != dl {
			continue
		}
		rest := strings.TrimSpace(masked[f.closePos+1 : lines[f.closeLine].end])
		if f.kind == 's' {
			if rest != "" {
				continue
			}
		} else if !loopFlagCloseSuffixOK(masked, lines[f.closeLine], f.closePos) {
			continue
		}
		if lines[f.openLine].startDepth < 0 {
			continue
		}
		edits = append(edits, textEdit{start: g.start, end: g.end, text: "break;"})
	}
	_ = spans
	return edits
}
