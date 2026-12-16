package go2ssa

import (
	"go/build/constraint"
	"strings"
)

// goBuildConstraintVersion returns the minimum Go language version implied by
// the file's //go:build line, or "" when the header has no such line or the
// expression can be satisfied without a version tag.
//
// Go 1.21 introduced per-file language versions: a file may raise (or lower,
// down to go1.21) its language version with a //go:build line. The expression
// must be interpreted structurally instead of looking for a "go1.22" substring:
// "go1.22 || go1.23" implies go1.22, while "linux || (windows && go1.22)"
// implies nothing.
func goBuildConstraintVersion(src string) string {
	src = strings.TrimPrefix(src, "\ufeff")
	inBlockComment := false
	for len(src) > 0 {
		line := src
		if i := strings.IndexByte(src, '\n'); i >= 0 {
			line, src = src[:i], src[i+1:]
		} else {
			src = ""
		}
		line = strings.TrimSpace(line)
		if inBlockComment {
			i := strings.Index(line, "*/")
			if i < 0 {
				continue
			}
			inBlockComment = false
			line = strings.TrimSpace(line[i+2:])
		}
		for strings.HasPrefix(line, "/*") {
			i := strings.Index(line, "*/")
			if i < 0 {
				inBlockComment = true
				line = ""
				break
			}
			line = strings.TrimSpace(line[i+2:])
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "//") {
			if constraint.IsGoBuild(line) {
				expr, err := constraint.Parse(line)
				if err != nil {
					return ""
				}
				return constraint.GoVersion(expr)
			}
			// Other header comments, including a legacy "// +build" line,
			// do not pin a language version.
			continue
		}
		// //go:build must appear before the package clause.
		return ""
	}
	return ""
}
