package fortran2ssa

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reFortranTemplate     = regexp.MustCompile(`@[A-Za-z_][A-Za-z0-9_]*@`)
	reFortranTypeDecl     = regexp.MustCompile(`(?m)^([ \t]*)([A-Za-z_][A-Za-z0-9_]*)([ \t]*(?:,[^\n]*?)?::[ \t]*)([^\n]*)$`)
	reFortranInlineIfElse = regexp.MustCompile(`#\{(?:if|ifdef|ifndef)[^}]*\}#([^#]*)#\{(?:else|elif)[^}]*\}#[^#]*#\{endif\}#`)
	reFortranInlineIf     = regexp.MustCompile(`#\{(?:if|ifdef|ifndef)[^}]*\}#([^#]*)#\{endif\}#`)
	reFortranInlineDir    = regexp.MustCompile(`#\{[^}]*\}#`)
	reFyppVar             = regexp.MustCompile(`\$\{([^}\n]+)\}\$`)
)

var fortranIntrinsicTypes = map[string]bool{
	"INTEGER": true, "REAL": true, "LOGICAL": true, "CHARACTER": true,
	"COMPLEX": true, "DOUBLE": true, "PRECISION": true, "TYPE": true,
	"CLASS": true, "PROCEDURE": true, "IMPLICIT": true, "NAMELIST": true,
	"COMMON": true, "EQUIVALENCE": true, "DIMENSION": true, "PARAMETER": true,
	"ALLOCATABLE": true, "POINTER": true, "INTENT": true, "OPTIONAL": true,
	"SAVE": true, "TARGET": true, "PUBLIC": true, "PRIVATE": true,
	"PROTECTED": true, "VALUE": true, "VOLATILE": true, "CONTIGUOUS": true,
	"ASYNCHRONOUS": true, "BIND": true, "ABSTRACT": true, "EXTENDS": true,
	"DEFERRED": true, "FINAL": true, "GENERIC": true, "IMPORT": true,
	"NON_OVERRIDABLE": true, "PASS": true, "SEQUENCE": true, "ENUM": true,
	"ENUMERATOR": true, "ASSIGNMENT": true, "OPERATOR": true, "USE": true,
	"FORALL": true, "WHERE": true, "ELSEWHERE": true, "ASSOCIATE": true,
}

func fortranBlankLine(line string) string {
	b := []byte(line)
	for i := range b {
		if b[i] != '\n' && b[i] != '\r' {
			b[i] = ' '
		}
	}
	return string(b)
}

