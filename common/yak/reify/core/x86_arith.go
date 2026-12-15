package core

import (
	"math/big"
	"strings"
)

// RegisterWritePolicy describes how a sub-register write affects upper bits of
// the canonical root register.
type RegisterWritePolicy uint8

const (
	// WriteFull overwrites the entire canonical root register.
	WriteFull RegisterWritePolicy = iota
	// WritePreserveUpper updates bits [Shift, Shift+Width) and preserves all other bits.
	WritePreserveUpper
	// WriteZeroExtend writes [0, Width) and zeroes [Width, RootBits) (x86-64 32-bit writes).
	WriteZeroExtend
)

// RegisterSlice is the normalized view of an x86 register operand.
type RegisterSlice struct {
	Root     string
	RootBits uint16
	Shift    uint16
	Width    uint16
	Policy   RegisterWritePolicy
}

// NormalizeX86Slice resolves an x86 register spelling in modeBits (16, 32, or 64)
// to its canonical root register, bit offset, width, and upper-bit policy.
func NormalizeX86Slice(name string, modeBits uint16) (RegisterSlice, bool) {
	if modeBits == 0 {
		modeBits = 64
	}
	alias, ok := (RegisterModel{Naming: RegisterNamingX86, Width: modeBits}).AliasOf(name)
	if !ok {
		return RegisterSlice{}, false
	}
	width := alias.Width
	if width == 0 {
		width = modeBits
	}
	policy := WriteFull
	if width < modeBits {
		if modeBits == 64 && width == 32 && alias.Shift == 0 {
			policy = WriteZeroExtend
		} else {
			policy = WritePreserveUpper
		}
	}
	return RegisterSlice{
		Root:     alias.Name,
		RootBits: modeBits,
		Shift:    alias.Shift,
		Width:    width,
		Policy:   policy,
	}, true
}

// Mask returns the bitmask covering [Shift, Shift+Width) safely without UB
// shift overflow when Width == 64.
func (s RegisterSlice) Mask() uint64 {
	if s.Width == 0 || s.Width >= 64 {
		return ^uint64(0)
	}
	return ((uint64(1) << s.Width) - 1) << s.Shift
}

// ApplyX86RegisterWrite applies a sub-register write to current according to
// x86-64 / x86-32 / x86-16 architectural partial-register semantics:
//   - AL/AH/AX/R8B/R8W preserve untouched bits: (R & ~mask) | ((trunc_n(v) << k) & mask)
//   - EAX/R8D in 64-bit mode zero-extend to 64 bits
//   - Full-width writes replace the entire root value.
func ApplyX86RegisterWrite(current, value uint64, s RegisterSlice) uint64 {
	rootMask := maskBitsU64(^uint64(0), s.RootBits)
	trunc := maskBitsU64(value, s.Width)
	switch s.Policy {
	case WriteZeroExtend:
		return trunc & rootMask
	case WritePreserveUpper:
		m := s.Mask() & rootMask
		return ((current &^ m) | ((trunc << s.Shift) & m)) & rootMask
	default:
		return trunc & rootMask
	}
}

// EvalX86Shift evaluates exact x86 SHL/SHR/SAR semantics for width in {8,16,32,64}:
//   - effective count c = rawCount & (63 if width==64 else 31)
//   - if c == 0: result = trunc(x), flagsUpdated = false (all flags preserved)
//   - if c >= width: result = all_sign_bits(x) for SAR else 0, flagsUpdated = true
//   - otherwise: exact n-bit shift, flagsUpdated = true.
func EvalX86Shift(op string, width uint16, x, rawCount uint64) (result uint64, flagsUpdated bool, ok bool) {
	if width != 8 && width != 16 && width != 32 && width != 64 {
		return 0, false, false
	}
	x = maskBitsU64(x, width)
	mask := uint64(31)
	if width == 64 {
		mask = 63
	}
	c := rawCount & mask
	if c == 0 {
		return x, false, true
	}
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "shl", "sal":
		if c >= uint64(width) {
			return 0, true, true
		}
		return maskBitsU64(x<<c, width), true, true
	case "shr":
		if c >= uint64(width) {
			return 0, true, true
		}
		return maskBitsU64(x>>c, width), true, true
	case "sar":
		if c >= uint64(width) {
			if msbOf(x, width) {
				return maskBitsU64(^uint64(0), width), true, true
			}
			return 0, true, true
		}
		sx := SignExtend(x, width)
		return maskBitsU64(uint64(sx>>c), width), true, true
	default:
		return 0, false, false
	}
}

// EvalX86Div evaluates exact x86 DIV (signed=false) or IDIV (signed=true) on a
// 2*width-bit dividend concat(hi, lo) and width-bit divisor using exact big.Int
// arithmetic. Returns trapDE=true on divisor==0 or quotient outside representable
// width-bit range (including INT_MIN / -1).
func EvalX86Div(signed bool, width uint16, hi, lo, divisor uint64) (quot uint64, rem uint64, trapDE bool) {
	if width != 8 && width != 16 && width != 32 && width != 64 {
		return 0, 0, true
	}
	hi = maskBitsU64(hi, width)
	lo = maskBitsU64(lo, width)
	divisor = maskBitsU64(divisor, width)
	if divisor == 0 {
		return 0, 0, true
	}
	// Build exact 2*width-bit unsigned dividend: (hi << width) | lo.
	num := new(big.Int).SetUint64(hi)
	num.Lsh(num, uint(width))
	num.Or(num, new(big.Int).SetUint64(lo))

	var den *big.Int
	var minQ, maxQ *big.Int
	if signed {
		// Convert 2*width-bit two's complement to signed big.Int.
		twoN := uint(width) * 2
		signBit := new(big.Int).Lsh(big.NewInt(1), twoN-1)
		if num.Cmp(signBit) >= 0 {
			mod := new(big.Int).Lsh(big.NewInt(1), twoN)
			num.Sub(num, mod)
		}
		den = big.NewInt(SignExtend(divisor, width))
		half := new(big.Int).Lsh(big.NewInt(1), uint(width-1))
		minQ = new(big.Int).Neg(half)
		maxQ = new(big.Int).Sub(half, big.NewInt(1))
	} else {
		den = new(big.Int).SetUint64(divisor)
		minQ = big.NewInt(0)
		maxQ = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(width)), big.NewInt(1))
	}
	// Go big.Int.QuoRem implements truncated-toward-zero division (matching x86 IDIV/DIV).
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	if q.Cmp(minQ) < 0 || q.Cmp(maxQ) > 0 {
		return 0, 0, true
	}
	return bigToBitsU64(q, width), bigToBitsU64(r, width), false
}

func bigToBitsU64(v *big.Int, width uint16) uint64 {
	if v.Sign() >= 0 {
		return maskBitsU64(v.Uint64(), width)
	}
	// Two's complement modulo 2^width.
	mod := new(big.Int).Lsh(big.NewInt(1), uint(width))
	pos := new(big.Int).Add(v, mod)
	return maskBitsU64(pos.Uint64(), width)
}
