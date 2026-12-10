// Package cpp holds the C++ name layer: the Itanium demangler and the marker
// that separates an encoded name from a plain one. C++ carries no compiler
// metadata of its own, so the layer has no detector and no recovery step; it
// is the demangling helper the symbol layer calls. Keep this package free of
// core imports: core/symbol imports it.
package cpp

import (
	"strings"

	"github.com/ianlancetaylor/demangle"
)

// Demangle decodes an Itanium C++ name. A name that is not an encoding comes
// back unchanged, so a caller can compare the result without a second check.
func Demangle(name string) string { return demangle.Filter(name) }

// Encoded reports whether a name is an encoding a demangler can decode. The
// Rust v0 scheme starts with _R; a symbol table mixes both schemes, so the
// marker covers both.
func Encoded(name string) bool {
	return strings.HasPrefix(name, "_Z") || strings.HasPrefix(name, "__Z") || strings.HasPrefix(name, "_R")
}
