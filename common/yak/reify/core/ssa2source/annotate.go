package ssa2source

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// AnnotateAddresses adds string and symbol comments to address constants. It
// is part of the SSA rendering stage, not the command entry point.
func AnnotateAddresses(program *ssa.Program, stringAt func(uint64) (string, bool), symbolAt func(uint64) (string, bool)) {
	if program == nil {
		return
	}
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		annotateFunctionAddresses(function, stringAt, symbolAt)
		return true
	})
}

func annotateFunctionAddresses(function *ssa.Function, stringAt func(uint64) (string, bool), symbolAt func(uint64) (string, bool)) {
	annotateFunctionWithArtifact(function, nil, stringAt, symbolAt)
}

func annotateFunctionWithArtifact(function *ssa.Function, artifact *core.Artifact, stringAt func(uint64) (string, bool), symbolAt func(uint64) (string, bool)) {
	if function == nil || function.IsExtern() {
		return
	}
	// One walk per function feeds every block. Asking the fact store per block
	// copied the whole function bucket once per block, which is quadratic for
	// large functions.
	var storesByBlock map[int64][]*ssadb.IrMemOp
	if artifact != nil {
		if prog := function.GetProgram(); prog != nil {
			storesByBlock = make(map[int64][]*ssadb.IrMemOp)
			prog.MemFacts().ForEachOpByFunc(function.GetId(), func(op *ssadb.IrMemOp) bool {
				if op == nil || op.OpKind != int64(ssadb.MemOpStore) || ssadb.MemOpFlags(op.Flags)&ssadb.MemOpFlagRawAddress != 0 {
					return true
				}
				storesByBlock[op.BlockID] = append(storesByBlock[op.BlockID], op)
				return true
			})
		}
	}
	for _, blockID := range function.Blocks {
		block, ok := function.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		if artifact != nil {
			annotateBlockSemanticPatterns(function, block, artifact, storesByBlock[block.GetId()])
		}
		for _, instructionID := range block.Insts {
			annotateInstructionAddresses(function, instructionID, stringAt, symbolAt, artifact)
		}
		for _, instructionID := range block.Phis {
			annotateInstructionAddresses(function, instructionID, stringAt, symbolAt, artifact)
		}
	}
}

func annotateInstructionAddresses(function *ssa.Function, instructionID int64, stringAt func(uint64) (string, bool), symbolAt func(uint64) (string, bool), artifact *core.Artifact) {
	instruction, ok := function.GetInstructionById(instructionID)
	if !ok || instruction == nil {
		return
	}
	node, ok := ssa.ToNode(instruction)
	if !ok || node == nil {
		return
	}
	for _, value := range node.GetValues() {
		constant, ok := ssa.ToConstInst(value)
		if !ok || constant == nil || constant.GetVerboseName() != "" {
			continue
		}
		address, ok := addressConstant(constant)
		if !ok {
			continue
		}
		if text, ok := stringAt(address); ok {
			constant.SetVerboseName(fmt.Sprintf("/* %q */", sanitizeComment(text)))
			continue
		}
		if decoded, ok := decodeLanguageStringDescriptor(artifact, address); ok {
			if name, hasSym := symbolAt(address); hasSym && name != "" {
				constant.SetVerboseName(fmt.Sprintf("/* %s: %q */", sanitizeComment(name), sanitizeComment(decoded)))
			} else {
				constant.SetVerboseName(fmt.Sprintf("/* %q */", sanitizeComment(decoded)))
			}
			continue
		}
		if name, ok := symbolAt(address); ok && name != "" {
			constant.SetVerboseName("/* " + sanitizeComment(name) + " */")
		}
	}
}

// AnnotateFunctions attaches string and symbol comments to only the provided functions.
func AnnotateFunctions(functions []*ssa.Function, artifact *core.Artifact) {
	if len(functions) == 0 || artifact == nil {
		return
	}
	stringAt, symbolAt := artifactLookupFuncs(artifact)
	for _, fn := range functions {
		annotateFunctionWithArtifact(fn, artifact, stringAt, symbolAt)
	}
}

// AnnotateArtifact attaches string and symbol comments using an Artifact.
func AnnotateArtifact(program *ssa.Program, artifact *core.Artifact) {
	_ = AnnotateArtifactContext(context.Background(), program, artifact)
}

