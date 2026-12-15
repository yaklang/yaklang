package core

import (
	"math/bits"
	"strings"
)

// CompareOp is the comparison or flag predicate one condition code selects.
type CompareOp int

const (
	CompareEQ CompareOp = iota
	CompareNE
	CompareLT
	CompareLE
	CompareGT
	CompareGE
	// Single-flag predicates must NEVER be conflated with signed relational
	// comparisons (SF != OF for LT, SF == OF for GE): JS/JNS inspect SF alone,
	// JO/JNO inspect OF alone, and JP/JNP inspect PF alone.
	CompareSign
	CompareNotSign
	CompareOverflow
	CompareNotOverflow
	CompareParity
	CompareNotParity
)

// Condition is one decoded condition code: the comparison or flag predicate it
// selects and whether relational operands are signed.
type Condition struct {
	Op     CompareOp
	Signed bool
}

// IsRelational reports whether the condition is one of the six two-operand
// ordering/equality relations (EQ/NE/LT/LE/GT/GE).
func (c Condition) IsRelational() bool {
	return c.Op >= CompareEQ && c.Op <= CompareGE
}

// conditions maps every mnemonic a target prints to the predicate it selects.
var conditions = map[string]Condition{
	"z":  {Op: CompareEQ},
	"e":  {Op: CompareEQ},
	"eq": {Op: CompareEQ},
	"nz": {Op: CompareNE},
	"ne": {Op: CompareNE},

	"l":   {Op: CompareLT, Signed: true},
	"lt":  {Op: CompareLT, Signed: true},
	"nge": {Op: CompareLT, Signed: true},
	"le":  {Op: CompareLE, Signed: true},
	"ng":  {Op: CompareLE, Signed: true},
	"g":   {Op: CompareGT, Signed: true},
	"gt":  {Op: CompareGT, Signed: true},
	"nle": {Op: CompareGT, Signed: true},
	"ge":  {Op: CompareGE, Signed: true},
	"nl":  {Op: CompareGE, Signed: true},

	// Sign-flag predicates (SF/N only, distinct from SF^OF signed < / >=).
	"s":  {Op: CompareSign},
	"mi": {Op: CompareSign},
	"ns": {Op: CompareNotSign},
	"pl": {Op: CompareNotSign},

	// Overflow-flag predicates (OF/V only).
	"o":  {Op: CompareOverflow},
	"vs": {Op: CompareOverflow},
	"no": {Op: CompareNotOverflow},
	"vc": {Op: CompareNotOverflow},

	// Parity-flag predicates (PF only).
	"p":  {Op: CompareParity},
	"pe": {Op: CompareParity},
	"np": {Op: CompareNotParity},
	"po": {Op: CompareNotParity},

	"b":   {Op: CompareLT},
	"c":   {Op: CompareLT},
	"nae": {Op: CompareLT},
	"lo":  {Op: CompareLT},
	"cc":  {Op: CompareLT},
	"be":  {Op: CompareLE},
	"na":  {Op: CompareLE},
	"ls":  {Op: CompareLE},
	"a":   {Op: CompareGT},
	"nbe": {Op: CompareGT},
	"hi":  {Op: CompareGT},
	"ae":  {Op: CompareGE},
	"cs":  {Op: CompareGE},
	"nb":  {Op: CompareGE},
	"nc":  {Op: CompareGE},
	"hs":  {Op: CompareGE},
}

// ParseCondition decodes one condition mnemonic, ignoring case and surrounding
// space.
func ParseCondition(name string) (Condition, bool) {
	condition, ok := conditions[strings.ToLower(strings.TrimSpace(name))]
	return condition, ok
}

// FlagMask is a bitmask of architectural status/control flag bits.
type FlagMask uint16

const (
	FlagNone FlagMask = 0
	FlagCF   FlagMask = 1 << iota
	FlagPF
	FlagAF
	FlagZF
	FlagSF
	FlagOF
	FlagDF

	FlagAllArith = FlagCF | FlagPF | FlagAF | FlagZF | FlagSF | FlagOF
	FlagAll      = FlagAllArith | FlagDF
)

// FlagEffect describes per-bit flag behavior of one flag-updating instruction.
//   - Read: bits consumed as inputs before writing.
//   - Defined: bits deterministically computed and written.
//   - Preserved: bits explicitly left unchanged from prior flags.
//   - Undefined: bits architecturally undefined after execution (must not pass
//     through old values or fabricate known constants).
//   - Unknown: bits whose semantics are not modeled yet (must not pass through
//     old values).
//   - MayPreserveAll: true for dynamic-count shifts/rotates where count==0
//     leaves every flag bit intact (so liveness must not kill any bit).
type FlagEffect struct {
	Read           FlagMask
	Defined        FlagMask
	Preserved      FlagMask
	Undefined      FlagMask
	Unknown        FlagMask
	MayPreserveAll bool
}

