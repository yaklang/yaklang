package wasm

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	wasmfmt "github.com/yaklang/yaklang/common/yak/reify/loader/fileformat/wasm"
)

func loadModuleMeta(readMem func(uint64, int) ([]byte, bool)) *wasmfmt.ModuleMeta {
	if readMem == nil {
		return nil
	}
	hdr, ok := readMem(wasmfmt.MetaBaseAddr, 4)
	if !ok || len(hdr) < 4 {
		return nil
	}
	length := binary.LittleEndian.Uint32(hdr)
	if length == 0 || length > 4<<20 {
		return nil
	}
	payload, ok := readMem(wasmfmt.MetaBaseAddr+4, int(length))
	if !ok || len(payload) < int(length) {
		return nil
	}
	var meta wasmfmt.ModuleMeta
	if err := json.Unmarshal(payload[:length], &meta); err != nil {
		return nil
	}
	return &meta
}

type ctrlKind int

const (
	ctrlFunc ctrlKind = iota
	ctrlBlock
	ctrlLoop
	ctrlIf
)

type ctrlFrame struct {
	kind        ctrlKind
	labelBlock  core.BlockID // branch target: startBlock for loop, endBlock for block/if/func
	endBlock    core.BlockID
	elseBlock   core.BlockID
	hasElse     bool
	stackBase   int
	resultCount int
	unreachable bool
}

type wasmLifter struct {
	meta        *wasmfmt.ModuleMeta
	selfMeta    *wasmfmt.FuncMeta
	diags       *diagCollector
	nextBlockID core.BlockID
	nextValID   core.ValueID
	blocks      []*core.Block
	curBlock    *core.Block
	curAddr     uint64
	curSize     uint32
	curBytes    []byte
	stackDepth  int
	ctrl        []ctrlFrame
}

func (l *wasmLifter) newBlock(addr uint64) *core.Block {
	l.nextBlockID++
	b := &core.Block{ID: l.nextBlockID, Address: addr}
	l.blocks = append(l.blocks, b)
	return b
}

func (l *wasmLifter) switchBlock(b *core.Block) {
	l.curBlock = b
}

func (l *wasmLifter) newVal(bits uint16) core.Value {
	l.nextValID++
	return core.Value{
		ID:   l.nextValID,
		Type: core.ValueType{Kind: core.TypeInteger, Bits: bits},
	}
}

func (l *wasmLifter) newFloatVal(bits uint16) core.Value {
	l.nextValID++
	return core.Value{
		ID:   l.nextValID,
		Type: core.ValueType{Kind: core.TypeFloat, Bits: bits},
	}
}

func (l *wasmLifter) emit(kind core.Opcode, ops []core.Operand, res []core.Value, targets []core.BlockID, effects core.Effect) {
	if l.curBlock == nil {
		return
	}
	l.curBlock.Instructions = append(l.curBlock.Instructions, core.Instruction{
		Kind:     kind,
		Operands: ops,
		Results:  res,
		Targets:  targets,
		Effects:  effects,
		Address:  l.curAddr,
		Size:     l.curSize,
		Bytes:    l.curBytes,
	})
}

func regOp(name string) core.Operand {
	return core.Operand{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Name: name}
}

func valOp(v core.Value) core.Operand {
	return core.Operand{Kind: core.OperandValue, Type: v.Type, Value: v.ID}
}

func litBytes(v uint64, bits uint16) []byte {
	n := int((bits + 7) / 8)
	if n <= 0 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	b := make([]byte, n)
	for i := 0; i < n; i++ {
		b[i] = byte(v >> (8 * i))
	}
	return b
}

func constOp(v uint64, bits uint16) core.Operand {
	return core.Operand{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Literal: litBytes(v, bits)}
}

func addrOp(addr uint64) core.Operand {
	return core.Operand{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}, Literal: litBytes(addr, 64)}
}

func symOp(name string) core.Operand {
	return core.Operand{Kind: core.OperandSymbol, Type: core.ValueType{Kind: core.TypeOpaque}, Name: name}
}

func (l *wasmLifter) constVal(v uint64, bits uint16) core.Value {
	res := l.newVal(bits)
	l.emit(core.OpConstant, []core.Operand{constOp(v, bits)}, []core.Value{res}, nil, core.EffectNone)
	return res
}

func (l *wasmLifter) readReg(name string) core.Value {
	res := l.newVal(64)
	l.emit(core.OpReadRegister, []core.Operand{regOp(name)}, []core.Value{res}, nil, core.EffectReadRegister)
	return res
}

func (l *wasmLifter) writeReg(name string, v core.Value) {
	if v.Type.Bits < 64 {
		v = l.zextTo(v, 64)
	}
	l.emit(core.OpWriteRegister, []core.Operand{regOp(name), valOp(v)}, nil, nil, core.EffectWriteRegister)
}

func (l *wasmLifter) truncTo(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := l.newVal(bits)
	l.emit(core.OpTruncate, []core.Operand{valOp(v)}, []core.Value{res}, nil, core.EffectNone)
	return res
}

func (l *wasmLifter) zextTo(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := l.newVal(bits)
	l.emit(core.OpZeroExtend, []core.Operand{valOp(v)}, []core.Value{res}, nil, core.EffectNone)
	return res
}

func (l *wasmLifter) sextTo(v core.Value, bits uint16) core.Value {
	if v.Type.Bits == bits {
		return v
	}
	res := l.newVal(bits)
	l.emit(core.OpSignExtend, []core.Operand{valOp(v)}, []core.Value{res}, nil, core.EffectNone)
	return res
}

func (l *wasmLifter) binOp(kind core.Opcode, a, b core.Value, bits uint16) core.Value {
	res := l.newVal(bits)
	l.emit(kind, []core.Operand{valOp(a), valOp(b)}, []core.Value{res}, nil, core.EffectNone)
	return res
}

func slotReg(depth int) string { return fmt.Sprintf("ws%d", depth) }
func localReg(idx uint32) string {
	return fmt.Sprintf("wl%d", idx)
}

