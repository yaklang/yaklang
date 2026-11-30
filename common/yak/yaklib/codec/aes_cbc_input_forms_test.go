package codec

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	testAESKey = []byte("0123456789abcdef")
	testAESIV  = []byte("abcdefghijklmnop")
)

// bytesInputForm 是 yak 用户把一段二进制（例如 AES 密文）传进 codec 时常见的入参形式
type bytesInputForm struct {
	Name string
	In   interface{}
}

// bytesToInputForms 把一段原始字节展开成 codec 需要能正确处理的多种入参形式。
// 注意：hex / base64 形式指“先解码成 []byte 再传入”，直接传编码后的字符串属于调用方错误。
func bytesToInputForms(raw []byte) []bytesInputForm {
	ints := make([]int, len(raw))
	int64s := make([]int64, len(raw))
	uint16s := make([]uint16, len(raw))
	floats := make([]float64, len(raw))
	anyInts := make([]interface{}, len(raw))
	anyInt64s := make([]interface{}, len(raw))
	for i, b := range raw {
		ints[i] = int(b)
		int64s[i] = int64(b)
		uint16s[i] = uint16(b)
		floats[i] = float64(b)
		anyInts[i] = int(b)
		anyInt64s[i] = int64(b)
	}

	return []bytesInputForm{
		{Name: "[]byte", In: raw},
		{Name: "hexDecoded []byte", In: mustDecodeHex(hex.EncodeToString(raw))},
		{Name: "base64Decoded []byte", In: mustDecodeBase64(base64.StdEncoding.EncodeToString(raw))},
		{Name: "[]int", In: ints},
		{Name: "[]int64", In: int64s},
		{Name: "[]uint16", In: uint16s},
		{Name: "[]float64", In: floats},
		{Name: "[]interface{} of int", In: anyInts},
		{Name: "[]interface{} of int64", In: anyInt64s},
	}
}

func mustDecodeHex(s string) []byte {
	raw, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return raw
}

func mustDecodeBase64(s string) []byte {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return raw
}

// patternBytes 生成 n 个确定性字节（含 0x00 与 0xff），避免用常量明文掩盖转换错误
func patternBytes(n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(i * 7 % 256)
	}
	return out
}

// TestAESCBCDecryptCiphertextLengthsAndInputForms 复现并锁定 memfit 报告的场景：
// 16/32/48/64 字节密文（即 1~4 个块）在 []byte / hex / base64 / 数字列表入参下都必须完整解出原文，
// 而不是只返回单块或返回与密文等长的垃圾。
func TestAESCBCDecryptCiphertextLengthsAndInputForms(t *testing.T) {
	for _, ctLen := range []int{16, 32, 48, 64} {
		// PKCS5 会额外补一个块，因此明文取 ctLen-1 就能得到 ctLen 字节的密文
		pt := patternBytes(ctLen - 1)
		t.Run(fmt.Sprintf("ct=%dbytes", ctLen), func(t *testing.T) {
			ct, err := AESCBCEncrypt(testAESKey, pt, testAESIV)
			require.NoError(t, err)
			require.Len(t, ct, ctLen)

			for _, form := range bytesToInputForms(ct) {
				got, err := AESCBCDecrypt(testAESKey, form.In, testAESIV)
				require.NoError(t, err, "input form %s", form.Name)
				require.Equal(t, pt, got, "input form %s must decrypt to the original plaintext", form.Name)
			}
		})
	}
}

// TestAESCBCDecryptLargeMultiBlock 覆盖 4KB 明文（256 个块），防止任何“只处理单块”的实现回归。
func TestAESCBCDecryptLargeMultiBlock(t *testing.T) {
	pt := patternBytes(4096)
	ct, err := AESCBCEncrypt(testAESKey, pt, testAESIV)
	require.NoError(t, err)
	require.Len(t, ct, 4112)

	nums := make([]int, len(ct))
	for i, b := range ct {
		nums[i] = int(b)
	}
	for _, form := range []bytesInputForm{
		{Name: "[]byte", In: ct},
		{Name: "[]int", In: nums},
	} {
		got, err := AESCBCDecrypt(testAESKey, form.In, testAESIV)
		require.NoError(t, err, "input form %s", form.Name)
		require.Equal(t, pt, got, "input form %s", form.Name)
	}
}

