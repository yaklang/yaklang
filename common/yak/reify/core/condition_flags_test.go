package core

import "testing"

func boolChar(b bool) byte {
	if b {
		return '1'
	}
	return '0'
}

func TestLift02VectorsL2aToL2e(t *testing.T) {
	// L2-a..L2-c: CF, SF, OF, JL (SF^OF), ZF.
	cmpCases := []struct {
		id   string
		bits uint16
		a, b uint64
		want string
	}{
		{"L2-a", 32, 0x80000000, 1, "00110"}, // SF=0, OF=1 -> JS=0, JL=1!
		{"L2-b", 8, 0x7f, 0xff, "11100"},     // 127 - (-1) = 0x80 -> CF=1, SF=1, OF=1, JL=0, ZF=0!
		{"L2-c", 8, 0x42, 0x42, "00001"},
	}
	for _, tc := range cmpCases {
		f, ok := EvalX86Flags("cmp", tc.bits, tc.a, tc.b, false)
		if !ok {
			t.Fatalf("%s: EvalX86Flags failed", tc.id)
		}
		bCF, _ := EvalX86Condition("b", f)
		bSF, _ := EvalX86Condition("s", f)
		bOF, _ := EvalX86Condition("o", f)
		bJL, _ := EvalX86Condition("l", f)
		bZF, _ := EvalX86Condition("e", f)
		got := string([]byte{boolChar(bCF), boolChar(bSF), boolChar(bOF), boolChar(bJL), boolChar(bZF)})
		if got != tc.want {
			t.Fatalf("%s: got %s, want %s", tc.id, got, tc.want)
		}
		// Negative control: SF MUST NOT equal JL on signed overflow cases L2-a and L2-b.
		if tc.id == "L2-a" && bSF == bJL {
			t.Fatalf("L2-a: SF (%v) conflated with JL (%v)", bSF, bJL)
		}
		if tc.id == "L2-b" && bSF == bJL {
			t.Fatalf("L2-b: SF (%v) conflated with JL (%v)", bSF, bJL)
		}
	}

	// L2-d, L2-e: INC 8-bit 0xff preserves incoming CF=1/0 and sets ZF=1.
	for _, tc := range []struct {
		id    string
		oldCF bool
		want  string
	}{
		{"L2-d", true, "11"},
		{"L2-e", false, "01"},
	} {
		f, ok := EvalX86Flags("inc", 8, 0xff, 1, tc.oldCF)
		if !ok {
			t.Fatalf("%s: EvalX86Flags(inc) failed", tc.id)
		}
		bCF, _ := EvalX86Condition("b", f)
		bZF, _ := EvalX86Condition("e", f)
		got := string([]byte{boolChar(bCF), boolChar(bZF)})
		if got != tc.want {
			t.Fatalf("%s: got %s, want %s", tc.id, got, tc.want)
		}
	}

	// STC then TEST clears CF and OF; DEC preserves CF then ADC consumes preserved CF.
	fStc, _ := EvalX86Flags("stc", 64, 0, 0, false)
	if !fStc.CF {
		t.Fatal("stc must set CF=1")
	}
	fTest, _ := EvalX86Flags("test", 64, 0xff, 0xff, fStc.CF)
	if fTest.CF || fTest.OF {
		t.Fatalf("test after stc must clear CF/OF, got CF=%v OF=%v", fTest.CF, fTest.OF)
	}
	if fTest.Defined&FlagAF != 0 {
		t.Fatal("test must leave AF undefined")
	}
	fDec, _ := EvalX86Flags("dec", 8, 0x00, 1, true)
	if !fDec.CF || !fDec.SF || fDec.OF {
		t.Fatalf("dec 0x00 with oldCF=1: got %+v", fDec)
	}
	fAdc, _ := EvalX86Flags("adc", 8, 0xff, 0x00, fDec.CF)
	if !fAdc.CF || !fAdc.ZF {
		t.Fatalf("adc 0xff + 0 + CF(1) must wrap to 0 with CF=1 ZF=1, got %+v", fAdc)
	}
}

