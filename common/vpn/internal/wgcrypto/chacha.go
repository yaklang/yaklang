package wgcrypto

import (
	"crypto/subtle"
	"encoding/binary"
	"math/bits"
)

func quarter(s *[16]uint32, a, b, c, d int) {
	s[a] += s[b]
	s[d] = bits.RotateLeft32(s[d]^s[a], 16)
	s[c] += s[d]
	s[b] = bits.RotateLeft32(s[b]^s[c], 12)
	s[a] += s[b]
	s[d] = bits.RotateLeft32(s[d]^s[a], 8)
	s[c] += s[d]
	s[b] = bits.RotateLeft32(s[b]^s[c], 7)
}

func chachaState(key [32]byte, tail [16]byte) [16]uint32 {
	s := [16]uint32{0x61707865, 0x3320646e, 0x79622d32, 0x6b206574}
	for i := 0; i < 8; i++ {
		s[4+i] = binary.LittleEndian.Uint32(key[4*i:])
	}
	for i := 0; i < 4; i++ {
		s[12+i] = binary.LittleEndian.Uint32(tail[4*i:])
	}
	return s
}

func rounds(s [16]uint32) [16]uint32 {
	for i := 0; i < 10; i++ {
		quarter(&s, 0, 4, 8, 12)
		quarter(&s, 1, 5, 9, 13)
		quarter(&s, 2, 6, 10, 14)
		quarter(&s, 3, 7, 11, 15)
		quarter(&s, 0, 5, 10, 15)
		quarter(&s, 1, 6, 11, 12)
		quarter(&s, 2, 7, 8, 13)
		quarter(&s, 3, 4, 9, 14)
	}
	return s
}

func block(key [32]byte, nonce [12]byte, counter uint32) (out [64]byte) {
	var tail [16]byte
	binary.LittleEndian.PutUint32(tail[:], counter)
	copy(tail[4:], nonce[:])
	s := chachaState(key, tail)
	x := rounds(s)
	for i := range x {
		binary.LittleEndian.PutUint32(out[4*i:], s[i]+x[i])
	}
	return
}

func xorStream(dst, src []byte, key [32]byte, nonce [12]byte) {
	for count := uint32(1); len(src) > 0; count++ {
		b := block(key, nonce, count)
		n := min(len(src), len(b))
		for i := 0; i < n; i++ {
			dst[i] = src[i] ^ b[i]
		}
		src, dst = src[n:], dst[n:]
	}
}

const limbMask uint64 = 1<<26 - 1

func limbs(b []byte) [5]uint64 {
	word := func(i int) uint64 { return uint64(binary.LittleEndian.Uint32(b[i:])) }
	return [5]uint64{word(0) & limbMask, word(3) >> 2 & limbMask, word(6) >> 4 & limbMask, word(9) >> 6 & limbMask, word(12) >> 8}
}

// Poly1305 in radix 2^26. AEAD framing pads each input to complete 16-byte
// blocks, so the implicit high bit is always at bit 128 (RFC 8439 §2.8).
func polyTag(key []byte, aad, ciphertext []byte) (out [16]byte) {
	clamped := [16]byte(key[:16])
	for _, i := range []int{3, 7, 11, 15} {
		clamped[i] &= 15
	}
	for _, i := range []int{4, 8, 12} {
		clamped[i] &= 252
	}
	r := limbs(clamped[:])
	var h [5]uint64
	update := func(b []byte) {
		m := limbs(b)
		m[4] += 1 << 24
		var product [5]uint64
		for i := range h {
			h[i] += m[i]
			for j := range r {
				k := i + j
				if k >= 5 {
					product[k-5] += 5 * h[i] * r[j]
				} else {
					product[k] += h[i] * r[j]
				}
			}
		}
		for i := 0; i < 4; i++ {
			product[i+1] += product[i] >> 26
			h[i] = product[i] & limbMask
		}
		h[4] = product[4] & limbMask
		h[0] += 5 * (product[4] >> 26)
		h[1] += h[0] >> 26
		h[0] &= limbMask
	}
	padded := func(data []byte) {
		for len(data) >= 16 {
			update(data[:16])
			data = data[16:]
		}
		if len(data) > 0 {
			var b [16]byte
			copy(b[:], data)
			update(b[:])
		}
	}
	padded(aad)
	padded(ciphertext)
	var lengths [16]byte
	binary.LittleEndian.PutUint64(lengths[:8], uint64(len(aad)))
	binary.LittleEndian.PutUint64(lengths[8:], uint64(len(ciphertext)))
	update(lengths[:])
	for i := 1; i < 4; i++ {
		h[i+1] += h[i] >> 26
		h[i] &= limbMask
	}
	h[0] += 5 * (h[4] >> 26)
	h[4] &= limbMask
	h[1] += h[0] >> 26
	h[0] &= limbMask
	// Select h-p if h >= 2^130-5 without branching on secret data.
	g := h
	g[0] += 5
	for i := 0; i < 4; i++ {
		g[i+1] += g[i] >> 26
		g[i] &= limbMask
	}
	mask := uint64(0) - (g[4] >> 26)
	for i := range h {
		h[i] = (h[i] &^ mask) | (g[i] & mask)
	}
	words := [4]uint32{uint32(h[0] | h[1]<<26), uint32(h[1]>>6 | h[2]<<20), uint32(h[2]>>12 | h[3]<<14), uint32(h[3]>>18 | h[4]<<8)}
	var carry uint32
	for i, w := range words {
		w, carry = bits.Add32(w, binary.LittleEndian.Uint32(key[16+4*i:]), carry)
		binary.LittleEndian.PutUint32(out[4*i:], w)
	}
	return
}

func Seal(key [32]byte, nonce [12]byte, plain, aad []byte) []byte {
	msg := make([]byte, len(plain)+16)
	xorStream(msg, plain, key, nonce)
	b := block(key, nonce, 0)
	tag := polyTag(b[:32], aad, msg[:len(plain)])
	copy(msg[len(plain):], tag[:])
	return msg
}

func Open(key [32]byte, nonce [12]byte, msg, aad []byte) ([]byte, bool) {
	if len(msg) < 16 {
		return nil, false
	}
	ciphertext := msg[:len(msg)-16]
	b := block(key, nonce, 0)
	tag := polyTag(b[:32], aad, ciphertext)
	if subtle.ConstantTimeCompare(tag[:], msg[len(ciphertext):]) != 1 {
		return nil, false
	}
	plain := make([]byte, len(ciphertext))
	xorStream(plain, ciphertext, key, nonce)
	return plain, true
}

// XSeal is used for WireGuard's cookie reply with a random 24-byte nonce.
func XSeal(key [32]byte, nonce [24]byte, plain, aad []byte) []byte {
	x := rounds(chachaState(key, [16]byte(nonce[:16])))
	var sub [32]byte
	for i, j := range [8]int{0, 1, 2, 3, 12, 13, 14, 15} {
		binary.LittleEndian.PutUint32(sub[4*i:], x[j])
	}
	var n [12]byte
	copy(n[4:], nonce[16:])
	return Seal(sub, n, plain, aad)
}
