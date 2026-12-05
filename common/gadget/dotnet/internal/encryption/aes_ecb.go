package encryption

import (
	"crypto/aes"
	"crypto/cipher"

	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/output"
)

// AESECBEncrypt encrypts plaintext using AES-ECB with PKCS7 padding by default.
// ECB uses no IV: identical plaintext blocks produce identical ciphertext blocks,
// so this mode is insecure for general use and is provided only to interoperate
// with targets that rely on it.
// An optional Padding may be provided to override the default scheme.
func AESECBEncrypt(plaintext, key []byte, padding ...Padding) ([]byte, bool) {
	return aesECBEncrypt(plaintext, key, resolvePadding(padding))
}

func aesECBEncrypt(plaintext, key []byte, pad Padding) ([]byte, bool) {
	block, ok := newAESBlock(key)
	if !ok {
		return nil, false
	}

	padded, ok := pad.Pad(plaintext, aes.BlockSize)
	if !ok {
		return nil, false
	}

	if len(padded)%aes.BlockSize != 0 {
		output.PrintFrameworkError("plaintext not block-aligned")

		return nil, false
	}

	ciphertext := make([]byte, len(padded))
	cryptECBBlocks(block, ciphertext, padded, block.Encrypt)

	return ciphertext, true
}

// AESECBDecrypt decrypts AES-ECB ciphertext with PKCS7 padding by default.
// An optional Padding may be provided to override the default scheme.
func AESECBDecrypt(ciphertext, key []byte, padding ...Padding) ([]byte, bool) {
	return aesECBDecrypt(ciphertext, key, resolvePadding(padding))
}

func aesECBDecrypt(ciphertext, key []byte, pad Padding) ([]byte, bool) {
	block, ok := newAESBlock(key)
	if !ok {
		return nil, false
	}

	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		output.PrintFrameworkError("ciphertext too short or not block-aligned")

		return nil, false
	}

	plaintext := make([]byte, len(ciphertext))
	cryptECBBlocks(block, plaintext, ciphertext, block.Decrypt)

	return pad.Unpad(plaintext, aes.BlockSize)
}

// cryptECBBlocks applies a single-block transform (Encrypt or Decrypt) to every
// block of src, writing the result into dst. Caller guarantees block alignment.
func cryptECBBlocks(block cipher.Block, dst, src []byte, crypt func(dst, src []byte)) {
	bs := block.BlockSize()
	for i := 0; i < len(src); i += bs {
		crypt(dst[i:i+bs], src[i:i+bs])
	}
}
