package dotnet

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

// withDeterministicIV injects a deterministic AES-CBC IV source so Protect
// output can be asserted without environment-variable switches.
func withDeterministicIV(t *testing.T) {
	t.Helper()
	old := viewStateRandReader
	viewStateRandReader = bytes.NewReader(bytes.Repeat([]byte{0x01}, 256))
	t.Cleanup(func() { viewStateRandReader = old })
}

const (
	viewStateValidationKeyHex = "00112233445566778899aabbccddeeff"
	viewStateDecryptionKeyHex = "ffeeddccbbaa99887766554433221100"
	viewStateGenerator        = "12345678"
	viewStateWebPath          = "/default.aspx"
)

func TestGenerateViewstateHMACDeterministicVector(t *testing.T) {
	got, err := GenerateViewstateHMAC("hello", "sha256", viewStateValidationKeyHex)
	if err != nil {
		t.Fatalf("GenerateViewstateHMAC: %v", err)
	}
	const want = "25583405b35bd64a6f8d0829c676a3b72db067eb80edf3dba3a405d66dc7a94e"
	if got != want {
		t.Fatalf("sha256 HMAC = %s, want %s", got, want)
	}

	got, err = GenerateViewstateHMAC("hello", "sha1", viewStateValidationKeyHex)
	if err != nil {
		t.Fatalf("GenerateViewstateHMAC sha1: %v", err)
	}
	const wantSHA1 = "762206a811e2a1c75d13094332d7693a971c4591"
	if got != wantSHA1 {
		t.Fatalf("sha1 HMAC = %s, want %s", got, wantSHA1)
	}

	if _, err := GenerateViewstateHMAC("hello", "md5", viewStateValidationKeyHex); err == nil {
		t.Fatal("expected unsupported algorithm error")
	}
	if _, err := GenerateViewstateHMAC("hello", "sha256", "not-hex"); err == nil {
		t.Fatal("expected invalid hex key error")
	}
}

func TestCreateViewstatePayloadDeterministicVector(t *testing.T) {
	got, err := CreateViewstatePayload("PAYLOAD", viewStateValidationKeyHex, viewStateGenerator)
	if err != nil {
		t.Fatalf("CreateViewstatePayload: %v", err)
	}
	const want = "UEFZTE9BRDnc95myi365uHgizckEUcPzAC8FCFEiluglefy2/th0"
	if got != want {
		t.Fatalf("viewstate payload = %s, want %s", got, want)
	}

	raw, err := base64.StdEncoding.DecodeString(got)
	if err != nil {
		t.Fatalf("payload is not valid base64: %v", err)
	}
	if len(raw) != len("PAYLOAD")+sha256.Size {
		t.Fatalf("unexpected decoded length %d", len(raw))
	}

	key, _ := hex.DecodeString(viewStateValidationKeyHex)
	generator, _ := hex.DecodeString(viewStateGenerator)
	for i, j := 0, len(generator)-1; i < j; i, j = i+1, j-1 {
		generator[i], generator[j] = generator[j], generator[i]
	}
	h := hmac.New(sha256.New, key)
	h.Write([]byte("PAYLOAD" + string(generator)))
	if !hmac.Equal(raw[len("PAYLOAD"):], h.Sum(nil)) {
		t.Fatal("appended HMAC does not validate")
	}
}

func TestDeriveKeysDeterministicVector(t *testing.T) {
	decryptionKey, validationKey, err := DeriveKeys(viewStateDecryptionKeyHex, viewStateValidationKeyHex, viewStateWebPath)
	if err != nil {
		t.Fatalf("DeriveKeys: %v", err)
	}
	if len(decryptionKey) != 16 || len(validationKey) != 16 {
		t.Fatalf("unexpected derived key lengths: %d/%d", len(decryptionKey), len(validationKey))
	}
	if got := hex.EncodeToString(decryptionKey); got != "d524744bf31b8c4c5bc8dcf77adc0c77" {
		t.Fatalf("derived decryption key = %s", got)
	}
	if got := hex.EncodeToString(validationKey); got != "772d2b041b77e67f0351050ba5b995a2" {
		t.Fatalf("derived validation key = %s", got)
	}

	if _, _, err := DeriveKeys("zz", viewStateValidationKeyHex, viewStateWebPath); err == nil {
		t.Fatal("expected invalid decryption key error")
	}
	if _, _, err := DeriveKeys(viewStateDecryptionKeyHex, "zz", viewStateWebPath); err == nil {
		t.Fatal("expected invalid validation key error")
	}
}

