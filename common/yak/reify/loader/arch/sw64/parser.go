// Package sw64 parses 64-bit Sunway sw_64 machine code into LowIR.
package sw64

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/irbuild"
)

// Parser implements core.Parser, core.Disassembler, and core.BoundaryDiscoverer
// for 64-bit Sunway sw_64 little-endian ELF binaries.
type Parser struct{}

var (
	_ core.Parser                    = Parser{}
	_ core.Disassembler              = Parser{}
	_ core.BoundaryDiscoverer        = Parser{}
	_ core.ContextBoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchSW64 }
func (Parser) Name() string            { return "sw_64" }
func (Parser) Available() bool         { return true }

// Facts describes the Sunway sw_64 ABI: $16..$21 arguments, $0 return value,
// $30 stack pointer, $26 return address, $9..$15 callee-saved.
func (Parser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Frame: core.FrameModel{
			StackPointer:  "r30",
			FramePointer:  "r15",
			ReturnAddress: "r26",
			CalleeSaved:   []string{"r9", "r10", "r11", "r12", "r13", "r14", "r15"},
			StackGrowth:   -1,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     64,
			Arguments: []string{"r16", "r17", "r18", "r19", "r20", "r21"},
			Return:    "r0",
		},
	}
}

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchSW64 {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchSW64, target.Architecture)
	}
	if target.Bits != 0 && target.Bits != 64 {
		return fmt.Errorf("sw_64 requires 64-bit addresses, got %d", target.Bits)
	}
	return nil
}

type insnKind int

const (
	kindInvalid insnKind = iota
	kindNop
	kindALU
	kindCmp
	kindLdi
	kindLoad
	kindStore
	kindBr
	kindBsr
	kindCallInd
	kindJmpInd
	kindRet
	kindCondBr
)

type decodedInsn struct {
	addr     uint64
	raw      []byte
	kind     insnKind
	mnemonic string
	text     string
	ra, rb   int
	rc       int
	useImm   bool
	imm      int64
	target   uint64
	opcode   core.Opcode
	word32   bool
	cond     irbuild.CompareKind
	width    uint16
	signed   bool
}

func rName(r int) string { return fmt.Sprintf("r%d", r&31) }

