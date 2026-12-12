package csource

import "regexp"

const maxGuardLine = 120

// Only an exit without an else is a guard. Ignore wrapped expressions,
// comments and labels; these need the original block for clarity.
var shortExit = regexp.MustCompile(`(?m)^ *if (\(.+\)) \{\n +((?:return(?: [^;\n]+)?|goto L_[A-Za-z0-9_]+|break|continue);)\n +\}\n`)

// Keep the two operands independently parenthesized. The right side
// of || runs only after a false test, even for calls or comma expressions.
// Restrict common exits to transfers with no expression-specific storage.
var commonExit = regexp.MustCompile(`^(?:return(?: [a-zA-Z0-9_]+)?|goto L_[A-Za-z0-9_]+|break|continue);$`)

func (e *ssaEmitter) compactGuards(firstRange int) {
	body := e.body.String()
	guards := shortExit.FindAllStringSubmatchIndex(body, -1)
	type guard struct{ start, end, open, close, exit, stop int }
	at := func(i int) guard {
		m := guards[i]
		return guard{m[0], m[1], m[2], m[3], m[4], m[5]}
	}
	var edits []textEdit
	for i := 0; i < len(guards); i++ {
		g := at(i)
		width := g.close - g.start + 1 + g.stop - g.exit
		if width > maxGuardLine {
			continue
		}
		width += 2 // outer parentheses around the joined operands
		first := i
		for i+1 < len(guards) {
			next := at(i + 1)
			width += len(" || ") + next.close - next.open
			if g.end != next.start || g.open-g.start != next.open-next.start || width > maxGuardLine ||
				body[g.exit:g.stop] != body[next.exit:next.stop] || !commonExit.MatchString(body[g.exit:g.stop]) {
				break
			}
			if i == first {
				edits = append(edits, textEdit{start: g.open, end: g.open, text: "("})
			}
			edits = append(edits, textEdit{start: g.close, end: next.open, text: " || "})
			// Redirect the duplicate statement's source to the surviving
			// exit before collapsing the whitespace between operands.
			for j := firstRange; j < len(e.sourceRanges); j++ {
				r := &e.sourceRanges[j]
				if r.start >= g.close+len(" {\n") && r.end <= g.stop+1 && r.end > r.start {
					r.start += next.exit - g.exit
					r.end += next.exit - g.exit
				}
			}
			g = next
			i++
		}
		separator := " "
		if i > first {
			separator = ") "
		}
		edits = append(edits,
			textEdit{start: g.close, end: g.exit, text: separator},
			textEdit{start: g.stop + 1, end: g.end})
	}
	e.editBody(firstRange, edits)
}
