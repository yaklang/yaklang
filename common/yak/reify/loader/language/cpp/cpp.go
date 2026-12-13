// Package cpp holds the C++ name layer: the Itanium demangler and the marker
// that separates an encoded name from a plain one. C++ carries no compiler
// metadata of its own, so the layer has no detector and no recovery step; it
// is the demangling helper the symbol layer calls. Keep this package free of
// core imports: core/symbol imports it.
//
// The Itanium decoder lives in internal/demangle. It is vendored into this
// repository because the C++ layer will grow its own detector and recovery
// step, and the decoder has to follow the rules of this package rather than an
// external module. Rust names are decoded by loader/language/rust.
package cpp

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/loader/language/cpp/internal/demangle"
)

const maxDemangleInputLen = 32768

// Demangle decodes an Itanium C++ name. A name that is not an encoding comes
// back unchanged, so a caller can compare the result without a second check.
// Rust v0 names are returned unchanged; loader/language/rust decodes them.
func Demangle(name string) string {
	if len(name) > maxDemangleInputLen {
		return name
	}
	if strings.HasPrefix(name, "_R") || strings.HasPrefix(name, "__R") {
		// Rust v0 names are decoded by loader/language/rust. This package
		// cannot call it: the Rust language layer depends on core/symbol,
		// which imports this package.
		return name
	}
	// A Mach-O symbol table prefixes the single underscore of the Itanium
	// encoding with its own underscore. Strip it before decoding.
	candidate := name
	if strings.HasPrefix(candidate, "__Z") {
		candidate = candidate[1:]
	}
	return demangle.Filter(candidate, demangle.MaxLength(16))
}

// Encoded reports whether a name is an encoding this layer recognizes. The
// Rust v0 scheme starts with _R; a symbol table mixes both schemes, so the
// marker covers both. Demangle leaves Rust names unchanged.
func Encoded(name string) bool {
	return strings.HasPrefix(name, "_Z") || strings.HasPrefix(name, "__Z") || strings.HasPrefix(name, "_R")
}
