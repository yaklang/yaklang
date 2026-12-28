package ruby2ssa

import (
	"regexp"
	"strings"
)

var reUnknownKw = regexp.MustCompile(`(^|[^:*])\*\*(\s*)([,)\]}])`)

func preprocessRuby(src string) string {
	src = truncateRubyEndData(src)
	src = fixRubyUpperCommandDo(src)
	src = fixRubyBlockParamContinuation(src)
	src = reUnknownKw.ReplaceAllString(src, `${1}**_kw$2$3`)
	src = convertRubyPercentParenQuote(src)
	return src
}

func truncateRubyEndData(src string) string {
	lineStart := 0
	for lineStart < len(src) {
		lineEnd := strings.IndexByte(src[lineStart:], '\n')
		if lineEnd < 0 {
			lineEnd = len(src)
		} else {
			lineEnd += lineStart
		}
		line := strings.TrimSuffix(src[lineStart:lineEnd], "\r")
		if line == "__END__" {
			return src[:lineStart]
		}
		if lineEnd >= len(src) {
			break
		}
		lineStart = lineEnd + 1
	}
	return src
}

var reRubyUpperCommandDo = regexp.MustCompile(`(?m)^([ \t]*[A-Z][A-Za-z0-9_]*)[ \t]+do\b`)

func fixRubyUpperCommandDo(src string) string {
	return reRubyUpperCommandDo.ReplaceAllString(src, `${1}() do`)
}

func fixRubyBlockParamContinuation(src string) string {
	lines := strings.SplitAfter(src, "\n")
	var out strings.Builder
	out.Grow(len(src))
	inParams := false
	for _, line := range lines {
		hasNL := strings.HasSuffix(line, "\n")
		content := strings.TrimSuffix(line, "\n")
		if !inParams {
			if idx := strings.Index(content, "do"); idx >= 0 {
				rest := strings.TrimLeft(content[idx+2:], " \t")
				if strings.HasPrefix(rest, "|") && !strings.Contains(rest[1:], "|") {
					inParams = true
					if hasNL {
						out.WriteString(content)
						out.WriteString("\\\n")
						continue
					}
				}
			}
			out.WriteString(line)
			continue
		}
		if strings.Contains(content, "|") {
			inParams = false
			out.WriteString(line)
			continue
		}
		if hasNL {
			out.WriteString(content)
			out.WriteString("\\\n")
		} else {
			out.WriteString(content)
		}
	}
	return out.String()
}

func convertRubyPercentParenQuote(src string) string {
	if !strings.Contains(src, `%("`) {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); {
		if strings.HasPrefix(src[i:], `%("`) {
			depth := 1
			j := i + 2
			for j < len(src) && depth > 0 {
				switch src[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
				j++
			}
			if depth == 0 {
				content := src[i+2 : j-1]
				if len(content) >= 2 && content[0] == '"' && content[len(content)-1] == '"' && strings.Contains(content, "#{") {
					out.WriteString(`"\"`)
					out.WriteString(content[1 : len(content)-1])
					out.WriteString(`\""`)
					i = j
					continue
				}
			}
		}
		out.WriteByte(src[i])
		i++
	}
	return out.String()
}
