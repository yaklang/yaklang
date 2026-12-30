package csource

import (
	"sort"
	"strconv"
	"strings"
)

type gotoWrapLine struct {
	start, end, nlEnd int
	raw               string
	maskedTrim        string
	indent            string
	startDepth        int
	endDepth          int
	minDepth          int
	nestStart         int
}

type gotoWrapOcc struct {
	line            int
	start, end      int
	name            string
	stack           string
	cont            bool
	nearestLoopLine int
	nearestLoopKind byte
}

type gotoWrapCandidate struct {
	hdrLine   int
	labelLine int
	indent    string
	converted []gotoWrapOcc
	rewrites  []gotoWrapOcc
	score     int
}

// gotoWrapBraceKind classifies the block opened at bracePos. Only loop and
// switch blocks affect the break/continue safety checks; everything else is
// treated as an ordinary block/if.
func gotoWrapBraceKind(masked string, bracePos int) byte {
	start := bracePos - 512
	if start < 0 {
		start = 0
	}
	// Walk back to the current statement start, keeping semicolons inside
	// parentheses (for headers) from cutting the keyword off.
	nest := 0
	cut := start
	for i := bracePos - 1; i >= start; i-- {
		switch masked[i] {
		case ')', ']':
			nest++
		case '(', '[':
			if nest > 0 {
				nest--
			}
		case ';', '{', '}':
			if nest == 0 {
				cut = i + 1
				i = -1
			}
		}
	}
	prefix := masked[cut:bracePos]
	for i := len(prefix); i > 0; {
		for i > 0 && !isIdentByte(prefix[i-1]) {
			i--
		}
		if i == 0 {
			break
		}
		j := i
		for j > 0 && isIdentByte(prefix[j-1]) {
			j--
		}
		switch prefix[j:i] {
		case "switch":
			return 's'
		case "for", "while", "do":
			return 'l'
		case "if", "else":
			return 'i'
		}
		i = j
	}
	return 'b'
}

func gotoWrapLineOf(pos int, starts []int) int {
	return sort.Search(len(starts), func(i int) bool { return starts[i] > pos }) - 1
}

func gotoWrapLoopStartWord(t string) bool {
	for _, word := range [...]string{"for", "while", "do", "switch"} {
		if strings.HasPrefix(t, word) {
			if len(t) == len(word) || !isIdentByte(t[len(word)]) {
				return true
			}
		}
	}
	return false
}

func gotoWrapSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

func gotoWrapParseLabel(s string) (string, bool) {
	if len(s) < 4 || s[0] != 'L' || s[1] != '_' {
		return "", false
	}
	i := 2
	for i < len(s) && isIdentByte(s[i]) {
		i++
	}
	if i == 2 {
		return "", false
	}
	name := s[:i]
	for i < len(s) && gotoWrapSpace(s[i]) {
		i++
	}
	if i >= len(s) || s[i] != ':' {
		return "", false
	}
	i++
	for i < len(s) && gotoWrapSpace(s[i]) {
		i++
	}
	if i < len(s) && s[i] == ';' {
		i++
	}
	for i < len(s) && gotoWrapSpace(s[i]) {
		i++
	}
	return name, i == len(s)
}

func gotoWrapParseGotoAt(line string, i int) (end, nameStart, nameEnd int, ok bool) {
	p := i + 4
	if p >= len(line) || !gotoWrapSpace(line[p]) {
		return 0, 0, 0, false
	}
	for p < len(line) && gotoWrapSpace(line[p]) {
		p++
	}
	if p+2 > len(line) || line[p] != 'L' || line[p+1] != '_' {
		return 0, 0, 0, false
	}
	nameStart = p
	p += 2
	nameEnd = p
	for p < len(line) && isIdentByte(line[p]) {
		p++
		nameEnd = p
	}
	if nameEnd == nameStart+2 {
		return 0, 0, 0, false
	}
	for p < len(line) && gotoWrapSpace(line[p]) {
		p++
	}
	if p >= len(line) || line[p] != ';' {
		return 0, 0, 0, false
	}
	return p + 1, nameStart, nameEnd, true
}

func gotoWrapParseCtrlAt(line string, i int) (end int, cont, ok bool) {
	word := "break"
	if line[i] == 'c' {
		word = "continue"
	}
	p := i + len(word)
	if p > len(line) || line[i:p] != word {
		return 0, false, false
	}
	for p < len(line) && gotoWrapSpace(line[p]) {
		p++
	}
	if p >= len(line) || line[p] != ';' {
		return 0, false, false
	}
	return p + 1, word == "continue", true
}

