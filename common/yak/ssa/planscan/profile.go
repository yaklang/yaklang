package planscan

import (
	"bytes"
	"regexp"
	"sync"
)

type SyntaxProfile uint8

const ProfileC, ProfileHash, ProfileLua, ProfileErlang, ProfileFortran SyntaxProfile = 0, 1, 2, 3, 4

type SyntaxOptions struct {
	Triple, Verbatim, Backtick, CppRaw, RustRaw, SwiftRaw bool
	Nested, HashComment, HashBoundary, Heredoc            bool
}

type profileOption struct {
	on     bool
	re     string
	op     []string
	prefix bool
}

type profileRuntime struct {
	allRe       *regexp.Regexp
	fastRe      *regexp.Regexp
	openers     [][]byte
	kind        uint8
	hashComment bool
	fortran     bool
	nestedBlock bool
}

var profileCache sync.Map

const (
	reBlock      = `\/\*.*?\*\/`
	reNested     = `\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*(?:\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/)?(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/`
	reLine       = `//[^\n]*`
	reHash       = `#[^\n]*`
	reBashHash   = `(?:^|[ \t\r\n;&|()])#[^\n]*`
	reTripleDq   = `"""[\s\S]*?"""`
	reTripleSq   = `'''[\s\S]*?'''`
	reDq         = `"(?:\\.|[^"\\\n])*"`
	reSq         = `'(?:\\.|[^'\\\n])*'`
	reChar       = `'(?:\\.|[^'\\\n])'`
	reBacktick   = "`[^`]*`"
	reCRaw       = `R"\([\s\S]*?\)"`
	reCSharpVerb = `(?:@\$|\$@|@)"(?:[^"]|"")*"`
	reRustRaw    = `(?:br|r)(?:###"[\s\S]*?"###|##"[\s\S]*?"##|#"[\s\S]*?"#|"[\s\S]*?")`
	reSwiftRaw   = `(?:###"""[\s\S]*?"""###|##"""[\s\S]*?"""##|#"""[\s\S]*?"""#|"""[\s\S]*?"""|###"[\s\S]*?"###|##"[\s\S]*?"##|#"[\s\S]*?"#|"(?:\\.|[^"\\\n])*")`
	reBashHere   = `<<-?[ \t]*['"]?[A-Za-z_][A-Za-z0-9_]*['"]?[^\n]*\n[\s\S]*?^[ \t]*[A-Za-z_][A-Za-z0-9_]*[ \t\r]*$`
	reLuaComment = `--\[==\[[\s\S]*?\]==\]|--\[=\[[\s\S]*?\]=\]|--\[\[[\s\S]*?\]\]|--[^\n]*`
	reLuaString  = `\[==\[[\s\S]*?\]==\]|\[=\[[\s\S]*?\]=\]|\[\[[\s\S]*?\]\]|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`
	reFortranStr = `'(?:''|[^'\n])*'|"(?:""|[^"\n])*"`
)

