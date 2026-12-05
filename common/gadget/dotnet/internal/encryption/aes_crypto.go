package encryption

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"io"

	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/output"
)

func newAESBlock(key []byte) (cipher.Block, bool) {
	block, err := aes.NewCipher(key)
	if err != nil {
		output.PrintFrameworkError(err.Error())

		return nil, false
	}

	return block, true
}

func newAESGCM(key []byte) (cipher.AEAD, bool) {
	block, ok := newAESBlock(key)
	if !ok {
		return nil, false
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		output.PrintFrameworkError(err.Error())

		return nil, false
	}

	return gcm, true
}

func resolvePadding(p []Padding) Padding {
	if len(p) > 0 {
		return p[0]
	}

	return PKCS7Padding
}

// AESCBCEncrypt encrypts plaintext using AES-CBC with PKCS7 padding by default.
// IV is prepended to the ciphertext.
// An optional Padding may be provided to override the default scheme.
func AESCBCEncrypt(plaintext, key []byte, padding ...Padding) ([]byte, bool) {
	return aesCBCEncrypt(plaintext, key, nil, true, resolvePadding(padding))
}

// AESCBCEncryptWithIV encrypts plaintext using AES-CBC with a caller-provided IV.
// Returns only the ciphertext (IV is not prepended).
// An optional Padding may be provided to override the default PKCS7 scheme.
func AESCBCEncryptWithIV(plaintext, key, iv []byte, padding ...Padding) ([]byte, bool) {
	return aesCBCEncrypt(plaintext, key, iv, false, resolvePadding(padding))
}

func aesCBCEncrypt(plaintext, key, iv []byte, prependIV bool, pad Padding) ([]byte, bool) {
	block, ok := newAESBlock(key)
	if !ok {
		return nil, false
	}

	padded, ok := pad.Pad(plaintext, aes.BlockSize)
	if !ok {
		return nil, false
	}

	if iv == nil {
		iv = make([]byte, aes.BlockSize)
		if _, err := io.ReadFull(rand.Reader, iv); err != nil {
			output.PrintFrameworkError(err.Error())

			return nil, false
		}
	}

	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ciphertext, padded)

	if prependIV {
		result := make([]byte, 0, len(iv)+len(ciphertext))
		result = append(result, iv...)
		result = append(result, ciphertext...)
		ciphertext = result
	}

	return ciphertext, true
}

// AESCBCDecrypt decrypts AES-CBC ciphertext with PKCS7 padding by default.
// Expects IV prepended to the ciphertext.
// An optional Padding may be provided to override the default scheme.
func AESCBCDecrypt(ciphertext, key []byte, padding ...Padding) ([]byte, bool) {
	if len(ciphertext) < aes.BlockSize*2 || len(ciphertext)%aes.BlockSize != 0 {
		output.PrintFrameworkError("ciphertext too short or not block-aligned")

		return nil, false
	}

	return aesCBCDecrypt(ciphertext[aes.BlockSize:], key, ciphertext[:aes.BlockSize], resolvePadding(padding))
}

// AESCBCDecryptWithIV decrypts AES-CBC ciphertext with a caller-provided IV.
// An optional Padding may be provided to override the default PKCS7 scheme.
func AESCBCDecryptWithIV(ciphertext, key, iv []byte, padding ...Padding) ([]byte, bool) {
	if len(ciphertext)%aes.BlockSize != 0 {
		output.PrintFrameworkError("ciphertext not block-aligned")

		return nil, false
	}

	return aesCBCDecrypt(ciphertext, key, iv, resolvePadding(padding))
}

func aesCBCDecrypt(ciphertext, key, iv []byte, pad Padding) ([]byte, bool) {
	block, ok := newAESBlock(key)
	if !ok {
		return nil, false
	}

	plaintext := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plaintext, ciphertext)

	return pad.Unpad(plaintext, aes.BlockSize)
}

// AESGCMEncrypt encrypts plaintext using AES-GCM.
// Nonce is prepended to the ciphertext.
func AESGCMEncrypt(plaintext, key []byte) ([]byte, bool) {
	gcm, ok := newAESGCM(key)
	if !ok {
		return nil, false
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		output.PrintFrameworkError(err.Error())

		return nil, false
	}

	return gcm.Seal(nonce, nonce, plaintext, nil), true
}

// AESGCMDecrypt decrypts AES-GCM ciphertext.
// Expects nonce prepended to the ciphertext.
func AESGCMDecrypt(ciphertext, key []byte) ([]byte, bool) {
	gcm, ok := newAESGCM(key)
	if !ok {
		return nil, false
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		output.PrintFrameworkError("ciphertext too short")

		return nil, false
	}

	nonce, raw := ciphertext[:nonceSize], ciphertext[nonceSize:]

	plaintext, err := gcm.Open(nil, nonce, raw, nil)
	if err != nil {
		output.PrintFrameworkError(err.Error())

		return nil, false
	}

	return plaintext, true
}
