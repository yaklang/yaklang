package structrecover

import (
	"fmt"
	"math"
	"sort"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// Options controls recovery. The defaults match a 64-bit C target with two
// observations needed before an object counts as an aggregate.
type Options struct {
	// MinFields is the smallest field count that may become a structure.
	MinFields int
	// MinHits is the smallest number of accesses a structure needs.
	MinHits int
	// PointerSize is the target pointer width in bytes.
	PointerSize int64
	// StackWindow bounds the byte span of a recovered stack aggregate.
	StackWindow int64
}

// Option customizes recovery.
type Option func(*Options)

// WithMinFields changes the smallest recovered field count.
func WithMinFields(count int) Option {
	return func(options *Options) {
		if count > 0 {
			options.MinFields = count
		}
	}
}

// WithMinHits changes the smallest access count.
func WithMinHits(count int) Option {
	return func(options *Options) {
		if count > 0 {
			options.MinHits = count
		}
	}
}

// WithPointerSize sets the target pointer width.
func WithPointerSize(size int64) Option {
	return func(options *Options) {
		if size > 0 {
			options.PointerSize = size
		}
	}
}

func defaultOptions() Options {
	return Options{MinFields: 2, MinHits: 1, PointerSize: 8, StackWindow: 256}
}

type fieldEvidence struct {
	offset  int64
	size    int64
	minSize int64
	hits    int
	read    bool
	write   bool
	pointer bool
}

type arrayEvidence struct {
	offset int64
	stride int64
	hits   int
}

type objectEvidence struct {
	object    int64
	hits      int
	conflicts int
	fields    map[int64]*fieldEvidence
	arrays    map[int64]*arrayEvidence
}

type recovery struct {
	program   *ssa.Program
	options   Options
	ops       []*ssadb.IrMemOp
	loads     map[int64]*ssadb.IrMemOp
	slotStore map[slotKey][]*ssadb.IrMemOp
	objects   map[int64]*objectEvidence
	bases     map[int64]bool
	// siteField maps a load result to the field that produced it, so a value
	// used as an address marks its source field as a pointer.
	siteField map[int64]fieldRef
	// pointerTarget maps a field to the base value its loaded pointer addresses.
	pointerTarget map[fieldRef]int64
	visiting      map[int64]bool
}

type slotKey struct {
	base   int64
	offset int64
}

type fieldRef struct {
	base   int64
	offset int64
}

type address struct {
	base   int64
	offset int64
	ok     bool
}

// Recover derives aggregate candidates from the memory facts of program.
// It never reads debug information; the layout comes only from accesses.
func Recover(program *ssa.Program, options ...Option) ([]*Struct, error) {
	if program == nil {
		return nil, fmt.Errorf("structrecover: nil program")
	}
	if program.MemFacts() == nil {
		return nil, fmt.Errorf("structrecover: program has no memory facts")
	}
	settings := defaultOptions()
	for _, option := range options {
		if option != nil {
			option(&settings)
		}
	}
	r := &recovery{
		program:       program,
		options:       settings,
		loads:         make(map[int64]*ssadb.IrMemOp),
		slotStore:     make(map[slotKey][]*ssadb.IrMemOp),
		objects:       make(map[int64]*objectEvidence),
		bases:         make(map[int64]bool),
		siteField:     make(map[int64]fieldRef),
		pointerTarget: make(map[fieldRef]int64),
		visiting:      make(map[int64]bool),
	}
	r.index()
	r.collect()
	return r.build(), nil
}

// index records the fact rows recovery needs by id.
func (r *recovery) index() {
	r.ops = r.program.MemFacts().AllOps()
	for _, op := range r.ops {
		if op == nil {
			continue
		}
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpLoad:
			r.loads[op.SiteID] = op
		case ssadb.MemOpStore:
			if op.AuxValueID <= 0 {
				continue
			}
			if slot, ok := r.resolveID(op.TargetID, 0); ok && slot.offset < 0 {
				key := slotKey{base: slot.base, offset: slot.offset}
				r.slotStore[key] = append(r.slotStore[key], op)
			}
		}
	}
	for _, stores := range r.slotStore {
		sort.SliceStable(stores, func(i, j int) bool {
			if stores[i].FuncID != stores[j].FuncID {
				return stores[i].FuncID < stores[j].FuncID
			}
			return stores[i].InstOrder < stores[j].InstOrder
		})
	}
}