// Written returns every flag bit that this producer may overwrite (defined,
// architecturally undefined, or unmodeled).
func (e FlagEffect) Written() FlagMask {
	return (e.Defined | e.Undefined | e.Unknown) &^ e.Preserved
}

// DefinitelyOverwritten returns only the bits guaranteed to be overwritten on
// every execution of the instruction (used as the kill mask in backward flag
// liveness analysis).
func (e FlagEffect) DefinitelyOverwritten() FlagMask {
	if e.MayPreserveAll {
		return FlagNone
	}
	return (e.Defined | e.Undefined | e.Unknown) &^ e.Preserved
}

// ConditionReadMask returns the exact set of flag bits read by condition cc.
// Unknown condition names conservatively require FlagAllArith.
func ConditionReadMask(cc string) FlagMask {
	cond, ok := ParseCondition(cc)
	if !ok {
		return FlagAllArith
	}
	switch cond.Op {
	case CompareEQ, CompareNE:
		return FlagZF
	case CompareSign, CompareNotSign:
		return FlagSF
	case CompareOverflow, CompareNotOverflow:
		return FlagOF
	case CompareParity, CompareNotParity:
		return FlagPF
	case CompareLT, CompareGE:
		if cond.Signed {
			return FlagSF | FlagOF
		}
		return FlagCF
	case CompareLE, CompareGT:
		if cond.Signed {
			return FlagZF | FlagSF | FlagOF
		}
		return FlagCF | FlagZF
	default:
		return FlagAllArith
	}
}

// X86FlagsEffect returns the exact per-bit flag contract for an x86 flags.*
// producer suffix (for example "cmp", "inc", "test", "adc", "shl").
func X86FlagsEffect(producer string) FlagEffect {
	p := strings.ToLower(strings.TrimSpace(producer))
	p = strings.TrimPrefix(p, FlagsIntrinsicPrefix)
	switch p {
	case "cmp", "sub", "add", "neg", "xadd", "cmpxchg":
		return FlagEffect{Defined: FlagAllArith}
	case "adc", "sbb":
		return FlagEffect{Read: FlagCF, Defined: FlagAllArith}
	case "inc", "dec":
		// x86 INC/DEC preserve CF and define PF, AF, ZF, SF, OF.
		return FlagEffect{
			Defined:   FlagPF | FlagAF | FlagZF | FlagSF | FlagOF,
			Preserved: FlagCF,
		}
	case "test", "and", "or", "xor":
		// Logical operations clear CF and OF, compute PF/ZF/SF, and leave AF undefined.
		return FlagEffect{
			Defined:   FlagCF | FlagPF | FlagZF | FlagSF | FlagOF,
			Undefined: FlagAF,
		}
	case "clc", "stc":
		return FlagEffect{
			Defined:   FlagCF,
			Preserved: FlagPF | FlagAF | FlagZF | FlagSF | FlagOF | FlagDF,
		}
	case "cmc":
		return FlagEffect{
			Read:      FlagCF,
			Defined:   FlagCF,
			Preserved: FlagPF | FlagAF | FlagZF | FlagSF | FlagOF | FlagDF,
		}
	case "cld", "std":
		return FlagEffect{
			Defined:   FlagDF,
			Preserved: FlagAllArith,
		}
	case "bt", "bts", "btr", "btc":
		return FlagEffect{
			Defined:   FlagCF,
			Undefined: FlagPF | FlagAF | FlagSF | FlagOF,
			Preserved: FlagZF | FlagDF,
		}
	case "shl", "shr", "sar", "shld", "shrd":
		// Dynamic count may be 0, which preserves all flags.
		return FlagEffect{
			Defined:        FlagCF | FlagPF | FlagZF | FlagSF | FlagOF,
			Undefined:      FlagAF,
			MayPreserveAll: true,
		}
	case "shl.nz", "shr.nz", "sar.nz":
		// Statically non-zero shift count != 1: ZF/SF/PF/CF written (CF undefined if count>=width), OF/AF undefined.
		return FlagEffect{
			Defined:   FlagCF | FlagPF | FlagZF | FlagSF,
			Undefined: FlagAF | FlagOF,
		}
	case "shl.1", "shr.1", "sar.1":
		// Statically count == 1: CF/OF/PF/ZF/SF defined, AF undefined.
		return FlagEffect{
			Defined:   FlagCF | FlagPF | FlagZF | FlagSF | FlagOF,
			Undefined: FlagAF,
		}
	case "rol", "ror":
		return FlagEffect{
			Defined:        FlagCF | FlagOF,
			Preserved:      FlagPF | FlagAF | FlagZF | FlagSF | FlagDF,
			MayPreserveAll: true,
		}
	case "rcl", "rcr":
		return FlagEffect{
			Read:           FlagCF,
			Defined:        FlagCF | FlagOF,
			Preserved:      FlagPF | FlagAF | FlagZF | FlagSF | FlagDF,
			MayPreserveAll: true,
		}
	case "mul", "imul":
		return FlagEffect{
			Defined:   FlagCF | FlagOF,
			Undefined: FlagPF | FlagAF | FlagZF | FlagSF,
		}
	case "bsf", "bsr":
		return FlagEffect{
			Defined:   FlagZF,
			Undefined: FlagCF | FlagPF | FlagAF | FlagSF | FlagOF,
		}
	case "popcnt":
		return FlagEffect{
			Defined: FlagAllArith,
		}
	case "lzcnt", "tzcnt":
		return FlagEffect{
			Defined:   FlagCF | FlagZF,
			Undefined: FlagPF | FlagAF | FlagSF | FlagOF,
		}
	case "cmpxchg8b", "cmpxchg16b":
		return FlagEffect{
			Defined:   FlagZF,
			Preserved: FlagCF | FlagPF | FlagAF | FlagSF | FlagOF | FlagDF,
		}
	default:
		// Unmodeled producer: mark arithmetic flags unknown so consumers cannot
		// read stale values through it, and conservatively keep prior writes live.
		return FlagEffect{
			Unknown:        FlagAllArith,
			MayPreserveAll: true,
		}
	}
}

