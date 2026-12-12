package structrecover

import (
	"sort"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// StackVar is one recovered frame slot. An aggregate has fields; a scalar has
// only Offset and Size and is rendered as an ordinary local variable.
type StackVar struct {
	FuncID    int64   `json:"func_id"`
	Offset    int64   `json:"offset"`
	Size      int64   `json:"size"`
	Aggregate bool    `json:"aggregate,omitempty"`
	Fields    []Field `json:"fields,omitempty"`
	// Object is the recovered aggregate a pointer-sized slot points at.
	Object int64  `json:"object,omitempty"`
	Flavor string `json:"flavor,omitempty"`
}

type stackKey struct {
	funcID int64
	base   int64
}

// escapeCall records a frame address passed to a callee. The callee layout
// then tells how many bytes that stack region holds.
type escapeCall struct {
	funcID  int64
	offset  int64
	paramID int64
	count   int64
	base    int64
}

func (r *recovery) collectFrameAccess(op *ssadb.IrMemOp, kind ssadb.MemOpKind, addr address) {
	if len(r.frames) == 0 || !r.frames[addr.base] {
		return
	}
	width := r.accessWidth(op, kind)
	if width <= 0 || width > 16 {
		return
	}
	key := stackKey{funcID: op.FuncID, base: addr.base}
	evidence := r.frameEvidence(key)
	field := evidence.field(addr.offset)
	field.hits++
	field.size = mergeSize(field.size, width)
	if field.minSize == 0 || width < field.minSize {
		field.minSize = width
	}
	if kind == ssadb.MemOpStore {
		field.write = true
		if op.AuxValueID > 0 {
			field.value = op.AuxValueID
		}
	} else {
		field.read = true
	}
	evidence.hits++
	r.baseOf[op.TargetID] = addr.base
}

func (r *recovery) frameEvidence(key stackKey) *objectEvidence {
	evidence := r.stack[key]
	if evidence == nil {
		evidence = &objectEvidence{
			object: key.base,
			fields: make(map[int64]*fieldEvidence),
			arrays: make(map[int64]*arrayEvidence),
		}
		r.stack[key] = evidence
	}
	return evidence
}

// collectEscapes finds frame addresses passed to calls. A callee that reads
// fields through the parameter proves the caller's stack region is an object.
func (r *recovery) collectEscapes() {
	r.program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range block.Insts {
				instruction, ok := fn.GetInstructionById(instID)
				if !ok || instruction == nil {
					continue
				}
				call, ok := ssa.ToCall(instruction)
				if !ok || call == nil || len(call.Args) == 0 {
					continue
				}
				callee, ok := fn.GetValueById(call.Method)
				if !ok || callee == nil {
					continue
				}
				target, ok := callee.(*ssa.Function)
				if !ok || target == nil {
					continue
				}
				for index, argID := range call.Args {
					addr, ok := r.resolveID(argID, 0)
					if !ok || addr.offset >= 0 || !r.frames[addr.base] {
						continue
					}
					escape := escapeCall{funcID: fn.GetId(), offset: addr.offset, base: addr.base}
					if index < len(target.Params) {
						escape.paramID = target.Params[index]
					}
					if index+1 < len(call.Args) {
						if count, ok := r.constValue(call.Args[index+1], 0); ok && count > 0 && count <= 1024 {
							escape.count = count
						}
					}
					r.escapes = append(r.escapes, escape)
				}
			}
		}
		return true
	})
}

// escapedSize asks the callee layout how many bytes the escaped region holds.
// An indexed parameter multiplies its stride by the count argument.
func (r *recovery) escapedSize(escape escapeCall) int64 {
	if escape.paramID == 0 {
		return 0
	}
	root := r.uf.find(escape.paramID)
	evidence := r.objects[root]
	if evidence == nil || len(evidence.fields) == 0 {
		return 0
	}
	layout := evidence.structOf(r.options.PointerSize, r.pointerTarget)
	size := layout.Size
	if array := evidence.arrays[0]; array != nil && array.stride > 0 && escape.count > 0 {
		size = array.stride * escape.count
	}
	return size
}

// stackRun measures a contiguous run of accesses starting at the escape
// offset. It is the fallback when the callee layout is empty because the
// parameter was only used with a variable index.
func (r *recovery) stackRun(key stackKey, start int64) int64 {
	evidence := r.stack[key]
	if evidence == nil {
		return 0
	}
	first := evidence.fields[start]
	if first == nil || first.size <= 0 {
		return 0
	}
	width := first.size
	end := start + width
	offsets := make([]int64, 0, len(evidence.fields))
	for offset := range evidence.fields {
		if offset >= start {
			offsets = append(offsets, offset)
		}
	}
	sort.Slice(offsets, func(i, j int) bool { return offsets[i] < offsets[j] })
	count := 1
	for _, offset := range offsets {
		if offset < end {
			continue
		}
		entry := evidence.fields[offset]
		if entry.size != width || offset > end+4 {
			break
		}
		end = offset + width
		count++
		if end-start > r.options.StackWindow {
			return 0
		}
	}
	if count < 2 {
		return 0
	}
	return end - start
}

