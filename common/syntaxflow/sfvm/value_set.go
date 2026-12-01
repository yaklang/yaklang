package sfvm

import (
	"cmp"
	"slices"
)

type ValueSet struct {
	m map[instructionKey]ValueOperator
}

func NewValueSet() *ValueSet {
	return &ValueSet{
		m: make(map[instructionKey]ValueOperator),
	}
}

func (v *ValueSet) Add(id int64, value ValueOperator) {
	if v.m == nil {
		v.m = make(map[instructionKey]ValueOperator)
	}
	v.m[scopedInstructionID(value, id)] = value
}

// Has reports whether the raw ID appears in the set in any program.
func (v *ValueSet) Has(id int64) bool {
	for key := range v.m {
		if key.id == id {
			return true
		}
	}
	return false
}

func (v *ValueSet) List() []ValueOperator {
	if v == nil || len(v.m) == 0 {
		return nil
	}

	keys := make([]instructionKey, 0, len(v.m))
	for key := range v.m {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(left, right instructionKey) int {
		if order := cmp.Compare(left.id, right.id); order != 0 {
			return order
		}
		return cmp.Compare(left.program, right.program)
	})
	res := make([]ValueOperator, 0, len(keys))
	for _, key := range keys {
		res = append(res, v.m[key])
	}
	return res
}

func (v *ValueSet) And(other *ValueSet) *ValueSet {
	if v == nil || other == nil {
		return nil
	}
	res := NewValueSet()
	for key, vo := range v.m {
		if _, ok := other.m[key]; ok {
			res.m[key] = vo
		}
	}
	return res
}

func (v *ValueSet) Or(other *ValueSet) *ValueSet {
	if v == nil && other == nil {
		return nil
	}
	res := NewValueSet()
	if v != nil {
		for key, vo := range v.m {
			res.m[key] = vo
		}
	}
	if other != nil {
		for key, vo := range other.m {
			res.m[key] = vo
		}
	}
	return res
}