// CanLowerDirectCompare reports whether a consumer condition cc on an x86
// flags.<producer> update may be lowered to a direct two-operand comparison
// (a <op> b) without losing flag-level semantics (such as SF vs SF^OF or INC's
// preserved CF).
func CanLowerDirectCompare(producer, cc string) bool {
	cond, ok := ParseCondition(cc)
	if !ok || !cond.IsRelational() {
		return false
	}
	p := strings.ToLower(strings.TrimSpace(producer))
	p = strings.TrimPrefix(p, FlagsIntrinsicPrefix)
	switch p {
	case "cmp", "sub":
		return true
	default:
		return false
	}
}

// X86FlagValues holds explicit per-bit flag values and which bits are defined.
type X86FlagValues struct {
	CF, PF, AF, ZF, SF, OF bool
	Defined                FlagMask
}

func maskBitsU64(v uint64, width uint16) uint64 {
	if width == 0 || width >= 64 {
		return v
	}
	return v & ((uint64(1) << width) - 1)
}

func msbOf(v uint64, width uint16) bool {
	if width == 0 || width > 64 {
		width = 64
	}
	return (v>>(width-1))&1 != 0
}

func evenParityByte(v uint64) bool {
	return bits.OnesCount8(uint8(v))%2 == 0
}

// EvalX86Flags evaluates exact x86 architectural flags for the given operation,
// bit width (8/16/32/64), operands (a, b), and incoming oldCF.
func EvalX86Flags(op string, width uint16, a, b uint64, oldCF bool) (X86FlagValues, bool) {
	if width != 8 && width != 16 && width != 32 && width != 64 {
		return X86FlagValues{}, false
	}
	a = maskBitsU64(a, width)
	b = maskBitsU64(b, width)
	cin := uint64(0)
	if oldCF {
		cin = 1
	}
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "cmp", "sub":
		r := maskBitsU64(a-b, width)
		return X86FlagValues{
			CF:      a < b,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			OF:      msbOf((a^b)&(a^r), width),
			PF:      evenParityByte(r),
			AF:      ((a ^ b ^ r) & 0x10) != 0,
			Defined: FlagAllArith,
		}, true
	case "sbb":
		r := maskBitsU64(a-b-cin, width)
		// Borrow occurs iff unsigned(a) < unsigned(b) + cin (computed without overflow).
		cf := a < b || (oldCF && a == b)
		return X86FlagValues{
			CF:      cf,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			OF:      msbOf((a^b)&(a^r), width),
			PF:      evenParityByte(r),
			AF:      ((a ^ b ^ r) & 0x10) != 0,
			Defined: FlagAllArith,
		}, true
	case "add":
		r := maskBitsU64(a+b, width)
		return X86FlagValues{
			CF:      r < a,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			OF:      msbOf((^(a ^ b))&(a^r), width),
			PF:      evenParityByte(r),
			AF:      ((a ^ b ^ r) & 0x10) != 0,
			Defined: FlagAllArith,
		}, true
	case "adc":
		sum1 := maskBitsU64(a+b, width)
		c1 := sum1 < a
		r := maskBitsU64(sum1+cin, width)
		c2 := r < sum1
		return X86FlagValues{
			CF:      c1 || c2,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			OF:      msbOf((^(a ^ b))&(a^r), width),
			PF:      evenParityByte(r),
			AF:      ((a ^ b ^ r) & 0x10) != 0,
			Defined: FlagAllArith,
		}, true
	case "inc":
		r := maskBitsU64(a+1, width)
		return X86FlagValues{
			CF:      oldCF,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			OF:      msbOf((^(a ^ 1))&(a^r), width),
			PF:      evenParityByte(r),
			AF:      ((a ^ 1 ^ r) & 0x10) != 0,
			Defined: FlagAllArith, // CF preserved from defined oldCF
		}, true
	case "dec":
		r := maskBitsU64(a-1, width)
		return X86FlagValues{
			CF:      oldCF,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			OF:      msbOf((a^1)&(a^r), width),
			PF:      evenParityByte(r),
			AF:      ((a ^ 1 ^ r) & 0x10) != 0,
			Defined: FlagAllArith,
		}, true
	case "neg":
		r := maskBitsU64(0-a, width)
		return X86FlagValues{
			CF:      a != 0,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			OF:      a == (uint64(1) << (width - 1)),
			PF:      evenParityByte(r),
			AF:      (a & 0x0f) != 0,
			Defined: FlagAllArith,
		}, true
	case "test", "and":
		r := maskBitsU64(a&b, width)
		return X86FlagValues{
			CF:      false,
			OF:      false,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			PF:      evenParityByte(r),
			Defined: FlagCF | FlagPF | FlagZF | FlagSF | FlagOF, // AF undefined
		}, true
	case "or":
		r := maskBitsU64(a|b, width)
		return X86FlagValues{
			CF:      false,
			OF:      false,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			PF:      evenParityByte(r),
			Defined: FlagCF | FlagPF | FlagZF | FlagSF | FlagOF,
		}, true
	case "xor":
		r := maskBitsU64(a^b, width)
		return X86FlagValues{
			CF:      false,
			OF:      false,
			ZF:      r == 0,
			SF:      msbOf(r, width),
			PF:      evenParityByte(r),
			Defined: FlagCF | FlagPF | FlagZF | FlagSF | FlagOF,
		}, true
	case "clc":
		return X86FlagValues{CF: false, Defined: FlagCF}, true
	case "stc":
		return X86FlagValues{CF: true, Defined: FlagCF}, true
	case "cmc":
		return X86FlagValues{CF: !oldCF, Defined: FlagCF}, true
	default:
		return X86FlagValues{}, false
	}
}