func TestProtectDeterministicVector(t *testing.T) {
	withDeterministicIV(t)

	got, err := Protect(viewStateDecryptionKeyHex, viewStateValidationKeyHex, "sha256", "aes", viewStateWebPath, []byte("PAYLOAD"))
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}
	const want = "AQEBAQEBAQEBAQEBAQEBAX+LrZ/bsLMxDaxn7eOOp+Yjf/1CZ6JHipakcaoSKfP8cprkZTNWcN4HgE4tMeetrg=="
	if got != want {
		t.Fatalf("Protect output = %s, want %s", got, want)
	}

	again, err := Protect(viewStateDecryptionKeyHex, viewStateValidationKeyHex, "sha256", "aes", viewStateWebPath, []byte("PAYLOAD"))
	if err != nil {
		t.Fatalf("Protect (second run): %v", err)
	}
	if got != again {
		t.Fatal("Protect output is not deterministic with the injected IV")
	}

	raw, err := base64.StdEncoding.DecodeString(got)
	if err != nil {
		t.Fatalf("Protect output is not valid base64: %v", err)
	}
	if len(raw) != aes.BlockSize+16+sha256.Size {
		t.Fatalf("unexpected protected payload length %d", len(raw))
	}

	data, mac := raw[:len(raw)-sha256.Size], raw[len(raw)-sha256.Size:]
	if string(data[:aes.BlockSize]) != strings.Repeat("\x01", aes.BlockSize) {
		t.Fatal("deterministic IV is not 16 * 0x01")
	}

	derivedDecryptionKey, derivedValidationKey, err := DeriveKeys(viewStateDecryptionKeyHex, viewStateValidationKeyHex, viewStateWebPath)
	if err != nil {
		t.Fatalf("DeriveKeys: %v", err)
	}

	h := hmac.New(sha256.New, derivedValidationKey)
	h.Write(data)
	if !hmac.Equal(mac, h.Sum(nil)) {
		t.Fatal("Protect MAC does not validate")
	}

	block, err := aes.NewCipher(derivedDecryptionKey)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	padded := make([]byte, len(data)-aes.BlockSize)
	cipher.NewCBCDecrypter(block, data[:aes.BlockSize]).CryptBlocks(padded, data[aes.BlockSize:])
	if plaintext := codec.PKCS7UnPadding(padded); string(plaintext) != "PAYLOAD" {
		t.Fatalf("decrypted plaintext = %q, want PAYLOAD", plaintext)
	}
}

func TestProtectErrors(t *testing.T) {
	withDeterministicIV(t)

	if _, err := Protect(viewStateDecryptionKeyHex, viewStateValidationKeyHex, "md5", "aes", viewStateWebPath, []byte("x")); err == nil {
		t.Fatal("expected unsupported validation algorithm error")
	}
	if _, err := Protect(viewStateDecryptionKeyHex, viewStateValidationKeyHex, "sha256", "des", viewStateWebPath, []byte("x")); err == nil {
		t.Fatal("expected unsupported encryption algorithm error")
	}
	if _, err := Protect("zz", viewStateValidationKeyHex, "sha256", "aes", viewStateWebPath, []byte("x")); err == nil {
		t.Fatal("expected invalid decryption key error")
	}
	if _, err := EncryptViewState([]byte("x"), []byte("short"), []byte("0123456789abcdef"), "sha256", "aes"); err == nil {
		t.Fatal("expected invalid AES key length error")
	}
}

func TestGeneratorToArray(t *testing.T) {
	got, err := GeneratorToArray(viewStateGenerator)
	if err != nil {
		t.Fatalf("GeneratorToArray: %v", err)
	}
	if hex.EncodeToString(got) != "78563412" {
		t.Fatalf("generator bytes = %x", got)
	}

	if _, err := GeneratorToArray("1234"); err == nil {
		t.Fatal("expected invalid generator length error")
	}
	if _, err := GeneratorToArray("zzzzzzzz"); err == nil {
		t.Fatal("expected invalid generator hex error")
	}
}

