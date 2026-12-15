package lua2ssa

import "github.com/yaklang/yaklang/common/yak/ssa"

func literalTable(v ssa.Value) ssa.Value {
	if p, ok := ssa.ToParameter(v); ok && p.IsFreeValue {
		v = p.GetDefault()
	}
	if _, ok := ssa.ToMake(v); ok {
		return v
	}
	return nil
}

func knownNil(v ssa.Value) bool {
	c, ok := ssa.ToConstInst(v)
	return ok && c.Const != nil && c.GetRawValue() == nil
}

// setmetatable mutates and returns its first argument. Keep the actual
// call in the graph and preserve aliases to the same literal table.
func (b *singleFileBuilder) setMetatable(value, meta ssa.Value) ssa.Value {
	obj := literalTable(value)
	if obj == nil {
		return nil
	}
	table := literalTable(meta)
	if table == nil {
		delete(b.metatables, obj.GetId())
		if knownNil(meta) {
			return value
		}
		return nil
	}
	if b.metatables == nil {
		b.metatables = make(map[int64]ssa.Value)
	}
	b.metatables[obj.GetId()] = table
	return value
}

// Only an absent or nil raw value consults __index. False is a value.
// A table metamethod can delegate to another metatable. Resolve these
// iteratively and keep unresolved cycles as dynamic reads.
func (b *singleFileBuilder) readIndex(value, key ssa.Value, writing bool) ssa.Value {
	if writing || len(b.metatables) == 0 || !ssa.IsConstInst(key) {
		return b.ReadMemberCallValue(value, key)
	}
	obj := literalTable(value)
	for steps := 0; obj != nil && steps <= len(b.metatables); steps++ {
		meta, ok := b.metatables[obj.GetId()]
		if !ok {
			if steps > 0 {
				return b.ReadMemberCallValue(obj, key)
			}
			break
		}
		if raw, found := ssa.GetLatestMemberByKey(obj, key); found && !knownNil(raw) {
			return b.ReadMemberCallValue(obj, key)
		}
		index, found := ssa.GetLatestMemberByKeyString(meta, "__index")
		if !found {
			break
		}
		if _, ok := ssa.ToFunction(index); ok {
			return b.EmitCall(b.NewCall(index, []ssa.Value{obj, key}))
		}
		obj = literalTable(index)
	}
	return b.ReadMemberCallValue(value, key)
}