// EvalX86Condition evaluates condition mnemonic cc from explicit flag bits.
// Returns (value, true) only when every flag bit required by cc is defined.
func EvalX86Condition(cc string, f X86FlagValues) (bool, bool) {
	cond, ok := ParseCondition(cc)
	if !ok {
		return false, false
	}
	need := ConditionReadMask(cc)
	if f.Defined&need != need {
		return false, false
	}
	switch cond.Op {
	case CompareEQ:
		return f.ZF, true
	case CompareNE:
		return !f.ZF, true
	case CompareSign:
		return f.SF, true
	case CompareNotSign:
		return !f.SF, true
	case CompareOverflow:
		return f.OF, true
	case CompareNotOverflow:
		return !f.OF, true
	case CompareParity:
		return f.PF, true
	case CompareNotParity:
		return !f.PF, true
	case CompareLT:
		if cond.Signed {
			return f.SF != f.OF, true
		}
		return f.CF, true
	case CompareGE:
		if cond.Signed {
			return f.SF == f.OF, true
		}
		return !f.CF, true
	case CompareLE:
		if cond.Signed {
			return f.ZF || (f.SF != f.OF), true
		}
		return f.CF || f.ZF, true
	case CompareGT:
		if cond.Signed {
			return !f.ZF && (f.SF == f.OF), true
		}
		return !f.CF && !f.ZF, true
	default:
		return false, false
	}
}