func decodeOne(buf []byte, addr uint64) (decodedInsn, error) {
	if len(buf) < 4 {
		return decodedInsn{}, fmt.Errorf("truncated sw_64 instruction at 0x%x", addr)
	}
	w := binary.LittleEndian.Uint32(buf[:4])
	raw := append([]byte(nil), buf[:4]...)
	op := (w >> 26) & 0x3f
	ra := int((w >> 21) & 0x1f)
	rb := int((w >> 16) & 0x1f)
	rc := int(w & 0x1f)
	disp16 := irbuild.SignExtend(uint64(w&0xffff), 16)
	disp21 := irbuild.SignExtend(uint64(w&0x1fffff), 21)
	d := decodedInsn{addr: addr, raw: raw, ra: ra, rb: rb, rc: rc}

	switch op {
	case 0x01: // call ra, (rb)
		d.kind, d.mnemonic = kindCallInd, "call"
		d.text = fmt.Sprintf("call %s, (%s)", rName(ra), rName(rb))
		return d, nil
	case 0x02: // ret ra, (rb)
		d.kind, d.mnemonic = kindRet, "ret"
		d.text = fmt.Sprintf("ret %s, (%s)", rName(ra), rName(rb))
		return d, nil
	case 0x03: // jmp ra, (rb)
		d.kind, d.mnemonic = kindJmpInd, "jmp"
		d.text = fmt.Sprintf("jmp %s, (%s)", rName(ra), rName(rb))
		return d, nil
	case 0x04: // br ra, disp21
		d.target = uint64(int64(addr+4) + disp21*4)
		d.kind, d.mnemonic = kindBr, "br"
		d.text = fmt.Sprintf("br %s, 0x%x", rName(ra), d.target)
		return d, nil
	case 0x05: // bsr ra, disp21
		d.target = uint64(int64(addr+4) + disp21*4)
		d.kind, d.mnemonic = kindBsr, "bsr"
		d.text = fmt.Sprintf("bsr %s, 0x%x", rName(ra), d.target)
		return d, nil
	case 0x10, 0x12: // integer register-register (0x10) / register-imm8 (0x12)
		fn := (w >> 5) & 0xff
		useImm := op == 0x12
		imm8 := int64((w >> 13) & 0xff)
		d.useImm, d.imm = useImm, imm8
		switch fn {
		case 0x00, 0x08:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpAdd, "addl"
			if fn == 0x00 {
				d.mnemonic, d.word32 = "addw", true
			}
		case 0x01, 0x09:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpSub, "subl"
			if fn == 0x01 {
				d.mnemonic, d.word32 = "subw", true
			}
		case 0x10, 0x18:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpMul, "mull"
			if fn == 0x10 {
				d.mnemonic, d.word32 = "mulw", true
			}
		case 0x38:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpAnd, "and"
		case 0x3a:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpOr, "bis"
		case 0x3c:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpXor, "xor"
		case 0x48:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpShl, "sll"
		case 0x49:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpLShr, "srl"
		case 0x4a:
			d.kind, d.opcode, d.mnemonic = kindALU, core.OpAShr, "sra"
		case 0x28:
			d.kind, d.cond, d.mnemonic = kindCmp, irbuild.CmpEQ, "cmpeq"
		case 0x29:
			d.kind, d.cond, d.mnemonic = kindCmp, irbuild.CmpSLT, "cmplt"
		case 0x2a:
			d.kind, d.cond, d.mnemonic = kindCmp, irbuild.CmpSLE, "cmple"
		case 0x2b:
			d.kind, d.cond, d.mnemonic = kindCmp, irbuild.CmpULT, "cmpult"
		case 0x2c:
			d.kind, d.cond, d.mnemonic = kindCmp, irbuild.CmpULE, "cmpule"
		}
		if d.kind != kindInvalid {
			if useImm {
				d.text = fmt.Sprintf("%s %s, %d, %s", d.mnemonic, rName(ra), imm8, rName(rc))
			} else {
				d.text = fmt.Sprintf("%s %s, %s, %s", d.mnemonic, rName(ra), rName(rb), rName(rc))
			}
			return d, nil
		}
	case 0x22:
		d.kind, d.mnemonic, d.imm, d.width = kindLoad, "ldhu", disp16, 16
		d.text = fmt.Sprintf("ldhu %s, %d(%s)", rName(ra), disp16, rName(rb))
		return d, nil
	case 0x23:
		d.kind, d.mnemonic, d.imm, d.width, d.signed = kindLoad, "ldw", disp16, 32, true
		d.text = fmt.Sprintf("ldw %s, %d(%s)", rName(ra), disp16, rName(rb))
		return d, nil
	case 0x24:
		d.kind, d.mnemonic, d.imm, d.width = kindLoad, "ldl", disp16, 64
		d.text = fmt.Sprintf("ldl %s, %d(%s)", rName(ra), disp16, rName(rb))
		return d, nil
	case 0x2a:
		d.kind, d.mnemonic, d.imm, d.width = kindStore, "sth", disp16, 16
		d.text = fmt.Sprintf("sth %s, %d(%s)", rName(ra), disp16, rName(rb))
		return d, nil
	case 0x2b:
		d.kind, d.mnemonic, d.imm, d.width = kindStore, "stw", disp16, 32
		d.text = fmt.Sprintf("stw %s, %d(%s)", rName(ra), disp16, rName(rb))
		return d, nil
	case 0x2c:
		d.kind, d.mnemonic, d.imm, d.width = kindStore, "stl", disp16, 64
		d.text = fmt.Sprintf("stl %s, %d(%s)", rName(ra), disp16, rName(rb))
		return d, nil
	case 0x38:
		d.kind, d.mnemonic, d.imm = kindLdi, "ldi", disp16
		d.text = fmt.Sprintf("ldi %s, %d(%s)", rName(ra), disp16, rName(rb))
		return d, nil
	case 0x39:
		d.kind, d.mnemonic, d.imm = kindLdi, "ldih", disp16<<16
		d.text = fmt.Sprintf("ldih %s, %d(%s)", rName(ra), disp16, rName(rb))
		return d, nil
	case 0x30, 0x31, 0x32, 0x33, 0x34, 0x35:
		d.target = uint64(int64(addr+4) + disp21*4)
		d.kind = kindCondBr
		switch op {
		case 0x30:
			d.mnemonic, d.cond = "beq", irbuild.CmpEQ
		case 0x31:
			d.mnemonic, d.cond = "bne", irbuild.CmpNE
		case 0x32:
			d.mnemonic, d.cond = "blt", irbuild.CmpSLT
		case 0x33:
			d.mnemonic, d.cond = "ble", irbuild.CmpSLE
		case 0x34:
			d.mnemonic, d.cond = "bgt", irbuild.CmpSGT
		case 0x35:
			d.mnemonic, d.cond = "bge", irbuild.CmpSGE
		}
		d.text = fmt.Sprintf("%s %s, 0x%x", d.mnemonic, rName(ra), d.target)
		return d, nil
	}
	return decodedInsn{addr: addr, raw: raw, kind: kindInvalid, mnemonic: "unknown", text: fmt.Sprintf(".word 0x%08x", w)}, nil
}