// collect turns access rows into field evidence.
func (r *recovery) collect() {
	for _, op := range r.ops {
		if op == nil {
			continue
		}
		kind := ssadb.MemOpKind(op.OpKind)
		if op.Flags&int64(ssadb.MemOpFlagFrameSpill) != 0 {
			continue
		}
		switch kind {
		case ssadb.MemOpIndexAddr:
			r.collectIndex(op)
		case ssadb.MemOpLoad, ssadb.MemOpStore, ssadb.MemOpDeref:
			r.collectAccess(op, kind)
		}
	}
	// A load whose result is used as an address produced a pointer field.
	for base := range r.bases {
		ref, ok := r.siteField[base]
		if !ok {
			continue
		}
		if evidence := r.objects[ref.base]; evidence != nil {
			if field := evidence.fields[ref.offset]; field != nil {
				field.pointer = true
			}
			r.pointerTarget[ref] = base
		}
	}
}

func (r *recovery) collectAccess(op *ssadb.IrMemOp, kind ssadb.MemOpKind) {
	addr, ok := r.resolveID(op.TargetID, 0)
	if !ok {
		return
	}
	if addr.offset < 0 {
		// Frame slots hold scalars and saved registers. Their fields are a
		// separate problem; a negative offset here is not a struct member.
		return
	}
	width := r.accessWidth(op, kind)
	evidence := r.object(addr.base)
	field := evidence.field(addr.offset)
	field.hits++
	field.size = mergeSize(field.size, width)
	if field.minSize == 0 || width < field.minSize {
		field.minSize = width
	}
	if kind == ssadb.MemOpStore {
		field.write = true
	} else {
		field.read = true
	}
	evidence.hits++
	if kind == ssadb.MemOpLoad && op.SiteID > 0 {
		r.siteField[op.SiteID] = fieldRef{base: addr.base, offset: addr.offset}
	}
}

func (r *recovery) collectIndex(op *ssadb.IrMemOp) {
	addr, ok := r.resolveID(op.TargetID, 0)
	if !ok || addr.offset < 0 {
		return
	}
	offset := addr.offset
	if op.ConstOffset > 0 && op.ConstOffset < (1<<20) {
		offset += op.ConstOffset
	}
	stride := op.ByteWidth
	if stride <= 0 || stride > 64 {
		stride = 1
	}
	scaled := op.Flags&int64(ssadb.MemOpFlagIndexScaled) != 0
	if !scaled {
		return
	}
	evidence := r.object(addr.base)
	evidence.arrays[offset] = &arrayEvidence{offset: offset, stride: stride, hits: evidence.arrays[offset].hits + 1}
	evidence.hits++
	// The element access is itself a field observation of the element width.
	field := evidence.field(offset)
	field.hits++
	field.size = mergeSize(field.size, stride)
	if op.Flags&int64(ssadb.MemOpFlagIsWrite) != 0 {
		field.write = true
	} else {
		field.read = true
	}
}

// accessWidth reads the width of the value actually transferred. The fact row
// often carries the pointer width, while the SSA result type names the access.
func (r *recovery) accessWidth(op *ssadb.IrMemOp, kind ssadb.MemOpKind) int64 {
	candidates := []int64{op.ByteWidth}
	if kind == ssadb.MemOpStore && op.AuxValueID > 0 {
		candidates = append([]int64{r.typeWidth(op.AuxValueID)}, candidates...)
	}
	if kind == ssadb.MemOpLoad && op.SiteID > 0 {
		candidates = append([]int64{r.typeWidth(op.SiteID)}, candidates...)
	}
	for _, width := range candidates {
		if width >= 1 && width <= 16 {
			return width
		}
	}
	return r.options.PointerSize
}

// typeWidth reads the byte width from an SSA type name such as i8 or i32.
func (r *recovery) typeWidth(id int64) int64 {
	_, value := r.valueOf(id)
	if value == nil || value.GetType() == nil {
		return 0
	}
	bits := 0
	for _, char := range value.GetType().String() {
		if char >= '0' && char <= '9' {
			bits = bits*10 + int(char-'0')
		}
	}
	if bits == 0 {
		return 0
	}
	return int64((bits + 7) / 8)
}

func (r *recovery) object(id int64) *objectEvidence {
	evidence := r.objects[id]
	if evidence == nil {
		evidence = &objectEvidence{
			object: id,
			fields: make(map[int64]*fieldEvidence),
			arrays: make(map[int64]*arrayEvidence),
		}
		r.objects[id] = evidence
	}
	return evidence
}

func (evidence *objectEvidence) field(offset int64) *fieldEvidence {
	field := evidence.fields[offset]
	if field == nil {
		field = &fieldEvidence{offset: offset}
		evidence.fields[offset] = field
	}
	return field
}

func mergeSize(current, next int64) int64 {
	if next > current {
		return next
	}
	return current
}

