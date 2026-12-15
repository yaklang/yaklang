package core

import "testing"

func TestLift04SideEffectClassificationAndRepMovsbVectors(t *testing.T) {
	// L4-a..L4-d exact vectors.
	repCases := []struct {
		id       string
		src, dst int
		count    int
		df       bool
		faultAt  int
		wantBuf  string
		wantSrc  int
		wantDst  int
		wantRem  int
		wantStat string
	}{
		{"L4-a", 1, 2, 4, false, -1, "!aaaaaf?", 5, 6, 0, "ok"},
		{"L4-b", 4, 5, 4, true, -1, "!aabcdf?", 0, 1, 0, "ok"},
		{"L4-c", 1, 2, 0, false, 0, "!abcdef?", 1, 2, 0, "ok"},
		{"L4-d", 1, 2, 4, false, 2, "!aaadef?", 3, 4, 2, "fault"},
	}
	for _, tc := range repCases {
		gotBuf, gotSrc, gotDst, gotRem, gotStat := EvalRepMovsb([]byte("!abcdef?"), tc.src, tc.dst, tc.count, tc.df, tc.faultAt)
		if string(gotBuf) != tc.wantBuf || gotSrc != tc.wantSrc || gotDst != tc.wantDst || gotRem != tc.wantRem || gotStat != tc.wantStat {
			t.Fatalf("%s: got (%q,%d,%d,%d,%s), want (%q,%d,%d,%d,%s)",
				tc.id, string(gotBuf), gotSrc, gotDst, gotRem, gotStat,
				tc.wantBuf, tc.wantSrc, tc.wantDst, tc.wantRem, tc.wantStat)
		}
	}

	// Resultless side-effecting intrinsic MUST be classified as observable.
	mfence := Instruction{
		ID:       10,
		Kind:     OpIntrinsic,
		Address:  0x1000,
		Operands: []Operand{{Kind: OperandSymbol, Name: "x86.mfence"}},
		Effects:  EffectReadMemory | EffectWriteMemory | EffectVolatile | EffectAtomic,
	}
	ev, ok := ClassifySideEffect(1, 0, mfence)
	if !ok || !ev.ReadsMemory || !ev.WritesMemory || !ev.IsAtomicOrFence || ev.Name != "x86.mfence" {
		t.Fatalf("mfence side effect classification = (%+v, %v)", ev, ok)
	}

	// Pure resultless landing pad (endbr64 with EffectNone) is NOT observable.
	endbr := Instruction{
		Kind:     OpIntrinsic,
		Address:  0x1000,
		Operands: []Operand{{Kind: OperandSymbol, Name: "x86.endbr64"}},
		Effects:  EffectNone,
	}
	if InstructionHasObservableEffect(endbr) {
		t.Fatal("pure x86.endbr64 should not be marked observable")
	}

	// Unknown-effect resultless intrinsic MUST be marked observable & barrier.
	unk := Instruction{
		Kind:     OpIntrinsic,
		Address:  0x1010,
		Operands: []Operand{{Kind: OperandSymbol, Name: "x86.cli"}},
		Effects:  EffectWriteRegister | EffectUnknown,
	}
	evUnk, ok := ClassifySideEffect(1, 3, unk)
	if !ok || !evUnk.IsUnknownBarrier || !evUnk.WritesRegisters {
		t.Fatalf("cli side effect classification = (%+v, %v)", evUnk, ok)
	}
}