func decodeRegion(ctx context.Context, request core.ParseRequest, b *irbuild.Builder) ([]decodedInsn, error) {
	buf, err := irbuild.ReadAll(request.Reader)
	if err != nil {
		return nil, fmt.Errorf("sw_64: %w", err)
	}
	if len(buf) == 0 {
		return nil, nil
	}
	var insns []decodedInsn
	for off := 0; off < len(buf); off += 4 {
		if ctx != nil && (len(insns)&255) == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		addr := request.Address + uint64(off)
		ins, derr := decodeOne(buf[off:], addr)
		if derr != nil {
			b.Diag("sw64-decode-error", derr.Error())
			break
		}
		if ins.kind == kindInvalid {
			b.Diag("sw64-unsupported-opcode", fmt.Sprintf("unsupported sw_64 opcode at 0x%x: %s", addr, ins.text))
		}
		insns = append(insns, ins)
	}
	return insns, nil
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	b := irbuild.New("sw_64", 64)
	insns, err := decodeRegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	lines := make([]core.DisassemblyLine, 0, len(insns))
	for _, ins := range insns {
		lines = append(lines, core.DisassemblyLine{
			Address: ins.addr,
			Size:    4,
			Bytes:   ins.raw,
			Text:    ins.text,
		})
	}
	return irbuild.FormatDisassembly(lines, b.FinishDiags()), nil
}

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	b := irbuild.New("sw_64", 64)
	insns, err := decodeRegion(ctx, request, b)
	if err != nil {
		return nil, err
	}
	if len(insns) == 0 {
		return nil, fmt.Errorf("sw_64: no instructions decoded at 0x%x", request.Address)
	}

	addrs := make([]uint64, len(insns))
	targets := make([][]uint64, len(insns))
	terms := make([]bool, len(insns))
	for i, ins := range insns {
		addrs[i] = ins.addr
		switch ins.kind {
		case kindBr, kindCondBr:
			targets[i] = []uint64{ins.target}
			terms[i] = true
		case kindRet, kindJmpInd:
			terms[i] = true
		}
	}
	spans, blockIDs := irbuild.PartitionBlocks(addrs, targets, terms)

	readR := func(r int) core.Value {
		if r == 31 {
			return b.Const(0, 64)
		}
		return b.ReadReg(rName(r), 64)
	}
	writeR := func(r int, v core.Value) {
		if r == 31 {
			return
		}
		b.WriteReg(rName(r), v)
	}

	facts := (Parser{}).Facts()
	fn := core.Function{
		ID:                  1,
		Address:             insns[0].addr,
		Size:                uint64(request.Reader.Size()),
		MachineInstructions: len(insns),
		Blocks:              make([]core.Block, 0, len(spans)),
	}

	for bi, sp := range spans {
		for idx := sp.First; idx < sp.Last; idx++ {
			ins := insns[idx]
			nextAddr := ins.addr + 4
			b.SetLoc(ins.addr, 4, ins.raw)

			switch ins.kind {
			case kindRet:
				b.Return("r0")
			case kindLdi:
				if ins.rb == 31 {
					writeR(ins.ra, b.ConstInt(ins.imm))
				} else {
					writeR(ins.ra, b.Bin(core.OpAdd, readR(ins.rb), b.ConstInt(ins.imm)))
				}
			case kindALU:
				lhs := readR(ins.ra)
				rhs := readR(ins.rb)
				if ins.useImm {
					rhs = b.ConstInt(ins.imm)
				}
				if ins.word32 {
					res32 := b.Bin(ins.opcode, b.Trunc(lhs, 32), b.Trunc(rhs, 32))
					writeR(ins.rc, b.SExt(res32, 64))
				} else {
					writeR(ins.rc, b.Bin(ins.opcode, lhs, rhs))
				}
			case kindCmp:
				lhs := readR(ins.ra)
				rhs := readR(ins.rb)
				if ins.useImm {
					rhs = b.ConstInt(ins.imm)
				}
				c := b.Compare(ins.cond, lhs, rhs)
				writeR(ins.rc, b.ZExt(c, 64))
			case kindLoad:
				if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, 4); ok && rel.Value != 0 {
					writeR(ins.ra, b.Const(rel.Value, 64))
					break
				}
				ea := b.Bin(core.OpAdd, readR(ins.rb), b.ConstInt(ins.imm))
				writeR(ins.ra, b.LoadExt(ea, ins.width, 64, ins.signed))
			case kindStore:
				ea := b.Bin(core.OpAdd, readR(ins.rb), b.ConstInt(ins.imm))
				b.Store(ea, readR(ins.ra), ins.width)
			case kindBsr:
				if rel, ok := irbuild.RelocAt(request.Relocations, ins.addr, 4); ok && rel.Symbol != "" {
					b.CallSym(rel.Symbol)
				} else {
					b.CallAddr(ins.target)
				}
			case kindCallInd:
				b.CallVal(readR(ins.rb))
			case kindJmpInd:
				b.Trap("sw64.indirect-jump")
			case kindBr:
				if dstBID, ok := blockIDs[ins.target]; ok {
					b.Jump(dstBID)
				} else {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Trap("sw64.bad-jump")
				}
			case kindCondBr:
				cond := b.Compare(ins.cond, readR(ins.ra), b.Const(0, 64))
				trueID, hasTrue := blockIDs[ins.target]
				falseID, hasFalse := blockIDs[nextAddr]
				if hasTrue && hasFalse {
					b.Branch(cond, trueID, falseID)
				} else if hasFalse {
					b.Diag("branch-target-outside-region", fmt.Sprintf("branch target 0x%x outside region", ins.target))
					b.Jump(falseID)
				} else {
					b.Trap("sw64.bad-branch")
				}
			default:
				b.Trap("sw64.unsupported")
			}
			if b.EndedWithControl() {
				break
			}
		}
		lastIns := insns[sp.Last-1]
		endAddr := lastIns.addr + 4
		var nextID core.BlockID
		hasNext := bi+1 < len(spans)
		if hasNext {
			nextID = spans[bi+1].ID
		}
		fn.Blocks = append(fn.Blocks, b.FlushBlock(sp.ID, sp.Start, nextID, hasNext, endAddr))
	}

	res := &core.ParseResult{
		IR: &core.LowIR{
			Target:    request.Target,
			Frame:     facts.Frame,
			Registers: facts.Registers,
			Functions: []core.Function{fn},
		},
		Diagnostics: b.FinishDiags(),
	}
	if request.WithAssembly {
		if dis, derr := (Parser{}).Disassemble(ctx, request); derr == nil && dis != nil {
			res.Assembly = dis.Text
		}
	}
	return res, nil
}

func (Parser) DiscoverBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	return irbuild.DiscoverBoundaries(reader, hints, image, func(ctx context.Context, reg core.Region, data []byte) ([]uint64, []uint64) {
		var calls, prologues []uint64
		for off := 0; off+4 <= len(data); off += 4 {
			if ctx != nil && (off&4095) == 0 && ctx.Err() != nil {
				return calls, prologues
			}
			addr := reg.Address + uint64(off)
			ins, err := decodeOne(data[off:], addr)
			if err != nil {
				continue
			}
			if ins.kind == kindLdi && ins.ra == 30 && ins.rb == 30 && ins.imm < 0 {
				prologues = append(prologues, addr)
			} else if ins.kind == kindBsr {
				calls = append(calls, ins.target)
			}
		}
		return calls, prologues
	})
}

func (p Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return p.DiscoverBoundaries(reader, hints, image)
}
