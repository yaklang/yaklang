// Package wgcrypto implements the fixed-size primitives used by WireGuard.
// Its callers only process bounded handshake messages and IP datagrams.
package wgcrypto

import (
	"encoding/binary"
	"math/bits"
)

var blakeIV = [8]uint32{
	0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
	0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
}

// Message permutations from RFC 7693, section 2.7.
var sigma = [10][16]uint8{
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
	{14, 10, 4, 8, 9, 15, 13, 6, 1, 12, 0, 2, 11, 7, 5, 3},
	{11, 8, 12, 0, 5, 2, 15, 13, 10, 14, 3, 6, 7, 1, 9, 4},
	{7, 9, 3, 1, 13, 12, 11, 14, 2, 6, 5, 10, 4, 0, 15, 8},
	{9, 0, 5, 7, 2, 4, 10, 15, 14, 1, 11, 12, 6, 8, 3, 13},
	{2, 12, 6, 10, 0, 11, 8, 3, 4, 13, 7, 5, 15, 14, 1, 9},
	{12, 5, 1, 15, 14, 13, 4, 10, 0, 7, 6, 3, 9, 2, 8, 11},
	{13, 11, 7, 14, 12, 1, 3, 9, 5, 0, 15, 4, 8, 6, 2, 10},
	{6, 15, 14, 9, 11, 3, 0, 8, 12, 2, 13, 7, 1, 4, 10, 5},
	{10, 2, 8, 4, 7, 6, 1, 5, 15, 11, 9, 14, 3, 12, 13, 0},
}

func blakeMix(v *[16]uint32, a, b, c, d int, x, y uint32) {
	v[a] += v[b] + x
	v[d] = bits.RotateLeft32(v[d]^v[a], -16)
	v[c] += v[d]
	v[b] = bits.RotateLeft32(v[b]^v[c], -12)
	v[a] += v[b] + y
	v[d] = bits.RotateLeft32(v[d]^v[a], -8)
	v[c] += v[d]
	v[b] = bits.RotateLeft32(v[b]^v[c], -7)
}

func compress(h *[8]uint32, block []byte, count uint64, final bool) {
	var m, v [16]uint32
	for i := range m {
		m[i] = binary.LittleEndian.Uint32(block[4*i:])
	}
	copy(v[:8], h[:])
	copy(v[8:], blakeIV[:])
	v[12] ^= uint32(count)
	v[13] ^= uint32(count >> 32)
	if final {
		v[14] = ^v[14]
	}
	for _, s := range sigma {
		blakeMix(&v, 0, 4, 8, 12, m[s[0]], m[s[1]])
		blakeMix(&v, 1, 5, 9, 13, m[s[2]], m[s[3]])
		blakeMix(&v, 2, 6, 10, 14, m[s[4]], m[s[5]])
		blakeMix(&v, 3, 7, 11, 15, m[s[6]], m[s[7]])
		blakeMix(&v, 0, 5, 10, 15, m[s[8]], m[s[9]])
		blakeMix(&v, 1, 6, 11, 12, m[s[10]], m[s[11]])
		blakeMix(&v, 2, 7, 8, 13, m[s[12]], m[s[13]])
		blakeMix(&v, 3, 4, 9, 14, m[s[14]], m[s[15]])
	}
	for i := range h {
		h[i] ^= v[i] ^ v[i+8]
	}
}

func blake(data, key []byte, size int) (out [32]byte) {
	h := blakeIV
	h[0] ^= 0x01010000 | uint32(len(key))<<8 | uint32(size)
	var block [64]byte
	var count uint64
	if len(key) != 0 {
		copy(block[:], key)
		count = 64
		if len(data) > 0 {
			compress(&h, block[:], count, false)
			clear(block[:])
		}
	}
	for len(data) > 64 {
		count += 64
		compress(&h, data[:64], count, false)
		data = data[64:]
	}
	copy(block[:], data)
	compress(&h, block[:], count+uint64(len(data)), true)
	for i, word := range h {
		binary.LittleEndian.PutUint32(out[4*i:], word)
	}
	return
}

func Hash(data []byte) [32]byte { return blake(data, nil, 32) }

func MAC(key, data []byte) (tag [16]byte) {
	digest := blake(data, key, 16)
	copy(tag[:], digest[:])
	return
}

// WireGuard's KDF always uses a 32-byte HMAC key.
func HMAC(key [32]byte, data []byte) [32]byte {
	inner := make([]byte, 64, 64+len(data))
	outer := make([]byte, 64, 96)
	for i := range inner {
		var k byte
		if i < len(key) {
			k = key[i]
		}
		inner[i] = k ^ 0x36
		outer[i] = k ^ 0x5c
	}
	sum := Hash(append(inner, data...))
	return Hash(append(outer, sum[:]...))
}
