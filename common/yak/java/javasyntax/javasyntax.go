// Package javasyntax holds the canonical preprocessing + syntax-validation logic for
// decompiled Java source. It is a dependency-light leaf package (only the generated ANTLR
// Java parser and the antlr4util helpers) so it can be imported by BOTH:
//
//   - common/yak/java/java2ssa (the SSA frontend, which normalizes decompiled Java before
//     building SSA), and
//   - common/javaclassparser (the decompiler, which validates its own output and degrades
//     un-parseable method bodies to stubs).
//
// Keeping a single source of truth here is what lets the decompiler guarantee "no syntax
// errors": it validates with exactly the same normalization + grammar the frontend/jdsc use,
// so a method that would be rejected downstream is detected and stubbed at decompile time.
package javasyntax

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/yak/antlr4util"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
)

// parseMu serializes ANTLR parses. NewJavaParser/NewJavaLexer share package-level
// static ATN/DFA/PredictionContextCache that are not safe for concurrent use; parallel
// jar decompilation + syntax validation otherwise triggers concurrent map read/write.
var parseMu sync.Mutex

// ---- normalization of known decompiler-output quirks -------------------------------------
//
// These regexes paper over byte-for-byte imperfect (but semantically recoverable) decompiler
// output so the grammar accepts it. They must stay in sync with what the decompiler can emit.

var decompiledEmptyCallablePlaceholder = regexp.MustCompile(`\(\s*\(\s*\)\s*\)`)
var decompiledAnonymousClassMissingCommaNull = regexp.MustCompile(`}\s*null\)`)
var decompiledAnonymousClassMissingCommaCast = regexp.MustCompile(`}\s*\(([A-Za-z_$][A-Za-z0-9_$.<>]*)\)(\s*[A-Za-z_$])`)
var decompiledAnonymousClassMissingCommaThis = regexp.MustCompile(`}[ \t]*(this\b)`)
var decompiledAnonymousClassMissingCommaNew = regexp.MustCompile(`}[ \t]*(new\s+[A-Za-z_$])`)
var decompiledMergeLambdaMissingComma = regexp.MustCompile(`}[ \t]*\(([A-Za-z_$][A-Za-z0-9_$]*\s*,\s*[A-Za-z_$][A-Za-z0-9_$]*)\)[ \t]*->`)
var decompiledBareCallablePlaceholder = regexp.MustCompile(`,\s*\(\s*\)\s*([,)])`)
var decompiledNullIdentifier = regexp.MustCompile(`\bnull\b\s*[=.+]`)
var decompiledSyntheticOuterThisAssign = regexp.MustCompile(`(?m)^([ \t]*)[A-Za-z_$][A-Za-z0-9_$.<>]*\.this\s*=\s*[A-Za-z_$][A-Za-z0-9_$.<>]*\.this;`)
var decompiledDuplicateAssignmentTemps = regexp.MustCompile(`(?m)^([ \t]*)[A-Za-z_$][A-Za-z0-9_$.<>\[\]]*\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*([A-Za-z_$][A-Za-z0-9_$.]*)\s*,\s*([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*([A-Za-z_$][A-Za-z0-9_$.]*)\s*=\s*(.+);\s*$`)

var javaRecordPatternCaseRegexp = regexp.MustCompile(`(?m)(case\s+[A-Za-z_][\w$.<>]*\s*)\(\s*var\s+([A-Za-z_]\w*)(?:\s*,[\s\S]*?)?\)\s*(->)`)