func TestCreateViewstatePayloadSHA1(t *testing.T) {
	payload, err := CreateViewstatePayloadWithAlg("PAYLOAD", viewStateValidationKeyHex, viewStateGenerator, "sha1")
	if err != nil {
		t.Fatalf("CreateViewstatePayloadWithAlg: %v", err)
	}

	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatalf("payload is not valid base64: %v", err)
	}
	if len(raw) != len("PAYLOAD")+sha1.Size {
		t.Fatalf("unexpected decoded length %d", len(raw))
	}

	key, _ := hex.DecodeString(viewStateValidationKeyHex)
	generator, _ := hex.DecodeString(viewStateGenerator)
	for i, j := 0, len(generator)-1; i < j; i, j = i+1, j-1 {
		generator[i], generator[j] = generator[j], generator[i]
	}
	h := hmac.New(sha1.New, key)
	h.Write([]byte("PAYLOAD" + string(generator)))
	if !hmac.Equal(raw[len("PAYLOAD"):], h.Sum(nil)) {
		t.Fatal("appended SHA1 HMAC does not validate")
	}

	if _, err := CreateViewstatePayloadWithAlg("PAYLOAD", viewStateValidationKeyHex, viewStateGenerator, "md5"); err == nil {
		t.Fatal("expected unsupported validation algorithm error")
	}
}

func TestProviderWrapViewState(t *testing.T) {
	withDeterministicIV(t)

	p := NewProvider()
	wrapper, ok := p.(gadget.ViewStateWrapper)
	if !ok {
		t.Fatal("provider does not implement gadget.ViewStateWrapper")
	}

	legacy, err := wrapper.WrapViewState(&gadget.ViewStateRequest{
		Payload:       []byte("PAYLOAD"),
		ValidationKey: viewStateValidationKeyHex,
		Generator:     viewStateGenerator,
	})
	if err != nil {
		t.Fatalf("WrapViewState legacy: %v", err)
	}
	if legacy != "UEFZTE9BRDnc95myi365uHgizckEUcPzAC8FCFEiluglefy2/th0" {
		t.Fatalf("legacy wrap = %s", legacy)
	}

	legacySHA1, err := wrapper.WrapViewState(&gadget.ViewStateRequest{
		Payload:       []byte("PAYLOAD"),
		ValidationKey: viewStateValidationKeyHex,
		ValidationAlg: "sha1",
		Generator:     viewStateGenerator,
	})
	if err != nil {
		t.Fatalf("WrapViewState legacy sha1: %v", err)
	}
	wantSHA1, err := CreateViewstatePayloadWithAlg("PAYLOAD", viewStateValidationKeyHex, viewStateGenerator, "sha1")
	if err != nil {
		t.Fatalf("CreateViewstatePayloadWithAlg sha1: %v", err)
	}
	if legacySHA1 != wantSHA1 {
		t.Fatalf("legacy sha1 wrap = %s, want %s", legacySHA1, wantSHA1)
	}

	protected, err := wrapper.WrapViewState(&gadget.ViewStateRequest{
		Payload:       []byte("PAYLOAD"),
		ValidationKey: viewStateValidationKeyHex,
		DecryptionKey: viewStateDecryptionKeyHex,
		WebPath:       viewStateWebPath,
	})
	if err != nil {
		t.Fatalf("WrapViewState protect: %v", err)
	}
	if protected != "AQEBAQEBAQEBAQEBAQEBAX+LrZ/bsLMxDaxn7eOOp+Yjf/1CZ6JHipakcaoSKfP8cprkZTNWcN4HgE4tMeetrg==" {
		t.Fatalf("protect wrap = %s", protected)
	}

	errorCases := []struct {
		name string
		req  *gadget.ViewStateRequest
		want string
	}{
		{name: "nil", req: nil, want: "nil ViewState request"},
		{name: "missing validation key", req: &gadget.ViewStateRequest{Payload: []byte("x")}, want: "validation key"},
		{name: "missing generator", req: &gadget.ViewStateRequest{Payload: []byte("x"), ValidationKey: viewStateValidationKeyHex}, want: "generator"},
		{name: "missing web path", req: &gadget.ViewStateRequest{Payload: []byte("x"), ValidationKey: viewStateValidationKeyHex, DecryptionKey: viewStateDecryptionKeyHex}, want: "web path"},
	}
	for _, tt := range errorCases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, err := wrapper.WrapViewState(tt.req)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want substring %q", err, tt.want)
			}
		})
	}
}
