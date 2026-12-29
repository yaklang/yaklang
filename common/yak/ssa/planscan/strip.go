package planscan

import (
	"bytes"
	"regexp"
)

type CommentFamily uint8

const CommentFamilyC, CommentFamilyHash, CommentFamilyLua = CommentFamily(0), CommentFamily(1), CommentFamily(2)

type MaskConfig struct {
	NestedBlockComments, KeepBackticks, HashComments, HashBoundaryOnly, BashHeredoc, RustLifetimes, SwiftRawStrings bool
}

const (
	qualifiedLowerSeg = "(?:`[^`\\r\\n]+`|[a-z_][a-z0-9_$]*)"
	qualifiedSeg      = "(?:`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*)"
)

var (
	// QualifiedRefRe keeps package/class chains (com.base.Base.id, b.B) and
	// drops local member accesses such as this.x or obj.len.
	QualifiedRefRe = regexp.MustCompile(
		"(?:(?:" + qualifiedLowerSeg + `\.){2,}` + qualifiedSeg + `(?:\.` + qualifiedSeg + `)*|` +
			qualifiedLowerSeg + `\.[A-Z][A-Za-z0-9_$]*(?:\.` + qualifiedSeg + `)*)`)
	DoubleQuotedRe = regexp.MustCompile(`"((?:\\.|[^"\\\r\n])*)"`)
	boolIndex      = map[bool]int{true: 1, false: 0}
)

func blankRange(buf []byte, from, to int) {
	if from < 0 {
		from = 0
	}
	if to > len(buf) {
		to = len(buf)
	}
	for i := from; i < to; i++ {
		if buf[i] != '\n' && buf[i] != '\r' {
			buf[i] = ' '
		}
	}
}

func blankReplacement(scratch *[]byte, b []byte) []byte {
	buf := *scratch
	if cap(buf) < len(b) {
		buf = make([]byte, len(b))
	} else {
		buf = buf[:len(b)]
	}
	for i, c := range b {
		if c == '\n' || c == '\r' {
			buf[i] = c
		} else {
			buf[i] = ' '
		}
	}
	*scratch = buf
	return buf
}

func maskOut(data []byte, rt *profileRuntime, keepStrings bool, scratch *[]byte) ([]byte, bool, bool) {
	if rt.allRe == nil || !rt.allRe.Match(data) {
		return data, false, false
	}
	sawComment, sawString := false, false
	out := rt.allRe.ReplaceAllFunc(data, func(b []byte) []byte {
		if rt.isCommentMatch(b) {
			sawComment = true
			return blankReplacement(scratch, b)
		}
		sawString = true
		if keepStrings {
			return b
		}
		return blankReplacement(scratch, b)
	})
	if keepStrings && !sawComment {
		return data, sawComment, sawString
	}
	return out, sawComment, sawString
}

// maskData returns comment-only and comment+string masks. Both outputs keep
// byte offsets and line endings unchanged.
func blockCommentEnd(data []byte, from int, nested bool) int {
	pos := from + 2
	if !nested {
		idx := bytes.Index(data[pos:], []byte("*/"))
		if idx < 0 {
			return -1
		}
		return pos + idx + 2
	}
	depth := 1
	for pos < len(data) {
		closeIdx := bytes.Index(data[pos:], []byte("*/"))
		if closeIdx < 0 {
			return -1
		}
		closePos := pos + closeIdx
		openIdx := bytes.Index(data[pos:], []byte("/*"))
		if openIdx >= 0 && pos+openIdx < closePos {
			depth++
			pos += openIdx + 2
			continue
		}
		depth--
		if depth == 0 {
			return closePos + 2
		}
		pos = closePos + 2
	}
	return -1
}

func maskDataFast(data []byte, rt *profileRuntime) (masked, code []byte, comments bool) {
	var copied, hasString bool
	pos := 0
	for pos < len(data) {
		loc := rt.fastRe.FindIndex(data[pos:])
		if loc == nil {
			break
		}
		from, to := pos+loc[0], pos+loc[1]
		if from >= to {
			pos = to
			continue
		}
		token := data[from:to]
		isComment := rt.isCommentMatch(token)
		if len(token) == 2 && token[0] == '/' && token[1] == '*' {
			end := blockCommentEnd(data, from, rt.nestedBlock)
			if end < 0 {
				pos = from + 2
				continue
			}
			to = end
			isComment = true
		}
		if !copied {
			masked = append([]byte(nil), data...)
			code = append([]byte(nil), data...)
			copied = true
		}
		if isComment {
			blankRange(masked, from, to)
			blankRange(code, from, to)
			comments = true
		} else {
			blankRange(code, from, to)
			hasString = true
		}
		pos = to
	}
	if !copied {
		return data, data, false
	}
	if !comments {
		masked = data
	}
	if !hasString {
		code = masked
	}
	return masked, code, comments
}

func maskData(data []byte, rt *profileRuntime) (masked, code []byte, comments bool) {
	if rt.fastRe != nil {
		return maskDataFast(data, rt)
	}
	var scratch []byte
	masked, comments, sawString := maskOut(data, rt, true, &scratch)
	if !sawString {
		return masked, masked, comments
	}
	code, _, _ = maskOut(data, rt, false, &scratch)
	return masked, code, comments
}

// maskLine inspects one short hit line and returns its masked forms and the
// comment/string ranges relative to the line.
func maskLine(line []byte, rt *profileRuntime) (masked, code []byte, comments, strings []int, hasComment, hasString bool) {
	if rt.allRe == nil {
		return line, line, nil, nil, false, false
	}
	locs := rt.allRe.FindAllIndex(line, -1)
	if len(locs) == 0 {
		return line, line, nil, nil, false, false
	}
	for _, loc := range locs {
		from, to := loc[0], loc[1]
		if from == to {
			continue
		}
		if rt.isCommentMatch(line[from:to]) {
			comments = append(comments, from, to)
			hasComment = true
		} else {
			strings = append(strings, from, to)
			hasString = true
		}
	}
	masked, code = line, line
	if hasComment {
		masked = append([]byte(nil), line...)
		for i := 0; i+1 < len(comments); i += 2 {
			blankRange(masked, comments[i], comments[i+1])
		}
	}
	if hasComment || hasString {
		code = append([]byte(nil), masked...)
		for i := 0; i+1 < len(strings); i += 2 {
			blankRange(code, strings[i], strings[i+1])
		}
	}
	return masked, code, comments, strings, hasComment, hasString
}

func rangesIntersect(ranges []int, from, to int) bool {
	for i := 0; i+1 < len(ranges); i += 2 {
		if ranges[i] < to && from < ranges[i+1] {
			return true
		}
	}
	return false
}

func MaskComments(src []byte, family CommentFamily, cfg ...MaskConfig) []byte {
	c := append(cfg[:len(cfg):len(cfg)], MaskConfig{})[0]
	masked, _, _ := maskData(src, runtimeForLegacy(family, c))
	return masked
}

func MaskCommentsAndStrings(src []byte, family CommentFamily, cfg ...MaskConfig) []byte {
	c := append(cfg[:len(cfg):len(cfg)], MaskConfig{})[0]
	_, code, _ := maskData(src, runtimeForLegacy(family, c))
	return code
}