func (l *wasmLifter) push(v core.Value) {
	l.writeReg(slotReg(l.stackDepth), v)
	l.stackDepth++
}

func (l *wasmLifter) pop64() core.Value {
	if l.stackDepth <= 0 {
		l.diags.add("wasm-stack-underflow", fmt.Sprintf("operand stack underflow at 0x%x", l.curAddr))
		return l.constVal(0, 64)
	}
	l.stackDepth--
	return l.readReg(slotReg(l.stackDepth))
}

func (l *wasmLifter) pop32() core.Value {
	return l.truncTo(l.pop64(), 32)
}

func (l *wasmLifter) peek64() core.Value {
	if l.stackDepth <= 0 {
		return l.constVal(0, 64)
	}
	return l.readReg(slotReg(l.stackDepth - 1))
}

func (l *wasmLifter) topCtrl() *ctrlFrame {
	if len(l.ctrl) == 0 {
		return nil
	}
	return &l.ctrl[len(l.ctrl)-1]
}

func (l *wasmLifter) ctrlAtDepth(rel uint32) *ctrlFrame {
	idx := len(l.ctrl) - 1 - int(rel)
	if idx < 0 || idx >= len(l.ctrl) {
		return nil
	}
	return &l.ctrl[idx]
}

func (l *wasmLifter) isTerminated() bool {
	if l.curBlock == nil || len(l.curBlock.Instructions) == 0 {
		return false
	}
	switch l.curBlock.Instructions[len(l.curBlock.Instructions)-1].Kind {
	case core.OpJump, core.OpBranch, core.OpSwitch, core.OpReturn, core.OpTrap:
		return true
	}
	return false
}

func (l *wasmLifter) copyBranchResult(target *ctrlFrame) {
	if target == nil || target.kind == ctrlLoop || target.resultCount == 0 {
		return
	}
	if l.stackDepth > target.stackBase {
		val := l.peek64()
		if l.stackDepth-1 != target.stackBase {
			l.writeReg(slotReg(target.stackBase), val)
		}
	}
}

func parse(ctx context.Context, req core.ParseRequest) (*core.ParseResult, error) {
	diags := &diagCollector{}
	body, err := decodeFunctionBody(ctx, req, diags)
	if err != nil {
		return nil, err
	}
	meta := loadModuleMeta(req.ReadMemory)
	var selfMeta *wasmfmt.FuncMeta
	if meta != nil {
		for i := range meta.Functions {
			if meta.Functions[i].Address == req.Address {
				selfMeta = &meta.Functions[i]
				break
			}
		}
	}
	paramCount := 0
	resultCount := 0
	if selfMeta != nil {
		paramCount = selfMeta.ParamCount
		resultCount = selfMeta.ResultCount
	}

	l := &wasmLifter{
		meta:     meta,
		selfMeta: selfMeta,
		diags:    diags,
	}

	entry := l.newBlock(req.Address)
	funcEnd := l.newBlock(req.Address + uint64(req.Reader.Size()))
	l.switchBlock(entry)
	l.curAddr = req.Address

	// Initialize param locals from ABI registers p0..p15 and zero-init declared locals.
	for i := 0; i < paramCount; i++ {
		if i < len(argRegNames) {
			l.writeReg(localReg(uint32(i)), l.readReg(argRegNames[i]))
		}
	}
	for i := range body.locals {
		l.writeReg(localReg(uint32(paramCount+i)), l.constVal(0, 64))
	}

	l.ctrl = append(l.ctrl, ctrlFrame{
		kind:        ctrlFunc,
		labelBlock:  funcEnd.ID,
		endBlock:    funcEnd.ID,
		stackBase:   0,
		resultCount: resultCount,
	})

	for _, ins := range body.insns {
		l.curAddr = ins.address
		l.curSize = uint32(ins.size)
		l.curBytes = ins.raw
		l.liftInst(ins)
	}

	// Emit function epilogue block (funcEnd).
	l.switchBlock(funcEnd)
	if !l.isTerminated() {
		if resultCount > 0 {
			res := l.readReg(slotReg(0))
			l.writeReg("r0", res)
			l.emit(core.OpReturn, []core.Operand{valOp(res)}, nil, nil, core.EffectNone)
		} else {
			l.emit(core.OpReturn, nil, nil, nil, core.EffectNone)
		}
	}

	// Compact block slice: remove completely empty unreachable synthetic blocks
	// unless targeted, and ensure every block terminates cleanly.
	usedTargets := make(map[core.BlockID]bool)
	usedTargets[entry.ID] = true
	for _, b := range l.blocks {
		for _, inst := range b.Instructions {
			for _, tid := range inst.Targets {
				usedTargets[tid] = true
			}
		}
	}
	finalBlocks := make([]core.Block, 0, len(l.blocks))
	for _, b := range l.blocks {
		if len(b.Instructions) == 0 && !usedTargets[b.ID] {
			continue
		}
		if len(b.Instructions) == 0 {
			b.Instructions = append(b.Instructions, core.Instruction{
				Kind:     core.OpTrap,
				Operands: []core.Operand{symOp("wasm.unreachable")},
				Effects:  core.EffectMayTrap,
				Address:  b.Address,
			})
		}
		finalBlocks = append(finalBlocks, *b)
	}

	facts := Facts()
	fn := core.Function{
		ID:                  1,
		Address:             req.Address,
		Size:                uint64(req.Reader.Size()),
		MachineInstructions: len(body.insns),
		Blocks:              finalBlocks,
	}
	ir := &core.LowIR{
		Target:    req.Target,
		Frame:     facts.Frame,
		Registers: facts.Registers,
		Functions: []core.Function{fn},
	}
	res := &core.ParseResult{
		IR:          ir,
		Diagnostics: diags.finish(),
	}
	if req.WithAssembly {
		if dis, derr := disassemble(ctx, req); derr == nil && dis != nil {
			res.Assembly = dis.Text
		}
	}
	return res, nil
}