// AnnotateArtifactContext attaches string and symbol comments using an
// Artifact and aborts between functions when ctx is canceled.
func AnnotateArtifactContext(ctx context.Context, program *ssa.Program, artifact *core.Artifact) error {
	if program == nil || artifact == nil {
		return nil
	}
	stringAt, symbolAt := artifactLookupFuncs(artifact)
	var stopErr error
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				stopErr = err
				return false
			}
		}
		annotateFunctionWithArtifact(function, artifact, stringAt, symbolAt)
		return true
	})
	return stopErr
}

func artifactLookupFuncs(artifact *core.Artifact) (func(uint64) (string, bool), func(uint64) (string, bool)) {
	stringAt := func(address uint64) (string, bool) { return artifact.StringAt(address, 128) }
	symbolAt := func(address uint64) (string, bool) {
		if artifact.Image == nil {
			return "", false
		}
		symbol, ok := artifact.Image.SymbolAt(address)
		if !ok {
			return "", false
		}
		return symbol.Name, symbol.Name != ""
	}
	return stringAt, symbolAt
}

func decodeLanguageStringDescriptor(artifact *core.Artifact, address uint64) (string, bool) {
	if artifact == nil || artifact.Image == nil || artifact.Language == nil || artifact.Language.Strings == nil {
		return "", false
	}
	model := artifact.Language.Strings
	if model.Layout != core.StringLayoutPointerLength && model.Layout != core.StringLayoutCFStringOrNul {
		return "", false
	}
	sec, ok := artifact.Image.SectionAt(address)
	if !ok || (sec.Writable && !strings.HasSuffix(sec.Name, "__cfstring")) {
		return "", false
	}
	// Only probe symbol-backed descriptors in read-only data so arbitrary pointers
	// are not speculatively interpreted as {ptr, len} headers. Constant CFString
	// descriptors are identified by their compiler-owned section instead.
	isCFString := model.Layout == core.StringLayoutCFStringOrNul && strings.HasSuffix(sec.Name, "__cfstring")
	if !isCFString {
		s, ok := artifact.Image.SymbolAt(address)
		if !ok || s.Kind != sym.SymbolObject {
			return "", false
		}
	}
	text, err := model.Decode(artifact, address)
	if err != nil || len(text) == 0 || len(text) > 128 || !isPrintableStringText(text) {
		return "", false
	}
	return text, true
}

func annotateBlockSemanticPatterns(function *ssa.Function, block *ssa.BasicBlock, artifact *core.Artifact, memStores []*ssadb.IrMemOp) {
	type storeRecord struct {
		inst   *ssa.BinOp
		baseID int64
		offset int64
		addr   *ssa.ConstInst
		addrV  uint64
		intVal int64
		hasInt bool
	}
	var stores []storeRecord

	for _, instructionID := range block.Insts {
		inst, ok := function.GetInstructionById(instructionID)
		if !ok || inst == nil {
			continue
		}
		switch typed := inst.(type) {
		case *ssa.Call:
			annotateCallStringPairs(typed, artifact)
		case *ssa.BinOp:
			switch typed.Op {
			case ssa.OpEq, ssa.OpNotEq:
				annotatePackedASCIIComparison(typed, artifact)
			}
		}
	}

	prog := function.GetProgram()
	if prog != nil {
		for _, op := range memStores {
			if op == nil || op.BlockID != block.GetId() {
				continue
			}
			baseID, off := decomposeAddressValue(prog, op.TargetID)
			rec := storeRecord{baseID: baseID, offset: off}
			val, _ := valueByID(prog, op.AuxValueID)
			if c, ok := ssa.ToConstInst(val); ok && c != nil {
				if addr, ok := addressConstant(c); ok {
					rec.addr = c
					rec.addrV = addr
					if addr <= 128 {
						rec.intVal = int64(addr)
						rec.hasInt = true
					}
				} else if n, ok := signedIntegerConstantValue(c); ok {
					rec.intVal = n
					rec.hasInt = true
				}
			} else if val != nil {
				if n, ok := signedIntegerConstantValue(val); ok {
					rec.intVal = n
					rec.hasInt = true
				}
			}
			stores = append(stores, rec)
		}
	}

	ptrBytes := int64(8)
	if artifact.Target.Bits == 32 {
		ptrBytes = 4
	}
	for i := range stores {
		sAddr := stores[i]
		if sAddr.addr == nil || sAddr.addr.GetVerboseName() != "" || sAddr.baseID == 0 {
			continue
		}
		for j := i - 4; j <= i+4; j++ {
			if j < 0 || j >= len(stores) || j == i {
				continue
			}
			sLen := stores[j]
			if !sLen.hasInt || sLen.intVal < 1 || sLen.intVal > 128 || sLen.baseID != sAddr.baseID {
				continue
			}
			if sLen.offset-sAddr.offset != ptrBytes {
				continue
			}
			if text, ok := readExactStringAt(artifact, sAddr.addrV, uint64(sLen.intVal)); ok {
				sAddr.addr.SetVerboseName(fmt.Sprintf("/* %q */", sanitizeComment(text)))
				break
			}
		}
	}
}