// resolveID resolves an SSA value to the object a byte address belongs to and
// its displacement. Casts and copies are transparent; adds with a constant
// move the displacement; a load follows the store that filled its slot.
func (r *recovery) resolveID(id int64, depth int) (address, bool) {
	if id <= 0 || depth > 32 {
		return address{}, false
	}
	if r.visiting[id] {
		return address{base: id, ok: true}, true
	}
	r.visiting[id] = true
	defer delete(r.visiting, id)
	fn, value := r.valueOf(id)
	if value == nil {
		return address{base: id, ok: true}, true
	}
	if constant, ok := ssa.ToConstInst(value); ok {
		if literal, ok := constInt(constant); ok && literal == 0 {
			return address{base: id, offset: 0, ok: true}, true
		}
		// A non-zero constant is an absolute address, such as a global. It is
		// its own object; adding it to another base would produce a fake offset.
		r.bases[id] = true
		return address{base: id, offset: 0, ok: true}, true
	}
	if binop, ok := ssa.ToBinOp(value); ok {
		left, _ := fn.GetValueById(binop.X)
		right, _ := fn.GetValueById(binop.Y)
		switch binop.Op {
		case ssa.OpAdd, ssa.OpSub:
			if literal, ok := constOf(right); ok {
				if inner, ok := r.resolveID(binop.X, depth+1); ok {
					if binop.Op == ssa.OpSub {
						inner.offset -= literal
					} else {
						inner.offset += literal
					}
					return inner, true
				}
			}
			if binop.Op == ssa.OpAdd {
				if literal, ok := constOf(left); ok {
					if inner, ok := r.resolveID(binop.Y, depth+1); ok {
						inner.offset += literal
						return inner, true
					}
				}
			}
		}
		r.bases[id] = true
		return address{base: id, ok: true}, true
	}
	if cast, ok := ssa.ToTypeCast(value); ok {
		if inner, ok := r.resolveID(cast.Value, depth+1); ok {
			return inner, true
		}
		return address{}, false
	}
	if phi, ok := ssa.ToPhi(value); ok {
		var first address
		for index, edge := range phi.Edge {
			inner, ok := r.resolveID(edge, depth+1)
			if !ok {
				r.bases[id] = true
				return address{base: id, ok: true}, true
			}
			if index == 0 {
				first = inner
				continue
			}
			if inner.base != first.base || inner.offset != first.offset {
				r.bases[id] = true
				return address{base: id, ok: true}, true
			}
		}
		if first.ok {
			return first, true
		}
		r.bases[id] = true
		return address{base: id, ok: true}, true
	}
	if _, ok := ssa.ToParameter(value); ok {
		r.bases[id] = true
		return address{base: id, ok: true}, true
	}
	if _, ok := ssa.ToCall(value); ok {
		r.bases[id] = true
		return address{base: id, ok: true}, true
	}
	if _, ok := ssa.ToUndefined(value); ok {
		if load := r.loads[id]; load != nil {
			if slot, ok := r.resolveID(load.TargetID, depth+1); ok && slot.offset < 0 {
				if stored, ok := r.storedValue(slot, load); ok {
					if resolved, ok := r.resolveID(stored, depth+1); ok {
						return resolved, true
					}
				}
			}
		}
		if value.GetName() == "frame" || value.GetName() == "entry_rsp" || value.GetName() == "entry_rbp" {
			r.bases[id] = true
			return address{base: id, ok: true}, true
		}
	}
	r.bases[id] = true
	return address{base: id, ok: true}, true
}

// storedValue finds the store that produced the value read from a slot.
func (r *recovery) storedValue(slot address, load *ssadb.IrMemOp) (int64, bool) {
	stores := r.slotStore[slotKey{base: slot.base, offset: slot.offset}]
	if len(stores) == 0 {
		return 0, false
	}
	best := stores[0]
	for _, store := range stores {
		if store.FuncID != load.FuncID {
			continue
		}
		if store.InstOrder <= load.InstOrder {
			best = store
		}
	}
	if best == nil || best.AuxValueID <= 0 {
		return 0, false
	}
	return best.AuxValueID, true
}

func (r *recovery) valueOf(id int64) (*ssa.Function, ssa.Value) {
	var found ssa.Value
	var owner *ssa.Function
	r.program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil {
			return true
		}
		if value, ok := fn.GetValueById(id); ok && value != nil {
			found = value
			owner = fn
			return false
		}
		return true
	})
	return owner, found
}