// TestLift02Exhaustive8BitCMP checks all 65,536 (a,b) pairs for 8-bit CMP
// against independent signed/unsigned integer relations and bit equations.
func TestLift02Exhaustive8BitCMP(t *testing.T) {
	for a := 0; a < 256; a++ {
		for b := 0; b < 256; b++ {
			f, ok := EvalX86Flags("cmp", 8, uint64(a), uint64(b), false)
			if !ok {
				t.Fatalf("EvalX86Flags failed at (%d,%d)", a, b)
			}
			ua, ub := uint8(a), uint8(b)
			sa, sb := int8(ua), int8(ub)
			r := uint8(ua - ub)
			want := map[string]bool{
				"e":  ua == ub,
				"ne": ua != ub,
				"b":  ua < ub,
				"ae": ua >= ub,
				"be": ua <= ub,
				"a":  ua > ub,
				"l":  sa < sb,
				"ge": sa >= sb,
				"le": sa <= sb,
				"g":  sa > sb,
				"s":  (r & 0x80) != 0,
				"ns": (r & 0x80) == 0,
				"o":  (int16(sa)-int16(sb)) < -128 || (int16(sa)-int16(sb)) > 127,
				"no": !((int16(sa)-int16(sb)) < -128 || (int16(sa)-int16(sb)) > 127),
			}
			for cc, w := range want {
				got, ok := EvalX86Condition(cc, f)
				if !ok || got != w {
					t.Fatalf("8-bit cmp(0x%02x,0x%02x) cond.%s = (%v,%v), want %v", a, b, cc, got, ok, w)
				}
			}
		}
	}
}

// TestLift02BoundaryWidthsCMP checks 16/32/64-bit boundary Cartesian products.
func TestLift02BoundaryWidthsCMP(t *testing.T) {
	for _, width := range []uint16{16, 32, 64} {
		allOnes := maskBitsU64(^uint64(0), width)
		minNeg := uint64(1) << (width - 1)
		maxPos := minNeg - 1
		vals := []uint64{0, 1, maxPos, minNeg, allOnes}
		for _, a := range vals {
			for _, b := range vals {
				f, ok := EvalX86Flags("cmp", width, a, b, false)
				if !ok {
					t.Fatalf("width %d failed", width)
				}
				sa, sb := SignExtend(a, width), SignExtend(b, width)
				r := maskBitsU64(a-b, width)
				check := func(cc string, want bool) {
					got, ok := EvalX86Condition(cc, f)
					if !ok || got != want {
						t.Fatalf("w=%d cmp(0x%x,0x%x) %s = (%v,%v), want %v", width, a, b, cc, got, ok, want)
					}
				}
				check("e", a == b)
				check("ne", a != b)
				check("b", a < b)
				check("ae", a >= b)
				check("be", a <= b)
				check("a", a > b)
				check("l", sa < sb)
				check("ge", sa >= sb)
				check("le", sa <= sb)
				check("g", sa > sb)
				check("s", msbOf(r, width))
				check("ns", !msbOf(r, width))
			}
		}
	}
}

func TestLift02DirectCompareGuardAndFlagEffects(t *testing.T) {
	if CanLowerDirectCompare("cmp", "s") || CanLowerDirectCompare("cmp", "ns") || CanLowerDirectCompare("cmp", "o") {
		t.Fatal("sign/overflow predicates must never lower to direct two-operand relational compare")
	}
	if !CanLowerDirectCompare("cmp", "l") || !CanLowerDirectCompare("sub", "ge") {
		t.Fatal("cmp/sub with signed relational conditions should allow direct compare")
	}
	if CanLowerDirectCompare("inc", "b") {
		t.Fatal("inc must not lower CF conditions as direct compare")
	}
	incEff := X86FlagsEffect("inc")
	if incEff.Preserved&FlagCF == 0 || incEff.DefinitelyOverwritten()&FlagCF != 0 {
		t.Fatalf("inc must preserve CF and not definitely overwrite CF: %+v", incEff)
	}
	shlEff := X86FlagsEffect("shl")
	if shlEff.DefinitelyOverwritten() != FlagNone {
		t.Fatalf("dynamic shift must not unconditionally kill flags: %+v", shlEff)
	}
}