func annotateCallStringPairs(call *ssa.Call, artifact *core.Artifact) {
	if call == nil || len(call.Args) < 2 {
		return
	}
	for i := 0; i+1 < len(call.Args); i++ {
		ptrConst, addr, ok := unwrapAddressConstInst(call, call.Args[i])
		if !ok || ptrConst.GetVerboseName() != "" {
			continue
		}
		length, ok := unwrapSmallIntConst(call, call.Args[i+1])
		if !ok || length < 1 || length > 128 {
			continue
		}
		if text, ok := readExactStringAt(artifact, addr, uint64(length)); ok {
			ptrConst.SetVerboseName(fmt.Sprintf("/* %q */", sanitizeComment(text)))
		}
	}
}

func annotatePackedASCIIComparison(cmp *ssa.BinOp, artifact *core.Artifact) {
	if cmp == nil || artifact == nil {
		return
	}
	trySide := func(constID, otherID int64) {
		val, ok := cmp.GetValueById(constID)
		if !ok || val == nil {
			return
		}
		c, ok := ssa.ToConstInst(val)
		if !ok || c == nil || c.GetVerboseName() != "" {
			return
		}
		rawVal, ok := constUint64(c)
		if !ok || rawVal < 0x2020 {
			return
		}
		bits := typeBits(c.GetType())
		if other, ok := cmp.GetValueById(otherID); ok && other != nil {
			if ob := typeBits(other.GetType()); ob == 16 || ob == 32 || ob == 64 {
				bits = ob
			}
		}
		if bits != 16 && bits != 32 && bits != 64 {
			return
		}
		nBytes := bits / 8
		if nBytes < 2 || nBytes > 8 {
			return
		}
		if nBytes < 8 && rawVal >= (uint64(1)<<bits) {
			return
		}
		if artifact.Image != nil {
			if _, inSec := artifact.Image.SectionAt(rawVal); inSec {
				return
			}
		}
		var buf [8]byte
		bigEndian := artifact.Target.ByteOrder == core.BigEndian
		for i := 0; i < nBytes; i++ {
			shift := uint(i * 8)
			if bigEndian {
				shift = uint((nBytes - 1 - i) * 8)
			}
			buf[i] = byte(rawVal >> shift)
		}
		hasLetter := false
		for i := 0; i < nBytes; i++ {
			b := buf[i]
			if b < 0x20 || b > 0x7e {
				return
			}
			if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
				hasLetter = true
			}
		}
		if !hasLetter {
			return
		}
		c.SetVerboseName(fmt.Sprintf("/* %q */", sanitizeComment(string(buf[:nBytes]))))
	}
	trySide(cmp.X, cmp.Y)
	trySide(cmp.Y, cmp.X)
}

