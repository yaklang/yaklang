package core

import (
	"math/big"
	"strconv"
	"testing"
)

func TestLift03VectorsL3aToL3q(t *testing.T) {
	// L3-a..L3-d: partial register writes on 64-bit RAX + R8D/R8B/R8W + 32-bit mode.
	base := uint64(0x1122334455667788)
	writeCases := []struct {
		id   string
		reg  string
		val  uint64
		want uint64
	}{
		{"L3-a", "ah", 0xff, 0x112233445566ff88},
		{"L3-b", "al", 0x0a, 0x112233445566770a},
		{"L3-c", "ax", 0x1234, 0x1122334455661234},
		{"L3-d", "eax", 0xffffffff, 0x00000000ffffffff},
		{"r8d-zext", "r8d", 0xdeadbeef, 0x00000000deadbeef},
		{"r8b-preserve", "r8b", 0xaa, 0x11223344556677aa},
		{"r8w-preserve", "r8w", 0xbeef, 0x112233445566beef},
	}
	for _, tc := range writeCases {
		s, ok := NormalizeX86Slice(tc.reg, 64)
		if !ok {
			t.Fatalf("%s: NormalizeX86Slice(%q) failed", tc.id, tc.reg)
		}
		got := ApplyX86RegisterWrite(base, tc.val, s)
		if got != tc.want {
			t.Fatalf("%s (%s): got 0x%x, want 0x%x", tc.id, tc.reg, got, tc.want)
		}
	}
	// 32-bit mode: writing ax preserves bits [31:16]; writing eax overwrites full 32 bits.
	s32, ok := NormalizeX86Slice("ax", 32)
	if !ok || s32.Policy != WritePreserveUpper {
		t.Fatalf("32-bit ax slice = %+v", s32)
	}
	if got := ApplyX86RegisterWrite(0x55667788, 0x1234, s32); got != 0x55661234 {
		t.Fatalf("32-bit ax write = 0x%x, want 0x55661234", got)
	}

	// L3-e..L3-j: shift masking and 0-count flag preservation.
	shiftCases := []struct {
		id      string
		op      string
		bits    uint16
		x, cnt  uint64
		wantVal uint64
		wantUpd bool
	}{
		{"L3-e", "shl", 32, 1, 32, 1, false},
		{"L3-f", "shl", 8, 1, 8, 0, true},
		{"L3-g", "shl", 16, 3, 33, 6, true},
		{"L3-h", "sar", 8, 128, 31, 255, true},
		{"L3-i", "shr", 64, 1, 64, 1, false},
		{"L3-j", "shr", 32, 16, 34, 4, true},
	}
	for _, tc := range shiftCases {
		got, upd, ok := EvalX86Shift(tc.op, tc.bits, tc.x, tc.cnt)
		if !ok || got != tc.wantVal || upd != tc.wantUpd {
			t.Fatalf("%s: EvalX86Shift = (%d, upd=%v, ok=%v), want (%d, upd=%v)", tc.id, got, upd, ok, tc.wantVal, tc.wantUpd)
		}
	}

	// Exhaustive boundary counts across all 4 widths x 3 shift ops.
	for _, width := range []uint16{8, 16, 32, 64} {
		mask := uint64(31)
		if width == 64 {
			mask = 63
		}
		counts := []uint64{0, 1, uint64(width - 1), uint64(width), uint64(width + 1), 31, 32, 33, 63, 64, 65, 255}
		negVal := uint64(1) << (width - 1)
		for _, op := range []string{"shl", "shr", "sar"} {
			for _, cnt := range counts {
				got, upd, ok := EvalX86Shift(op, width, negVal, cnt)
				if !ok {
					t.Fatalf("shift failed w=%d op=%s cnt=%d", width, op, cnt)
				}
				c := cnt & mask
				if (c != 0) != upd {
					t.Fatalf("w=%d op=%s cnt=%d: upd=%v, want %v", width, op, cnt, upd, c != 0)
				}
				if c == 0 && got != negVal {
					t.Fatalf("w=%d op=%s cnt=%d: zero-count mutated value 0x%x != 0x%x", width, op, cnt, got, negVal)
				}
				if c >= uint64(width) {
					wantOver := uint64(0)
					if op == "sar" {
						wantOver = maskBitsU64(^uint64(0), width)
					}
					if got != wantOver {
						t.Fatalf("w=%d op=%s cnt=%d (c=%d): got 0x%x, want 0x%x", width, op, cnt, c, got, wantOver)
					}
				}
			}
		}
	}

	// L3-k..L3-q: DIV/IDIV exact 2N-by-N and #DE traps.
	divCases := []struct {
		id     string
		signed bool
		bits   uint16
		hi, lo string
		div    string
		trap   bool
		wantQ  int64
		wantR  int64
	}{
		{"L3-k", true, 8, "ff", "f9", "03", false, -2, -1},
		{"L3-l", true, 8, "ff", "80", "ff", true, 0, 0},
		{"L3-m", false, 8, "01", "00", "01", true, 0, 0},
		{"L3-n", false, 8, "01", "00", "02", false, 128, 0},
		{"L3-o", false, 64, "00", "00", "00", true, 0, 0},
		{"L3-p", true, 64, "ffffffffffffffff", "8000000000000000", "ffffffffffffffff", true, 0, 0},
		{"L3-q", false, 64, "1", "2", "ffffffffffffffff", false, 1, 3},
	}
	for _, tc := range divCases {
		hi, _ := strconv.ParseUint(tc.hi, 16, 64)
		lo, _ := strconv.ParseUint(tc.lo, 16, 64)
		dv, _ := strconv.ParseUint(tc.div, 16, 64)
		q, r, trap := EvalX86Div(tc.signed, tc.bits, hi, lo, dv)
		if trap != tc.trap {
			t.Fatalf("%s: trap=%v, want %v (q=0x%x r=0x%x)", tc.id, trap, tc.trap, q, r)
		}
		if trap {
			continue
		}
		if tc.signed {
			sq, sr := SignExtend(q, tc.bits), SignExtend(r, tc.bits)
			if sq != tc.wantQ || sr != tc.wantR {
				t.Fatalf("%s: got (%d,%d), want (%d,%d)", tc.id, sq, sr, tc.wantQ, tc.wantR)
			}
		} else {
			if q != uint64(tc.wantQ) || r != uint64(tc.wantR) {
				t.Fatalf("%s: got (%d,%d), want (%d,%d)", tc.id, q, r, tc.wantQ, tc.wantR)
			}
		}
		// Verify reconstruction identity N == q*D + r using big.Int.
		num := new(big.Int).Or(new(big.Int).Lsh(new(big.Int).SetUint64(hi), uint(tc.bits)), new(big.Int).SetUint64(lo))
		if tc.signed {
			twoN := uint(tc.bits) * 2
			signBit := new(big.Int).Lsh(big.NewInt(1), twoN-1)
			if num.Cmp(signBit) >= 0 {
				num.Sub(num, new(big.Int).Lsh(big.NewInt(1), twoN))
			}
			recon := new(big.Int).Add(new(big.Int).Mul(big.NewInt(SignExtend(q, tc.bits)), big.NewInt(SignExtend(dv, tc.bits))), big.NewInt(SignExtend(r, tc.bits)))
			if recon.Cmp(num) != 0 {
				t.Fatalf("%s: reconstruction mismatch %s != %s", tc.id, recon, num)
			}
		} else {
			recon := new(big.Int).Add(new(big.Int).Mul(new(big.Int).SetUint64(q), new(big.Int).SetUint64(dv)), new(big.Int).SetUint64(r))
			if recon.Cmp(num) != 0 {
				t.Fatalf("%s: reconstruction mismatch %s != %s", tc.id, recon, num)
			}
		}
	}
}
