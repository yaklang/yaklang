package lowir2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func vec128SSAType() ssa.Type {
	return ssa.NewBasicType(ssa.NumberTypeKind, "v128")
}

func isVec128SSAType(t ssa.Type) bool {
	return t != nil && t.GetTypeKind() == ssa.NumberTypeKind && t.String() == "v128"
}

func isVectorRegName(canonical string) bool {
	if strings.HasPrefix(canonical, "xmm") || strings.HasPrefix(canonical, "ymm") || strings.HasPrefix(canonical, "zmm") {
		return true
	}
	if len(canonical) >= 2 && (canonical[0] == 'v' || canonical[0] == 'q') && canonical[1] >= '0' && canonical[1] <= '9' {
		return true
	}
	return false
}

func functionHasVecOps(function core.Function) bool {
	for _, block := range function.Blocks {
		for _, inst := range block.Instructions {
			if inst.Kind == core.OpIntrinsic && len(inst.Operands) > 0 && strings.HasPrefix(inst.Operands[0].Name, "vec.") {
				return true
			}
		}
	}
	return false
}

// vecIntrinsicSpec describes how one architecture-neutral `vec.*` LowIR
// intrinsic maps to a portable C99 `__reify_v128_*` helper call.
type vecIntrinsicSpec struct {
	helper     string
	arity      int    // number of operands after the symbol operand
	resultBits uint16 // 128 -> v128; 32 -> i32; 64 -> i64; 0 -> void
}

