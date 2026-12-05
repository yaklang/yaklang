package encryption

import (
	"bytes"
	"crypto/cipher"
	"crypto/des"

	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/output"
)

// PKCS5Padding pads bytes based on RFC-8018.
func PKCS5Padding(src []byte, blockSize int) []byte {
	padding := blockSize - len(src)%blockSize
	padtext := bytes.Repeat([]byte{byte(padding)}, padding)

	return append(src, padtext...)
}

// TripleDesEncryption wraps the upstream Go des.NewTripleDESCipher but automatically sets up block size defaults and pads with PKCS#5.
func TripleDesEncryption(key, iv, plainText []byte) ([]byte, bool) {
	block, err := des.NewTripleDESCipher(key)
	if err != nil {
		output.PrintFrameworkError(err.Error())

		return nil, false
	}

	blockSize := block.BlockSize()
	origData := PKCS5Padding(plainText, blockSize)
	blockMode := cipher.NewCBCEncrypter(block, iv)
	cryted := make([]byte, len(origData))
	blockMode.CryptBlocks(cryted, origData)

	return cryted, true
}