func gotoWrapParseWhile0(s string) (int, bool) {
	for off := 0; off < len(s); {
		idx := strings.Index(s[off:], "while")
		if idx < 0 {
			return 0, false
		}
		start := off + idx
		p := start + 5
		if p < len(s) {
			for p < len(s) && gotoWrapSpace(s[p]) {
				p++
			}
			if p < len(s) && s[p] == '(' {
				p++
				for p < len(s) && gotoWrapSpace(s[p]) {
					p++
				}
				if p < len(s) && s[p] == '0' {
					p++
					for p < len(s) && gotoWrapSpace(s[p]) {
						p++
					}
					if p < len(s) && s[p] == ')' {
						p++
						for p < len(s) && gotoWrapSpace(s[p]) {
							p++
						}
						if p < len(s) && s[p] == ';' {
							return p + 1, true
						}
					}
				}
			}
		}
		off = start + 1
	}
	return 0, false
}

func gotoWrapSameDepthHeaderOK(lines []gotoWrapLine, hdr, firstLine int) bool {
	t := lines[hdr].maskedTrim
	if t == "" || strings.HasPrefix(t, "}") || strings.HasPrefix(t, "else") ||
		strings.HasPrefix(t, "case ") || strings.HasPrefix(t, "default:") ||
		gotoWrapLoopStartWord(t) {
		return false
	}
	for k := hdr - 1; k >= firstLine; k-- {
		pt := lines[k].maskedTrim
		if pt == "" {
			continue
		}
		last := pt[len(pt)-1]
		return last == ';' || last == '{' || last == '}' || last == ':'
	}
	return true
}

