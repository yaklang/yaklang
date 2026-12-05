// Package encryption provides functions for dealing with cryptography and cryptographic padding.
package encryption

import (
	"bytes"

	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/output"
)

// Padding defines a pad/unpad strategy for block ciphers.
type Padding struct {
	Pad   func(data []byte, blockSize int) ([]byte, bool)
	Unpad func(data []byte, blockSize int) ([]byte, bool)
}

// PKCS7Padding is the standard PKCS#7 padding scheme.
var PKCS7Padding = Padding{
	Pad:   PKCS7Pad,
	Unpad: PKCS7Unpad,
}

// NoPadding skips padding. Data must already be block-aligned.
var NoPadding = Padding{
	Pad:   noPad,
	Unpad: noPad,
}

func noPad(data []byte, blockSize int) ([]byte, bool) {
	if blockSize > 0 && len(data)%blockSize != 0 {
		output.PrintFrameworkError("data is not block-aligned")

		return nil, false
	}

	return data, true
}

// PKCS7Pad applies PKCS#7 padding to data for the given block size.
func PKCS7Pad(data []byte, blockSize int) ([]byte, bool) {
	if blockSize <= 0 {
		output.PrintFrameworkError("Invalid block size")

		return []byte{}, false
	}

	padding := blockSize - (len(data) % blockSize)
	padtext := bytes.Repeat([]byte{byte(padding)}, padding)

	return append(data, padtext...), true
}

// PKCS7Unpad removes PKCS#7 padding from data.
func PKCS7Unpad(data []byte, blockSize int) ([]byte, bool) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		output.PrintFrameworkError("invalid padding")

		return nil, false
	}

	padLen := int(data[len(data)-1])
	if padLen == 0 || padLen > blockSize || padLen > len(data) {
		output.PrintFrameworkError("invalid padding")

		return nil, false
	}

	for i := len(data) - padLen; i < len(data); i++ {
		if data[i] != byte(padLen) {
			output.PrintFrameworkError("invalid padding")

			return nil, false
		}
	}

	return data[:len(data)-padLen], true
}
