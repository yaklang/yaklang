package planscan

import (
	"regexp"
	"strings"
	"sync"
)

// SyntaxProfile identifies the language-specific comment/string grammar used
// by planscan. Profiles keep the mask regex small instead of running one
// union of every supported language.
type SyntaxProfile uint8

const (
	ProfileGeneric SyntaxProfile = iota
	ProfileGo
	ProfileJava
	ProfileKotlinScala
	ProfileCSharp
	ProfileCFamily
	ProfileRust
	ProfileSwift
	ProfileJS
	ProfileYak
	ProfilePHP
	ProfilePython
	ProfileBash
	ProfileLua
)

// Convenience aliases for languages that share a syntax profile.
const (
	ProfileKotlin     = ProfileKotlinScala
	ProfileScala      = ProfileKotlinScala
	ProfileTypeScript = ProfileJS
	ProfileObjC       = ProfileCFamily
	ProfileC          = ProfileCFamily
	ProfileCpp        = ProfileCFamily
)

// ProfileForRuleSet maps a production RuleSet name to its syntax profile.
func ProfileForRuleSet(name string) SyntaxProfile {
	switch strings.ToLower(name) {
	case "go":
		return ProfileGo
	case "java":
		return ProfileJava
	case "kotlin", "scala":
		return ProfileKotlinScala
	case "csharp":
		return ProfileCSharp
	case "cfamily", "objc":
		return ProfileCFamily
	case "rust":
		return ProfileRust
	case "swift":
		return ProfileSwift
	case "typescript", "js":
		return ProfileJS
	case "yak":
		return ProfileYak
	case "php":
		return ProfilePHP
	case "python":
		return ProfilePython
	case "bash":
		return ProfileBash
	case "lua":
		return ProfileLua
	default:
		return ProfileGeneric
	}
}

type profileSpec struct {
	comment, str string
	fastComment  string
	openers      []string
	triggers     string
	kind         uint8 // 0=C-family, 1=hash-family, 2=Lua
	hashComment  bool
	nestedBlock  bool
}

type profileRuntime struct {
	allRe       *regexp.Regexp
	fastRe      *regexp.Regexp
	openers     [][]byte
	trigger     [256]bool
	kind        uint8
	hashComment bool
	nestedBlock bool
}

var (
	profileCache sync.Map // map[profileCacheKey]*profileRuntime
	legacyCache  sync.Map // map[legacyCacheKey]*profileRuntime
)

type profileCacheKey struct {
	profile SyntaxProfile
}

type legacyCacheKey struct {
	family CommentFamily
	cfg    MaskConfig
}

func newRuntime(spec profileSpec) *profileRuntime {
	rt := &profileRuntime{
		kind:        spec.kind,
		hashComment: spec.hashComment,
		nestedBlock: spec.nestedBlock,
		openers:     make([][]byte, 0, len(spec.openers)),
	}
	for _, op := range spec.openers {
		rt.openers = append(rt.openers, []byte(op))
	}
	parts := make([]string, 0, 2)
	if spec.comment != "" {
		parts = append(parts, "(?:"+spec.comment+")")
	}
	if spec.str != "" {
		parts = append(parts, "(?:"+spec.str+")")
	}
	if len(parts) > 0 {
		rt.allRe = regexp.MustCompile(`(?ms)(?:` + strings.Join(parts, "|") + `)`)
	}
	if spec.fastComment != "" {
		fastParts := []string{"(?:" + spec.fastComment + ")"}
		if spec.str != "" {
			fastParts = append(fastParts, "(?:"+spec.str+")")
		}
		rt.fastRe = regexp.MustCompile(`(?ms)(?:` + strings.Join(fastParts, "|") + `)`)
	}
	for i := 0; i < len(spec.triggers); i++ {
		rt.trigger[spec.triggers[i]] = true
	}
	return rt
}

func (rt *profileRuntime) isCommentMatch(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	switch rt.kind {
	case 1:
		return b[0] != '\'' && b[0] != '"'
	case 2:
		return b[0] == '-'
	default:
		return b[0] == '/' || rt.hashComment && b[0] == '#'
	}
}

