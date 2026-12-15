// Package wasm loads WebAssembly Core 1.0 binary modules (.wasm), validating
// headers, section ordering, LEB128 bounds, function signatures, imports,
// exports, indirect call tables, globals, and active linear-memory data segments.
package wasm

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Fixed synthetic virtual address bases for WebAssembly module regions. All
// fit cleanly within 32-bit and 64-bit address spaces and never collide.
const (
	CodeBaseAddr    uint64 = 0x00010000
	MemoryBaseAddr  uint64 = 0x10000000
	GlobalsBaseAddr uint64 = 0x14000000
	TableBaseAddr   uint64 = 0x18000000
	MetaBaseAddr    uint64 = 0x20000000

	maxWasmModuleBytes  = 64 << 20
	maxLinearMemoryInit = 1 << 20 // cap synthetic initialized memory section at 1 MiB
)

// FuncMeta describes one function in the WebAssembly function index space.
type FuncMeta struct {
	Index       uint32 `json:"index"`
	Name        string `json:"name"`
	Address     uint64 `json:"address"`
	Size        uint64 `json:"size"`
	ParamCount  int    `json:"param_count"`
	ResultCount int    `json:"result_count"`
	Imported    bool   `json:"imported,omitempty"`
}

// TypeMeta describes one entry in the WebAssembly Type section.
type TypeMeta struct {
	ParamCount  int `json:"param_count"`
	ResultCount int `json:"result_count"`
}

// ModuleMeta is serialized into the read-only .wasm.meta section at
// MetaBaseAddr so the WASM architecture parser resolves call targets,
// signatures, indirect tables, globals, and linear memory bounds cleanly.
type ModuleMeta struct {
	MemoryBase  uint64     `json:"memory_base"`
	MemoryPages uint32     `json:"memory_pages"`
	GlobalsBase uint64     `json:"globals_base"`
	GlobalCount int        `json:"global_count"`
	TableBase   uint64     `json:"table_base"`
	TableLen    int        `json:"table_len"`
	Types       []TypeMeta `json:"types,omitempty"`
	Functions   []FuncMeta `json:"functions,omitempty"`
}

// Loader loads WebAssembly binary modules.
type Loader struct{}

var (
	_ core.Loader        = Loader{}
	_ core.ProfileLoader = Loader{}
)

func (Loader) Kind() core.Format        { return core.FormatWASM }
func (Loader) Name() string             { return "WASM" }
func (Loader) Description() string      { return core.FormatDescription(core.FormatWASM) }
func (Loader) Match(prefix []byte) bool { return core.CheckFormat(prefix) == core.FormatWASM }

func (Loader) Check(reader *core.ByteReader) (*core.CheckResult, error) {
	artifact, err := Loader{}.Load(context.Background(), reader)
	if err != nil {
		return nil, err
	}
	return &core.CheckResult{
		Kind:        core.KindNative,
		Format:      core.FormatWASM,
		Target:      artifact.Target,
		ObjectType:  artifact.Image.ObjectType,
		Sections:    len(artifact.Image.Sections),
		Diagnostics: artifact.Diagnostics,
	}, nil
}

func (Loader) Load(ctx context.Context, reader *core.ByteReader) (*core.Artifact, error) {
	return Loader{}.LoadProfile(ctx, reader, core.LoadOptions{})
}

type funcType struct {
	params  []byte
	results []byte
}

type importEntry struct {
	module string
	name   string
	kind   byte
	typeID uint32
}

type codeBody struct {
	offset uint64 // byte offset inside raw module
	size   uint64
	bytes  []byte
}

type dataSegment struct {
	offset uint64
	data   []byte
}

type elemSegment struct {
	offset  uint32
	funcIDs []uint32
}

type cursor struct {
	data []byte
	pos  int
}

func (c *cursor) remaining() int { return len(c.data) - c.pos }

func (c *cursor) readByte() (byte, error) {
	if c.pos >= len(c.data) {
		return 0, fmt.Errorf("unexpected EOF at offset 0x%x", c.pos)
	}
	b := c.data[c.pos]
	c.pos++
	return b, nil
}