// NormalizeDecompiledJava rewrites recoverable decompiler-output quirks into grammar-legal forms.
func NormalizeDecompiledJava(src string) string {
	// ReplaceAllString copies the whole file even on a miss. The repairs
	// are rare in source projects, so probe before materializing a copy.
	replace := func(pattern *regexp.Regexp, replacement string) {
		if pattern.MatchString(src) {
			src = pattern.ReplaceAllString(src, replacement)
		}
	}
	replace(decompiledEmptyCallablePlaceholder, "(__yak_decompiled_placeholder__)")
	if strings.Contains(src, "}") {
		replace(decompiledAnonymousClassMissingCommaNull, "}, null)")
		replace(decompiledAnonymousClassMissingCommaCast, "}, ($1)$2")
		replace(decompiledAnonymousClassMissingCommaThis, "}, $1")
		replace(decompiledAnonymousClassMissingCommaNew, "}, $1")
		replace(decompiledMergeLambdaMissingComma, "}, ($1) ->")
	}
	replace(decompiledBareCallablePlaceholder, ", __yak_decompiled_placeholder__$1")
	if strings.Contains(src, "null") {
		// A left-hand null in an equality test is a literal, not a
		// decompiler placeholder. Expanding it also shifts every later
		// token on the line away from its original source position.
		var out strings.Builder
		last := 0
		for _, match := range decompiledNullIdentifier.FindAllStringIndex(src, -1) {
			end := match[1]
			if src[end-1] == '=' && end < len(src) && src[end] == '=' {
				continue
			}
			out.WriteString(src[last:match[0]])
			out.WriteString("__yak_decompiled_null__")
			last = match[0] + len("null")
		}
		if last != 0 {
			out.WriteString(src[last:])
			src = out.String()
		}
	}
	if strings.Contains(src, ".this") {
		replace(decompiledSyntheticOuterThisAssign, "${1}this.this$$0 = this$$0;")
	}
	if !strings.Contains(src, ",") || !decompiledDuplicateAssignmentTemps.MatchString(src) {
		return src
	}
	src = decompiledDuplicateAssignmentTemps.ReplaceAllStringFunc(src, func(match string) string {
		parts := decompiledDuplicateAssignmentTemps.FindStringSubmatch(match)
		if len(parts) != 7 {
			return match
		}
		if parts[3] != parts[5] {
			return match
		}
		return parts[1] + parts[3] + " = " + parts[6] + ";"
	})
	return src
}

// PreprocessJavaRecordPatternSwitchCases relaxes `case Type(var x) ->` record-pattern cases
// into a form the current grammar accepts.
func PreprocessJavaRecordPatternSwitchCases(src string) string {
	if !strings.Contains(src, "case ") || !strings.Contains(src, "->") || !strings.Contains(src, "(var ") {
		return src
	}
	return javaRecordPatternCaseRegexp.ReplaceAllString(src, `$1$2 $3`)
}

// PreprocessJavaUnicodeEscapes expands `\uXXXX` escapes outside of an even backslash run so the
// lexer sees the decoded rune. Mirrors javac's unicode-escape handling.
func PreprocessJavaUnicodeEscapes(src string) string {
	if !strings.Contains(src, `\u`) {
		return src
	}

	var out strings.Builder
	out.Grow(len(src))
	backslashCount := 0

	for i := 0; i < len(src); i++ {
		if src[i] != '\\' {
			out.WriteByte(src[i])
			backslashCount = 0
			continue
		}

		if i+1 >= len(src) || src[i+1] != 'u' || backslashCount%2 != 0 {
			out.WriteByte(src[i])
			backslashCount++
			continue
		}

		j := i + 1
		for j < len(src) && src[j] == 'u' {
			j++
		}
		if j+4 > len(src) {
			out.WriteByte(src[i])
			continue
		}

		hex := src[j : j+4]
		code, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			out.WriteByte(src[i])
			backslashCount++
			continue
		}

		var buf [utf8.UTFMax]byte
		n := utf8.EncodeRune(buf[:], rune(code))
		out.Write(buf[:n])
		if rune(code) == '\\' {
			backslashCount = 1
		} else {
			backslashCount = 0
		}
		i = j + 3
	}

	return out.String()
}

// Preprocess applies every decompiled-Java normalization step, in the canonical order used by
// the SSA frontend, and returns grammar-ready source.
func Preprocess(src string) string {
	src = PreprocessJavaUnicodeEscapes(src)
	src = PreprocessJavaRecordPatternSwitchCases(src)
	src = NormalizeDecompiledJava(src)
	return src
}

// Parse preprocesses and parses Java source via the SLL-first ANTLR pipeline, returning the
// compilation-unit AST and any syntax error. It is the cache-less twin of java2ssa.Frontend.
func Parse(src string) (javaparser.ICompilationUnitContext, error) {
	src = Preprocess(src)
	parseMu.Lock()
	defer parseMu.Unlock()
	return antlr4util.ParseASTWithSLLFirst(
		src,
		javaparser.NewJavaLexer,
		javaparser.NewJavaParser,
		nil,
		nil,
		func(parser *javaparser.JavaParser) javaparser.ICompilationUnitContext {
			return parser.CompilationUnit()
		},
	)
}

// Validate reports whether src is syntactically valid Java (after decompiler normalization).
// A nil return means the grammar accepts it; a non-nil error carries the first syntax problem.
func Validate(src string) error {
	_, err := Parse(src)
	return err
}
