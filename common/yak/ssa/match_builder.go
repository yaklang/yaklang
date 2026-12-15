package ssa

import (
	"fmt"
	"sync/atomic"
)

// MatchCase is one ordered arm of a match/when expression. Condition is
// evaluated in the current scope. A nil condition denotes the default arm.
// Only a selected arm evaluates Body and assigns the candidate result.
type MatchCase struct {
	Condition func() Value
	Body      func() Value
}

var matchValueSeq atomic.Uint64

// BuildMatchValue lowers an ordered multi-way match into a chain of if/else
// blocks and merges the arm results through a variable, so the final read is a
// Phi. Cases are evaluated in source order and later conditions are not
// evaluated after the first match. A nil Body leaves the arm result nil.
func (b *FunctionBuilder) BuildMatchValue(cases []MatchCase, otherwise func() Value) Value {
	if b == nil || b.CurrentBlock == nil {
		return nil
	}
	name := fmt.Sprintf("__match_value_%d", matchValueSeq.Add(1))
	b.AssignVariable(b.CreateLocalVariable(name), b.EmitConstInstNil())

	assign := func(body func() Value) {
		value := Value(nil)
		if body != nil {
			value = body()
		}
		if value == nil {
			value = b.EmitConstInstNil()
		}
		b.AssignVariable(b.CreateVariable(name), value)
	}

	var emit func(index int)
	emit = func(index int) {
		if b.CurrentBlock == nil || b.CurrentBlock.finish {
			return
		}
		if index >= len(cases) {
			if otherwise != nil {
				assign(otherwise)
			}
			return
		}
		item := cases[index]
		if item.Condition == nil {
			assign(item.Body)
			return
		}
		// A condition may build calls and side effects. Use the same value
		// for the constant check and for the conditional jump.
		condition := item.Condition()
		if constant, ok := ToConstInst(condition); ok && constant.IsBoolean() {
			if constant.Boolean() {
				assign(item.Body)
			} else {
				emit(index + 1)
			}
			return
		}
		ifBuilder := b.CreateIfBuilder()
		ifBuilder.SetCondition(func() Value { return condition }, func() {
			assign(item.Body)
		})
		if index+1 < len(cases) || otherwise != nil {
			ifBuilder.SetElse(func() {
				emit(index + 1)
			})
		}
		ifBuilder.Build()
	}

	emit(0)
	return b.ReadValue(name)
}

// NewPatternCase defers pattern evaluation until control reaches this arm.
// Bindings shadow outer names only while checking the guard and evaluating
// the selected body. In particular a failed guard must not rebind an outer
// variable seen by the next arm.
func (b *FunctionBuilder) NewPatternCase(subject Value, pattern func() (Value, []string), guard, body func() Value) MatchCase {
	return b.NewBindingCase(func() (Value, []PatternBinding) {
		if pattern == nil {
			return nil, nil
		}
		condition, names := pattern()
		var bindings []PatternBinding
		for _, name := range names {
			bindings = append(bindings, PatternBinding{Name: name, Value: subject})
		}
		return condition, bindings
	}, guard, body)
}

// PatternBinding records the value selected for one name by an extractor.
// Two names in the same arm can refer to different fields of its subject.
type PatternBinding struct {
	Name  string
	Value Value
}

// NewBindingCase evaluates a pattern once and installs its projections
// in separate scopes for the guard and body. A failed guard leaks no names.
func (b *FunctionBuilder) NewBindingCase(pattern func() (Value, []PatternBinding), guard, body func() Value) MatchCase {
	var bindings []PatternBinding
	scoped := func(eval func() Value) Value {
		if eval == nil {
			return nil
		}
		if len(bindings) == 0 {
			return eval()
		}
		var result Value
		b.BuildSyntaxBlock(func() {
			for _, binding := range bindings {
				b.AssignVariable(b.CreateLocalVariable(binding.Name), binding.Value)
			}
			result = eval()
		})
		return result
	}
	return MatchCase{
		Condition: func() Value {
			var condition Value
			if pattern != nil {
				condition, bindings = pattern()
			}
			if condition == nil {
				condition = b.EmitConstInst(true)
			}
			if guard == nil {
				return condition
			}
			return b.BuildShortCircuit(func() Value { return condition }, func() Value { return scoped(guard) }, true)
		},
		Body: func() Value { return scoped(body) },
	}
}