// TestAESCBCBinaryPlaintextWithNUL 覆盖含 0x00 的二进制明文：NUL 不能被当成字符串结束符，
// 数字列表入参也不能把 0 变成字符 '0'。
func TestAESCBCBinaryPlaintextWithNUL(t *testing.T) {
	pt := []byte{0x00, 0x41, 0x00, 0x00, 0xff, 0x00, 'Z', 0x00, 0x00}
	ct, err := AESCBCEncrypt(testAESKey, pt, testAESIV)
	require.NoError(t, err)
	require.Len(t, ct, 16)

	for _, form := range bytesToInputForms(ct) {
		got, err := AESCBCDecrypt(testAESKey, form.In, testAESIV)
		require.NoError(t, err, "input form %s", form.Name)
		require.Equal(t, pt, got, "input form %s", form.Name)
	}
}

// TestAESCBCZeroPaddingNumericListInput 覆盖 ZeroPadding 变体 + 数字列表入参
func TestAESCBCZeroPaddingNumericListInput(t *testing.T) {
	pt := patternBytes(32) // 32 字节，末字节 0xd9，不会被 ZeroUnPadding 误删
	require.Len(t, pt, 32)

	ct, err := AESEncryptCBCWithZeroPadding(testAESKey, pt, testAESIV)
	require.NoError(t, err)
	require.Len(t, ct, 32)

	for _, form := range bytesToInputForms(ct) {
		got, err := AESDecryptCBCWithZeroPadding(testAESKey, form.In, testAESIV)
		require.NoError(t, err, "input form %s", form.Name)
		require.Equal(t, pt, got, "input form %s", form.Name)
	}
}

// TestAESCBCMultiBlockKnownAnswer 用 openssl 生成的参考密文做已知答案测试，
// 证明多块 CBC 加解密本身（而不是只靠自加密自解密）是正确的。
//
// 参考命令：
//
//	printf 'The quick brown fox jumps over the lazy dog 0123456789ABCDEF' \
//	  | openssl enc -aes-128-cbc -K 30313233343536373839616263646566 \
//	      -iv 6162636465666768696a6b6c6d6e6f70 | xxd -p -c 128
//
// key = "0123456789abcdef", iv = "abcdefghijklmnop", 明文 60 字节 -> 密文 64 字节
func TestAESCBCMultiBlockKnownAnswer(t *testing.T) {
	const plaintext = "The quick brown fox jumps over the lazy dog 0123456789ABCDEF"
	const wantCipherHex = "8908ab27816299f75d4f7fb688764d451b87b92e379e822e7f20016d5a3fd74a" +
		"d46df306041dc3352631e5265a259558e877a99d39d2c513ffed903ffac4d6aa"

	ct, err := AESCBCEncrypt(testAESKey, plaintext, testAESIV)
	require.NoError(t, err)
	require.Equal(t, wantCipherHex, hex.EncodeToString(ct), "encrypt must match openssl reference")

	// 末字节 0xaa=170 > 长度 64，PKCS5UnPadding 会原样返回，不会截断
	got, err := AESCBCDecrypt(testAESKey, ct, testAESIV)
	require.NoError(t, err)
	require.Equal(t, []byte(plaintext), got)

	// 同一份密文改用数字列表入参，也必须解出同样的 60 字节
	nums := make([]interface{}, len(ct))
	for i, b := range ct {
		nums[i] = int64(b)
	}
	gotFromList, err := AESCBCDecrypt(testAESKey, nums, testAESIV)
	require.NoError(t, err)
	require.Equal(t, []byte(plaintext), gotFromList)
}

// TestAESCBCEncryptSharesByteConversionWithDecrypt 说明 encrypt / decrypt 走的是同一个
// interfaceToBytes：报告里“encrypt 正常、decrypt 不正常”只是入参形式不同（明文是 string，
// 密文是数字列表），用数字列表当明文加密同样会坏。这里锁定两者必须等价。
func TestAESCBCEncryptSharesByteConversionWithDecrypt(t *testing.T) {
	pt := patternBytes(48)
	want, err := AESCBCEncrypt(testAESKey, pt, testAESIV)
	require.NoError(t, err)
	require.Len(t, want, 64)

	for _, form := range bytesToInputForms(pt) {
		got, err := AESCBCEncrypt(testAESKey, form.In, testAESIV)
		require.NoError(t, err, "input form %s", form.Name)
		require.Equal(t, want, got, "input form %s must encrypt exactly like []byte", form.Name)
	}
}

// TestAESCBCDecryptFixedSizeArrayInput 覆盖 Go 侧才会出现的定长数组入参（[64]byte）
func TestAESCBCDecryptFixedSizeArrayInput(t *testing.T) {
	pt := patternBytes(60)
	ct, err := AESCBCEncrypt(testAESKey, pt, testAESIV)
	require.NoError(t, err)

	var arr [64]byte
	copy(arr[:], ct)

	got, err := AESCBCDecrypt(testAESKey, arr, testAESIV)
	require.NoError(t, err)
	require.Equal(t, pt, got)
}