func preprocessFortran(raw []byte, condMode int, fixedForm bool) []byte {
	s := string(raw)
	if strings.HasPrefix(s, "\ufeff") {
		s = strings.TrimPrefix(s, "\ufeff")
	}
	// Template placeholders.
	lines := strings.SplitAfter(s, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\n"))
		if trimmed != "" && reFortranTemplate.MatchString(trimmed) && reFortranTemplate.ReplaceAllString(trimmed, "") == "" {
			nl := ""
			if strings.HasSuffix(line, "\n") {
				nl = "\n"
			}
			lines[i] = "integer, parameter :: wp = 8" + nl
			continue
		}
		if reFortranTemplate.MatchString(line) {
			lines[i] = reFortranTemplate.ReplaceAllString(line, "0")
		}
	}
	s = strings.Join(lines, "")
	// Preprocessor / Fypp / cpp directives.
	lines = strings.SplitAfter(s, "\n")
	var skipStack []bool
	testCounter := 0
	fyppCont := false
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		trimNoNL := strings.TrimSpace(strings.TrimSuffix(line, "\n"))
		// Inline Fypp conditionals inside expressions.
		if strings.Contains(line, "#{") {
			line = reFortranInlineIfElse.ReplaceAllString(line, "$1")
			line = reFortranInlineIf.ReplaceAllString(line, "$1")
			line = reFortranInlineDir.ReplaceAllString(line, " ")
			lines[i] = line
			trimmed = strings.TrimLeft(line, " \t")
			trimNoNL = strings.TrimSpace(strings.TrimSuffix(line, "\n"))
		}
		if fyppCont {
			lines[i] = fortranBlankLine(line)
			fyppCont = strings.HasSuffix(trimNoNL, "&")
			continue
		}
		trimSpace := strings.TrimSpace(trimmed)
		if strings.HasPrefix(trimSpace, "@:") || strings.HasPrefix(trimSpace, "$:") {
			// Convert Fypp test wrappers into subroutine blocks so bodies parse.
			lower := strings.ToLower(trimSpace)
			if strings.HasPrefix(lower, "$:test_items(") || strings.HasPrefix(lower, "@:test_items(") {
				indent := line[:strings.Index(line, trimSpace)]
				val := "0"
				for k := i + 1; k < len(lines); k++ {
					next := strings.TrimSpace(lines[k])
					if next == "" {
						continue
					}
					if !strings.HasPrefix(next, "]") && !strings.HasPrefix(next, ")") {
						val = "0,"
					}
					break
				}
				lines[i] = indent + val + "\n"
				continue
			}
			if strings.HasPrefix(lower, "$:test(") || strings.HasPrefix(lower, "@:test(") {
				testCounter++
				indent := line[:strings.Index(line, trimSpace)]
				lines[i] = indent + fmt.Sprintf("subroutine test_auto_%d()\n", testCounter)
				continue
			}
			if strings.HasPrefix(lower, "$:end_test") || strings.HasPrefix(lower, "@:end_test") {
				indent := line[:strings.Index(line, trimSpace)]
				lines[i] = indent + "end subroutine\n"
				continue
			}
			fyppCont = strings.HasSuffix(trimNoNL, "&")
			lines[i] = fortranBlankLine(line)
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			d := strings.TrimSpace(trimmed)
			dl := strings.ToLower(d)
			if strings.HasPrefix(dl, "#:") {
				dl = "#" + strings.TrimPrefix(dl, "#:")
			}
			body := strings.TrimPrefix(dl, "#")
			body = strings.TrimSpace(body)
			word := body
			if j := strings.IndexAny(word, " \t("); j >= 0 {
				word = word[:j]
			}
			isIf := strings.HasPrefix(word, "if")
			isElse := strings.HasPrefix(word, "else") || strings.HasPrefix(word, "elif")
			isEnd := strings.HasPrefix(word, "end")
			isTemplateBlock := word == "for" || word == "def" || word == "block" || word == "call" || word == "mute"
			if condMode > 0 {
				switch {
				case isIf:
					if condMode == 1 {
						skipStack = append(skipStack, true)
					} else {
						skipStack = append(skipStack, false)
					}
				case isTemplateBlock:
					skipStack = append(skipStack, true)
				case isElse:
					if len(skipStack) > 0 {
						skipStack[len(skipStack)-1] = true
					}
				case isEnd:
					if len(skipStack) > 0 {
						skipStack = skipStack[:len(skipStack)-1]
					}
				}
			}
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(trimmed)), "#:") && strings.HasSuffix(trimNoNL, "&") {
				fyppCont = true
			}
			lines[i] = fortranBlankLine(line)
			continue
		}
		skipping := false
		for _, sk := range skipStack {
			if sk {
				skipping = true
				break
			}
		}
		if skipping {
			lines[i] = fortranBlankLine(line)
		}
	}
	s = strings.Join(lines, "")
	// "attributes" is treated as a keyword by the parser.
	s = regexp.MustCompile(`(?i)\battributes\b`).ReplaceAllStringFunc(s, func(m string) string {
		return m + "_"
	})
	// Alternate return arguments and typed array constructors.
	s = fixFortranAltReturns(s)
	s = regexp.MustCompile(`\[\s*[A-Za-z_][A-Za-z0-9_]*\s*::[^\]\n]*\]`).ReplaceAllString(s, `[1]`)
	s = reFyppVar.ReplaceAllStringFunc(s, func(m string) string {
		name := m[2 : len(m)-2]
		up := strings.ToUpper(name)
		switch {
		case strings.Contains(up, "TYPE"):
			return "real"
		case strings.Contains(up, "KIND") || strings.Contains(up, "PREC"):
			return "dp"
		case up == "RANK" || up == "DIM":
			return "1"
		default:
			return "x"
		}
	})
	// Fix bare PETSc-style type declarations like "KSP :: ksp".
	s = reFortranTypeDecl.ReplaceAllStringFunc(s, func(m string) string {
		sub := reFortranTypeDecl.FindStringSubmatch(m)
		if len(sub) != 5 || fortranIntrinsicTypes[strings.ToUpper(sub[2])] {
			return m
		}
		return sub[1] + "type(" + sub[2] + ")" + sub[3] + sub[4]
	})
	if fixedForm {
		s = fortranFixedToFree(s)
	}
	return []byte(s)
}