func (c *cursor) readBytes(n int) ([]byte, error) {
	if n < 0 || n > c.remaining() {
		return nil, fmt.Errorf("truncated payload: need %d bytes at offset 0x%x, have %d", n, c.pos, c.remaining())
	}
	out := c.data[c.pos : c.pos+n]
	c.pos += n
	return out, nil
}

func (c *cursor) readU32() (uint32, error) {
	var result uint32
	var shift uint
	for i := 0; i < 5; i++ {
		b, err := c.readByte()
		if err != nil {
			return 0, err
		}
		if i == 4 && b >= 0x10 {
			return 0, fmt.Errorf("u32 LEB128 overflow at offset 0x%x", c.pos-1)
		}
		result |= uint32(b&0x7f) << shift
		if b&0x80 == 0 {
			return result, nil
		}
		shift += 7
	}
	return 0, fmt.Errorf("unterminated u32 LEB128 at offset 0x%x", c.pos)
}

func (c *cursor) readI32() (int32, error) {
	var result int64
	var shift uint
	for i := 0; i < 5; i++ {
		b, err := c.readByte()
		if err != nil {
			return 0, err
		}
		result |= int64(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			if shift < 64 && (b&0x40) != 0 {
				result |= -(int64(1) << shift)
			}
			if result < math.MinInt32 || result > math.MaxInt32 {
				return 0, fmt.Errorf("i32 LEB128 overflow at offset 0x%x", c.pos-1)
			}
			return int32(result), nil
		}
	}
	return 0, fmt.Errorf("unterminated i32 LEB128 at offset 0x%x", c.pos)
}

func (c *cursor) readI64() (int64, error) {
	var result int64
	var shift uint
	for i := 0; i < 10; i++ {
		b, err := c.readByte()
		if err != nil {
			return 0, err
		}
		result |= int64(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			if shift < 64 && (b&0x40) != 0 {
				result |= -(int64(1) << shift)
			}
			return result, nil
		}
	}
	return 0, fmt.Errorf("unterminated i64 LEB128 at offset 0x%x", c.pos)
}

