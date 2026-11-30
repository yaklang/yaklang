package codec

import (
	"encoding/hex"
	"fmt"
	"strings"

	"golang.org/x/crypto/blowfish"
)

// BlowfishECBEncryptHex encrypts UTF-8 text with Blowfish ECB and returns lowercase hex.
// The AE demo uses space padding and does not add a full padding block when the input
// already aligns to Blowfish's 8-byte block size.
func BlowfishECBEncryptHex(plainText, key string) (string, error) {
	block, err := blowfish.NewCipher([]byte(key))
	if err != nil {
		return "", fmt.Errorf("create Blowfish cipher: %w", err)
	}

	plainBytes := []byte(plainText)
	blockSize := block.BlockSize()
	if remainder := len(plainBytes) % blockSize; remainder != 0 {
		plainBytes = append(plainBytes, []byte(strings.Repeat(" ", blockSize-remainder))...)
	}

	cipherBytes := make([]byte, len(plainBytes))
	for offset := 0; offset < len(plainBytes); offset += blockSize {
		block.Encrypt(cipherBytes[offset:offset+blockSize], plainBytes[offset:offset+blockSize])
	}
	return hex.EncodeToString(cipherBytes), nil
}

// BlowfishECBDecryptHex decodes lowercase or uppercase hex, decrypts Blowfish ECB,
// and removes the trailing ASCII-space padding used by the AE demo.
func BlowfishECBDecryptHex(cipherTextHex, key string) (string, error) {
	cipherBytes, err := hex.DecodeString(strings.TrimSpace(cipherTextHex))
	if err != nil {
		return "", fmt.Errorf("decode Blowfish ciphertext hex: %w", err)
	}

	block, err := blowfish.NewCipher([]byte(key))
	if err != nil {
		return "", fmt.Errorf("create Blowfish cipher: %w", err)
	}
	blockSize := block.BlockSize()
	if len(cipherBytes) == 0 || len(cipherBytes)%blockSize != 0 {
		return "", fmt.Errorf("Blowfish ECB ciphertext length must be a positive multiple of %d bytes", blockSize)
	}

	plainBytes := make([]byte, len(cipherBytes))
	for offset := 0; offset < len(cipherBytes); offset += blockSize {
		block.Decrypt(plainBytes[offset:offset+blockSize], cipherBytes[offset:offset+blockSize])
	}
	return strings.TrimRight(string(plainBytes), " "), nil
}