func runtimeForProfile(p SyntaxProfile) *profileRuntime {
	if p == ProfileGeneric {
		p = 0
	}
	spec := specForProfile(p)
	key := profileCacheKey{profile: p}
	if v, ok := profileCache.Load(key); ok {
		return v.(*profileRuntime)
	}
	v, _ := profileCache.LoadOrStore(key, newRuntime(spec))
	return v.(*profileRuntime)
}

func runtimeForLegacy(family CommentFamily, cfg MaskConfig) *profileRuntime {
	key := legacyCacheKey{family: family, cfg: cfg}
	if v, ok := legacyCache.Load(key); ok {
		return v.(*profileRuntime)
	}
	v, _ := legacyCache.LoadOrStore(key, newRuntime(specForLegacy(family, cfg)))
	return v.(*profileRuntime)
}

const (
	reBlock       = `\/\*.*?\*\/`
	reNestedBlock = `\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*(?:\/\*(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/)?(?:[^*/]|\/(?:[^*]|\z)|\*+[^*/])*\*+\/`
	reLine        = `//[^\n]*`
	reHash        = `#[^\n]*`
	reBashHash    = `(?:^|[ \t\r\n;&|()])#[^\n]*`
	reTripleDq    = `"""[\s\S]*?"""`
	reTripleSq    = `'''[\s\S]*?'''`
	reDq          = `"(?:\\.|[^"\\\n])*"`
	reSq          = `'(?:\\.|[^'\\\n])*'`
	reRustChar    = `'(?:\\.|[^'\\\n])'`
	reBacktick    = "`[^`]*`"
	reCRaw        = `R"\([\s\S]*?\)"`
	reCSharpVerb  = `(?:@\$|\$@|@)"(?:[^"]|"")*"`
	reRustRaw     = `(?:br|r)(?:###"[\s\S]*?"###|##"[\s\S]*?"##|#"[\s\S]*?"#|"[\s\S]*?")`
	reSwiftRaw    = `(?:###"""[\s\S]*?"""###|##"""[\s\S]*?"""##|#"""[\s\S]*?"""#|"""[\s\S]*?"""|###"[\s\S]*?"###|##"[\s\S]*?"##|#"[\s\S]*?"#|"(?:\\.|[^"\\\n])*")`
	reBashHere    = `<<-?[ \t]*['"]?[A-Za-z_][A-Za-z0-9_]*['"]?[^\n]*\n[\s\S]*?^[ \t]*[A-Za-z_][A-Za-z0-9_]*[ \t\r]*$`
	reLuaComment  = `--\[==\[[\s\S]*?\]==\]|--\[=\[[\s\S]*?\]=\]|--\[\[[\s\S]*?\]\]|--[^\n]*`
	reLuaString   = `\[==\[[\s\S]*?\]==\]|\[=\[[\s\S]*?\]=\]|\[\[[\s\S]*?\]\]|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`
)

