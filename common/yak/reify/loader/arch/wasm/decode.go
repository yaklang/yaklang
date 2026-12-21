// Package wasm decodes, disassembles, and lifts WebAssembly Core 1.0 bytecode
// (operand stack, locals, structured control flow, branch tables, indirect
// calls, globals, and linear memory) into LowIR.
package wasm

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type wasmInst struct {
	address  uint64
	size     int
	raw      []byte
	opcode   byte
	blockVal byte // blocktype: 0x40=void, 0x7f=i32, 0x7e=i64, 0x7d=f32, 0x7c=f64
	immU32   uint32
	immU32B  uint32 // second u32 (e.g. memarg offset, call_indirect tableIdx)
	immI32   int32
	immI64   int64
	targets  []uint32 // br_table label indices
	defLabel uint32   // br_table default label
	text     string
	invalid  bool
}

type localDecl struct {
	count   uint32
	valType byte
}

type decodedBody struct {
	locals []byte // valtypes of non-param locals
	insns  []wasmInst
}

type diagCollector struct {
	items   []core.Diagnostic
	dropped int
}

func (d *diagCollector) add(code, msg string) {
	if len(d.items) < 64 {
		d.items = append(d.items, core.Diagnostic{Code: code, Message: msg})
		return
	}
	d.dropped++
}

func (d *diagCollector) finish() []core.Diagnostic {
	if d.dropped == 0 {
		return d.items
	}
	return append(d.items, core.Diagnostic{
		Code:    "diagnostics-truncated",
		Message: "further wasm diagnostics were omitted",
	})
}

type byteCursor struct {
	data []byte
	pos  int
}

func (c *byteCursor) rem() int { return len(c.data) - c.pos }

func (c *byteCursor) u8() (byte, error) {
	if c.pos >= len(c.data) {
		return 0, fmt.Errorf("unexpected EOF at 0x%x", c.pos)
	}
	b := c.data[c.pos]
	c.pos++
	return b, nil
}

func (c *byteCursor) bytes(n int) ([]byte, error) {
	if n < 0 || n > c.rem() {
		return nil, fmt.Errorf("truncated %d bytes at 0x%x", n, c.pos)
	}
	out := c.data[c.pos : c.pos+n]
	c.pos += n
	return out, nil
}

func (c *byteCursor) u32() (uint32, error) {
	var res uint32
	var shift uint
	for i := 0; i < 5; i++ {
		b, err := c.u8()
		if err != nil {
			return 0, err
		}
		if i == 4 && b >= 0x10 {
			return 0, fmt.Errorf("u32 LEB128 overflow")
		}
		res |= uint32(b&0x7f) << shift
		if b&0x80 == 0 {
			return res, nil
		}
		shift += 7
	}
	return 0, fmt.Errorf("unterminated u32 LEB128")
}

func (c *byteCursor) i32() (int32, error) {
	var res int64
	var shift uint
	for i := 0; i < 5; i++ {
		b, err := c.u8()
		if err != nil {
			return 0, err
		}
		res |= int64(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			if shift < 64 && b&0x40 != 0 {
				res |= -(int64(1) << shift)
			}
			if res < math.MinInt32 || res > math.MaxInt32 {
				return 0, fmt.Errorf("i32 LEB128 overflow")
			}
			return int32(res), nil
		}
	}
	return 0, fmt.Errorf("unterminated i32 LEB128")
}

func (c *byteCursor) i64() (int64, error) {
	var res int64
	var shift uint
	for i := 0; i < 10; i++ {
		b, err := c.u8()
		if err != nil {
			return 0, err
		}
		res |= int64(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			if shift < 64 && b&0x40 != 0 {
				res |= -(int64(1) << shift)
			}
			return res, nil
		}
	}
	return 0, fmt.Errorf("unterminated i64 LEB128")
}

func valTypeName(vt byte) string {
	switch vt {
	case 0x40:
		return ""
	case 0x7f:
		return "i32"
	case 0x7e:
		return "i64"
	case 0x7d:
		return "f32"
	case 0x7c:
		return "f64"
	default:
		return fmt.Sprintf("type(0x%02x)", vt)
	}
}

func isValidLocalValType(vt byte) bool {
	switch vt {
	case 0x7f, 0x7e, 0x7d, 0x7c, 0x7b, 0x70, 0x6f:
		return true
	}
	return false
}

