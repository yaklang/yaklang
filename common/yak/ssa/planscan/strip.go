package planscan

import (
	"regexp"
	"strings"
	"sync"
)

type CommentFamily uint8

const CommentFamilyC, CommentFamilyHash, CommentFamilyLua = CommentFamily(0), CommentFamily(1), CommentFamily(2)

type MaskConfig struct {
	NestedBlockComments, KeepBackticks, HashComments, HashBoundaryOnly, BashHeredoc, RustLifetimes, SwiftRawStrings bool
}

var (
	QualifiedRefRe = regexp.MustCompile("(?:`[^`\\r\\n]+`|[_\\p{L}$][_\\p{L}\\p{N}$]*)(?:\\.(?:`[^`\\r\\n]+`|[_\\p{L}$][_\\p{L}\\p{N}$]*))+")
	DoubleQuotedRe = regexp.MustCompile(`"((?:\\.|[^"\\\r\n])*)"`)
	nonSpaceRe     = regexp.MustCompile(`\S`)
	stripCache     sync.Map
	boolIndex      = map[bool]int{true: 1, false: 0}
)

type stripPattern struct {
	re     *regexp.Regexp
	family CommentFamily
	cfg    MaskConfig
}

func stripPatternFor(family CommentFamily, cfg MaskConfig) *stripPattern {
	key := [9]bool{family == CommentFamilyHash, family == CommentFamilyLua, cfg.NestedBlockComments, cfg.KeepBackticks, cfg.HashComments, cfg.HashBoundaryOnly, cfg.BashHeredoc, cfg.RustLifetimes, cfg.SwiftRawStrings}
	if v, ok := stripCache.Load(key); ok {
		return v.(*stripPattern)
	}
	var expr string
	switch family {
	case CommentFamilyHash:
		comment := [2]string{`#[^\n]*`, `(?:^|[ \t\r\n;&|()])#[^\n]*`}[boolIndex[cfg.HashBoundaryOnly]]
		comment = [2]string{comment, `<<-?[ \t]*['"]?[A-Za-z_][A-Za-z0-9_]*['"]?[^\n]*\n[\s\S]*?^[ \t]*[A-Za-z_][A-Za-z0-9_]*[ \t\r]*$` + `|` + comment}[boolIndex[cfg.BashHeredoc]]
		expr = `(?ms)(?:` + comment + `)|(?:"""[\s\S]*?"""|'''[\s\S]*?'''|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*')`
	case CommentFamilyLua:
		expr = `(?ms)(?:(?P<c>--\[==\[[\s\S]*?\]==\]|--\[=\[[\s\S]*?\]=\]|--\[\[[\s\S]*?\]\]|--[^\n]*))|(?P<s>\[==\[[\s\S]*?\]==\]|\[=\[[\s\S]*?\]=\]|\[\[[\s\S]*?\]\]|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*')`
	default:
		block := [2]string{`\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/`, `\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*(?:\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/)?(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/`}[boolIndex[cfg.NestedBlockComments]]
		comment := block + `|//[^\n]*` + [2]string{``, `|#[^\n]*`}[boolIndex[cfg.HashComments]]
		strs := `"""[\s\S]*?"""|(?:@\$|\$@|@)"(?:[^"]|"")*"|R"\([\s\S]*?\)"|(?:br|r)(?:###"[\s\S]*?"###|##"[\s\S]*?"##|#"[\s\S]*?"#|"[\s\S]*?")|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`
		strs += [2]string{``, `|###"""[\s\S]*?"""###|##"""[\s\S]*?"""##|#"""[\s\S]*?"""#|###"[\s\S]*?"###|##"[\s\S]*?"##|#"[\s\S]*?"#`}[boolIndex[cfg.SwiftRawStrings]] + [2]string{"|`[^`]*`", ``}[boolIndex[cfg.KeepBackticks]]
		strs = [2]string{strs, strings.Replace(strs, `'(?:\\.|[^'\\\n])*'`, `'(?:\\.|[^'\\\n])'`, 1)}[boolIndex[cfg.RustLifetimes]]
		expr = `(?ms)(?:` + comment + `)|(?:` + strs + `)`
	}
	p := &stripPattern{re: regexp.MustCompile(expr), family: family, cfg: cfg}
	v, _ := stripCache.LoadOrStore(key, p)
	return v.(*stripPattern)
}
func blankStripRange(buf []byte, from, to int) {
	for i := from; i < to && i < len(buf); i++ {
		if buf[i] != '\n' && buf[i] != '\r' {
			buf[i] = ' '
		}
	}
}
func stripIsComment(family CommentFamily, cfg MaskConfig, first byte) bool {
	return family == CommentFamilyLua && first == '-' || family == CommentFamilyHash && first != '\'' && first != '"' || family == CommentFamilyC && (first == '/' || first == '#' && cfg.HashComments && !cfg.SwiftRawStrings)
}

func stripSource(src []byte, p *stripPattern, maskedBuf, codeBuf *[]byte) ([]byte, []byte, bool) {
	locs := p.re.FindAllIndex(src, -1)
	if len(locs) == 0 {
		return src, src, false
	}
	masked, code := append((*maskedBuf)[:0], src...), append((*codeBuf)[:0], src...)
	*maskedBuf, *codeBuf = masked, code
	comments := false
	for _, loc := range locs {
		from, to := loc[0], loc[1]
		if stripIsComment(p.family, p.cfg, src[from]) {
			blankStripRange(masked, from, to)
			comments = true
		}
		blankStripRange(code, from, to)
	}
	return masked, code, comments
}
func MaskComments(src []byte, family CommentFamily, cfg ...MaskConfig) []byte {
	var masked, code []byte
	masked, _, _ = stripSource(src, stripPatternFor(family, append(cfg[:len(cfg):len(cfg)], MaskConfig{})[0]), &masked, &code)
	return masked
}
func MaskCommentsAndStrings(src []byte, family CommentFamily, cfg ...MaskConfig) []byte {
	var masked, code []byte
	_, code, _ = stripSource(src, stripPatternFor(family, append(cfg[:len(cfg):len(cfg)], MaskConfig{})[0]), &masked, &code)
	return code
}
