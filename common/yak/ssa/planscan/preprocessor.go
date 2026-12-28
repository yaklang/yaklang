package planscan

import (
	"bytes"
	"strings"
)

// MaskCSharpInactive blanks lines inside literal `#if false` regions while
// preserving byte offsets and newlines. Conditions other than literal false
// stay active because planning cannot evaluate project symbols.
func MaskCSharpInactive(src []byte) []byte {
	if !bytes.Contains(src, []byte("#if")) {
		return src
	}
	// Use a code-only view to keep lines that merely mention #if inside
	// comments or strings from toggling the inactive region.
	codeMask := MaskCommentsAndStrings(src, CommentFamilyC, MaskConfig{})
	type frame struct {
		condFalse bool
		active    bool
		elseSeen  bool
	}
	stack := make([]frame, 0, 4)
	active := true
	var out []byte
	copyStarted := false
	ensure := func() {
		if !copyStarted {
			out = make([]byte, len(src))
			copy(out, src)
			copyStarted = true
		}
	}
	for start := 0; start < len(src); {
		end := start
		for end < len(src) && src[end] != '\n' {
			end++
		}
		line := src[start:end]
		trimmed := strings.TrimSpace(string(line))
		directive := ""
		rest := ""
		if strings.HasPrefix(trimmed, "#") && lineHasLeadingDirective(codeMask[start:end]) {
			body := strings.TrimSpace(trimmed[1:])
			i := 0
			for i < len(body) && (body[i] >= 'a' && body[i] <= 'z' || body[i] >= 'A' && body[i] <= 'Z') {
				i++
			}
			directive = body[:i]
			rest = strings.TrimSpace(body[i:])
		}
		blankLine := func() {
			ensure()
			for i := start; i < end; i++ {
				out[i] = ' '
			}
		}
		switch directive {
		case "if":
			condFalse := strings.HasPrefix(rest, "false")
			if condFalse && len(rest) > len("false") {
				next := rest[len("false")]
				if next != ' ' && next != '\t' && next != '\r' && next != '/' {
					condFalse = false
				}
			}
			stack = append(stack, frame{condFalse: condFalse, active: active && !condFalse})
			active = stack[len(stack)-1].active
			blankLine()
		case "else":
			if len(stack) > 0 {
				top := &stack[len(stack)-1]
				top.elseSeen = true
				if top.condFalse {
					parentActive := true
					if len(stack) > 1 {
						parentActive = stack[len(stack)-2].active
					}
					top.active = parentActive
					active = parentActive
				} else {
					active = false
				}
			}
			blankLine()
		case "elif":
			if len(stack) > 0 {
				top := &stack[len(stack)-1]
				parentActive := true
				if len(stack) > 1 {
					parentActive = stack[len(stack)-2].active
				}
				condFalse := strings.HasPrefix(rest, "false")
				if condFalse && len(rest) > len("false") {
					next := rest[len("false")]
					if next != ' ' && next != '\t' && next != '\r' && next != '/' {
						condFalse = false
					}
				}
				if top.condFalse {
					top.active = parentActive && !condFalse
				} else {
					top.active = false
				}
				active = top.active
			}
			blankLine()
		case "endif":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			active = true
			if len(stack) > 0 {
				active = stack[len(stack)-1].active
			}
			blankLine()
		default:
			if !active || directive != "" {
				blankLine()
			}
		}
		if end < len(src) && src[end] == '\n' {
			end++
		}
		start = end
	}
	if !copyStarted {
		return src
	}
	return out
}

func lineHasLeadingDirective(line []byte) bool {
	for _, c := range line {
		switch c {
		case ' ', '\t', '\r', '\n':
			continue
		case '#':
			return true
		default:
			return false
		}
	}
	return false
}