func (c *cursor) readName() (string, error) {
	n, err := c.readU32()
	if err != nil {
		return "", err
	}
	raw, err := c.readBytes(int(n))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (c *cursor) readLimits() (uint32, uint32, error) {
	flags, err := c.readByte()
	if err != nil {
		return 0, 0, err
	}
	if flags > 1 {
		return 0, 0, fmt.Errorf("invalid limits flag 0x%02x", flags)
	}
	minVal, err := c.readU32()
	if err != nil {
		return 0, 0, err
	}
	maxVal := uint32(0)
	if flags == 1 {
		maxVal, err = c.readU32()
		if err != nil {
			return 0, 0, err
		}
		if maxVal < minVal {
			return 0, 0, fmt.Errorf("limits max %d < min %d", maxVal, minVal)
		}
	}
	return minVal, maxVal, nil
}

func (c *cursor) evalConstExpr() (uint64, error) {
	var val uint64
	for {
		op, err := c.readByte()
		if err != nil {
			return 0, fmt.Errorf("truncated const expression: %w", err)
		}
		switch op {
		case 0x0b: // end
			return val, nil
		case 0x41: // i32.const
			v, err := c.readI32()
			if err != nil {
				return 0, err
			}
			val = uint64(uint32(v))
		case 0x42: // i64.const
			v, err := c.readI64()
			if err != nil {
				return 0, err
			}
			val = uint64(v)
		case 0x43: // f32.const
			b, err := c.readBytes(4)
			if err != nil {
				return 0, err
			}
			val = uint64(binary.LittleEndian.Uint32(b))
		case 0x44: // f64.const
			b, err := c.readBytes(8)
			if err != nil {
				return 0, err
			}
			val = binary.LittleEndian.Uint64(b)
		case 0x23: // global.get
			idx, err := c.readU32()
			if err != nil {
				return 0, err
			}
			val = uint64(idx)
		case 0xd0: // ref.null
			if _, err := c.readByte(); err != nil {
				return 0, err
			}
			val = 0
		case 0xd2: // ref.func
			idx, err := c.readU32()
			if err != nil {
				return 0, err
			}
			val = uint64(idx)
		default:
			return 0, fmt.Errorf("unsupported opcode 0x%02x in const expression", op)
		}
	}
}

func isValidValType(b byte) bool {
	switch b {
	case 0x7f, 0x7e, 0x7d, 0x7c, 0x7b, 0x70, 0x6f:
		return true
	}
	return false
}

// canonicalSectionOrder returns the WebAssembly spec ordering rank (1..12) of
// non-custom sections; section 12 (DataCount) precedes Code (10) in the spec.
func sectionRank(id byte) int {
	switch id {
	case 1, 2, 3, 4, 5, 6, 7, 8, 9:
		return int(id)
	case 12: // DataCount precedes Code (10)
		return 10
	case 10: // Code
		return 11
	case 11: // Data
		return 12
	default:
		return -1
	}
}

func (Loader) LoadProfile(ctx context.Context, reader *core.ByteReader, _ core.LoadOptions) (*core.Artifact, error) {
	if reader == nil {
		return nil, fmt.Errorf("wasm: nil reader")
	}
	if reader.Size() < 8 {
		return nil, fmt.Errorf("wasm: truncated header (%d bytes, need at least 8)", reader.Size())
	}
	if reader.Size() > maxWasmModuleBytes {
		return nil, fmt.Errorf("wasm: module size %d exceeds %d byte limit", reader.Size(), maxWasmModuleBytes)
	}
	raw, err := reader.Bytes(0, uint64(reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("wasm: read module: %w", err)
	}
	if !bytes.Equal(raw[0:4], []byte{0x00, 'a', 's', 'm'}) {
		return nil, fmt.Errorf("wasm: invalid magic header")
	}
	version := binary.LittleEndian.Uint32(raw[4:8])
	if version != 1 {
		return nil, fmt.Errorf("wasm: unsupported binary version %d (want 1)", version)
	}

	var (
		types         []funcType
		imports       []importEntry
		funcTypeIDs   []uint32
		exports       = make(map[uint32]string)
		hasStart      bool
		startFuncIdx  uint32
		memPages      uint32
		hasMemory     bool
		tableMin      uint32
		globals       []uint64
		elems         []elemSegment
		bodies        []codeBody
		dataSegs      []dataSegment
		hasDataCount  bool
		dataCount     uint32
		diagnostics   []core.Diagnostic
		lastRank      int
		importedFuncs int
		importedGlobs int
	)

	c := &cursor{data: raw, pos: 8}
	for c.remaining() > 0 {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		secID, err := c.readByte()
		if err != nil {
			return nil, fmt.Errorf("wasm: %w", err)
		}
		secSize, err := c.readU32()
		if err != nil {
			return nil, fmt.Errorf("wasm: section %d size: %w", secID, err)
		}
		secPayload, err := c.readBytes(int(secSize))
		if err != nil {
			return nil, fmt.Errorf("wasm: truncated section %d: %w", secID, err)
		}
		if secID == 0 {
			continue // custom section
		}
		rank := sectionRank(secID)
		if rank < 0 {
			return nil, fmt.Errorf("wasm: unknown section id %d", secID)
		}
		if rank <= lastRank {
			return nil, fmt.Errorf("wasm: section %d out of order or duplicated", secID)
		}
		lastRank = rank

		sc := &cursor{data: secPayload}
		switch secID {
		case 1: // Type
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: type section: %w", err)
			}
			for i := uint32(0); i < count; i++ {
				form, err := sc.readByte()
				if err != nil {
					return nil, fmt.Errorf("wasm: type[%d]: %w", i, err)
				}
				if form != 0x60 {
					return nil, fmt.Errorf("wasm: type[%d]: expected functype 0x60, got 0x%02x", i, form)
				}
				pCount, err := sc.readU32()
				if err != nil {
					return nil, fmt.Errorf("wasm: type[%d] params: %w", i, err)
				}
				params, err := sc.readBytes(int(pCount))
				if err != nil {
					return nil, fmt.Errorf("wasm: type[%d] params: %w", i, err)
				}
				for _, pt := range params {
					if !isValidValType(pt) {
						return nil, fmt.Errorf("wasm: type[%d]: invalid param valtype 0x%02x", i, pt)
					}
				}
				rCount, err := sc.readU32()
				if err != nil {
					return nil, fmt.Errorf("wasm: type[%d] results: %w", i, err)
				}
				results, err := sc.readBytes(int(rCount))
				if err != nil {
					return nil, fmt.Errorf("wasm: type[%d] results: %w", i, err)
				}
				for _, rt := range results {
					if !isValidValType(rt) {
						return nil, fmt.Errorf("wasm: type[%d]: invalid result valtype 0x%02x", i, rt)
					}
				}
				types = append(types, funcType{
					params:  append([]byte(nil), params...),
					results: append([]byte(nil), results...),
				})
			}

		case 2: // Import
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: import section: %w", err)
			}
			for i := uint32(0); i < count; i++ {
				mod, err := sc.readName()
				if err != nil {
					return nil, fmt.Errorf("wasm: import[%d] module: %w", i, err)
				}
				field, err := sc.readName()
				if err != nil {
					return nil, fmt.Errorf("wasm: import[%d] field: %w", i, err)
				}
				kind, err := sc.readByte()
				if err != nil {
					return nil, fmt.Errorf("wasm: import[%d] kind: %w", i, err)
				}
				entry := importEntry{module: mod, name: field, kind: kind}
				switch kind {
				case 0x00: // func
					tid, err := sc.readU32()
					if err != nil {
						return nil, fmt.Errorf("wasm: import[%d] func type: %w", i, err)
					}
					if int(tid) >= len(types) {
						return nil, fmt.Errorf("wasm: import[%d] invalid type index %d", i, tid)
					}
					entry.typeID = tid
					importedFuncs++
				case 0x01: // table
					if _, err := sc.readByte(); err != nil {
						return nil, err
					}
					if minT, _, err := sc.readLimits(); err != nil {
						return nil, err
					} else if minT > tableMin {
						tableMin = minT
					}
				case 0x02: // memory
					if minP, _, err := sc.readLimits(); err != nil {
						return nil, err
					} else {
						hasMemory = true
						memPages = minP
					}
				case 0x03: // global
					if _, err := sc.readByte(); err != nil {
						return nil, err
					}
					if _, err := sc.readByte(); err != nil {
						return nil, err
					}
					globals = append(globals, 0)
					importedGlobs++
				default:
					return nil, fmt.Errorf("wasm: import[%d] unknown kind 0x%02x", i, kind)
				}
				imports = append(imports, entry)
			}

		case 3: // Function
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: function section: %w", err)
			}
			for i := uint32(0); i < count; i++ {
				tid, err := sc.readU32()
				if err != nil {
					return nil, fmt.Errorf("wasm: function[%d]: %w", i, err)
				}
				if int(tid) >= len(types) {
					return nil, fmt.Errorf("wasm: function[%d] references unknown type index %d", i, tid)
				}
				funcTypeIDs = append(funcTypeIDs, tid)
			}

		case 4: // Table
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: table section: %w", err)
			}
			for i := uint32(0); i < count; i++ {
				if _, err := sc.readByte(); err != nil {
					return nil, err
				}
				minT, _, err := sc.readLimits()
				if err != nil {
					return nil, fmt.Errorf("wasm: table[%d]: %w", i, err)
				}
				if i == 0 && minT > tableMin {
					tableMin = minT
				}
			}

		case 5: // Memory
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: memory section: %w", err)
			}
			for i := uint32(0); i < count; i++ {
				minP, _, err := sc.readLimits()
				if err != nil {
					return nil, fmt.Errorf("wasm: memory[%d]: %w", i, err)
				}
				if i == 0 {
					hasMemory = true
					memPages = minP
				}
			}

		case 6: // Global
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: global section: %w", err)
			}
			for i := uint32(0); i < count; i++ {
				vt, err := sc.readByte()
				if err != nil || !isValidValType(vt) {
					return nil, fmt.Errorf("wasm: global[%d]: invalid valtype", i)
				}
				mut, err := sc.readByte()
				if err != nil || mut > 1 {
					return nil, fmt.Errorf("wasm: global[%d]: invalid mutability", i)
				}
				val, err := sc.evalConstExpr()
				if err != nil {
					return nil, fmt.Errorf("wasm: global[%d] init: %w", i, err)
				}
				globals = append(globals, val)
			}

		case 7: // Export
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: export section: %w", err)
			}
			for i := uint32(0); i < count; i++ {
				name, err := sc.readName()
				if err != nil {
					return nil, fmt.Errorf("wasm: export[%d] name: %w", i, err)
				}
				kind, err := sc.readByte()
				if err != nil {
					return nil, fmt.Errorf("wasm: export[%d] kind: %w", i, err)
				}
				idx, err := sc.readU32()
				if err != nil {
					return nil, fmt.Errorf("wasm: export[%d] index: %w", i, err)
				}
				if kind == 0x00 { // exported function
					if _, exists := exports[idx]; !exists {
						exports[idx] = name
					}
				}
			}

		case 8: // Start
			idx, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: start section: %w", err)
			}
			hasStart = true
			startFuncIdx = idx

		case 9: // Element
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: element section: %w", err)
			}
			for i := uint32(0); i < count; i++ {
				flags, err := sc.readU32()
				if err != nil {
					return nil, fmt.Errorf("wasm: elem[%d]: %w", i, err)
				}
				if flags == 0 {
					offVal, err := sc.evalConstExpr()
					if err != nil {
						return nil, fmt.Errorf("wasm: elem[%d] offset: %w", i, err)
					}
					nFuncs, err := sc.readU32()
					if err != nil {
						return nil, fmt.Errorf("wasm: elem[%d] count: %w", i, err)
					}
					fids := make([]uint32, nFuncs)
					for j := uint32(0); j < nFuncs; j++ {
						fid, err := sc.readU32()
						if err != nil {
							return nil, fmt.Errorf("wasm: elem[%d][%d]: %w", i, j, err)
						}
						fids[j] = fid
					}
					elems = append(elems, elemSegment{offset: uint32(offVal), funcIDs: fids})
				} else {
					diagnostics = append(diagnostics, core.Diagnostic{
						Code:    "wasm-elem-segment-skipped",
						Message: fmt.Sprintf("skipped non-MVP element segment flags=%d", flags),
					})
					break
				}
			}

		case 10: // Code
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: code section: %w", err)
			}
			if int(count) != len(funcTypeIDs) {
				return nil, fmt.Errorf("wasm: code section count (%d) does not match function section count (%d)", count, len(funcTypeIDs))
			}
			for i := uint32(0); i < count; i++ {
				bodySize, err := sc.readU32()
				if err != nil {
					return nil, fmt.Errorf("wasm: code[%d] size: %w", i, err)
				}
				bodyBytes, err := sc.readBytes(int(bodySize))
				if err != nil {
					return nil, fmt.Errorf("wasm: code[%d] truncated body: %w", i, err)
				}
				if len(bodyBytes) == 0 || bodyBytes[len(bodyBytes)-1] != 0x0b {
					return nil, fmt.Errorf("wasm: code[%d] missing terminating end opcode (0x0b)", i)
				}
				bodies = append(bodies, codeBody{
					size:  uint64(bodySize),
					bytes: append([]byte(nil), bodyBytes...),
				})
			}

		case 11: // Data
			count, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: data section: %w", err)
			}
			if hasDataCount && count != dataCount {
				return nil, fmt.Errorf("wasm: data section count (%d) disagrees with datacount section (%d)", count, dataCount)
			}
			for i := uint32(0); i < count; i++ {
				mode, err := sc.readU32()
				if err != nil {
					return nil, fmt.Errorf("wasm: data[%d]: %w", i, err)
				}
				switch mode {
				case 0: // active, memory 0
					offVal, err := sc.evalConstExpr()
					if err != nil {
						return nil, fmt.Errorf("wasm: data[%d] offset: %w", i, err)
					}
					nBytes, err := sc.readU32()
					if err != nil {
						return nil, fmt.Errorf("wasm: data[%d] len: %w", i, err)
					}
					payload, err := sc.readBytes(int(nBytes))
					if err != nil {
						return nil, fmt.Errorf("wasm: data[%d] payload: %w", i, err)
					}
					dataSegs = append(dataSegs, dataSegment{offset: offVal, data: append([]byte(nil), payload...)})
				case 1: // passive
					nBytes, err := sc.readU32()
					if err != nil {
						return nil, err
					}
					if _, err := sc.readBytes(int(nBytes)); err != nil {
						return nil, err
					}
				default:
					return nil, fmt.Errorf("wasm: data[%d] unsupported segment mode %d", i, mode)
				}
			}

		case 12: // DataCount
			dc, err := sc.readU32()
			if err != nil {
				return nil, fmt.Errorf("wasm: datacount section: %w", err)
			}
			hasDataCount = true
			dataCount = dc
		}
		if sc.remaining() != 0 {
			return nil, fmt.Errorf("wasm: section %d has %d trailing unread bytes", secID, sc.remaining())
		}
	}

	if len(funcTypeIDs) != len(bodies) {
		return nil, fmt.Errorf("wasm: function section (%d) and code section (%d) mismatch", len(funcTypeIDs), len(bodies))
	}

	// Build a flat synthetic image containing:
	//   1. .code         @ CodeBaseAddr (all defined function bodies, 8-byte aligned)
	//   2. .memory       @ MemoryBaseAddr (linear memory initialized with Data segments)
	//   3. .wasm.globals @ GlobalsBaseAddr (8 bytes per global, initialized)
	//   4. .wasm.table   @ TableBaseAddr (8 bytes per funcref table slot, with relocations)
	//   5. .wasm.meta    @ MetaBaseAddr (length-prefixed JSON ModuleMeta for the arch parser)
	var flat bytes.Buffer
	var sections []core.Section
	var execRegions []core.Region
	var symbols []sym.Symbol
	var relocs []core.Relocation
	var funcStarts []uint64
	var funcMetas []FuncMeta

	// Imported functions occupy indices [0, importedFuncs).
	impIdx := uint32(0)
	for _, imp := range imports {
		if imp.kind != 0x00 {
			continue
		}
		ft := types[imp.typeID]
		fullName := imp.name
		if imp.module != "" {
			fullName = imp.module + "_" + imp.name
		}
		symbols = append(symbols, sym.Symbol{
			Name:     fullName,
			Library:  imp.module,
			Kind:     sym.SymbolFunction,
			Imported: true,
		})
		funcMetas = append(funcMetas, FuncMeta{
			Index:       impIdx,
			Name:        fullName,
			ParamCount:  len(ft.params),
			ResultCount: len(ft.results),
			Imported:    true,
		})
		impIdx++
	}

	// 1. Pack .code section
	codeStartOff := uint64(flat.Len())
	funcAddrByIdx := make(map[uint32]uint64, len(bodies))
	funcNameByIdx := make(map[uint32]string, len(bodies))
	for i, body := range bodies {
		// Align each body on 8 bytes for clean boundaries.
		for flat.Len()%8 != 0 {
			flat.WriteByte(0)
		}
		relOff := uint64(flat.Len()) - codeStartOff
		addr := CodeBaseAddr + relOff
		flat.Write(body.bytes)

		fIdx := uint32(importedFuncs + i)
		name := exports[fIdx]
		if name == "" {
			name = fmt.Sprintf("wasm_func_%d", fIdx)
		}
		ft := types[funcTypeIDs[i]]
		funcAddrByIdx[fIdx] = addr
		funcNameByIdx[fIdx] = name
		funcStarts = append(funcStarts, addr)
		symbols = append(symbols, sym.Symbol{
			Name:    name,
			Address: addr,
			Size:    body.size,
			Kind:    sym.SymbolFunction,
		})
		funcMetas = append(funcMetas, FuncMeta{
			Index:       fIdx,
			Name:        name,
			Address:     addr,
			Size:        body.size,
			ParamCount:  len(ft.params),
			ResultCount: len(ft.results),
		})
	}
	codeSize := uint64(flat.Len()) - codeStartOff
	if codeSize > 0 {
		sections = append(sections, core.Section{
			Name:           ".code",
			FileOffset:     codeStartOff,
			FileSize:       codeSize,
			VirtualAddress: CodeBaseAddr,
			MemorySize:     codeSize,
			Flags:          0x5,
			Alloc:          true,
		})
		execRegions = append(execRegions, core.Region{
			Address: CodeBaseAddr,
			Offset:  codeStartOff,
			Size:    codeSize,
		})
	}

	// 2. Pack .memory section (linear memory: file-backed up to active data
	//    extent, zero-filled BSS for the remainder up to linear memory size).
	if hasMemory || len(dataSegs) > 0 {
		memSize := uint64(4096)
		if memPages > 0 {
			want := uint64(memPages) * 65536
			if want > maxLinearMemoryInit {
				want = maxLinearMemoryInit
			}
			if want > memSize {
				memSize = want
			}
		}
		var fileBacked uint64
		for _, ds := range dataSegs {
			end := ds.offset + uint64(len(ds.data))
			if end > maxLinearMemoryInit {
				return nil, fmt.Errorf("wasm: active data segment 0x%x..0x%x exceeds %d-byte linear memory cap", ds.offset, end, maxLinearMemoryInit)
			}
			if end > fileBacked {
				fileBacked = end
			}
			if end > memSize {
				memSize = (end + 0xfff) &^ 0xfff
			}
		}
		memOff := uint64(flat.Len())
		if fileBacked > 0 {
			memBuf := make([]byte, fileBacked)
			for _, ds := range dataSegs {
				copy(memBuf[ds.offset:], ds.data)
			}
			flat.Write(memBuf)
		}
		sections = append(sections, core.Section{
			Name:           ".memory",
			FileOffset:     memOff,
			FileSize:       fileBacked,
			VirtualAddress: MemoryBaseAddr,
			MemorySize:     memSize,
			Flags:          0x6, // RW
			Writable:       true,
			Alloc:          true,
		})
	}

	// 3. Pack .wasm.globals section
	if len(globals) > 0 {
		gOff := uint64(flat.Len())
		var gSlot [8]byte
		for _, gv := range globals {
			binary.LittleEndian.PutUint64(gSlot[:], gv)
			flat.Write(gSlot[:])
		}
		gSize := uint64(len(globals) * 8)
		sections = append(sections, core.Section{
			Name:           ".wasm.globals",
			FileOffset:     gOff,
			FileSize:       gSize,
			VirtualAddress: GlobalsBaseAddr,
			MemorySize:     gSize,
			Flags:          0x6,
			Writable:       true,
			Alloc:          true,
		})
	}

	// 4. Pack .wasm.table section (indirect call function pointer table)
	tableLen := int(tableMin)
	for _, el := range elems {
		end := int(el.offset) + len(el.funcIDs)
		if end > tableLen {
			tableLen = end
		}
	}
	if tableLen > 0 {
		tableEntries := make([]uint64, tableLen)
		tableNames := make([]string, tableLen)
		for _, el := range elems {
			for i, fid := range el.funcIDs {
				slot := int(el.offset) + i
				if slot < tableLen {
					if addr, ok := funcAddrByIdx[fid]; ok {
						tableEntries[slot] = addr
						tableNames[slot] = funcNameByIdx[fid]
					}
				}
			}
		}
		tOff := uint64(flat.Len())
		var tSlot [8]byte
		for slot, addr := range tableEntries {
			binary.LittleEndian.PutUint64(tSlot[:], addr)
			flat.Write(tSlot[:])
			if addr != 0 {
				relocs = append(relocs, core.Relocation{
					Address: TableBaseAddr + uint64(slot*8),
					Value:   addr,
					Type:    "R_WASM_RELATIVE",
					Symbol:  tableNames[slot],
				})
			}
		}
		tSize := uint64(tableLen * 8)
		sections = append(sections, core.Section{
			Name:           ".wasm.table",
			FileOffset:     tOff,
			FileSize:       tSize,
			VirtualAddress: TableBaseAddr,
			MemorySize:     tSize,
			Flags:          0x4, // RO
			Alloc:          true,
		})
	}

	// 5. Pack .wasm.meta section (u32 length + JSON ModuleMeta)
	typeMetas := make([]TypeMeta, len(types))
	for i, t := range types {
		typeMetas[i] = TypeMeta{ParamCount: len(t.params), ResultCount: len(t.results)}
	}
	meta := ModuleMeta{
		MemoryBase:  MemoryBaseAddr,
		MemoryPages: memPages,
		GlobalsBase: GlobalsBaseAddr,
		GlobalCount: len(globals),
		TableBase:   TableBaseAddr,
		TableLen:    tableLen,
		Types:       typeMetas,
		Functions:   funcMetas,
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return nil, fmt.Errorf("wasm: encode module meta: %w", err)
	}
	metaOff := uint64(flat.Len())
	var lenHdr [4]byte
	binary.LittleEndian.PutUint32(lenHdr[:], uint32(len(metaJSON)))
	flat.Write(lenHdr[:])
	flat.Write(metaJSON)
	metaSize := uint64(4 + len(metaJSON))
	sections = append(sections, core.Section{
		Name:           ".wasm.meta",
		FileOffset:     metaOff,
		FileSize:       metaSize,
		VirtualAddress: MetaBaseAddr,
		MemorySize:     metaSize,
		Flags:          0x4,
		Alloc:          true,
	})

	_ = importedGlobs
	flatBytes := flat.Bytes()
	// Ensure Origin.Size check passes cleanly: pad flatBytes? No, Origin.Size is
	// set by Catalog.OpenAs to the input file size, wait! If .memory is 64 KiB
	// and the input .wasm file is 200 bytes, ValidateImage checks
	// section.FileOffset + section.FileSize <= artifact.Origin.Size!!
	// IMPORTANT: keep FileSize <= reader.Size() by making .memory zero-fill BSS
	// when no data segments exist, and only backing up to maxDataEnd + 64B (or
	// keeping MemorySize = full linear memory and FileSize = exact data extent)!
	memReader, err := core.NewByteReader(reader.Name(), bytes.NewReader(flatBytes), int64(len(flatBytes)))
	if err != nil {
		return nil, err
	}

	var entryPtr *uint64
	if hasStart {
		if addr, ok := funcAddrByIdx[startFuncIdx]; ok {
			e := addr
			entryPtr = &e
		}
	} else if len(funcStarts) > 0 {
		// Prefer exported "main" or "_start" if present, else first function.
		e := funcStarts[0]
		for fIdx, name := range exports {
			if name == "main" || name == "_start" {
				if addr, ok := funcAddrByIdx[fIdx]; ok {
					e = addr
					break
				}
			}
		}
		entryPtr = &e
	}

	target := core.Target{
		OS:           core.OSUnknown,
		Architecture: core.ArchWASM,
		Bits:         64,
		ByteOrder:    core.LittleEndian,
		ABI:          "wasm32",
		Machine:      "wasm",
	}
	image := &core.Image{
		ObjectType:  "WASM_MODULE",
		Base:        CodeBaseAddr,
		Entry:       entryPtr,
		Sections:    sections,
		Symbols:     symbols,
		Relocations: relocs,
	}
	artifact, err := core.NewArtifact(ctx, memReader, core.FormatWASM, target, image, diagnostics)
	if err != nil {
		return nil, err
	}
	artifact.Hints = &core.BoundaryHints{
		ExecSections:   execRegions,
		FunctionStarts: funcStarts,
	}
	return artifact, nil
}