// stackFields returns the caller accesses inside one escaped range, normalized
// so the first byte is offset zero.
func (r *recovery) stackFields(key stackKey, start, size int64) []Field {
	evidence := r.stack[key]
	if evidence == nil {
		return nil
	}
	offsets := make([]int64, 0, len(evidence.fields))
	for offset := range evidence.fields {
		if offset >= start && offset < start+size {
			offsets = append(offsets, offset)
		}
	}
	sort.Slice(offsets, func(i, j int) bool { return offsets[i] < offsets[j] })
	var fields []Field
	for _, offset := range offsets {
		entry := evidence.fields[offset]
		width := entry.size
		if width <= 0 {
			width = r.options.PointerSize
		}
		if width > 16 {
			continue
		}
		kind := KindInt
		if entry.pointer && width == r.options.PointerSize {
			kind = KindPointer
		}
		if width == 1 {
			kind = KindUInt
		}
		fields = append(fields, Field{
			Offset: offset - start,
			Size:   width,
			Kind:   kind,
			Read:   entry.read,
			Write:  entry.write,
			Hits:   entry.hits,
		})
	}
	return fields
}

// buildStack emits escaped aggregates plus every remaining consistent scalar
// slot. The top pointer-sized slot is the canary or saved frame pointer and is
// never turned into a local.
func (r *recovery) buildStack() []*StackVar {
	if !r.options.Stack {
		return nil
	}
	pointerSize := r.options.PointerSize
	var result []*StackVar
	covered := make(map[stackKey][]span)
	unbounded := make(map[stackKey]int64)
	for _, escape := range r.escapes {
		key := stackKey{funcID: escape.funcID, base: escape.base}
		size := r.escapedSize(escape)
		if size <= 0 {
			size = r.stackRun(key, escape.offset)
		}
		if size <= 0 && escape.offset < unbounded[key] {
			unbounded[key] = escape.offset
		}
		if size < 2 || size > r.options.StackWindow {
			continue
		}
		if escape.offset+size > -pointerSize {
			continue
		}
		fields := r.stackFields(key, escape.offset, size)
		if len(fields) < 2 {
			continue
		}
		span := span{start: escape.offset, end: escape.offset + size}
		if overlapsSpan(covered[key], span) {
			continue
		}
		covered[key] = append(covered[key], span)
		result = append(result, &StackVar{
			FuncID:    escape.funcID,
			Offset:    escape.offset,
			Size:      size,
			Aggregate: true,
			Fields:    fields,
		})
	}
	for key, evidence := range r.stack {
		offsets := make([]int64, 0, len(evidence.fields))
		for offset := range evidence.fields {
			offsets = append(offsets, offset)
		}
		sort.Slice(offsets, func(i, j int) bool { return offsets[i] < offsets[j] })
		for _, offset := range offsets {
			if offset >= -pointerSize {
				continue
			}
			if inSpan(covered[key], offset) {
				continue
			}
			entry := evidence.fields[offset]
			if entry.size == 0 || entry.minSize != entry.size {
				continue
			}
			// Without a layout the callee may observe any byte from the
			// passed address upward. Do not split an overlapping slot off
			// into a separate C object disconnected from the frame.
			if first, ok := unbounded[key]; ok && offset+entry.size > first {
				continue
			}
			if entry.size > 8 {
				continue
			}
			object := int64(0)
			if entry.size == pointerSize && entry.value > 0 {
				if resolved, ok := r.resolveID(entry.value, 0); ok {
					object = r.uf.find(resolved.base)
				}
			}
			result = append(result, &StackVar{
				FuncID: key.funcID,
				Offset: offset,
				Size:   entry.size,
				Object: object,
			})
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].FuncID != result[j].FuncID {
			return result[i].FuncID < result[j].FuncID
		}
		return result[i].Offset < result[j].Offset
	})
	return result
}

type span struct {
	start int64
	end   int64
}

func overlapsSpan(spans []span, candidate span) bool {
	for _, existing := range spans {
		if candidate.start < existing.end && existing.start < candidate.end {
			return true
		}
	}
	return false
}

func inSpan(spans []span, offset int64) bool {
	for _, existing := range spans {
		if offset >= existing.start && offset < existing.end {
			return true
		}
	}
	return false
}
