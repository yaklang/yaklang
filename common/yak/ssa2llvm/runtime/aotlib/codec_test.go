package aotlib

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCodecExports_AESCBCRoundTrip(t *testing.T) {
	for _, name := range []string{
		"AESCBCEncrypt", "AESCBCDecrypt",
		"AESCBCEncryptWithZeroPadding", "AESCBCDecryptWithZeroPadding",
		"AESCBCEncryptWithPKCS7Padding", "AESCBCDecryptWithPKCS7Padding",
		"AESEncrypt", "AESDecrypt",
	} {
		require.Contains(t, CodecExports, name)
	}

	enc := CodecExports["AESCBCEncrypt"].(func([]byte, interface{}, []byte) ([]byte, error))
	dec := CodecExports["AESCBCDecrypt"].(func([]byte, interface{}, []byte) ([]byte, error))
	key := []byte("0123456789abcdef")
	iv := []byte("abcdefghijklmnop")

	ct, err := enc(key, "hello from aot", iv)
	require.NoError(t, err)
	pt, err := dec(key, ct, iv)
	require.NoError(t, err)
	require.Equal(t, "hello from aot", string(pt))
}
