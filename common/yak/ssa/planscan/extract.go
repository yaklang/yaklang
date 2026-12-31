package planscan

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

var (
	QualifiedRefRe = regexp.MustCompile("(?:(?:(?:`[^`\\r\\n]+`|[a-z_][a-z0-9_$]*)\\.){2,}(?:`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*)(?:\\.(?:`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*))*|(?:`[^`\\r\\n]+`|[a-z_][a-z0-9_$]*)\\.[A-Z][A-Za-z0-9_$]*(?:\\.(?:`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*))*)")
	quotedRe       = regexp.MustCompile("\"(?:\\\\.|[^\"\\\\\\r\\n])*\"|'(?:\\\\.|[^'\\\\\\r\\n])*'|`[^`]*`")
	importRefRe    = regexp.MustCompile(`(?m)^[ \t]*import[ \t]+(?:static[ \t]+)?([A-Za-z_][A-Za-z0-9_.]*)`)
)

func ExtractQuoted(s string) (out []string) {
	for _, m := range quotedRe.FindAllString(s, -1) {
		v, err := strconv.Unquote(m)
		if err != nil && len(m) >= 2 {
			v = strings.ReplaceAll(strings.ReplaceAll(m[1:len(m)-1], `\\`, `\`), `\'`, `'`)
		}
		if v != "" {
			out = append(out, v)
		}
	}
	return
}

func ExtractGroup(re *regexp.Regexp) func(string) []string {
	return func(s string) []string {
		if m := re.FindStringSubmatch(s); len(m) > 1 {
			for _, g := range m[1:] {
				if g != "" {
					return []string{g}
				}
			}
		}
		return nil
	}
}

func ExtractQualifiedRefs(code []byte) (out []string) {
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSuffix(strings.TrimSuffix(strings.ReplaceAll(raw, "`", ""), ".*"), ".")
		if raw != "" && !seen[raw] {
			seen[raw] = true
			out = append(out, raw)
		}
	}
	s := string(code)
	for _, raw := range QualifiedRefRe.FindAllString(s, -1) {
		add(raw)
	}
	for _, m := range importRefRe.FindAllStringSubmatch(s, -1) {
		add(m[1])
	}
	return
}

func hasOpener(data []byte, openers [][]byte) bool {
	for _, op := range openers {
		if bytes.Contains(data, op) {
			return true
		}
	}
	return false
}

func hasUnclosedOpener(data, code []byte, openers [][]byte) bool {
	for _, op := range openers {
		for off := 0; ; {
			idx := bytes.Index(data[off:], op)
			if idx < 0 {
				break
			}
			pos := off + idx
			for i := pos; i < min(pos+len(op), len(code)); i++ {
				if code[i] != ' ' {
					return true
				}
			}
			off = pos + 1
		}
	}
	return false
}

func startsInCode(src, code []byte, from, to int) bool {
	for i := from; i < min(to, len(src)); i++ {
		if c := src[i]; c != ' ' && c != '\t' && c != '\r' && c != '\n' && c != '\v' && c != '\f' {
			return i < len(code) && code[i] != ' '
		}
	}
	return false
}

func lineBounds(src []byte, pos int) (int, int) {
	pos = min(max(pos, 0), len(src))
	start := bytes.LastIndexByte(src[:pos], '\n') + 1
	if end := bytes.IndexByte(src[pos:], '\n'); end >= 0 {
		return start, pos + end + 1
	}
	return start, len(src)
}

func headerScanLimit(src []byte, re *regexp.Regexp) int {
	if re != nil {
		if loc := re.FindIndex(src); loc != nil && loc[0] > 0 && !bytes.Contains(src[:loc[0]], []byte("/*")) {
			return loc[0]
		}
	}
	return len(src)
}