func (l *wasmLifter) blockByID(id core.BlockID) *core.Block {
	for _, b := range l.blocks {
		if b.ID == id {
			return b
		}
	}
	return nil
}

func (l *wasmLifter) liftInst(ins wasmInst) {
	top := l.topCtrl()
	// Even inside an unreachable structured region, we must still track nested
	// block/loop/if/else/end balance so control flow resumes cleanly at end/else.
	if top != nil && top.unreachable {
		switch ins.opcode {
		case 0x02, 0x03, 0x04: // block, loop, if
			rc := 0
			if ins.blockVal != 0x40 {
				rc = 1
			}
			endBlk := l.newBlock(ins.address)
			l.ctrl = append(l.ctrl, ctrlFrame{
				kind:        ctrlBlock,
				labelBlock:  endBlk.ID,
				endBlock:    endBlk.ID,
				stackBase:   l.stackDepth,
				resultCount: rc,
				unreachable: true,
			})
		case 0x05: // else
			if top.kind == ctrlIf && top.elseBlock != 0 {
				top.hasElse = true
				top.unreachable = false
				l.stackDepth = top.stackBase
				elseBlk := l.blockByID(top.elseBlock)
				elseBlk.Address = ins.address
				l.switchBlock(elseBlk)
			}
		case 0x0b: // end
			l.handleEnd(ins.address)
		}
		return
	}

	if ins.invalid {
		l.emit(core.OpTrap, []core.Operand{symOp(fmt.Sprintf("wasm.unsupported_0x%02x", ins.opcode))}, nil, nil, core.EffectMayTrap)
		if top != nil {
			top.unreachable = true
		}
		return
	}

	switch ins.opcode {
	case 0x00: // unreachable
		l.emit(core.OpCall, []core.Operand{symOp("abort")}, nil, nil, core.EffectCall|core.EffectMayTrap)
		l.emit(core.OpTrap, []core.Operand{symOp("wasm.unreachable")}, nil, nil, core.EffectMayTrap)
		if top != nil {
			top.unreachable = true
		}
	case 0x01: // nop

	case 0x02: // block
		rc := 0
		if ins.blockVal != 0x40 {
			rc = 1
		}
		endBlk := l.newBlock(ins.address)
		l.ctrl = append(l.ctrl, ctrlFrame{
			kind:        ctrlBlock,
			labelBlock:  endBlk.ID,
			endBlock:    endBlk.ID,
			stackBase:   l.stackDepth,
			resultCount: rc,
		})

	case 0x03: // loop
		rc := 0
		if ins.blockVal != 0x40 {
			rc = 1
		}
		loopHead := l.newBlock(ins.address + uint64(ins.size))
		endBlk := l.newBlock(ins.address)
		l.emit(core.OpJump, nil, nil, []core.BlockID{loopHead.ID}, core.EffectNone)
		l.switchBlock(loopHead)
		l.ctrl = append(l.ctrl, ctrlFrame{
			kind:        ctrlLoop,
			labelBlock:  loopHead.ID,
			endBlock:    endBlk.ID,
			stackBase:   l.stackDepth,
			resultCount: rc,
		})

	case 0x04: // if
		rc := 0
		if ins.blockVal != 0x40 {
			rc = 1
		}
		cond32 := l.pop32()
		zero32 := l.constVal(0, 32)
		isZero := l.newVal(1)
		l.emit(core.OpEqual, []core.Operand{valOp(cond32), valOp(zero32)}, []core.Value{isZero}, nil, core.EffectNone)
		condBit := l.binOp(core.OpXor, isZero, l.constVal(1, 1), 1)

		thenBlk := l.newBlock(ins.address + uint64(ins.size))
		elseBlk := l.newBlock(ins.address)
		endBlk := l.newBlock(ins.address)
		l.emit(core.OpBranch, []core.Operand{valOp(condBit)}, nil, []core.BlockID{thenBlk.ID, elseBlk.ID}, core.EffectNone)
		l.switchBlock(thenBlk)
		l.ctrl = append(l.ctrl, ctrlFrame{
			kind:        ctrlIf,
			labelBlock:  endBlk.ID,
			endBlock:    endBlk.ID,
			elseBlock:   elseBlk.ID,
			stackBase:   l.stackDepth,
			resultCount: rc,
		})

	case 0x05: // else
		if top != nil && top.kind == ctrlIf && top.elseBlock != 0 {
			l.copyBranchResult(top)
			if !l.isTerminated() {
				l.emit(core.OpJump, nil, nil, []core.BlockID{top.endBlock}, core.EffectNone)
			}
			top.hasElse = true
			top.unreachable = false
			l.stackDepth = top.stackBase
			elseBlk := l.blockByID(top.elseBlock)
			elseBlk.Address = ins.address
			l.switchBlock(elseBlk)
		}

	case 0x0b: // end
		l.handleEnd(ins.address)

	case 0x0c: // br
		target := l.ctrlAtDepth(ins.immU32)
		if target != nil {
			l.copyBranchResult(target)
			l.emit(core.OpJump, nil, nil, []core.BlockID{target.labelBlock}, core.EffectNone)
		}
		if top != nil {
			top.unreachable = true
		}

	case 0x0d: // br_if
		cond32 := l.pop32()
		target := l.ctrlAtDepth(ins.immU32)
		if target != nil {
			l.copyBranchResult(target)
			zero32 := l.constVal(0, 32)
			isZero := l.newVal(1)
			l.emit(core.OpEqual, []core.Operand{valOp(cond32), valOp(zero32)}, []core.Value{isZero}, nil, core.EffectNone)
			condBit := l.binOp(core.OpXor, isZero, l.constVal(1, 1), 1)
			contBlk := l.newBlock(ins.address + uint64(ins.size))
			l.emit(core.OpBranch, []core.Operand{valOp(condBit)}, nil, []core.BlockID{target.labelBlock, contBlk.ID}, core.EffectNone)
			l.switchBlock(contBlk)
		}

	case 0x0e: // br_table
		idx32 := l.pop32()
		defFrame := l.ctrlAtDepth(ins.defLabel)
		if defFrame != nil {
			l.copyBranchResult(defFrame)
		}
		for i, lbl := range ins.targets {
			tFrame := l.ctrlAtDepth(lbl)
			if tFrame == nil {
				continue
			}
			caseConst := l.constVal(uint64(i), 32)
			eq := l.newVal(1)
			l.emit(core.OpEqual, []core.Operand{valOp(idx32), valOp(caseConst)}, []core.Value{eq}, nil, core.EffectNone)
			nextCmp := l.newBlock(ins.address)
			l.emit(core.OpBranch, []core.Operand{valOp(eq)}, nil, []core.BlockID{tFrame.labelBlock, nextCmp.ID}, core.EffectNone)
			l.switchBlock(nextCmp)
		}
		if defFrame != nil {
			l.emit(core.OpJump, nil, nil, []core.BlockID{defFrame.labelBlock}, core.EffectNone)
		} else {
			l.emit(core.OpTrap, []core.Operand{symOp("wasm.bad-br-table")}, nil, nil, core.EffectMayTrap)
		}
		if top != nil {
			top.unreachable = true
		}

	case 0x0f: // return
		funcFrame := &l.ctrl[0]
		if funcFrame.resultCount > 0 {
			retVal := l.pop64()
			l.writeReg("r0", retVal)
			l.emit(core.OpReturn, []core.Operand{valOp(retVal)}, nil, nil, core.EffectNone)
		} else {
			l.emit(core.OpReturn, nil, nil, nil, core.EffectNone)
		}
		if top != nil {
			top.unreachable = true
		}

	case 0x10: // call
		l.liftCall(ins.immU32)

	case 0x11: // call_indirect
		l.liftCallIndirect(ins.immU32)

	case 0x1a: // drop
		_ = l.pop64()

	case 0x1b: // select
		cond32 := l.pop32()
		v2 := l.pop64()
		v1 := l.pop64()
		zero32 := l.constVal(0, 32)
		isZero := l.newVal(1)
		l.emit(core.OpEqual, []core.Operand{valOp(cond32), valOp(zero32)}, []core.Value{isZero}, nil, core.EffectNone)
		res := l.newVal(64)
		// WASM select: returns v1 when cond != 0, v2 when cond == 0.
		l.emit(core.OpSelect, []core.Operand{valOp(isZero), valOp(v2), valOp(v1)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)

	case 0x20: // local.get
		l.push(l.readReg(localReg(ins.immU32)))
	case 0x21: // local.set
		l.writeReg(localReg(ins.immU32), l.pop64())
	case 0x22: // local.tee
		l.writeReg(localReg(ins.immU32), l.peek64())

	case 0x23: // global.get
		addr := l.constVal(wasmfmt.GlobalsBaseAddr+uint64(ins.immU32)*8, 64)
		res := l.newVal(64)
		l.emit(core.OpLoad, []core.Operand{valOp(addr)}, []core.Value{res}, nil, core.EffectReadMemory)
		l.push(res)
	case 0x24: // global.set
		v := l.pop64()
		addr := l.constVal(wasmfmt.GlobalsBaseAddr+uint64(ins.immU32)*8, 64)
		l.emit(core.OpStore, []core.Operand{valOp(addr), valOp(v)}, nil, nil, core.EffectWriteMemory)

	case 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35:
		l.liftMemLoad(ins)

	case 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e:
		l.liftMemStore(ins)

	case 0x3f: // memory.size
		pages := uint64(1)
		if l.meta != nil {
			pages = uint64(l.meta.MemoryPages)
		}
		l.push(l.constVal(pages, 32))

	case 0x40: // memory.grow
		delta := l.pop32()
		res := l.newVal(32)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm.memory.grow"), valOp(delta)}, []core.Value{res}, nil, core.EffectUnknown)
		l.push(res)

	case 0x41: // i32.const
		l.push(l.constVal(uint64(uint32(ins.immI32)), 32))
	case 0x42: // i64.const
		l.push(l.constVal(uint64(ins.immI64), 64))
	case 0x43: // f32.const
		l.push(l.constVal(uint64(ins.immU32), 32))
	case 0x44: // f64.const
		l.push(l.constVal(uint64(ins.immI64), 64))

	default:
		l.liftNumeric(ins)
	}
}

func (l *wasmLifter) handleEnd(addr uint64) {
	if len(l.ctrl) == 0 {
		return
	}
	frame := l.ctrl[len(l.ctrl)-1]
	l.ctrl = l.ctrl[:len(l.ctrl)-1]

	if !frame.unreachable {
		l.copyBranchResult(&frame)
		if !l.isTerminated() {
			l.emit(core.OpJump, nil, nil, []core.BlockID{frame.endBlock}, core.EffectNone)
		}
	}
	// If an `if` had no `else`, wire elseBlock directly to endBlock.
	if frame.kind == ctrlIf && !frame.hasElse && frame.elseBlock != 0 {
		elseBlk := l.blockByID(frame.elseBlock)
		if elseBlk != nil && len(elseBlk.Instructions) == 0 {
			elseBlk.Address = addr
			elseBlk.Instructions = append(elseBlk.Instructions, core.Instruction{
				Kind:    core.OpJump,
				Targets: []core.BlockID{frame.endBlock},
				Address: addr,
			})
		}
	}

	if len(l.ctrl) > 0 {
		endBlk := l.blockByID(frame.endBlock)
		endBlk.Address = addr
		l.switchBlock(endBlk)
		l.stackDepth = frame.stackBase + frame.resultCount
	}
}

func (l *wasmLifter) liftCall(funcIdx uint32) {
	var targetMeta *wasmfmt.FuncMeta
	if l.meta != nil {
		for i := range l.meta.Functions {
			if l.meta.Functions[i].Index == funcIdx {
				targetMeta = &l.meta.Functions[i]
				break
			}
		}
	}
	paramCount := 0
	resultCount := 0
	if targetMeta != nil {
		paramCount = targetMeta.ParamCount
		resultCount = targetMeta.ResultCount
	}
	args := make([]core.Value, paramCount)
	for i := paramCount - 1; i >= 0; i-- {
		args[i] = l.pop64()
	}
	for i, a := range args {
		if i < len(argRegNames) {
			l.writeReg(argRegNames[i], a)
		}
	}
	if targetMeta != nil && !targetMeta.Imported && targetMeta.Address != 0 {
		l.emit(core.OpCall, []core.Operand{addrOp(targetMeta.Address)}, nil, nil, core.EffectCall)
	} else {
		name := fmt.Sprintf("wasm_func_%d", funcIdx)
		if targetMeta != nil && targetMeta.Name != "" {
			name = targetMeta.Name
		}
		l.emit(core.OpCall, []core.Operand{symOp(name)}, nil, nil, core.EffectCall)
	}
	if resultCount > 0 {
		l.push(l.readReg("r0"))
	}
}

func (l *wasmLifter) liftCallIndirect(typeIdx uint32) {
	elemIdx := l.pop32()
	paramCount := 0
	resultCount := 0
	if l.meta != nil && int(typeIdx) < len(l.meta.Types) {
		paramCount = l.meta.Types[typeIdx].ParamCount
		resultCount = l.meta.Types[typeIdx].ResultCount
	}
	args := make([]core.Value, paramCount)
	for i := paramCount - 1; i >= 0; i-- {
		args[i] = l.pop64()
	}

	// Bounds check elemIdx against table length (trap on out-of-bounds).
	if l.meta != nil && l.meta.TableLen > 0 {
		limit := l.constVal(uint64(l.meta.TableLen), 32)
		inBounds := l.newVal(1)
		l.emit(core.OpULess, []core.Operand{valOp(elemIdx), valOp(limit)}, []core.Value{inBounds}, nil, core.EffectNone)
		okBlk := l.newBlock(l.curAddr)
		trapBlk := l.newBlock(l.curAddr)
		l.emit(core.OpBranch, []core.Operand{valOp(inBounds)}, nil, []core.BlockID{okBlk.ID, trapBlk.ID}, core.EffectNone)
		trapBlk.Instructions = append(trapBlk.Instructions,
			core.Instruction{
				Kind:     core.OpCall,
				Operands: []core.Operand{symOp("abort")},
				Effects:  core.EffectCall | core.EffectMayTrap,
				Address:  l.curAddr,
			},
			core.Instruction{
				Kind:     core.OpTrap,
				Operands: []core.Operand{symOp("wasm.table-oob")},
				Effects:  core.EffectMayTrap,
				Address:  l.curAddr,
			},
		)
		l.switchBlock(okBlk)
	}

	// Load function pointer from .wasm.table[elemIdx].
	idx64 := l.zextTo(elemIdx, 64)
	offBytes := l.binOp(core.OpShl, idx64, l.constVal(3, 64), 64)
	slotAddr := l.binOp(core.OpAdd, l.constVal(wasmfmt.TableBaseAddr, 64), offBytes, 64)
	fnPtr := l.newVal(64)
	l.emit(core.OpLoad, []core.Operand{valOp(slotAddr)}, []core.Value{fnPtr}, nil, core.EffectReadMemory)

	for i, a := range args {
		if i < len(argRegNames) {
			l.writeReg(argRegNames[i], a)
		}
	}
	l.emit(core.OpCall, []core.Operand{valOp(fnPtr)}, nil, nil, core.EffectCall)
	if resultCount > 0 {
		l.push(l.readReg("r0"))
	}
}

func (l *wasmLifter) linearAddr(offset uint32) core.Value {
	base32 := l.pop32()
	eff := l.zextTo(base32, 64)
	if offset != 0 {
		eff = l.binOp(core.OpAdd, eff, l.constVal(uint64(offset), 64), 64)
	}
	return l.binOp(core.OpAdd, l.constVal(wasmfmt.MemoryBaseAddr, 64), eff, 64)
}

func (l *wasmLifter) liftMemLoad(ins wasmInst) {
	addr := l.linearAddr(ins.immU32B)
	var loadBits, outBits uint16
	signed := false
	switch ins.opcode {
	case 0x28, 0x2a:
		loadBits, outBits = 32, 32
	case 0x29, 0x2b:
		loadBits, outBits = 64, 64
	case 0x2c:
		loadBits, outBits, signed = 8, 32, true
	case 0x2d:
		loadBits, outBits = 8, 32
	case 0x2e:
		loadBits, outBits, signed = 16, 32, true
	case 0x2f:
		loadBits, outBits = 16, 32
	case 0x30:
		loadBits, outBits, signed = 8, 64, true
	case 0x31:
		loadBits, outBits = 8, 64
	case 0x32:
		loadBits, outBits, signed = 16, 64, true
	case 0x33:
		loadBits, outBits = 16, 64
	case 0x34:
		loadBits, outBits, signed = 32, 64, true
	case 0x35:
		loadBits, outBits = 32, 64
	}
	loaded := l.newVal(loadBits)
	l.emit(core.OpLoad, []core.Operand{valOp(addr)}, []core.Value{loaded}, nil, core.EffectReadMemory)
	var out core.Value
	if signed {
		out = l.sextTo(loaded, outBits)
	} else {
		out = l.zextTo(loaded, outBits)
	}
	l.push(out)
}

func (l *wasmLifter) liftMemStore(ins wasmInst) {
	val := l.pop64()
	addr := l.linearAddr(ins.immU32B)
	var storeBits uint16
	switch ins.opcode {
	case 0x36, 0x38, 0x3e:
		storeBits = 32
	case 0x37, 0x39:
		storeBits = 64
	case 0x3a, 0x3c:
		storeBits = 8
	case 0x3b, 0x3d:
		storeBits = 16
	}
	narrow := l.truncTo(val, storeBits)
	l.emit(core.OpStore, []core.Operand{valOp(addr), valOp(narrow)}, nil, nil, core.EffectWriteMemory)
}

func (l *wasmLifter) liftNumeric(ins wasmInst) {
	pushBool := func(b core.Value) {
		l.push(l.zextTo(b, 32))
	}
	not1 := func(b core.Value) core.Value {
		return l.binOp(core.OpXor, b, l.constVal(1, 1), 1)
	}
	cmp := func(kind core.Opcode, a, b core.Value) core.Value {
		c := l.newVal(1)
		l.emit(kind, []core.Operand{valOp(a), valOp(b)}, []core.Value{c}, nil, core.EffectNone)
		return c
	}

	liftDivRem := func(bits uint16, signed, isRem bool) {
		var a, b core.Value
		if bits == 32 {
			b = l.pop32()
			a = l.pop32()
		} else {
			b = l.pop64()
			a = l.pop64()
		}
		// WASM traps on division by zero.
		isZero := cmp(core.OpEqual, b, l.constVal(0, bits))
		trapBlk := l.newBlock(l.curAddr)
		okBlk := l.newBlock(l.curAddr)
		l.emit(core.OpBranch, []core.Operand{valOp(isZero)}, nil, []core.BlockID{trapBlk.ID, okBlk.ID}, core.EffectNone)
		trapBlk.Instructions = append(trapBlk.Instructions,
			core.Instruction{
				Kind:     core.OpCall,
				Operands: []core.Operand{symOp("abort")},
				Effects:  core.EffectCall | core.EffectMayTrap,
				Address:  l.curAddr,
			},
			core.Instruction{
				Kind:     core.OpTrap,
				Operands: []core.Operand{symOp("wasm.div-by-zero")},
				Effects:  core.EffectMayTrap,
				Address:  l.curAddr,
			},
		)
		l.switchBlock(okBlk)
		divOp := core.OpUDiv
		if signed {
			divOp = core.OpSDiv
		}
		q := l.binOp(divOp, a, b, bits)
		if isRem {
			prod := l.binOp(core.OpMul, q, b, bits)
			l.push(l.binOp(core.OpSub, a, prod, bits))
		} else {
			l.push(q)
		}
	}

	switch ins.opcode {
	// i32 comparisons
	case 0x45: // i32.eqz
		pushBool(cmp(core.OpEqual, l.pop32(), l.constVal(0, 32)))
	case 0x46: // i32.eq
		b, a := l.pop32(), l.pop32()
		pushBool(cmp(core.OpEqual, a, b))
	case 0x47: // i32.ne
		b, a := l.pop32(), l.pop32()
		pushBool(not1(cmp(core.OpEqual, a, b)))
	case 0x48: // i32.lt_s
		b, a := l.pop32(), l.pop32()
		pushBool(cmp(core.OpSLess, a, b))
	case 0x49: // i32.lt_u
		b, a := l.pop32(), l.pop32()
		pushBool(cmp(core.OpULess, a, b))
	case 0x4a: // i32.gt_s
		b, a := l.pop32(), l.pop32()
		pushBool(cmp(core.OpSLess, b, a))
	case 0x4b: // i32.gt_u
		b, a := l.pop32(), l.pop32()
		pushBool(cmp(core.OpULess, b, a))
	case 0x4c: // i32.le_s
		b, a := l.pop32(), l.pop32()
		pushBool(not1(cmp(core.OpSLess, b, a)))
	case 0x4d: // i32.le_u
		b, a := l.pop32(), l.pop32()
		pushBool(not1(cmp(core.OpULess, b, a)))
	case 0x4e: // i32.ge_s
		b, a := l.pop32(), l.pop32()
		pushBool(not1(cmp(core.OpSLess, a, b)))
	case 0x4f: // i32.ge_u
		b, a := l.pop32(), l.pop32()
		pushBool(not1(cmp(core.OpULess, a, b)))

	// i64 comparisons
	case 0x50: // i64.eqz
		pushBool(cmp(core.OpEqual, l.pop64(), l.constVal(0, 64)))
	case 0x51: // i64.eq
		b, a := l.pop64(), l.pop64()
		pushBool(cmp(core.OpEqual, a, b))
	case 0x52: // i64.ne
		b, a := l.pop64(), l.pop64()
		pushBool(not1(cmp(core.OpEqual, a, b)))
	case 0x53: // i64.lt_s
		b, a := l.pop64(), l.pop64()
		pushBool(cmp(core.OpSLess, a, b))
	case 0x54: // i64.lt_u
		b, a := l.pop64(), l.pop64()
		pushBool(cmp(core.OpULess, a, b))
	case 0x55: // i64.gt_s
		b, a := l.pop64(), l.pop64()
		pushBool(cmp(core.OpSLess, b, a))
	case 0x56: // i64.gt_u
		b, a := l.pop64(), l.pop64()
		pushBool(cmp(core.OpULess, b, a))
	case 0x57: // i64.le_s
		b, a := l.pop64(), l.pop64()
		pushBool(not1(cmp(core.OpSLess, b, a)))
	case 0x58: // i64.le_u
		b, a := l.pop64(), l.pop64()
		pushBool(not1(cmp(core.OpULess, b, a)))
	case 0x59: // i64.ge_s
		b, a := l.pop64(), l.pop64()
		pushBool(not1(cmp(core.OpSLess, a, b)))
	case 0x5a: // i64.ge_u
		b, a := l.pop64(), l.pop64()
		pushBool(not1(cmp(core.OpULess, a, b)))

	// i32 arithmetic/bitwise
	case 0x6a:
		b, a := l.pop32(), l.pop32()
		l.push(l.binOp(core.OpAdd, a, b, 32))
	case 0x6b:
		b, a := l.pop32(), l.pop32()
		l.push(l.binOp(core.OpSub, a, b, 32))
	case 0x6c:
		b, a := l.pop32(), l.pop32()
		l.push(l.binOp(core.OpMul, a, b, 32))
	case 0x6d:
		liftDivRem(32, true, false)
	case 0x6e:
		liftDivRem(32, false, false)
	case 0x6f:
		liftDivRem(32, true, true)
	case 0x70:
		liftDivRem(32, false, true)
	case 0x71:
		b, a := l.pop32(), l.pop32()
		l.push(l.binOp(core.OpAnd, a, b, 32))
	case 0x72:
		b, a := l.pop32(), l.pop32()
		l.push(l.binOp(core.OpOr, a, b, 32))
	case 0x73:
		b, a := l.pop32(), l.pop32()
		l.push(l.binOp(core.OpXor, a, b, 32))
	case 0x74:
		b, a := l.pop32(), l.pop32()
		sh := l.binOp(core.OpAnd, b, l.constVal(31, 32), 32)
		l.push(l.binOp(core.OpShl, a, sh, 32))
	case 0x75:
		b, a := l.pop32(), l.pop32()
		sh := l.binOp(core.OpAnd, b, l.constVal(31, 32), 32)
		l.push(l.binOp(core.OpAShr, a, sh, 32))
	case 0x76:
		b, a := l.pop32(), l.pop32()
		sh := l.binOp(core.OpAnd, b, l.constVal(31, 32), 32)
		l.push(l.binOp(core.OpLShr, a, sh, 32))
	case 0x77: // i32.rotl
		b, a := l.pop32(), l.pop32()
		sh := l.binOp(core.OpAnd, b, l.constVal(31, 32), 32)
		inv := l.binOp(core.OpAnd, l.binOp(core.OpSub, l.constVal(32, 32), sh, 32), l.constVal(31, 32), 32)
		l.push(l.binOp(core.OpOr, l.binOp(core.OpShl, a, sh, 32), l.binOp(core.OpLShr, a, inv, 32), 32))
	case 0x78: // i32.rotr
		b, a := l.pop32(), l.pop32()
		sh := l.binOp(core.OpAnd, b, l.constVal(31, 32), 32)
		inv := l.binOp(core.OpAnd, l.binOp(core.OpSub, l.constVal(32, 32), sh, 32), l.constVal(31, 32), 32)
		l.push(l.binOp(core.OpOr, l.binOp(core.OpLShr, a, sh, 32), l.binOp(core.OpShl, a, inv, 32), 32))

	// i64 arithmetic/bitwise
	case 0x7c:
		b, a := l.pop64(), l.pop64()
		l.push(l.binOp(core.OpAdd, a, b, 64))
	case 0x7d:
		b, a := l.pop64(), l.pop64()
		l.push(l.binOp(core.OpSub, a, b, 64))
	case 0x7e:
		b, a := l.pop64(), l.pop64()
		l.push(l.binOp(core.OpMul, a, b, 64))
	case 0x7f:
		liftDivRem(64, true, false)
	case 0x80:
		liftDivRem(64, false, false)
	case 0x81:
		liftDivRem(64, true, true)
	case 0x82:
		liftDivRem(64, false, true)
	case 0x83:
		b, a := l.pop64(), l.pop64()
		l.push(l.binOp(core.OpAnd, a, b, 64))
	case 0x84:
		b, a := l.pop64(), l.pop64()
		l.push(l.binOp(core.OpOr, a, b, 64))
	case 0x85:
		b, a := l.pop64(), l.pop64()
		l.push(l.binOp(core.OpXor, a, b, 64))
	case 0x86:
		b, a := l.pop64(), l.pop64()
		sh := l.binOp(core.OpAnd, b, l.constVal(63, 64), 64)
		l.push(l.binOp(core.OpShl, a, sh, 64))
	case 0x87:
		b, a := l.pop64(), l.pop64()
		sh := l.binOp(core.OpAnd, b, l.constVal(63, 64), 64)
		l.push(l.binOp(core.OpAShr, a, sh, 64))
	case 0x88:
		b, a := l.pop64(), l.pop64()
		sh := l.binOp(core.OpAnd, b, l.constVal(63, 64), 64)
		l.push(l.binOp(core.OpLShr, a, sh, 64))
	case 0x89: // i64.rotl
		b, a := l.pop64(), l.pop64()
		sh := l.binOp(core.OpAnd, b, l.constVal(63, 64), 64)
		inv := l.binOp(core.OpAnd, l.binOp(core.OpSub, l.constVal(64, 64), sh, 64), l.constVal(63, 64), 64)
		l.push(l.binOp(core.OpOr, l.binOp(core.OpShl, a, sh, 64), l.binOp(core.OpLShr, a, inv, 64), 64))
	case 0x8a: // i64.rotr
		b, a := l.pop64(), l.pop64()
		sh := l.binOp(core.OpAnd, b, l.constVal(63, 64), 64)
		inv := l.binOp(core.OpAnd, l.binOp(core.OpSub, l.constVal(64, 64), sh, 64), l.constVal(63, 64), 64)
		l.push(l.binOp(core.OpOr, l.binOp(core.OpLShr, a, sh, 64), l.binOp(core.OpShl, a, inv, 64), 64))

	// Conversions & sign extensions
	case 0xa7: // i32.wrap_i64
		l.push(l.truncTo(l.pop64(), 32))
	case 0xac: // i64.extend_i32_s
		l.push(l.sextTo(l.pop32(), 64))
	case 0xad: // i64.extend_i32_u
		l.push(l.zextTo(l.pop32(), 64))
	case 0xc0: // i32.extend8_s
		l.push(l.sextTo(l.truncTo(l.pop32(), 8), 32))
	case 0xc1: // i32.extend16_s
		l.push(l.sextTo(l.truncTo(l.pop32(), 16), 32))
	case 0xc2: // i64.extend8_s
		l.push(l.sextTo(l.truncTo(l.pop64(), 8), 64))
	case 0xc3: // i64.extend16_s
		l.push(l.sextTo(l.truncTo(l.pop64(), 16), 64))
	case 0xc4: // i64.extend32_s
		l.push(l.sextTo(l.truncTo(l.pop64(), 32), 64))

	// Bit counts (intrinsics)
	case 0x67, 0x68, 0x69:
		a := l.pop32()
		res := l.newVal(32)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)
	case 0x79, 0x7a, 0x7b:
		a := l.pop64()
		res := l.newVal(64)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)

	// IEEE-754 floating-point comparisons, arithmetic, unary ops, and conversions
	case 0x5b, 0x5c, 0x5d, 0x5e, 0x5f, 0x60:
		b, a := l.pop32(), l.pop32()
		fa := l.newFloatVal(32)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.from_bits"), valOp(a)}, []core.Value{fa}, nil, core.EffectNone)
		fb := l.newFloatVal(32)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.from_bits"), valOp(b)}, []core.Value{fb}, nil, core.EffectNone)
		pred := map[byte]string{0x5b: "eq", 0x5c: "neq", 0x5d: "lt", 0x5e: "nle", 0x5f: "le", 0x60: "nlt"}[ins.opcode]
		res := l.newVal(1)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.cmp." + pred), valOp(fa), valOp(fb)}, []core.Value{res}, nil, core.EffectNone)
		pushBool(res)
	case 0x61, 0x62, 0x63, 0x64, 0x65, 0x66:
		b, a := l.pop64(), l.pop64()
		fa := l.newFloatVal(64)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.from_bits"), valOp(a)}, []core.Value{fa}, nil, core.EffectNone)
		fb := l.newFloatVal(64)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.from_bits"), valOp(b)}, []core.Value{fb}, nil, core.EffectNone)
		pred := map[byte]string{0x61: "eq", 0x62: "neq", 0x63: "lt", 0x64: "nle", 0x65: "le", 0x66: "nlt"}[ins.opcode]
		res := l.newVal(1)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.cmp." + pred), valOp(fa), valOp(fb)}, []core.Value{res}, nil, core.EffectNone)
		pushBool(res)
	case 0x8b, 0x8c, 0x8d, 0x8e, 0x8f, 0x90, 0x91:
		a := l.pop32()
		res := l.newVal(32)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)
	case 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98:
		b, a := l.pop32(), l.pop32()
		switch ins.opcode {
		case 0x92, 0x93, 0x94, 0x95:
			op := map[byte]core.Opcode{0x92: core.OpAdd, 0x93: core.OpSub, 0x94: core.OpMul, 0x95: core.OpSDiv}[ins.opcode]
			fa := l.newFloatVal(32)
			l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.from_bits"), valOp(a)}, []core.Value{fa}, nil, core.EffectNone)
			fb := l.newFloatVal(32)
			l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.from_bits"), valOp(b)}, []core.Value{fb}, nil, core.EffectNone)
			fr := l.newFloatVal(32)
			l.emit(op, []core.Operand{valOp(fa), valOp(fb)}, []core.Value{fr}, nil, core.EffectNone)
			out := l.newVal(32)
			l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.to_bits"), valOp(fr)}, []core.Value{out}, nil, core.EffectNone)
			l.push(out)
		default:
			res := l.newVal(32)
			l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a), valOp(b)}, []core.Value{res}, nil, core.EffectNone)
			l.push(res)
		}
	case 0x99, 0x9a, 0x9b, 0x9c, 0x9d, 0x9e, 0x9f:
		a := l.pop64()
		res := l.newVal(64)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)
	case 0xa0, 0xa1, 0xa2, 0xa3, 0xa4, 0xa5, 0xa6:
		b, a := l.pop64(), l.pop64()
		switch ins.opcode {
		case 0xa0, 0xa1, 0xa2, 0xa3:
			op := map[byte]core.Opcode{0xa0: core.OpAdd, 0xa1: core.OpSub, 0xa2: core.OpMul, 0xa3: core.OpSDiv}[ins.opcode]
			fa := l.newFloatVal(64)
			l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.from_bits"), valOp(a)}, []core.Value{fa}, nil, core.EffectNone)
			fb := l.newFloatVal(64)
			l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.from_bits"), valOp(b)}, []core.Value{fb}, nil, core.EffectNone)
			fr := l.newFloatVal(64)
			l.emit(op, []core.Operand{valOp(fa), valOp(fb)}, []core.Value{fr}, nil, core.EffectNone)
			out := l.newVal(64)
			l.emit(core.OpIntrinsic, []core.Operand{symOp("fp.to_bits"), valOp(fr)}, []core.Value{out}, nil, core.EffectNone)
			l.push(out)
		default:
			res := l.newVal(64)
			l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a), valOp(b)}, []core.Value{res}, nil, core.EffectNone)
			l.push(res)
		}
	case 0xa8, 0xa9, 0xb2, 0xb3:
		a := l.pop32()
		res := l.newVal(32)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)
	case 0xaa, 0xab, 0xb4, 0xb5, 0xb6:
		a := l.pop64()
		res := l.newVal(32)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)
	case 0xae, 0xaf, 0xb7, 0xb8, 0xbb:
		a := l.pop32()
		res := l.newVal(64)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)
	case 0xb0, 0xb1, 0xb9, 0xba:
		a := l.pop64()
		res := l.newVal(64)
		l.emit(core.OpIntrinsic, []core.Operand{symOp("wasm." + ins.text), valOp(a)}, []core.Value{res}, nil, core.EffectNone)
		l.push(res)
	case 0xbc, 0xbe:
		l.push(l.pop32())
	case 0xbd, 0xbf:
		l.push(l.pop64())

	default:
		l.diags.add("wasm-unsupported-opcode", fmt.Sprintf("unsupported wasm numeric opcode 0x%02x (%s) at 0x%x", ins.opcode, ins.text, l.curAddr))
		l.emit(core.OpTrap, []core.Operand{symOp(fmt.Sprintf("wasm.op_0x%02x", ins.opcode))}, nil, nil, core.EffectMayTrap)
	}
}