var (
	reFortranSubAltParam = regexp.MustCompile(`([,(][ \t]*)\*([ \t]*[,)])`)
	reFortranCallAlt     = regexp.MustCompile(`(,[ \t]*)\*[ \t]*(\d+)`)
)

func fixFortranAltReturns(s string) string {
	s = reFortranCallAlt.ReplaceAllString(s, `${1}${2}`)
	lines := strings.SplitAfter(s, "\n")
	for i, line := range lines {
		tr := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(strings.ToLower(tr), "subroutine ") {
			for {
				next := reFortranSubAltParam.ReplaceAllString(line, `${1}alt_ret${2}`)
				if next == line {
					break
				}
				line = next
			}
			lines[i] = line
		}
	}
	return strings.Join(lines, "")
}

func stripFortranInlineComment(line string) string {
	inSingle, inDouble := false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '\'' && !inDouble {
			if inSingle && i+1 < len(line) && line[i+1] == '\'' {
				i++
				continue
			}
			inSingle = !inSingle
			continue
		}
		if c == '"' && !inSingle {
			if inDouble && i+1 < len(line) && line[i+1] == '"' {
				i++
				continue
			}
			inDouble = !inDouble
			continue
		}
		if c == '!' && !inSingle && !inDouble {
			return line[:i]
		}
	}
	return line
}

func fortranFixedToFree(s string) string {
	in := strings.Split(s, "\n")
	out := make([]string, len(in))
	prev := -1
	for i, raw := range in {
		line := strings.TrimSuffix(raw, "\r")
		left := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(left, "*") || strings.HasPrefix(left, "!") {
			out[i] = ""
			continue
		}
		// Expand a leading tab to column 7.
		if strings.HasPrefix(line, "\t") {
			line = "      " + line[1:]
		}
		if len(line) == 0 || strings.TrimSpace(line) == "" {
			out[i] = ""
			continue
		}
		if line[0] == '!' || line[0] == '*' || line[0] == 'c' || line[0] == 'C' {
			out[i] = ""
			continue
		}
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			out[i] = ""
			continue
		}
		if len(line) > 72 {
			line = line[:72]
		}
		line = stripFortranInlineComment(line)
		for len(line) < 6 {
			line += " "
		}
		label := strings.TrimSpace(line[:5])
		cont := line[5]
		body := strings.TrimSpace(line[6:])
		if body == "" {
			out[i] = ""
			continue
		}
		isCont := cont != ' ' && cont != '0'
		if isCont && prev >= 0 {
			out[prev] = strings.TrimRight(out[prev], " \\t") + " " + body
			out[i] = ""
			continue
		}
		stmt := body
		if label != "" {
			stmt = label + " " + body
		}
		out[i] = stmt
		prev = i
	}
	res := strings.Join(out, "\n")
	reFixedName := regexp.MustCompile(`(?im)^([ \t]*(?:subroutine|function)[ \t]+)((?:[A-Za-z][ \t]+)+[A-Za-z])`)
	res = reFixedName.ReplaceAllStringFunc(res, func(m string) string {
		sub := reFixedName.FindStringSubmatch(m)
		if len(sub) != 3 {
			return m
		}
		return sub[1] + strings.ReplaceAll(sub[2], " ", "")
	})
	return res
}