func readExactStringAt(artifact *core.Artifact, address, length uint64) (string, bool) {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil || length == 0 || length > 128 {
		return "", false
	}
	section, ok := artifact.Image.SectionAt(address)
	if !ok || section.VirtualAddress == 0 || section.Writable {
		return "", false
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize || length > section.FileSize-delta {
		return "", false
	}
	data, err := artifact.Reader.Bytes(section.FileOffset+delta, length)
	if err != nil || uint64(len(data)) != length {
		return "", false
	}
	text := string(data)
	if !isPrintableStringText(text) {
		return "", false
	}
	return text, true
}

func isPrintableStringText(text string) bool {
	if text == "" || !utf8.ValidString(text) {
		return false
	}
	for _, r := range text {
		if !unicode.IsPrint(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

func unwrapAddressConstInst(ref ssa.Instruction, id int64) (*ssa.ConstInst, uint64, bool) {
	val, ok := ref.GetValueById(id)
	for depth := 0; depth < 6 && ok && val != nil; depth++ {
		if cast, isCast := ssa.ToTypeCast(val); isCast && cast != nil {
			val, ok = ref.GetValueById(cast.Value)
			continue
		}
		if c, isConst := ssa.ToConstInst(val); isConst && c != nil {
			addr, okAddr := addressConstant(c)
			return c, addr, okAddr
		}
		break
	}
	return nil, 0, false
}

func unwrapSmallIntConst(ref ssa.Instruction, id int64) (int64, bool) {
	val, ok := ref.GetValueById(id)
	for depth := 0; depth < 6 && ok && val != nil; depth++ {
		if cast, isCast := ssa.ToTypeCast(val); isCast && cast != nil {
			val, ok = ref.GetValueById(cast.Value)
			continue
		}
		if c, isConst := ssa.ToConstInst(val); isConst && c != nil {
			return signedIntegerConstant(ref, c.GetId())
		}
		break
	}
	return 0, false
}

func constUint64(constant *ssa.ConstInst) (uint64, bool) {
	switch value := constant.GetRawValue().(type) {
	case uint64:
		return value, true
	case int64:
		return uint64(value), true
	case uint32:
		return uint64(value), true
	case int:
		return uint64(value), true
	default:
		return 0, false
	}
}

func valueByID(prog *ssa.Program, id int64) (ssa.Value, bool) {
	if prog == nil || prog.Cache == nil {
		return nil, false
	}
	return ssa.GetEx[ssa.Value](prog.Cache, ssa.ToValue, id)
}

func decomposeAddressValue(prog *ssa.Program, id int64) (int64, int64) {
	offset := int64(0)
	cur := id
	for depth := 0; depth < 6; depth++ {
		val, ok := valueByID(prog, cur)
		if !ok || val == nil {
			return cur, offset
		}
		if cast, isCast := ssa.ToTypeCast(val); isCast && cast != nil {
			cur = cast.Value
			continue
		}
		if bin, isBin := val.(*ssa.BinOp); isBin && bin != nil && (bin.Op == ssa.OpAdd || bin.Op == ssa.OpSub) {
			yVal, _ := valueByID(prog, bin.Y)
			if delta, okConst := signedIntegerConstantValue(yVal); okConst {
				if bin.Op == ssa.OpSub {
					delta = -delta
				}
				offset += delta
				cur = bin.X
				continue
			}
		}
		return rootValueIDValue(prog, cur), offset
	}
	return rootValueIDValue(prog, cur), offset
}

func rootValueIDValue(prog *ssa.Program, id int64) int64 {
	for depth := 0; depth < 6; depth++ {
		val, ok := valueByID(prog, id)
		if !ok || val == nil {
			return id
		}
		if cast, isCast := ssa.ToTypeCast(val); isCast && cast != nil {
			id = cast.Value
			continue
		}
		if bin, isBin := val.(*ssa.BinOp); isBin && bin != nil && (bin.Op == ssa.OpAdd || bin.Op == ssa.OpSub) {
			id = bin.X
			continue
		}
		return id
	}
	return id
}

func signedIntegerConstantValue(v ssa.Value) (int64, bool) {
	c, ok := ssa.ToConstInst(v)
	if !ok || c == nil {
		return 0, false
	}
	switch value := c.GetRawValue().(type) {
	case int64:
		return value, true
	case uint64:
		return int64(value), true
	case int:
		return int64(value), true
	case uint32:
		return int64(value), true
	default:
		return 0, false
	}
}

func decomposeAddressExpr(ref ssa.Instruction, id int64) (int64, int64) {
	offset := int64(0)
	cur := id
	for depth := 0; depth < 6; depth++ {
		val, ok := ref.GetValueById(cur)
		if !ok || val == nil {
			return cur, offset
		}
		if cast, isCast := ssa.ToTypeCast(val); isCast && cast != nil {
			cur = cast.Value
			continue
		}
		if bin, isBin := val.(*ssa.BinOp); isBin && bin != nil && (bin.Op == ssa.OpAdd || bin.Op == ssa.OpSub) {
			if delta, okConst := signedIntegerConstant(bin, bin.Y); okConst {
				if bin.Op == ssa.OpSub {
					delta = -delta
				}
				offset += delta
				cur = bin.X
				continue
			}
		}
		return rootValueID(ref, cur), offset
	}
	return rootValueID(ref, cur), offset
}

func addressConstant(constant *ssa.ConstInst) (uint64, bool) {
	switch value := constant.GetRawValue().(type) {
	case int64:
		if value < 0 {
			return 0, false
		}
		return uint64(value), true
	case uint64:
		return value, true
	case int:
		if value < 0 {
			return 0, false
		}
		return uint64(value), true
	case uint32:
		return uint64(value), true
	default:
		return 0, false
	}
}
