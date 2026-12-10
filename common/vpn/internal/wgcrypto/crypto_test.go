package wgcrypto

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, e := hex.DecodeString(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestBlake2s(t *testing.T) {
	var key [32]byte
	data := make([]byte, 129)
	for i := range data {
		data[i] = byte(i)
	}
	copy(key[:], data)
	for _, tc := range []struct {
		n        int
		sum, tag string
	}{
		{0, "69217a3079908094e11121d042354a7c1f55b6482ca1a51e1b250dfd1ed0eef9", "9536f9b267655743dee97b8a670f9f53"},
		{63, "e57cb79487dd57902432b250733813bd96a84efce59f650fac26e6696aefafc3", "ece382a8bd5018f1de5da44b72cea75b"},
		{64, "56f34e8b96557e90c1f24b52d0c89d51086acf1b00f634cf1dde9233b8eaaa3e", "f1efa90d2547036841ecd3627fafbc36"},
		{65, "1b53ee94aaf34e4b159d48de352c7f0661d0a40edff95a0b1639b4090e974472", "811ff8686d23a435ecbd0bdafcd27b1b"},
		{129, "5bd169e67c82c2c2e98ef7008bdf261f2ddf30b1c00f9e7f275bb3e8a28dc9a2", "5c363ae42a5bec26fbc5e996428d9bd7"},
	} {
		sum := Hash(data[:tc.n])
		tag := MAC(key[:], data[:tc.n])
		if !bytes.Equal(sum[:], unhex(t, tc.sum)) || !bytes.Equal(tag[:], unhex(t, tc.tag)) {
			t.Fatalf("BLAKE2s mismatch at %d bytes", tc.n)
		}
	}
}

// Published AEAD vector from RFC 8439 section 2.8.2.
func TestRFC8439(t *testing.T) {
	key := [32]byte(unhex(t, "808182838485868788898a8b8c8d8e8f909192939495969798999a9b9c9d9e9f"))
	iv := [12]byte(unhex(t, "070000004041424344454647"))
	aad := unhex(t, "50515253c0c1c2c3c4c5c6c7")
	msg := []byte("Ladies and Gentlemen of the class of '99: If I could offer you only one tip for the future, sunscreen would be it.")
	ciphertext := unhex(t, "d31a8d34648e60db7b86afbc53ef7ec2a4aded51296e08fea9e2b5a736ee62d63dbea45e8ca9671282fafb69da92728b1a71de0a9e060b2905d6a5b67ecd3b3692ddbd7f2d778b8c9803aee328091b58fab324e4fad675945585808b4831d7bc3ff4def08e4b7a9de576d26586cec64b61161ae10b594f09e26a7e902ecbd0600691")
	if !bytes.Equal(Seal(key, iv, msg, aad), ciphertext) {
		t.Fatal("AEAD encryption mismatch")
	}
	if plain, ok := Open(key, iv, ciphertext, aad); !ok || !bytes.Equal(plain, msg) {
		t.Fatal("AEAD decryption mismatch")
	}
	ciphertext[len(ciphertext)-1] ^= 1
	if _, ok := Open(key, iv, ciphertext, aad); ok {
		t.Fatal("accepted altered tag")
	}
}

// Cross-implementation vector for the cookie AEAD (libsodium).
func TestCookieAEAD(t *testing.T) {
	var key [32]byte
	for i := range key {
		key[i] = byte(i)
	}
	iv := [24]byte(key[:24])
	got := XSeal(key, iv, []byte("This is a cookie"), []byte("cookie mac data"))
	if !bytes.Equal(got, unhex(t, "caaa660cb0bbfe8e526445a1a439c18dfb951c30ddc9c9357f2c7992e56bf641")) {
		t.Fatal("XChaCha20-Poly1305 mismatch")
	}
}

// Digest of 260 libsodium AEAD outputs covering short, aligned and MTU-sized inputs.
func TestAEADBoundaryCorpus(t *testing.T) {
	hash := sha256.New()
	for i := 0; i < 260; i++ {
		key := [32]byte(bytes.Repeat([]byte{byte(i)}, 32))
		var iv [12]byte
		for j := range iv {
			iv[j] = byte(i + j)
		}
		aad := bytes.Repeat([]byte{0xff}, i%34)
		plain := make([]byte, i)
		for j := range plain {
			plain[j] = byte(37*j + i)
		}
		if i >= 256 {
			plain = bytes.Repeat([]byte{0xff}, 1380)
		}
		hash.Write(Seal(key, iv, plain, aad))
	}
	if !bytes.Equal(hash.Sum(nil), unhex(t, "c5abc992f15565a0e7ed2b2c7d09c6a68cd7c2a9a65dd06ab227fa8a38659d3b")) {
		t.Fatal("AEAD boundary vector mismatch")
	}
}
