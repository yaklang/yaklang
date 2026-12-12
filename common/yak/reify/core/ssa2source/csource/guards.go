package csource

import "regexp"

const maxGuardLine = 120

// Only an exit without an else is a guard. Ignore wrapped expressions,
// comments and labels; these need the original block for clarity.
var shortExit = regexp.MustCompile(`(?m)^( *if \(.+\)) \{\n +((?:return(?: [^;\n]+)?|goto L_[A-Za-z0-9_]+|break|continue);)\n +\}\n`)

func (e *ssaEmitter) compactGuards(firstRange int) {
	var edits []textEdit
	for _, pos := range shortExit.FindAllStringSubmatchIndex(e.body.String(), -1) {
		if pos[3]-pos[2]+1+pos[5]-pos[4] > maxGuardLine {
			continue
		}
		// Leave the condition and statement untouched. Each can have its
		// own source range, even after both fit on a single line.
		edits = append(edits,
			textEdit{start: pos[3], end: pos[4], text: " "},
			textEdit{start: pos[5] + 1, end: pos[1]})
	}
	e.editBody(firstRange, edits)
}
