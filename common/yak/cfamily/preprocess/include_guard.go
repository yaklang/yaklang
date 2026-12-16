package preprocess

import (
	"slices"
	"strings"
)

// Use preprocessing tokens: removing a comment must not turn "on/**/ce"
// into "once" or concatenate two identifiers in a guard.
func directiveTokens(line string) []macroToken {
	return slices.DeleteFunc(tokenizeMacroSource(DirectiveRest(line)), isMacroWhitespaceToken)
}

func guardName(line string) string {
	switch DirectiveName(line) {
	case "ifndef":
		if args := directiveTokens(line); len(args) == 1 && args[0].kind == macroTokIdent {
			return args[0].text
		}
	case "if":
		args := directiveTokens(line)
		if len(args) < 3 || args[0].text != "!" || !args[1].isIdent("defined") {
			return ""
		}
		if len(args) == 3 && args[2].kind == macroTokIdent {
			return args[2].text
		}
		if len(args) == 5 && args[2].text == "(" && args[3].kind == macroTokIdent && args[4].text == ")" {
			return args[3].text
		}
	}
	return ""
}

// A guard is a shortcut only if the entire header is one negative test
// with no alternative branch. Otherwise run the normal conditional pass
// again. directiveLogicalLines keeps multiline comments and raw strings
// together, so directive-like text inside them cannot affect nesting.
func detectHeaderIncludeGuardLines(lines []string) string {
	var guard string
	depth := 0
	for _, line := range lines {
		if depth == 0 {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "//") {
				continue
			}
			if strings.HasPrefix(line, "/*") && len(slices.DeleteFunc(tokenizeMacroSource(line), isMacroWhitespaceToken)) == 0 {
				continue
			}
			if guard != "" {
				return ""
			}
			guard = guardName(line)
			if guard == "" {
				return ""
			}
			depth++
			continue
		}
		switch DirectiveName(line) {
		case "if", "ifdef", "ifndef":
			depth++
		case "elif", "elifdef", "elifndef", "else":
			if depth == 1 {
				return ""
			}
		case "endif":
			depth--
		}
	}
	if depth != 0 {
		return ""
	}
	// The spelling is a substring of the whole header.
	return strings.Clone(guard)
}