func tryParseLocalDecls(raw []byte) ([]byte, int, bool) {
	if len(raw) == 0 {
		return nil, 0, false
	}
	c := byteCursor{data: raw}
	declCount, err := c.u32()
	if err != nil {
		return nil, 0, false
	}
	if declCount == 0 {
		return nil, c.pos, true
	}
	if declCount > 4096 {
		return nil, 0, false
	}
	var locals []byte
	for i := uint32(0); i < declCount; i++ {
		cnt, err := c.u32()
		if err != nil {
			return nil, 0, false
		}
		vt, err := c.u8()
		if err != nil || !isValidLocalValType(vt) {
			return nil, 0, false
		}
		if len(locals)+int(cnt) > 65536 {
			return nil, 0, false
		}
		for j := uint32(0); j < cnt; j++ {
			locals = append(locals, vt)
		}
	}
	return locals, c.pos, true
}

func decodeFunctionBody(ctx context.Context, req core.ParseRequest, diags *diagCollector) (*decodedBody, error) {
	if req.Reader == nil || req.Reader.Size() == 0 {
		return nil, fmt.Errorf("wasm: empty function body")
	}
	raw, err := req.Reader.Bytes(0, uint64(req.Reader.Size()))
	if err != nil {
		return nil, err
	}
	c := &byteCursor{data: raw}

	// Parse local variable declarations. If the input is a raw instruction
	// stream (no local-declaration count prefix), fall back cleanly to pos 0.
	var locals []byte
	if parsedLocals, nextPos, ok := tryParseLocalDecls(raw); ok {
		locals = parsedLocals
		c.pos = nextPos
	} else {
		c.pos = 0
	}

	var insns []wasmInst
	depth := 1
	for c.rem() > 0 && depth > 0 {
		if ctx != nil && len(insns)&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		startPos := c.pos
		op, err := c.u8()
		if err != nil {
			break
		}
		ins := wasmInst{
			address: req.Address + uint64(startPos),
			opcode:  op,
		}
		switch op {
		case 0x00:
			ins.text = "unreachable"
		case 0x01:
			ins.text = "nop"
		case 0x02, 0x03, 0x04: // block, loop, if
			bt, err := c.u8()
			if err != nil {
				return nil, err
			}
			ins.blockVal = bt
			depth++
			kw := map[byte]string{0x02: "block", 0x03: "loop", 0x04: "if"}[op]
			if bt != 0x40 {
				ins.text = fmt.Sprintf("%s (result %s)", kw, valTypeName(bt))
			} else {
				ins.text = kw
			}
		case 0x05:
			ins.text = "else"
		case 0x0b:
			ins.text = "end"
			depth--
		case 0x0c, 0x0d: // br, br_if
			lbl, err := c.u32()
			if err != nil {
				return nil, err
			}
			ins.immU32 = lbl
			if op == 0x0c {
				ins.text = fmt.Sprintf("br %d", lbl)
			} else {
				ins.text = fmt.Sprintf("br_if %d", lbl)
			}
		case 0x0e: // br_table
			n, err := c.u32()
			if err != nil {
				return nil, err
			}
			if n > 65536 {
				return nil, fmt.Errorf("wasm: br_table too large (%d)", n)
			}
			targets := make([]uint32, n)
			var parts []string
			for i := uint32(0); i < n; i++ {
				t, err := c.u32()
				if err != nil {
					return nil, err
				}
				targets[i] = t
				parts = append(parts, fmt.Sprintf("%d", t))
			}
			def, err := c.u32()
			if err != nil {
				return nil, err
			}
			ins.targets = targets
			ins.defLabel = def
			parts = append(parts, fmt.Sprintf("%d", def))
			ins.text = "br_table " + strings.Join(parts, " ")
		case 0x0f:
			ins.text = "return"
		case 0x10: // call
			idx, err := c.u32()
			if err != nil {
				return nil, err
			}
			ins.immU32 = idx
			ins.text = fmt.Sprintf("call %d", idx)
		case 0x11: // call_indirect
			typeIdx, err := c.u32()
			if err != nil {
				return nil, err
			}
			tableIdx, err := c.u32()
			if err != nil {
				return nil, err
			}
			ins.immU32 = typeIdx
			ins.immU32B = tableIdx
			ins.text = fmt.Sprintf("call_indirect (type %d)", typeIdx)
		case 0x1a:
			ins.text = "drop"
		case 0x1b:
			ins.text = "select"
		case 0x20, 0x21, 0x22, 0x23, 0x24: // local/global get/set/tee
			idx, err := c.u32()
			if err != nil {
				return nil, err
			}
			ins.immU32 = idx
			kw := map[byte]string{
				0x20: "local.get", 0x21: "local.set", 0x22: "local.tee",
				0x23: "global.get", 0x24: "global.set",
			}[op]
			ins.text = fmt.Sprintf("%s %d", kw, idx)
		case 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
			0x30, 0x31, 0x32, 0x33, 0x34, 0x35,
			0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e: // memory load/store
			align, err := c.u32()
			if err != nil {
				return nil, err
			}
			offset, err := c.u32()
			if err != nil {
				return nil, err
			}
			ins.immU32 = align
			ins.immU32B = offset
			ins.text = fmt.Sprintf("%s offset=%d align=%d", memOpName(op), offset, align)
		case 0x3f, 0x40: // memory.size, memory.grow
			memIdx, err := c.u8()
			if err != nil {
				return nil, err
			}
			ins.immU32 = uint32(memIdx)
			if op == 0x3f {
				ins.text = "memory.size"
			} else {
				ins.text = "memory.grow"
			}
		case 0x41: // i32.const
			v, err := c.i32()
			if err != nil {
				return nil, err
			}
			ins.immI32 = v
			ins.text = fmt.Sprintf("i32.const %d", v)
		case 0x42: // i64.const
			v, err := c.i64()
			if err != nil {
				return nil, err
			}
			ins.immI64 = v
			ins.text = fmt.Sprintf("i64.const %d", v)
		case 0x43: // f32.const
			b, err := c.bytes(4)
			if err != nil {
				return nil, err
			}
			bits := binary.LittleEndian.Uint32(b)
			ins.immU32 = bits
			ins.text = fmt.Sprintf("f32.const %g", math.Float32frombits(bits))
		case 0x44: // f64.const
			b, err := c.bytes(8)
			if err != nil {
				return nil, err
			}
			bits := binary.LittleEndian.Uint64(b)
			ins.immI64 = int64(bits)
			ins.text = fmt.Sprintf("f64.const %g", math.Float64frombits(bits))
		default:
			if name, ok := simpleOpcodeName(op); ok {
				ins.text = name
			} else {
				ins.invalid = true
				ins.text = fmt.Sprintf(".unsupported_op 0x%02x", op)
				diags.add("wasm-unsupported-opcode", fmt.Sprintf("unsupported wasm opcode 0x%02x at 0x%x", op, ins.address))
			}
		}
		ins.size = c.pos - startPos
		ins.raw = append([]byte(nil), raw[startPos:c.pos]...)
		insns = append(insns, ins)
	}
	if depth != 0 {
		diags.add("wasm-unbalanced-blocks", fmt.Sprintf("unbalanced structured control blocks (remaining depth=%d)", depth))
	}
	return &decodedBody{locals: locals, insns: insns}, nil
}

