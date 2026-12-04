package ssaconfig

import (
	"strings"

	"github.com/pkg/errors"
)

type Language string

func (l Language) String() string {
	return string(l)
}

const (
	Yak     Language = "yak"
	PHP     Language = "php"
	JAVA    Language = "java"
	GO      Language = "golang"
	C       Language = "c"
	CPP     Language = "cpp"
	TS      Language = "typescript"
	PYTHON  Language = "python"
	CSHARP  Language = "csharp"
	BASH    Language = "bash"
	LUA     Language = "lua"
	RUST    Language = "rust"
	KOTLIN  Language = "kotlin"
	SCALA   Language = "scala"
	OBJC    Language = "objective-c"
	SWIFT   Language = "swift"
	PERL    Language = "perl"
	ERLANG  Language = "erlang"
	RUBY    Language = "ruby"
	R       Language = "r"
	FORTRAN Language = "fortran"
	// BINARY and JAR are artifact frontends, not source languages. BINARY
	// lifts native executables through reify; JAR decompiles jar/war/ear
	// archives and hands the source tree to the Java frontend.
	BINARY  Language = "binary"
	JAR     Language = "jar"
	General Language = "general"
)

func (l Language) GetFileExt() string {
	switch l {
	case Yak:
		return ".yak"
	case JAVA:
		return ".java"
	case GO:
		return ".go"
	case TS:
		return ".ts"
	case C:
		return ".c"
	case CPP:
		return ".cpp"
	case PHP:
		return ".php"
	case PYTHON:
		return ".py"
	case CSHARP:
		return ".cs"
	case BASH:
		return ".sh"
	case LUA:
		return ".lua"
	case RUST:
		return ".rs"
	case KOTLIN:
		return ".kt"
	case SCALA:
		return ".scala"
	case OBJC:
		return ".m"
	case SWIFT:
		return ".swift"
	case PERL:
		return ".pl"
	case ERLANG:
		return ".erl"
	case RUBY:
		return ".rb"
	case R:
		return ".r"
	case FORTRAN:
		return ".f90"
	default:
		return ""
	}
}

// CanonicalLanguage resolves every accepted spelling to the single language
// value. It is the alias layer: javascript, js, ts and typescript all name the
// TypeScript frontend, the same way go and golang name the golang value.
func CanonicalLanguage(l Language) Language {
	if normalized, err := ValidateLanguage(string(l)); err == nil {
		return normalized
	}
	return l
}

// SameLanguage reports whether two language ids name the same language. Stored
// rules may still carry legacy spellings such as js or javascript, so both
// sides are canonicalized before they are compared.
func SameLanguage(a, b Language) bool {
	return CanonicalLanguage(a) == CanonicalLanguage(b)
}

func GetAllSupportedLanguages() []string {
	return []string{
		string(Yak),
		string(PHP),
		string(JAVA),
		string(GO),
		string(C),
		string(CPP),
		string(TS),
		string(PYTHON),
		string(CSHARP),
		string(BASH),
		string(LUA),
		string(RUST),
		string(KOTLIN),
		string(SCALA),
		string(OBJC),
		string(SWIFT),
		string(PERL),
		string(ERLANG),
		string(RUBY),
		string(R),
		string(FORTRAN),
	}
}

func ValidateLanguage(language string) (Language, error) {
	switch strings.TrimSpace(strings.ToLower(language)) {
	case "":
		return "", nil // empty language
	case "yak", "yaklang":
		return Yak, nil
	case "java":
		return JAVA, nil
	case "php":
		return PHP, nil
	case "js", "es", "javascript", "ecmascript", "nodejs", "node", "node.js", "ts", "typescript":
		return TS, nil
	case "go", "golang":
		return GO, nil
	case "c", "clang":
		return C, nil
	case "cpp", "c++", "cplusplus", "cc", "cxx":
		return CPP, nil
	case "python", "py":
		return PYTHON, nil
	case "csharp", "c#", "cs", ".net", "dotnet":
		return CSHARP, nil
	case "bash", "sh", "shell":
		return BASH, nil
	case "lua":
		return LUA, nil
	case "rust", "rs":
		return RUST, nil
	case "kotlin", "kt", "kts":
		return KOTLIN, nil
	case "scala", "sc":
		return SCALA, nil
	case "objc", "objective-c", "objectivec", "objective_c", "obj-c":
		return OBJC, nil
	case "swift", "swiftlang":
		return SWIFT, nil
	case "perl", "pl":
		return PERL, nil
	case "erlang", "erl":
		return ERLANG, nil
	case "ruby", "rb":
		return RUBY, nil
	case "r", "rlang":
		return R, nil
	case "fortran", "f90", "f95", "for":
		return FORTRAN, nil
	case "general":
		return General, nil
	}
	return "", errors.Errorf("unsupported language: %s", language)
}

// sourceOnlyRuleLanguages names the rule-metadata languages that have no SSA
// frontend. A source-mode rule may declare one because that value only selects
// the files to scan and never reaches a compile frontend. They stay outside
// ValidateLanguage on purpose: a scan config or a non-source rule must not ask
// the engine to compile them.
var sourceOnlyRuleLanguages = map[Language]struct{}{
	"dockerfile": {},
	"kubernetes": {},
	"solidity":   {},
	"terraform":  {},
}

// IsSourceOnlyLanguage reports whether the value is a source-only rule language
// accepted on source-mode rules in addition to the compile languages.
func IsSourceOnlyLanguage(language Language) bool {
	normalized := Language(strings.TrimSpace(strings.ToLower(string(language))))
	_, ok := sourceOnlyRuleLanguages[normalized]
	return ok
}

// ValidateRuleLanguage resolves the language metadata of a rule. It is the
// rule counterpart of ValidateLanguage: a source-mode rule may carry a
// source-only language, while every other case keeps the compile-language
// contract. Callers must pass whether the rule runs in source mode; the parsed
// mode or the snapshot tag is the authority, not the language value itself.
func ValidateRuleLanguage(language string, sourceMode bool) (Language, error) {
	normalized := strings.TrimSpace(strings.ToLower(language))
	if normalized == "" {
		return "", nil
	}
	if validated, err := ValidateLanguage(normalized); err == nil {
		return validated, nil
	}
	if sourceMode && IsSourceOnlyLanguage(Language(normalized)) {
		return Language(normalized), nil
	}
	return "", errors.Errorf("unsupported language: %s", language)
}
