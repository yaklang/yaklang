package csource

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	gotoWrapLabelParseRE = regexp.MustCompile(`^(L_[A-Za-z0-9_]+)\s*:\s*;?\s*$`)
	gotoWrapGotoRE       = regexp.MustCompile(`\bgoto\s+(L_[A-Za-z0-9_]+)\s*;`)
	gotoWrapCtrlRE       = regexp.MustCompile(`\b(break|continue)\s*;`)
	gotoWrapKeywordRE    = regexp.MustCompile(`\b(switch|for|while|do|if|else)\b`)
	gotoWrapWhile0RE     = regexp.MustCompile(`while\s*\(\s*0\s*\)\s*;`)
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
	matches := gotoWrapKeywordRE.FindAllString(prefix, -1)
	if len(matches) == 0 {
		return 'b'
	}
	switch matches[len(matches)-1] {
	case "switch":
		return 's'
	case "for", "while", "do":
		return 'l'
	case "if", "else":
		return 'i'
	}
	return 'b'
}

func gotoWrapLineOf(pos int, starts []int) int {
	return sort.Search(len(starts), func(i int) bool { return starts[i] > pos }) - 1
}

var gotoWrapLoopStartRE = regexp.MustCompile(`^(for|while|do|switch)\b`)

func gotoWrapSameDepthHeaderOK(lines []gotoWrapLine, hdr, firstLine int) bool {
	t := lines[hdr].maskedTrim
	if t == "" || strings.HasPrefix(t, "}") || strings.HasPrefix(t, "else") ||
		strings.HasPrefix(t, "case ") || strings.HasPrefix(t, "default:") ||
		gotoWrapLoopStartRE.MatchString(t) {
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
	var lines []gotoWrapLine
	var lineStarts []int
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
		var events []lineEvent
		for i := 0; i < len(maskedLine); i++ {
			switch maskedLine[i] {
			case '{':
				events = append(events, lineEvent{pos: i, kind: '{'})
			case '}':
				events = append(events, lineEvent{pos: i, kind: '}'})
			}
		}
		for _, m := range gotoWrapGotoRE.FindAllStringSubmatchIndex(maskedLine, -1) {
			events = append(events, lineEvent{pos: m[0], kind: 'g', m: m})
		}
		for _, m := range gotoWrapCtrlRE.FindAllStringSubmatchIndex(maskedLine, -1) {
			events = append(events, lineEvent{pos: m[0], kind: 'c', m: m})
		}
		sort.SliceStable(events, func(i, j int) bool { return events[i].pos < events[j].pos })
		for _, ev := range events {
			switch ev.kind {
			case '{':
				kind := gotoWrapBraceKind(masked, base+ev.pos)
				stack = append(stack, kind)
				stackLines = append(stackLines, li)
			case '}':
				if len(stack) > 0 {
					kind := stack[len(stack)-1]
					openLine := stackLines[len(stackLines)-1]
					stack = stack[:len(stack)-1]
					stackLines = stackLines[:len(stackLines)-1]
					if kind == 'l' {
						if loc := gotoWrapWhile0RE.FindStringIndex(maskedLine[ev.pos+1:]); loc != nil {
							wrapperCloseLine[openLine] = li
							wrapperExitOff[openLine] = base + ev.pos + 1 + loc[1]
						}
					}
					if len(stack) < ln.minDepth {
						ln.minDepth = len(stack)
					}
				}
			case 'g':
				gotos = append(gotos, gotoWrapOcc{
					line:  li,
					start: base + ev.m[0],
					end:   base + ev.m[1],
					name:  maskedLine[ev.m[2]:ev.m[3]],
					stack: string(stack),
				})
			case 'c':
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
					start:           base + ev.m[0],
					end:             base + ev.m[1],
					stack:           string(stack),
					cont:            maskedLine[ev.m[2]:ev.m[3]] == "continue",
					nearestLoopLine: nearestLine,
					nearestLoopKind: nearestKind,
				})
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
			if m := gotoWrapLabelParseRE.FindStringSubmatch(lines[li].maskedTrim); m != nil {
				labels[m[1]] = li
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
			if m := gotoWrapLabelParseRE.FindStringSubmatch(ln.maskedTrim); m != nil {
				usedLabels[m[1]] = true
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
					if m := gotoWrapLabelParseRE.FindStringSubmatch(lines[closeLine+1].maskedTrim); m != nil {
						lbl = m[1]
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
