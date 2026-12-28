package rlang

import "strings"

// preprocessRTemplate blanks standalone {{ ... }} template blocks such as
// those in shiny's htmlTemplate sources. The inner content is R source meant
// for a template renderer, not valid R at that position in the outer file.
// Text before "{{" and after the matching "}}" is kept.
func preprocessRTemplate(src string) string {
	if !strings.Contains(src, "{{") || !strings.Contains(src, "}}") {
		return src
	}
	lines := strings.SplitAfter(src, "\n")
	var out strings.Builder
	out.Grow(len(src))
	inBlock := false
	for _, line := range lines {
		hasNL := strings.HasSuffix(line, "\n")
		content := strings.TrimSuffix(line, "\n")
		if !inBlock {
			trimmed := strings.TrimLeft(content, " \t\r")
			pos := len(content) - len(trimmed)
			if strings.HasPrefix(trimmed, "{{") {
				if rel := strings.Index(content[pos+2:], "}}"); rel >= 0 {
					blankEnd := pos + 2 + rel + 2
					for i := 0; i < len(content); i++ {
						if i < pos || i >= blankEnd {
							out.WriteByte(content[i])
						} else {
							out.WriteByte(' ')
						}
					}
				} else {
					for i := 0; i < len(content); i++ {
						if i < pos {
							out.WriteByte(content[i])
						} else {
							out.WriteByte(' ')
						}
					}
					inBlock = true
				}
				if hasNL {
					out.WriteByte('\n')
				}
				continue
			}
			out.WriteString(line)
			continue
		}
		if rel := strings.Index(content, "}}"); rel >= 0 {
			for i := 0; i < rel+2; i++ {
				out.WriteByte(' ')
			}
			out.WriteString(content[rel+2:])
			if hasNL {
				out.WriteByte('\n')
			}
			inBlock = false
		} else if hasNL {
			out.WriteByte('\n')
		}
	}
	return out.String()
}