var vecIntrinsicSpecs = map[string]vecIntrinsicSpec{
	"vec.zero":          {"__reify_v128_zero", 0, 128},
	"vec.allones":       {"__reify_v128_allones", 0, 128},
	"vec.from_u32":      {"__reify_v128_from_u32", 1, 128},
	"vec.from_u64":      {"__reify_v128_from_u64", 1, 128},
	"vec.to_u32":        {"__reify_v128_to_u32", 1, 32},
	"vec.to_u64":        {"__reify_v128_to_u64", 1, 64},
	"vec.splat.u8":      {"__reify_v128_splat_u8", 1, 128},
	"vec.splat.u16":     {"__reify_v128_splat_u16", 1, 128},
	"vec.splat.u32":     {"__reify_v128_splat_u32", 1, 128},
	"vec.splat.u64":     {"__reify_v128_splat_u64", 1, 128},
	"vec.not":           {"__reify_v128_not", 1, 128},
	"vec.xor":           {"__reify_v128_xor", 2, 128},
	"vec.and":           {"__reify_v128_and", 2, 128},
	"vec.andn":          {"__reify_v128_andn", 2, 128},
	"vec.or":            {"__reify_v128_or", 2, 128},
	"vec.add.i8":        {"__reify_v128_add_i8", 2, 128},
	"vec.add.i16":       {"__reify_v128_add_i16", 2, 128},
	"vec.add.i32":       {"__reify_v128_add_i32", 2, 128},
	"vec.add.i64":       {"__reify_v128_add_i64", 2, 128},
	"vec.sub.i8":        {"__reify_v128_sub_i8", 2, 128},
	"vec.sub.i16":       {"__reify_v128_sub_i16", 2, 128},
	"vec.sub.i32":       {"__reify_v128_sub_i32", 2, 128},
	"vec.sub.i64":       {"__reify_v128_sub_i64", 2, 128},
	"vec.adds.s8":       {"__reify_v128_adds_s8", 2, 128},
	"vec.adds.s16":      {"__reify_v128_adds_s16", 2, 128},
	"vec.adds.u8":       {"__reify_v128_adds_u8", 2, 128},
	"vec.adds.u16":      {"__reify_v128_adds_u16", 2, 128},
	"vec.subs.s8":       {"__reify_v128_subs_s8", 2, 128},
	"vec.subs.s16":      {"__reify_v128_subs_s16", 2, 128},
	"vec.subs.u8":       {"__reify_v128_subs_u8", 2, 128},
	"vec.subs.u16":      {"__reify_v128_subs_u16", 2, 128},
	"vec.mul.i16":       {"__reify_v128_mul_i16", 2, 128},
	"vec.mul.i32":       {"__reify_v128_mul_i32", 2, 128},
	"vec.mulhi.s16":     {"__reify_v128_mulhi_s16", 2, 128},
	"vec.mulhi.u16":     {"__reify_v128_mulhi_u16", 2, 128},
	"vec.muludq":        {"__reify_v128_muludq", 2, 128},
	"vec.maddwd":        {"__reify_v128_maddwd", 2, 128},
	"vec.sadbw":         {"__reify_v128_sadbw", 2, 128},
	"vec.min.u8":        {"__reify_v128_min_u8", 2, 128},
	"vec.max.u8":        {"__reify_v128_max_u8", 2, 128},
	"vec.min.s8":        {"__reify_v128_min_s8", 2, 128},
	"vec.max.s8":        {"__reify_v128_max_s8", 2, 128},
	"vec.min.s16":       {"__reify_v128_min_s16", 2, 128},
	"vec.max.s16":       {"__reify_v128_max_s16", 2, 128},
	"vec.min.u16":       {"__reify_v128_min_u16", 2, 128},
	"vec.max.u16":       {"__reify_v128_max_u16", 2, 128},
	"vec.min.s32":       {"__reify_v128_min_s32", 2, 128},
	"vec.max.s32":       {"__reify_v128_max_s32", 2, 128},
	"vec.min.u32":       {"__reify_v128_min_u32", 2, 128},
	"vec.max.u32":       {"__reify_v128_max_u32", 2, 128},
	"vec.avg.u8":        {"__reify_v128_avg_u8", 2, 128},
	"vec.avg.u16":       {"__reify_v128_avg_u16", 2, 128},
	"vec.abs.i8":        {"__reify_v128_abs_i8", 1, 128},
	"vec.abs.i16":       {"__reify_v128_abs_i16", 1, 128},
	"vec.abs.i32":       {"__reify_v128_abs_i32", 1, 128},
	"vec.shl.i16":       {"__reify_v128_shl_i16", 2, 128},
	"vec.shl.i32":       {"__reify_v128_shl_i32", 2, 128},
	"vec.shl.i64":       {"__reify_v128_shl_i64", 2, 128},
	"vec.lshr.i16":      {"__reify_v128_lshr_i16", 2, 128},
	"vec.lshr.i32":      {"__reify_v128_lshr_i32", 2, 128},
	"vec.lshr.i64":      {"__reify_v128_lshr_i64", 2, 128},
	"vec.ashr.i16":      {"__reify_v128_ashr_i16", 2, 128},
	"vec.ashr.i32":      {"__reify_v128_ashr_i32", 2, 128},
	"vec.shl_bytes":     {"__reify_v128_shl_bytes", 2, 128},
	"vec.shr_bytes":     {"__reify_v128_shr_bytes", 2, 128},
	"vec.cmpeq.i8":      {"__reify_v128_cmpeq_i8", 2, 128},
	"vec.cmpeq.i16":     {"__reify_v128_cmpeq_i16", 2, 128},
	"vec.cmpeq.i32":     {"__reify_v128_cmpeq_i32", 2, 128},
	"vec.cmpeq.i64":     {"__reify_v128_cmpeq_i64", 2, 128},
	"vec.cmpgt.i8":      {"__reify_v128_cmpgt_i8", 2, 128},
	"vec.cmpgt.i16":     {"__reify_v128_cmpgt_i16", 2, 128},
	"vec.cmpgt.i32":     {"__reify_v128_cmpgt_i32", 2, 128},
	"vec.cmpgt.i64":     {"__reify_v128_cmpgt_i64", 2, 128},
	"vec.cmpgt.u8":      {"__reify_v128_cmpgt_u8", 2, 128},
	"vec.cmpgt.u16":     {"__reify_v128_cmpgt_u16", 2, 128},
	"vec.cmpgt.u32":     {"__reify_v128_cmpgt_u32", 2, 128},
	"vec.movmskb":       {"__reify_v128_movmskb", 1, 32},
	"vec.shufd":         {"__reify_v128_shufd", 2, 128},
	"vec.shuflw":        {"__reify_v128_shuflw", 2, 128},
	"vec.shufhw":        {"__reify_v128_shufhw", 2, 128},
	"vec.shufb":         {"__reify_v128_shufb", 2, 128},
	"vec.punpckl.i8":    {"__reify_v128_punpckl_i8", 2, 128},
	"vec.punpckh.i8":    {"__reify_v128_punpckh_i8", 2, 128},
	"vec.punpckl.i16":   {"__reify_v128_punpckl_i16", 2, 128},
	"vec.punpckh.i16":   {"__reify_v128_punpckh_i16", 2, 128},
	"vec.punpckl.i32":   {"__reify_v128_punpckl_i32", 2, 128},
	"vec.punpckh.i32":   {"__reify_v128_punpckh_i32", 2, 128},
	"vec.punpckl.i64":   {"__reify_v128_punpckl_i64", 2, 128},
	"vec.punpckh.i64":   {"__reify_v128_punpckh_i64", 2, 128},
	"vec.packsswb":      {"__reify_v128_packsswb", 2, 128},
	"vec.packuswb":      {"__reify_v128_packuswb", 2, 128},
	"vec.packssdw":      {"__reify_v128_packssdw", 2, 128},
	"vec.packusdw":      {"__reify_v128_packusdw", 2, 128},
	"vec.palignr":       {"__reify_v128_palignr", 3, 128},
	"vec.pextr.u8":      {"__reify_v128_pextr_u8", 2, 32},
	"vec.pextr.u16":     {"__reify_v128_pextr_u16", 2, 32},
	"vec.pextr.u32":     {"__reify_v128_pextr_u32", 2, 32},
	"vec.pextr.u64":     {"__reify_v128_pextr_u64", 2, 64},
	"vec.pinsr.i8":      {"__reify_v128_pinsr_i8", 3, 128},
	"vec.pinsr.i16":     {"__reify_v128_pinsr_i16", 3, 128},
	"vec.pinsr.i32":     {"__reify_v128_pinsr_i32", 3, 128},
	"vec.pinsr.i64":     {"__reify_v128_pinsr_i64", 3, 128},
	"vec.zext_lo.8_16":  {"__reify_v128_zext_lo_8_16", 1, 128},
	"vec.zext_hi.8_16":  {"__reify_v128_zext_hi_8_16", 1, 128},
	"vec.zext_lo.16_32": {"__reify_v128_zext_lo_16_32", 1, 128},
	"vec.zext_hi.16_32": {"__reify_v128_zext_hi_16_32", 1, 128},
	"vec.zext_lo.32_64": {"__reify_v128_zext_lo_32_64", 1, 128},
	"vec.zext_hi.32_64": {"__reify_v128_zext_hi_32_64", 1, 128},
	"vec.zext_lo.8_32":  {"__reify_v128_zext_lo_8_32", 1, 128},
	"vec.zext_lo.8_64":  {"__reify_v128_zext_lo_8_64", 1, 128},
	"vec.zext_lo.16_64": {"__reify_v128_zext_lo_16_64", 1, 128},
	"vec.sext_lo.8_16":  {"__reify_v128_sext_lo_8_16", 1, 128},
	"vec.sext_hi.8_16":  {"__reify_v128_sext_hi_8_16", 1, 128},
	"vec.sext_lo.16_32": {"__reify_v128_sext_lo_16_32", 1, 128},
	"vec.sext_hi.16_32": {"__reify_v128_sext_hi_16_32", 1, 128},
	"vec.sext_lo.32_64": {"__reify_v128_sext_lo_32_64", 1, 128},
	"vec.sext_hi.32_64": {"__reify_v128_sext_hi_32_64", 1, 128},
	"vec.sext_lo.8_32":  {"__reify_v128_sext_lo_8_32", 1, 128},
	"vec.sext_lo.8_64":  {"__reify_v128_sext_lo_8_64", 1, 128},
	"vec.sext_lo.16_64": {"__reify_v128_sext_lo_16_64", 1, 128},
	"vec.movhlps":       {"__reify_v128_movhlps", 2, 128},
	"vec.movlhps":       {"__reify_v128_movlhps", 2, 128},
	"vec.movsd":         {"__reify_v128_movsd", 2, 128},
	"vec.movss":         {"__reify_v128_movss", 2, 128},
	"vec.shufps":        {"__reify_v128_shufps", 3, 128},
	"vec.shufpd":        {"__reify_v128_shufpd", 3, 128},
	"vec.addv.i8":       {"__reify_v128_addv_i8", 1, 32},
	"vec.addv.i16":      {"__reify_v128_addv_i16", 1, 32},
	"vec.addv.i32":      {"__reify_v128_addv_i32", 1, 32},
	"vec.addp.i32":      {"__reify_v128_addp_i32", 2, 128},
	"vec.uzp1.i8":       {"__reify_v128_uzp1_i8", 2, 128},
	"vec.uzp2.i8":       {"__reify_v128_uzp2_i8", 2, 128},
	"vec.uzp1.i16":      {"__reify_v128_uzp1_i16", 2, 128},
	"vec.uzp2.i16":      {"__reify_v128_uzp2_i16", 2, 128},
	"vec.uzp1.i32":      {"__reify_v128_uzp1_i32", 2, 128},
	"vec.uzp2.i32":      {"__reify_v128_uzp2_i32", 2, 128},
	"vec.trn1.i8":       {"__reify_v128_trn1_i8", 2, 128},
	"vec.trn2.i8":       {"__reify_v128_trn2_i8", 2, 128},
	"vec.trn1.i16":      {"__reify_v128_trn1_i16", 2, 128},
	"vec.trn2.i16":      {"__reify_v128_trn2_i16", 2, 128},
	"vec.trn1.i32":      {"__reify_v128_trn1_i32", 2, 128},
	"vec.trn2.i32":      {"__reify_v128_trn2_i32", 2, 128},
	"vec.add.f64":       {"__reify_v128_add_f64", 2, 128},
	"vec.sub.f64":       {"__reify_v128_sub_f64", 2, 128},
	"vec.mul.f64":       {"__reify_v128_mul_f64", 2, 128},
	"vec.div.f64":       {"__reify_v128_div_f64", 2, 128},
	"vec.add.f32":       {"__reify_v128_add_f32", 2, 128},
	"vec.sub.f32":       {"__reify_v128_sub_f32", 2, 128},
	"vec.mul.f32":       {"__reify_v128_mul_f32", 2, 128},
	"vec.div.f32":       {"__reify_v128_div_f32", 2, 128},
	"vec.cvtdq2pd":      {"__reify_v128_cvtdq2pd", 1, 128},
}