func memOpName(op byte) string {
	switch op {
	case 0x28:
		return "i32.load"
	case 0x29:
		return "i64.load"
	case 0x2a:
		return "f32.load"
	case 0x2b:
		return "f64.load"
	case 0x2c:
		return "i32.load8_s"
	case 0x2d:
		return "i32.load8_u"
	case 0x2e:
		return "i32.load16_s"
	case 0x2f:
		return "i32.load16_u"
	case 0x30:
		return "i64.load8_s"
	case 0x31:
		return "i64.load8_u"
	case 0x32:
		return "i64.load16_s"
	case 0x33:
		return "i64.load16_u"
	case 0x34:
		return "i64.load32_s"
	case 0x35:
		return "i64.load32_u"
	case 0x36:
		return "i32.store"
	case 0x37:
		return "i64.store"
	case 0x38:
		return "f32.store"
	case 0x39:
		return "f64.store"
	case 0x3a:
		return "i32.store8"
	case 0x3b:
		return "i32.store16"
	case 0x3c:
		return "i64.store8"
	case 0x3d:
		return "i64.store16"
	case 0x3e:
		return "i64.store32"
	default:
		return fmt.Sprintf("mem_0x%02x", op)
	}
}

func simpleOpcodeName(op byte) (string, bool) {
	names := map[byte]string{
		0x45: "i32.eqz", 0x46: "i32.eq", 0x47: "i32.ne",
		0x48: "i32.lt_s", 0x49: "i32.lt_u", 0x4a: "i32.gt_s", 0x4b: "i32.gt_u",
		0x4c: "i32.le_s", 0x4d: "i32.le_u", 0x4e: "i32.ge_s", 0x4f: "i32.ge_u",
		0x50: "i64.eqz", 0x51: "i64.eq", 0x52: "i64.ne",
		0x53: "i64.lt_s", 0x54: "i64.lt_u", 0x55: "i64.gt_s", 0x56: "i64.gt_u",
		0x57: "i64.le_s", 0x58: "i64.le_u", 0x59: "i64.ge_s", 0x5a: "i64.ge_u",
		0x5b: "f32.eq", 0x5c: "f32.ne", 0x5d: "f32.lt", 0x5e: "f32.gt", 0x5f: "f32.le", 0x60: "f32.ge",
		0x61: "f64.eq", 0x62: "f64.ne", 0x63: "f64.lt", 0x64: "f64.gt", 0x65: "f64.le", 0x66: "f64.ge",
		0x67: "i32.clz", 0x68: "i32.ctz", 0x69: "i32.popcnt",
		0x6a: "i32.add", 0x6b: "i32.sub", 0x6c: "i32.mul",
		0x6d: "i32.div_s", 0x6e: "i32.div_u", 0x6f: "i32.rem_s", 0x70: "i32.rem_u",
		0x71: "i32.and", 0x72: "i32.or", 0x73: "i32.xor",
		0x74: "i32.shl", 0x75: "i32.shr_s", 0x76: "i32.shr_u",
		0x77: "i32.rotl", 0x78: "i32.rotr",
		0x79: "i64.clz", 0x7a: "i64.ctz", 0x7b: "i64.popcnt",
		0x7c: "i64.add", 0x7d: "i64.sub", 0x7e: "i64.mul",
		0x7f: "i64.div_s", 0x80: "i64.div_u", 0x81: "i64.rem_s", 0x82: "i64.rem_u",
		0x83: "i64.and", 0x84: "i64.or", 0x85: "i64.xor",
		0x86: "i64.shl", 0x87: "i64.shr_s", 0x88: "i64.shr_u",
		0x89: "i64.rotl", 0x8a: "i64.rotr",
		0x8b: "f32.abs", 0x8c: "f32.neg", 0x8d: "f32.ceil", 0x8e: "f32.floor",
		0x8f: "f32.trunc", 0x90: "f32.nearest", 0x91: "f32.sqrt",
		0x92: "f32.add", 0x93: "f32.sub", 0x94: "f32.mul", 0x95: "f32.div",
		0x96: "f32.min", 0x97: "f32.max", 0x98: "f32.copysign",
		0x99: "f64.abs", 0x9a: "f64.neg", 0x9b: "f64.ceil", 0x9c: "f64.floor",
		0x9d: "f64.trunc", 0x9e: "f64.nearest", 0x9f: "f64.sqrt",
		0xa0: "f64.add", 0xa1: "f64.sub", 0xa2: "f64.mul", 0xa3: "f64.div",
		0xa4: "f64.min", 0xa5: "f64.max", 0xa6: "f64.copysign",
		0xa7: "i32.wrap_i64",
		0xa8: "i32.trunc_f32_s", 0xa9: "i32.trunc_f32_u", 0xaa: "i32.trunc_f64_s", 0xab: "i32.trunc_f64_u",
		0xac: "i64.extend_i32_s", 0xad: "i64.extend_i32_u",
		0xae: "i64.trunc_f32_s", 0xaf: "i64.trunc_f32_u", 0xb0: "i64.trunc_f64_s", 0xb1: "i64.trunc_f64_u",
		0xb2: "f32.convert_i32_s", 0xb3: "f32.convert_i32_u", 0xb4: "f32.convert_i64_s", 0xb5: "f32.convert_i64_u",
		0xb6: "f32.demote_f64",
		0xb7: "f64.convert_i32_s", 0xb8: "f64.convert_i32_u", 0xb9: "f64.convert_i64_s", 0xba: "f64.convert_i64_u",
		0xbb: "f64.promote_f32",
		0xbc: "i32.reinterpret_f32", 0xbd: "i64.reinterpret_f64", 0xbe: "f32.reinterpret_i32", 0xbf: "f64.reinterpret_i64",
		0xc0: "i32.extend8_s", 0xc1: "i32.extend16_s",
		0xc2: "i64.extend8_s", 0xc3: "i64.extend16_s", 0xc4: "i64.extend32_s",
	}
	s, ok := names[op]
	return s, ok
}

func formatBytesHex(raw []byte) string {
	var sb strings.Builder
	for i, b := range raw {
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%02x", b)
	}
	return sb.String()
}

func disassemble(ctx context.Context, req core.ParseRequest) (*core.Disassembly, error) {
	diags := &diagCollector{}
	body, err := decodeFunctionBody(ctx, req, diags)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	lines := make([]core.DisassemblyLine, 0, len(body.insns))
	for _, ins := range body.insns {
		line := fmt.Sprintf("0x%x  %-18s  %s", ins.address, formatBytesHex(ins.raw), ins.text)
		text.WriteString(line)
		text.WriteByte('\n')
		lines = append(lines, core.DisassemblyLine{
			Address: ins.address,
			Size:    uint32(ins.size),
			Bytes:   append([]byte(nil), ins.raw...),
			Text:    line,
		})
	}
	return &core.Disassembly{
		Text:         text.String(),
		Lines:        lines,
		Instructions: len(body.insns),
		Diagnostics:  diags.finish(),
	}, nil
}