// collectReadableGotoBlockWrapEdits turns forward outward gotos into break
// statements by wrapping the skipped region in a do { ... } while (0) block.
// It only considers regions whose crossed braces contain no loop or switch
// and rejects regions that contain break/continue statements targeting an
// enclosing loop or switch.
func collectReadableGotoBlockWrapEdits(e *ssaEmitter, text string) []textEdit {
	if !strings.Contains(text, "goto L_") || !strings.Contains(text, ": ;") {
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
	lineCap := strings.Count(text, "\n") + 1
	lines := make([]gotoWrapLine, 0, lineCap)
	lineStarts := make([]int, 0, lineCap)
	var stack []byte
	nest := 0
	for start := 0; start < len(text); {
		nl := strings.IndexByte(text[start:], '\n')
		end := len(text)
		nlEnd := len(text)
		if nl >= 0 {
			end = start + nl
			nlEnd = end + 1
		}
		raw := text[start:end]
		maskedLine := masked[start:end]
		indentLen := cleanupLineIndent(raw)
		lineStarts = append(lineStarts, start)
		lines = append(lines, gotoWrapLine{
			start:      start,
			end:        end,
			nlEnd:      nlEnd,
			raw:        raw,
			maskedTrim: strings.TrimSpace(maskedLine),
			indent:     raw[:indentLen],
			startDepth: len(stack),
			nestStart:  nest,
		})
		start = nlEnd
	}
	var gotos []gotoWrapOcc
	var ctrls []gotoWrapOcc
	var stackLines []int
	wrapperCloseLine := make(map[int]int)
	wrapperExitOff := make(map[int]int)
	type lineEvent struct {
		pos  int
		kind byte
		m    []int
	}
	for li := range lines {
		ln := &lines[li]
		ln.startDepth = len(stack)
		ln.minDepth = len(stack)
		ln.nestStart = nest
		base := ln.start
		maskedLine := masked[base:ln.end]
		for i := 0; i < len(maskedLine); {
			c := maskedLine[i]
			switch c {
			case '{':
				kind := gotoWrapBraceKind(masked, base+i)
				stack = append(stack, kind)
				stackLines = append(stackLines, li)
				i++
			case '}':
				if len(stack) > 0 {
					kind := stack[len(stack)-1]
					openLine := stackLines[len(stackLines)-1]
					stack = stack[:len(stack)-1]
					stackLines = stackLines[:len(stackLines)-1]
					if kind == 'l' {
						if rel, ok := gotoWrapParseWhile0(maskedLine[i+1:]); ok {
							wrapperCloseLine[openLine] = li
							wrapperExitOff[openLine] = base + i + 1 + rel
						}
					}
					if len(stack) < ln.minDepth {
						ln.minDepth = len(stack)
					}
				}
				i++
			case 'g':
				if (i == 0 || !isIdentByte(maskedLine[i-1])) && strings.HasPrefix(maskedLine[i:], "goto") {
					if end, ns, ne, ok := gotoWrapParseGotoAt(maskedLine, i); ok {
						gotos = append(gotos, gotoWrapOcc{
							line:  li,
							start: base + i,
							end:   base + end,
							name:  maskedLine[ns:ne],
							stack: string(stack),
						})
						i = end
						continue
					}
				}
				i++
			case 'b', 'c':
				if i == 0 || !isIdentByte(maskedLine[i-1]) {
					if end, cont, ok := gotoWrapParseCtrlAt(maskedLine, i); ok {
						nearestLine := 0
						var nearestKind byte
						for si := len(stack) - 1; si >= 0; si-- {
							if stack[si] == 'l' || stack[si] == 's' {
								nearestLine = stackLines[si]
								nearestKind = stack[si]
								break
							}
						}
						ctrls = append(ctrls, gotoWrapOcc{
							line:            li,
							start:           base + i,
							end:             base + end,
							stack:           string(stack),
							cont:            cont,
							nearestLoopLine: nearestLine,
							nearestLoopKind: nearestKind,
						})
						i = end
						continue
					}
				}
				i++
			default:
				i++
			}
		}
		ln.endDepth = len(stack)
		nest += strings.Count(maskedLine, "(") - strings.Count(maskedLine, ")")
		nest += strings.Count(maskedLine, "[") - strings.Count(maskedLine, "]")
		if nest < 0 {
			nest = 0
		}
	}
	if len(gotos) == 0 {
		return nil
	}
	var allEdits []textEdit
	for _, sp := range spans {
		if !strings.Contains(masked[sp.start:sp.end], "goto L_") {
			continue
		}
		firstLine := gotoWrapLineOf(sp.start, lineStarts)
		lastLine := gotoWrapLineOf(sp.end-1, lineStarts)
		if firstLine < 0 || lastLine >= len(lines) || lastLine < firstLine {
			continue
		}
		byName := make(map[string][]gotoWrapOcc)
		for _, g := range gotos {
			if g.line >= firstLine && g.line <= lastLine {
				byName[g.name] = append(byName[g.name], g)
			}
		}
		if len(byName) == 0 {
			continue
		}
		var spanCtrls []gotoWrapOcc
		for _, c := range ctrls {
			if c.line >= firstLine && c.line <= lastLine {
				spanCtrls = append(spanCtrls, c)
			}
		}
		labels := make(map[string]int)
		for li := firstLine; li <= lastLine; li++ {
			if name, ok := gotoWrapParseLabel(lines[li].maskedTrim); ok {
				labels[name] = li
			}
		}
		var cands []gotoWrapCandidate
		for name, ll := range labels {
			refs := byName[name]
			if len(refs) == 0 {
				continue
			}
			dt := lines[ll].startDepth
			hasDeep := false
			srcLine := -1
			for _, g := range refs {
				if g.line < ll && len(g.stack) >= dt && !strings.ContainsAny(g.stack[dt:], "ls") {
					if len(g.stack) > dt {
						hasDeep = true
					}
					if srcLine < 0 || g.line < srcLine {
						srcLine = g.line
					}
				}
			}
			if srcLine < 0 {
				continue
			}
			hdr := -1
			inlineHdr := false
			sameLineHeader := lines[srcLine].startDepth == dt && gotoWrapSameDepthHeaderOK(lines, srcLine, firstLine)
			if !hasDeep {
				if !sameLineHeader {
					continue
				}
				hdr = srcLine
				inlineHdr = true
			} else if sameLineHeader || (lines[srcLine].startDepth == dt && lines[srcLine].endDepth > dt) {
				hdr = srcLine
				inlineHdr = sameLineHeader
			} else {
				for k := srcLine - 1; k >= firstLine; k-- {
					if lines[k].startDepth < dt {
						break
					}
					if lines[k].startDepth == dt && lines[k].endDepth > dt {
						hdr = k
						break
					}
				}
			}
			if hdr < 0 || hdr >= ll {
				continue
			}
			if !inlineHdr {
				for hdr > firstLine && lines[hdr].nestStart > 0 && lines[hdr-1].startDepth == dt {
					hdr--
				}
			}
			if lines[hdr].startDepth != dt {
				continue
			}
			if hasDeep && !inlineHdr && lines[hdr].endDepth <= dt {
				continue
			}
			converted := make([]gotoWrapOcc, 0, len(refs))
			for _, g := range refs {
				if g.line < hdr || g.line >= ll {
					continue
				}
				if len(g.stack) < dt || strings.ContainsAny(g.stack[dt:], "ls") {
					continue
				}
				converted = append(converted, g)
			}
			if len(converted) == 0 {
				continue
			}
			unsafe := false
			for k := hdr; k < ll; k++ {
				if lines[k].minDepth < dt {
					unsafe = true
					break
				}
			}
			if unsafe {
				continue
			}
			var rewrites []gotoWrapOcc
			for _, c := range spanCtrls {
				if c.line < hdr || c.line >= ll {
					continue
				}
				cut := ""
				if dt < len(c.stack) {
					cut = c.stack[dt:]
				}
				if c.cont {
					if !strings.Contains(cut, "l") {
						unsafe = true
						break
					}
				} else if !strings.ContainsAny(cut, "ls") {
					if c.nearestLoopKind == 'l' {
						if _, ok := wrapperCloseLine[c.nearestLoopLine]; ok {
							rewrites = append(rewrites, c)
							continue
						}
					}
					unsafe = true
					break
				}
			}
			if unsafe || len(converted) <= len(rewrites) {
				continue
			}
			cands = append(cands, gotoWrapCandidate{
				hdrLine:   hdr,
				labelLine: ll,
				indent:    lines[hdr].indent,
				converted: converted,
				rewrites:  rewrites,
				score:     len(converted) - len(rewrites),
			})
		}
		if len(cands) == 0 {
			continue
		}
		sort.SliceStable(cands, func(i, j int) bool {
			if cands[i].score != cands[j].score {
				return cands[i].score > cands[j].score
			}
			if cands[i].hdrLine != cands[j].hdrLine {
				return cands[i].hdrLine < cands[j].hdrLine
			}
			return cands[i].labelLine < cands[j].labelLine
		})
		type interval struct{ start, end int }
		var chosen []interval
		usedLabels := make(map[string]bool)
		for _, ln := range lines {
			if name, ok := gotoWrapParseLabel(ln.maskedTrim); ok {
				usedLabels[name] = true
			}
		}
		wrapperLabel := make(map[int]string)
		exitInserted := make(map[int]bool)
		labelSeq := 0
		labelForWrapper := func(openLine int) string {
			if lbl, ok := wrapperLabel[openLine]; ok {
				return lbl
			}
			closeLine := wrapperCloseLine[openLine]
			exitOff := wrapperExitOff[openLine]
			lbl := ""
			if closeLine >= 0 && closeLine < len(lines) {
				rest := ""
				if exitOff >= lines[closeLine].start && exitOff <= lines[closeLine].end {
					rest = strings.TrimSpace(masked[exitOff:lines[closeLine].end])
				}
				if rest == "" && closeLine+1 < len(lines) {
					if name, ok := gotoWrapParseLabel(lines[closeLine+1].maskedTrim); ok {
						lbl = name
					}
				}
			}
			if lbl == "" {
				for {
					labelSeq++
					cand := "L_zrw_" + strconv.Itoa(labelSeq)
					if !usedLabels[cand] {
						lbl = cand
						usedLabels[cand] = true
						break
					}
				}
				if !exitInserted[exitOff] {
					exitInserted[exitOff] = true
					txt := "\n" + lbl + ": ;\n"
					if exitOff < len(text) && text[exitOff] == '\n' {
						txt = "\n" + lbl + ": ;"
					}
					allEdits = append(allEdits, textEdit{start: exitOff, end: exitOff, text: txt})
				}
			}
			wrapperLabel[openLine] = lbl
			return lbl
		}
		for _, c := range cands {
			overlap := false
			for _, iv := range chosen {
				if c.hdrLine < iv.end && iv.start < c.labelLine {
					overlap = true
					break
				}
			}
			if overlap {
				continue
			}
			chosen = append(chosen, interval{c.hdrLine, c.labelLine})
			allEdits = append(allEdits, textEdit{
				start: lines[c.hdrLine].start,
				end:   lines[c.hdrLine].start,
				text:  c.indent + "do {\n    ",
			})
			for k := c.hdrLine + 1; k < c.labelLine; k++ {
				if strings.TrimSpace(lines[k].raw) == "" {
					continue
				}
				allEdits = append(allEdits, textEdit{
					start: lines[k].start,
					end:   lines[k].start,
					text:  "    ",
				})
			}
			allEdits = append(allEdits, textEdit{
				start: lines[c.labelLine].start,
				end:   lines[c.labelLine].start,
				text:  c.indent + "} while (0);\n",
			})
			for _, g := range c.converted {
				allEdits = append(allEdits, textEdit{
					start: g.start,
					end:   g.end,
					text:  "break;",
				})
			}
			for _, ctrl := range c.rewrites {
				lbl := labelForWrapper(ctrl.nearestLoopLine)
				allEdits = append(allEdits, textEdit{
					start: ctrl.start,
					end:   ctrl.end,
					text:  "goto " + lbl + ";",
				})
			}
		}
	}
	return allEdits
}