func (c *converter) emitVecIntrinsic(name string, instruction core.Instruction) bool {
	if name == "vec.load128" {
		if len(instruction.Operands) < 2 || len(instruction.Results) == 0 {
			return false
		}
		c.recordAddressPlace(instruction.Operands[1])
		addr := c.operandValue(instruction.Operands[1])
		if addr == nil {
			return false
		}
		if c.classifyMemorySlot(c.addressMemoryKey(instruction.Operands[1]), instruction.Operands[1]) != memorySlotFrame {
			c.recordVectorChunks(addr, 16, false)
		}
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_v128_load"), []ssa.Value{addr}))
		if call == nil {
			return false
		}
		call.SetType(vec128SSAType())
		c.setVal(instruction.Results[0].ID, call)
		c.anchor = call
		return true
	}
	if name == "vec.store128" {
		if len(instruction.Operands) < 3 {
			return false
		}
		c.recordAddressPlace(instruction.Operands[1])
		addr := c.operandValue(instruction.Operands[1])
		val := c.operandValue(instruction.Operands[2])
		if addr == nil || val == nil {
			return false
		}
		// Invalidate cached scalar memory slots (marking memoryValid[k] = false
		// rather than deleting) so memoryInvalidatedAt(k) stays true and blocks
		// stale store-log folding across 128-bit vector overwrites.
		c.invalidatePartition(memorySlotOther)
		c.invalidatePartition(memorySlotConstant)
		c.invalidatePartition(memorySlotFrame)
		c.memBaseSnap = nil
		for k, v := range c.memoryValid {
			if v {
				c.memoryValid[k] = false
			}
		}
		clear(c.memoryCurrent)
		clear(c.memorySlotVal)
		if c.classifyMemorySlot(c.addressMemoryKey(instruction.Operands[1]), instruction.Operands[1]) != memorySlotFrame {
			c.recordVectorChunks(addr, 16, true)
		}
		call := c.builder.EmitCall(c.builder.NewCall(c.externFunction("__reify_v128_store"), []ssa.Value{addr, val}))
		if call == nil {
			return false
		}
		c.anchor = call
		return true
	}

	spec, ok := vecIntrinsicSpecs[name]
	if !ok {
		return false
	}
	if len(instruction.Operands) < 1+spec.arity {
		return false
	}
	args := make([]ssa.Value, 0, spec.arity)
	for i := 0; i < spec.arity; i++ {
		arg := c.operandValue(instruction.Operands[1+i])
		if arg == nil {
			return false
		}
		args = append(args, arg)
	}
	call := c.builder.EmitCall(c.builder.NewCall(c.externFunction(spec.helper), args))
	if call == nil {
		return false
	}
	if len(instruction.Results) > 0 {
		switch spec.resultBits {
		case 128:
			call.SetType(vec128SSAType())
			c.setVal(instruction.Results[0].ID, call)
		case 32:
			call.SetType(c.typeFor(integerType(32)))
			c.setVal(instruction.Results[0].ID, call)
		case 64:
			call.SetType(c.typeFor(integerType(64)))
			c.setVal(instruction.Results[0].ID, call)
		default:
			c.setResult(instruction, call)
		}
	}
	return true
}
