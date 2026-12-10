package pickle

import (
	"fmt"
	"unicode/utf8"
)

// This file contains the two protocol encoding guards shared by the generic
// assembler and the public Fragment builders. Concrete preset constructors
// live in the XOR-encoded plan archive, not in Go.

// encodeString validates s as a Python string and encodes it as a
// BINUNICODE fragment. label names the logical parameter in the error
// message (for example `parameter "cmd"`).
func encodeString(label, s string) (Fragment, error) {
	if !utf8.ValidString(s) {
		return nil, fmt.Errorf("cannot encode %s as BINUNICODE: invalid UTF-8", label)
	}
	frag, ok := Str(s)
	if !ok {
		return nil, fmt.Errorf("cannot encode %s as BINUNICODE: exceeds 4-byte length cap", label)
	}

	return frag, nil
}

// encodeGlobalName validates a GLOBAL module/attr name. Newlines are
// rejected because GLOBAL uses '\n' as its field terminator.
func encodeGlobalName(label, s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("cannot encode %s as GLOBAL: invalid UTF-8", label)
	}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			return fmt.Errorf("cannot encode %s as GLOBAL: contains newline", label)
		}
	}

	return nil
}