func specForProfile(p SyntaxProfile) profileSpec {
	switch p {
	case ProfileGo:
		return profileSpec{comment: reBlock + `|` + reLine, fastComment: `\/\*|//[^\n]*`, str: reBacktick + `|` + reDq + `|` + reSq, openers: []string{"/*", "`"}, triggers: "/\"'`"}
	case ProfileJava:
		return profileSpec{comment: reBlock + `|` + reLine, fastComment: `\/\*|//[^\n]*`, str: reTripleDq + `|` + reDq + `|` + reSq, openers: []string{"/*", `"""`}, triggers: "/\"'"}
	case ProfileKotlinScala:
		return profileSpec{comment: reNestedBlock + `|` + reLine, fastComment: `\/\*|//[^\n]*`, str: reTripleDq + `|` + reDq + `|` + reSq, openers: []string{"/*", `"""`}, triggers: "/\"'", nestedBlock: true}
	case ProfileCSharp:
		return profileSpec{comment: reBlock + `|` + reLine, fastComment: `\/\*|//[^\n]*`, str: reTripleDq + `|` + reCSharpVerb + `|` + reDq + `|` + reSq, openers: []string{"/*", `"""`, `@"`, `@$`}, triggers: "/\"'@"}
	case ProfileCFamily:
		return profileSpec{comment: reBlock + `|` + reLine, fastComment: `\/\*|//[^\n]*`, str: reCRaw + `|` + reDq + `|` + reSq, openers: []string{"/*", `R"`}, triggers: "/\"'"}
	case ProfileRust:
		return profileSpec{comment: reNestedBlock + `|` + reLine, fastComment: `\/\*|//[^\n]*`, str: reRustRaw + `|` + reDq + `|` + reRustChar, openers: []string{"/*", `r"`, `r#`, `br"`}, triggers: "/\"'", nestedBlock: true}
	case ProfileSwift:
		return profileSpec{comment: reNestedBlock + `|` + reLine, fastComment: `\/\*|//[^\n]*`, str: reSwiftRaw, openers: []string{"/*", `"""`}, triggers: "/\"'", nestedBlock: true}
	case ProfileJS, ProfileYak:
		return profileSpec{comment: reBlock + `|` + reLine, fastComment: `\/\*|//[^\n]*`, str: reBacktick + `|` + reDq + `|` + reSq, openers: []string{"/*", "`"}, triggers: "/\"'`"}
	case ProfilePHP:
		return profileSpec{comment: reBlock + `|` + reLine + `|` + reHash, fastComment: `\/\*|//[^\n]*|#[^\n]*`, str: reDq + `|` + reSq, openers: []string{"/*"}, triggers: "/\"'#", hashComment: true}
	case ProfilePython:
		return profileSpec{comment: reHash, str: reTripleDq + `|` + reTripleSq + `|` + reDq + `|` + reSq, openers: []string{`"""`, `'''`}, triggers: "#\"'", kind: 1}
	case ProfileBash:
		return profileSpec{comment: reBashHash + `|` + reBashHere, str: reDq + `|` + reSq, openers: []string{"<<"}, triggers: "#\"'<", kind: 1}
	case ProfileLua:
		return profileSpec{comment: reLuaComment, str: reLuaString, openers: []string{"[[", "[=[", "[==["}, triggers: "-'\"[", kind: 2}
	default:
		return specForLegacy(CommentFamilyC, MaskConfig{})
	}
}

func specForLegacy(family CommentFamily, cfg MaskConfig) profileSpec {
	switch family {
	case CommentFamilyHash:
		comment := reHash
		if cfg.HashBoundaryOnly {
			comment = reBashHash
		}
		if cfg.BashHeredoc {
			comment = reBashHere + `|` + comment
		}
		str := reTripleDq + `|` + reTripleSq + `|` + reDq + `|` + reSq
		openers := []string{"\"\"\"", "'''"}
		triggers := "#\"'"
		if cfg.BashHeredoc {
			openers = append(openers, "<<")
			triggers += "<"
		}
		return profileSpec{comment: comment, str: str, openers: openers, triggers: triggers, kind: 1}
	case CommentFamilyLua:
		return profileSpec{comment: reLuaComment, str: reLuaString, openers: []string{"[[", "[=[", "[==["}, triggers: "-'\"[", kind: 2}
	default:
		block := reBlock
		if cfg.NestedBlockComments {
			block = reNestedBlock
		}
		comment := block + `|` + reLine
		if cfg.HashComments {
			comment += `|` + reHash
		}
		str := reTripleDq + `|` + reCSharpVerb + `|` + reCRaw + `|` + reRustRaw
		if cfg.RustLifetimes {
			str += `|` + reDq + `|` + reRustChar
		} else {
			str += `|` + reDq + `|` + reSq
		}
		if cfg.SwiftRawStrings {
			str += `|` + reSwiftRaw
		}
		if !cfg.KeepBackticks {
			str += `|` + "`[^`]*`"
		}
		openers := []string{"/*", `"""`, `R"`}
		triggers := "/\"'"
		if cfg.HashComments {
			triggers += "#"
		}
		if cfg.SwiftRawStrings {
			openers = append(openers, `#"""`, `#"`)
		}
		if !cfg.KeepBackticks {
			openers = append(openers, "`")
			triggers += "`"
		}
		if cfg.RustLifetimes {
			openers = append(openers, `r"`, `r#`, `br"`)
		}
		fastComment := `\/\*|//[^\n]*`
		if cfg.HashComments {
			fastComment += `|#[^\n]*`
		}
		return profileSpec{comment: comment, fastComment: fastComment, str: str, openers: openers, triggers: triggers, hashComment: cfg.HashComments && !cfg.SwiftRawStrings, nestedBlock: cfg.NestedBlockComments}
	}
}
