package core

import (
	"encoding/binary"
	"fmt"
)

// ReadLiteral decodes a LowIR OperandConstant.Literal payload.
// LowIR literals always use canonical little-endian bit representation,
// independent of the target architecture's memory byte order.
func ReadLiteral(raw []byte, bits uint16) (uint64, error) {
	if len(raw) == 0 {
		return 0, fmt.Errorf("core: empty literal payload")
	}
	if bits == 0 {
		if len(raw) > 8 {
			return 0, fmt.Errorf("core: literal length %d exceeds 64 bits", len(raw))
		}
		bits = uint16(len(raw) * 8)
	}
	if bits > 64 {
		return 0, fmt.Errorf("core: literal bit width %d exceeds 64", bits)
	}
	limit := len(raw)
	if limit > 8 {
		limit = 8
	}
	var buf [8]byte
	copy(buf[:limit], raw[:limit])
	val := binary.LittleEndian.Uint64(buf[:])
	if bits < 64 {
		val &= (uint64(1) << bits) - 1
	}
	return val, nil
}

// ReadLiteralSigned decodes a canonical little-endian LowIR literal and
// sign-extends it from bits to int64.
func ReadLiteralSigned(raw []byte, bits uint16) (int64, error) {
	if bits == 0 && len(raw) > 0 && len(raw) <= 8 {
		bits = uint16(len(raw) * 8)
	}
	u, err := ReadLiteral(raw, bits)
	if err != nil {
		return 0, err
	}
	return SignExtend(u, bits), nil
}

// EncodeLiteral encodes value into canonical little-endian LowIR literal bytes
// sized for bits (rounded up to whole bytes, minimum 1, maximum 8).
func EncodeLiteral(value uint64, bits uint16) []byte {
	if bits == 0 {
		bits = 64
	}
	if bits > 64 {
		bits = 64
	}
	if bits < 64 {
		value &= (uint64(1) << bits) - 1
	}
	size := int((bits + 7) / 8)
	if size == 0 {
		size = 1
	}
	out := make([]byte, size)
	for i := 0; i < size; i++ {
		out[i] = byte(value >> (8 * i))
	}
	return out
}

// ReadImage decodes an unsigned integer of bits width from target image memory
// bytes using targetOrder (LittleEndian or BigEndian). Unlike ReadLiteral, this
// strictly requires a known byte order and enough input bytes for bits.
func ReadImage(raw []byte, targetOrder ByteOrder, bits uint16) (uint64, error) {
	if targetOrder != LittleEndian && targetOrder != BigEndian {
		return 0, fmt.Errorf("core: invalid target byte order %q", targetOrder)
	}
	if bits == 0 || bits > 64 {
		return 0, fmt.Errorf("core: image integer bit width %d out of range [1,64]", bits)
	}
	need := int((bits + 7) / 8)
	if len(raw) < need {
		return 0, fmt.Errorf("core: image slice len %d too short for %d-bit read (need %d)", len(raw), bits, need)
	}
	var val uint64
	if targetOrder == BigEndian {
		for i := 0; i < need; i++ {
			val = (val << 8) | uint64(raw[i])
		}
	} else {
		for i := need - 1; i >= 0; i-- {
			val = (val << 8) | uint64(raw[i])
		}
	}
	if bits < 64 {
		val &= (uint64(1) << bits) - 1
	}
	return val, nil
}

// ReadImageSigned decodes a signed integer of bits width from target image
// memory bytes using targetOrder and sign-extends it to int64.
func ReadImageSigned(raw []byte, targetOrder ByteOrder, bits uint16) (int64, error) {
	u, err := ReadImage(raw, targetOrder, bits)
	if err != nil {
		return 0, err
	}
	return SignExtend(u, bits), nil
}

// SignExtend sign-extends the low bits of value (1..64) to int64.
func SignExtend(value uint64, bits uint16) int64 {
	if bits == 0 || bits >= 64 {
		return int64(value)
	}
	shift := 64 - bits
	return int64(value<<shift) >> shift
}