func constOf(value ssa.Value) (int64, bool) {
	if value == nil {
		return 0, false
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok {
		return 0, false
	}
	return constInt(constant)
}

func constInt(value ssa.Value) (int64, bool) {
	constant, ok := ssa.ToConstInst(value)
	if !ok {
		return 0, false
	}
	switch raw := constant.GetRawValue().(type) {
	case int64:
		return raw, true
	case int:
		return int64(raw), true
	case int32:
		return int64(raw), true
	case uint64:
		return int64(raw), true
	case uint32:
		return int64(raw), true
	}
	return 0, false
}

// build converts object evidence into merged structure candidates.
func (r *recovery) build() []*Struct {
	var candidates []*Struct
	for id, evidence := range r.objects {
		if len(evidence.fields) < r.options.MinFields || evidence.hits < r.options.MinHits {
			continue
		}
		candidate := evidence.structOf(r.options.PointerSize, r.pointerTarget)
		if len(candidate.Fields) == 0 {
			continue
		}
		candidate.Members = []int64{id}
		candidate.Hits = evidence.hits
		candidate.Conflicts = evidence.conflicts
		candidate.Confidence = confidence(candidate.Hits, candidate.Conflicts)
		candidate.Score = score(candidate)
		candidates = append(candidates, candidate)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Hits != candidates[j].Hits {
			return candidates[i].Hits > candidates[j].Hits
		}
		return candidates[i].Members[0] < candidates[j].Members[0]
	})
	merged := make(map[string]*Struct)
	var order []string
	for _, candidate := range candidates {
		key := candidate.layoutKey()
		existing := merged[key]
		if existing == nil {
			merged[key] = candidate
			order = append(order, key)
			continue
		}
		mergeEvidence(existing, candidate)
	}
	result := make([]*Struct, 0, len(order))
	for _, key := range order {
		result = append(result, merged[key])
	}
	refine(result, r.options.PointerSize)
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Score != result[j].Score {
			return result[i].Score > result[j].Score
		}
		return result[i].Members[0] < result[j].Members[0]
	})
	return result
}

// mergeEvidence folds a second instance into the first. Pointer and array
// evidence wins over a plain integer guess, because one instance saw the use
// the other did not.
func mergeEvidence(into, from *Struct) {
	into.Members = append(into.Members, from.Members...)
	into.Hits += from.Hits
	into.Conflicts += from.Conflicts
	for index := range into.Fields {
		if index >= len(from.Fields) {
			break
		}
		field := &into.Fields[index]
		other := from.Fields[index]
		field.Read = field.Read || other.Read
		field.Write = field.Write || other.Write
		field.Hits += other.Hits
		switch {
		case other.Kind == KindPointer:
			field.Kind = KindPointer
			if field.PointerTo == 0 {
				field.PointerTo = other.PointerTo
			}
		case other.Kind == KindArray && field.Kind != KindArray:
			field.Kind = KindArray
			field.Stride = other.Stride
			field.Count = other.Count
		}
	}
	into.Confidence = confidence(into.Hits, into.Conflicts)
	into.Score = score(into)
}

func (evidence *objectEvidence) structOf(pointerSize int64, targets map[fieldRef]int64) *Struct {
	offsets := make([]int64, 0, len(evidence.fields))
	for offset := range evidence.fields {
		offsets = append(offsets, offset)
	}
	sort.Slice(offsets, func(i, j int) bool { return offsets[i] < offsets[j] })
	var fields []Field
	var conflicts int
	var previousEnd int64
	for _, offset := range offsets {
		entry := evidence.fields[offset]
		if entry.size <= 0 {
			entry.size = pointerSize
		}
		kind := KindInt
		if entry.pointer && entry.size == pointerSize {
			kind = KindPointer
		}
		if entry.size == 1 {
			kind = KindUInt
		}
		if array := evidence.arrays[offset]; array != nil && array.stride > 0 {
			kind = KindArray
			entry.size = array.stride
		}
		if offset < previousEnd || (entry.minSize > 0 && entry.minSize != entry.size) {
			conflicts++
		}
		field := Field{
			Offset:     offset,
			Size:       entry.size,
			Kind:       kind,
			Stride:     arrayStride(evidence.arrays[offset]),
			Read:       entry.read,
			Write:      entry.write,
			Hits:       entry.hits,
			Confidence: confidence(entry.hits, 0),
		}
		if target, ok := targets[fieldRef{base: evidence.object, offset: offset}]; ok {
			field.PointerTo = target
		}
		fields = append(fields, field)
		if end := offset + entry.size; end > previousEnd {
			previousEnd = end
		}
	}
	size := int64(0)
	for _, field := range fields {
		if field.End() > size {
			size = field.End()
		}
	}
	return &Struct{Size: size, Fields: fields, Conflicts: conflicts}
}

func arrayStride(evidence *arrayEvidence) int64 {
	if evidence == nil {
		return 0
	}
	return evidence.stride
}

func confidence(hits, conflicts int) float64 {
	if hits <= 0 {
		return 0
	}
	value := float64(hits-conflicts) / float64(hits)
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return math.Round(value*100) / 100
}

func score(candidate *Struct) float64 {
	if candidate == nil {
		return 0
	}
	points := 1.0
	for _, field := range candidate.Fields {
		switch field.Kind {
		case KindPointer, KindArray:
			points += 0.5
		}
	}
	return math.Round(float64(candidate.Hits)*points*100) / 100
}