func runtimeFor(p SyntaxProfile, o SyntaxOptions) *profileRuntime {
	key := struct {
		p SyntaxProfile
		o SyntaxOptions
	}{p, o}
	if v, ok := profileCache.Load(key); ok {
		return v.(*profileRuntime)
	}
	rt := &profileRuntime{}
	var comment, str string
	add := func(xs ...string) {
		for _, x := range xs {
			rt.openers = append(rt.openers, []byte(x))
		}
	}
	switch p {
	case ProfileHash:
		rt.kind, comment, str = 1, reHash, reDq+"|"+reSq
		if o.HashBoundary {
			comment = reBashHash
		}
		if o.Heredoc {
			comment = reBashHere + "|" + comment
			add("<<")
		}
		if o.Triple {
			str = reTripleDq + "|" + reTripleSq + "|" + str
			add(`"""`, `'''`)
		}
		if o.Backtick {
			str += "|" + reBacktick
			add("`")
		}
	case ProfileLua:
		rt.kind, comment, str = 2, reLuaComment, reLuaString
		add("[[", "[=[", "[==[")
	case ProfileErlang:
		rt.kind, comment, str = 1, `%[^\n]*`, reDq+"|"+reSq+`|\$[^\n]`
	case ProfileFortran:
		rt.kind, rt.fortran, comment, str = 1, true, `![^\n]*|(?:^|\n)[cC*][^\n]*`, reFortranStr
	default:
		comment, str = reBlock+"|"+reLine, reDq
		if o.RustRaw {
			str += "|" + reChar
		} else {
			str += "|" + reSq
		}
		if o.Nested {
			comment = reNested + "|" + reLine
		}
		if o.HashComment {
			comment, rt.hashComment = comment+"|"+reHash, true
		}
		for _, x := range []profileOption{
			{o.Triple, reTripleDq, []string{`"""`}, true},
			{o.Verbatim, reCSharpVerb, []string{`@"`, `@$`, `$@`}, true},
			{o.CppRaw, reCRaw, []string{`R"`}, true},
			{o.RustRaw, reRustRaw, []string{`r"`, `r#`, `br"`, `br#`}, true},
			{o.SwiftRaw, reSwiftRaw, []string{`#"""`, `#"`}, true},
			{o.Backtick, reBacktick, []string{"`"}, false},
		} {
			if x.on {
				if x.prefix {
					str = x.re + "|" + str
				} else {
					str += "|" + x.re
				}
				add(x.op...)
			}
		}
		add("/*")
		fastComment := `\/\*|//[^\n]*`
		if rt.hashComment {
			fastComment += `|#[^\n]*`
		}
		rt.fastRe = regexp.MustCompile("(?ms)(?:" + fastComment + ")|(?:" + str + ")")
		rt.nestedBlock = o.Nested
	}
	rt.allRe = regexp.MustCompile("(?ms)(?:" + comment + ")|(?:" + str + ")")
	actual, _ := profileCache.LoadOrStore(key, rt)
	return actual.(*profileRuntime)
}

func (rt *profileRuntime) isComment(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	switch rt.kind {
	case 2:
		return b[0] == '-'
	case 1:
		return b[0] != '\'' && b[0] != '"' && b[0] != '`' && b[0] != '$'
	default:
		return b[0] == '/' || rt.hashComment && b[0] == '#'
	}
}

func Mask(src []byte, profile SyntaxProfile, opts SyntaxOptions) []byte {
	_, code, _ := maskData(src, runtimeFor(profile, opts))
	return code
}

func blankRange(buf []byte, from, to int) {
	for i := max(0, from); i < min(to, len(buf)); i++ {
		if buf[i] != '\n' && buf[i] != '\r' {
			buf[i] = ' '
		}
	}
}

func blockCommentEnd(data []byte, pos int, nested bool) int {
	depth := 1
	for pos < len(data) {
		close := bytes.Index(data[pos:], []byte("*/"))
		if close < 0 {
			return -1
		}
		if !nested {
			return pos + close + 2
		}
		if open := bytes.Index(data[pos:], []byte("/*")); open >= 0 && open < close {
			depth++
			pos += open + 2
			continue
		}
		depth--
		pos += close + 2
		if depth == 0 {
			return pos
		}
	}
	return -1
}

func maskDataFast(data []byte, rt *profileRuntime) (masked, code []byte, hasComment bool) {
	var hasString bool
	for pos := 0; pos < len(data); {
		loc := rt.fastRe.FindIndex(data[pos:])
		if loc == nil {
			break
		}
		from, to := pos+loc[0], pos+loc[1]
		if data[from] == '/' && data[to-1] == '*' && to-from == 2 {
			to = blockCommentEnd(data, from+2, rt.nestedBlock)
			if to < 0 {
				pos = from + 2
				continue
			}
		}
		if masked == nil {
			masked, code = append([]byte(nil), data...), append([]byte(nil), data...)
		}
		blankRange(code, from, to)
		if rt.isComment(data[from:to]) {
			blankRange(masked, from, to)
			hasComment = true
		} else {
			hasString = true
		}
		pos = to
	}
	if !hasComment {
		masked = data
	}
	if !hasString || masked == nil {
		code = masked
	}
	return masked, code, hasComment
}

func maskData(data []byte, rt *profileRuntime) (masked, code []byte, hasComment bool) {
	if rt.fastRe != nil {
		return maskDataFast(data, rt)
	}
	if rt.allRe == nil || !rt.allRe.Match(data) {
		return data, data, false
	}
	masked, code = append([]byte(nil), data...), append([]byte(nil), data...)
	for _, loc := range rt.allRe.FindAllIndex(data, -1) {
		blankRange(code, loc[0], loc[1])
		if rt.isComment(data[loc[0]:loc[1]]) {
			blankRange(masked, loc[0], loc[1])
			hasComment = true
		}
	}
	if !hasComment {
		masked = data
	}
	return
}
