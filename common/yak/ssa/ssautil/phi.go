package ssautil

import (
	"cmp"
	"slices"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/omap"
)

func ForEachCapturedVariable[T versionedValue](
	scope ScopedVersionedTableIF[T],
	base ScopedVersionedTableIF[T],
	handler VariableHandler[T],
) {
	scope.ForEachCapturedVariable(func(name string, ver VersionedIF[T]) {
		if ver.CanCaptureInScope(base) || scope.GetForceCapture() {
			handler(name, ver)
			return
		}
		// An intervening lexical block may have reassigned a shadow after
		// an indirect store. Preserve the last store to the declaration that
		// survives this join, not the last use of the spelling.
		if outer := base.ReadVariable(name); outer != nil && outer.GetCaptured() != nil {
			target := outer.GetCaptured().GetGlobalIndex()
			if store := FindVariableByName(scope, name, true, func(x VersionedIF[T]) bool {
				return x.GetCross() && x.GetCaptured() != nil && x.GetCaptured().GetGlobalIndex() == target
			}); store != nil {
				handler(name, store)
			}
		}
	})
}

func ForEachCapturedSideEffect[T versionedValue](
	scope ScopedVersionedTableIF[T],
	base ScopedVersionedTableIF[T],
	handler func(string, []VersionedIF[T]),
) {
	scope.ForEachCapturedSideEffect(func(name string, ver []VersionedIF[T]) {
		if ver[0].GetValue().IsSideEffect() || ver[0].GetValue().IsPhi() {
			handler(name, ver)
		} else {
			log.Warnf("link-SideEffect must be side effect or phi")
		}
	})
}

func (base *ScopedVersionedTable[T]) CoverBy(scope ScopedVersionedTableIF[T]) {
	if utils.IsNil(scope) {
		log.Errorf("cover scope is nil")
		return
	}

	baseScope := ScopedVersionedTableIF[T](base)
	ForEachCapturedVariable(scope, baseScope, func(name string, ver VersionedIF[T]) {
		base.AssignVariable(ver, ver.GetValue())
	})
	ForEachCapturedSideEffect(scope, baseScope, func(name string, ver []VersionedIF[T]) {
		if baseScope.GetParent() == ver[1].GetScope() {
			baseScope.AssignVariable(ver[0], ver[0].GetValue())
		} else {
			baseScope.SetCapturedSideEffect(ver[0].GetName(), ver[0], ver[1])
		}
	})
}

// readOuterBindingInScope resolves the latest value along scope's lexical chain
// (stopping before or at base / baseVar's declaring scope) that writes to the
// same outer variable binding as baseVar. Local shadows declared inside scope
// are skipped so they never leak into an outer join.
func readOuterBindingInScope[T versionedValue](
	scope ScopedVersionedTableIF[T],
	base ScopedVersionedTableIF[T],
	baseVar VersionedIF[T],
) T {
	name := baseVar.GetName()
	var targetIdx int
	if capVar := baseVar.GetCaptured(); !utils.IsNil(capVar) {
		targetIdx = capVar.GetGlobalIndex()
	} else {
		targetIdx = baseVar.GetGlobalIndex()
	}
	baseOrigin := baseVar.GetScope()

	walk := scopeWalk[T]{start: scope}
	for cur := walk.start; !utils.IsNil(cur); cur = walk.parent(cur) {
		if cur.Compare(base) || (!utils.IsNil(baseOrigin) && cur.Compare(baseOrigin)) {
			break
		}
		var found VersionedIF[T]
		if local, ok := cur.(lexicalScope[T]); ok && !local.lexicalTable().spin {
			found = local.lexicalTable().getLatestVersionInCurrentLexicalScope(name)
		} else {
			found = cur.ReadVariable(name, true)
		}
		if !utils.IsNil(found) {
			if found.CanCaptureInScope(base) {
				return found.GetValue()
			}
			if capVar := found.GetCaptured(); !utils.IsNil(capVar) && capVar.GetGlobalIndex() == targetIdx {
				return found.GetValue()
			}
		}
	}
	return baseVar.GetValue()
}

func (base *ScopedVersionedTable[T]) Merge(
	hasSelf, setLocal bool,
	merge MergeHandle[T],
	subScopes ...ScopedVersionedTableIF[T],
) {
	base.mergeWithExtraDiscovery(hasSelf, setLocal, merge, nil, subScopes...)
}

func (base *ScopedVersionedTable[T]) mergeWithExtraDiscovery(
	hasSelf, setLocal bool,
	merge MergeHandle[T],
	extraDiscovery []ScopedVersionedTableIF[T],
	subScopes ...ScopedVersionedTableIF[T],
) {
	var zero T
	length := len(subScopes)
	if hasSelf {
		length++
	}
	tmpVariable := omap.NewEmptyOrderedMap[VersionedIF[T], []T]()
	tmpPhiScope := omap.NewEmptyOrderedMap[VersionedIF[T], T]()
	tmpPhiCapture := omap.NewEmptyOrderedMap[VersionedIF[T], T]()
	tmpIsCapture := omap.NewEmptyOrderedMap[VersionedIF[T], bool]()
	seenVarNames := make(map[string]struct{})

	addPhiContent := func(index int, name string, ver VersionedIF[T], sub ScopedVersionedTableIF[T], forceScope ...ScopedVersionedTableIF[T]) VersionedIF[T] {
		variable := ver
		parentScope := sub.GetParent()
		if len(forceScope) > 0 {
			parentScope = forceScope[0]
		}

		// Traverse this parent chain once. ReadVariable normally searches
		// all ancestors, and testing sub.IsSameOrSubScope at every level
		// would walk the same prefix a second time for every loop header.
		findOrigin := func() {
			walk := scopeWalk[T]{start: parentScope}
			minLevel := sub.GetScopeLevel()
			for scope := walk.start; !utils.IsNil(scope); scope = walk.parent(scope) {
				minLevel = min(minLevel, scope.GetScopeLevel())
				var find VersionedIF[T]
				if local, ok := scope.(lexicalScope[T]); ok && !local.lexicalTable().spin {
					find = local.lexicalTable().getLatestVersionInCurrentLexicalScope(name)
					if utils.IsNil(find) {
						continue
					}
				} else {
					// Loop headers must still materialize their incoming phis.
					// Foreign scopes own their lookup semantics.
					find = scope.ReadVariable(name)
					if utils.IsNil(find) {
						break
					}
				}
				origin := find.GetScope()
				// A forced scope can be on an unrelated chain (side effects).
				onPath := len(forceScope) == 0 && origin != nil && origin.GetScopeLevel() <= minLevel && scope.Compare(origin)
				if onPath || sub.IsSameOrSubScope(origin) {
					variable = find
				}
				if find.GetLocal() {
					break
				}
			}
		}
		// Two arms can pass through different shadow scopes after a
		// preceding join. Writes to the same captured local must share
		// one phi. Otherwise each arm invents an unchanged predecessor.
		if captured := ver.GetCaptured(); len(forceScope) == 0 && !utils.IsNil(captured) && captured.GetLocal() {
			if before := base.ReadVariable(name); !utils.IsNil(before) && before.GetCaptured() == captured {
				variable = before
			} else {
				findOrigin()
			}
		} else {
			findOrigin()
		}
		m, ok := tmpVariable.Get(variable)
		if !ok {
			m = make([]T, length)
			tmpVariable.Set(variable, m)
		}
		m[index] = ver.GetValue()
		tmpVariable.Set(variable, m)
		seenVarNames[name] = struct{}{}
		return variable
	}

	baseScope := ScopedVersionedTableIF[T](base)
	// Memoize base.ReadVariable lookups for the duration of this merge (base is
	// not mutated until the deferred commit below) to avoid repeated deep
	// parent-chain walks across many arms/bindings.
	baseReadMemo := make(map[string]VersionedIF[T])
	readBaseVar := func(name string) VersionedIF[T] {
		if cached, ok := baseReadMemo[name]; ok {
			return cached
		}
		v := base.ReadVariable(name)
		baseReadMemo[name] = v
		return v
	}

	generatePhi := func(ver VersionedIF[T], m []T, canCapture bool) {
		var v VersionedIF[T]
		name := ver.GetName()
		variable := readBaseVar(name)
		if utils.IsNil(variable) {
			return
		}
		origin := variable.GetValue()
		if capturedVariable := variable.GetCaptured(); !utils.IsNil(capturedVariable) && capturedVariable.GetLocal() {
			if canCapture {
				origin = ver.GetValue()
			}
		}

		if hasSelf {
			m[len(m)-1] = origin
		}
		for index := range subScopes {
			v := m[index]
			if v == zero {
				if canCapture {
					m[index] = origin
				} else {
					sub := subScopes[index]
					// Fast path: when sub is a direct non-spin child of base
					// with no local binding for name, the outer binding value
					// is guaranteed to be origin without walking parent chains.
					if local, ok := sub.(lexicalScope[T]); ok && !local.lexicalTable().spin {
						if parent := sub.GetParent(); !utils.IsNil(parent) && parent.Compare(baseScope) && utils.IsNil(local.lexicalTable().getLatestVersionInCurrentLexicalScope(name)) {
							m[index] = origin
							continue
						}
					}
					m[index] = readOuterBindingInScope(sub, baseScope, variable)
				}
			}
		}

		ret := merge(name, m)

		if base.GetParent().GetParent() == variable.GetScope() && setLocal {
			v = base.CreateVariable(name, variable.GetLocal())
		} else {
			v = base.CreateVariable(name, false)
		}
		v.SetKind(variable.GetKind())
		if canCapture {
			tmpPhiCapture.Set(v, ret)
		}
		capturedVariable := variable.GetCaptured()
		capturedVersion := ver.GetCaptured()
		if !utils.IsNil(capturedVariable) && !utils.IsNil(capturedVersion) &&
			!utils.IsNil(capturedVariable.GetScope()) && !utils.IsNil(capturedVersion.GetScope()) &&
			capturedVariable.GetScope().Compare(capturedVersion.GetScope()) {
			tmpPhiScope.Set(v, ret)
		}
	}

	defer func() {
		tmpPhiScope.ForEach(func(v VersionedIF[T], ret T) bool {
			base.AssignVariable(v, ret)
			base.tryRegisterCapturedVariable(v.GetName(), v)
			return true
		})
		tmpPhiCapture.ForEach(func(v VersionedIF[T], ret T) bool {
			err := v.Assign(ret)
			if !utils.IsNil(err) {
				log.Warnf("BUG: variable.Assign error: %v", err)
				return false
			}
			base.ChangeCapturedSideEffect(v.GetName(), v)
			return true
		})
	}()

	for index, sub := range subScopes {
		ForEachCapturedVariable(sub, baseScope, func(name string, ver VersionedIF[T]) {
			tmpIsCapture.Set(addPhiContent(index, name, ver, sub), false)
		})
		ForEachCapturedSideEffect(sub, baseScope, func(name string, ver []VersionedIF[T]) {
			tmpIsCapture.Set(addPhiContent(index, name, ver[0], sub, ver[1].GetScope()), true)
			baseScope.SetCapturedSideEffect(ver[0].GetName(), ver[0], ver[1])
		})
	}

	tmpVariable.ForEach(func(ver VersionedIF[T], m []T) bool {
		canCapture, _ := tmpIsCapture.Get(ver)
		generatePhi(ver, m, canCapture)
		return true
	})

	// Discover outer bindings written only inside condition scopes (e.g.
	// else-if conditions) whose bodies did not directly reassign them.
	if len(extraDiscovery) > 0 && length > 0 {
		extraNames := omap.NewEmptyOrderedMap[string, VersionedIF[T]]()
		for _, condScope := range extraDiscovery {
			if utils.IsNil(condScope) {
				continue
			}
			ForEachCapturedVariable(condScope, baseScope, func(name string, ver VersionedIF[T]) {
				if _, already := seenVarNames[name]; already {
					return
				}
				if _, exists := extraNames.Get(name); !exists {
					extraNames.Set(name, ver)
				}
			})
		}
		extraNames.ForEach(func(name string, ver VersionedIF[T]) bool {
			variable := base.ReadVariable(name)
			if utils.IsNil(variable) {
				return true
			}
			m := make([]T, length)
			if hasSelf {
				m[length-1] = variable.GetValue()
			}
			for index, sub := range subScopes {
				m[index] = readOuterBindingInScope(sub, baseScope, variable)
			}
			allSame := true
			first := m[0]
			for i := 1; i < len(m); i++ {
				if m[i] != first {
					allSame = false
					break
				}
			}
			var ret T
			if allSame {
				ret = first
			} else {
				ret = merge(name, m)
			}
			var v VersionedIF[T]
			if base.GetParent().GetParent() == variable.GetScope() && setLocal {
				v = base.CreateVariable(name, variable.GetLocal())
			} else {
				v = base.CreateVariable(name, false)
			}
			v.SetKind(variable.GetKind())
			tmpPhiScope.Set(v, ret)
			return true
		})
	}
}

// A nested loop may rebind the owner and several of its members at once.
// The assignment order becomes the incoming phi order of the outer loop.
// Visit newer definitions first so a freshly derived member can be resolved
// before rebinding its original owner. Aliases use the same stable tie break.
func visitSpinBindings[T versionedValue](bindings map[string]T, visit func(string, T)) {
	if len(bindings) < 2 {
		for name, v := range bindings {
			visit(name, v)
		}
		return
	}
	type binding struct {
		name string
		id   int64
	}
	keys := make([]binding, 0, len(bindings))
	for name, v := range bindings {
		var id int64
		if !utils.IsNil(v) {
			id = v.GetId()
		}
		keys = append(keys, binding{name, id})
	}
	slices.SortFunc(keys, func(a, b binding) int {
		if d := cmp.Compare(b.id, a.id); d != 0 {
			return d
		}
		return cmp.Compare(a.name, b.name)
	})
	for _, k := range keys {
		visit(k.name, bindings[k.name])
	}
}

func (condition *ScopedVersionedTable[T]) Spin(
	header, latch ScopedVersionedTableIF[T],
	handler SpinHandle[T],
) {
	condition.spin = false
	condition.createEmptyPhi = nil
	condition.linkIncomingPhi.Load().ForEach(func(name string, ver VersionedIF[T]) bool {
		last := latch.ReadValue(name)
		origin := header.ReadValue(name)
		if utils.IsNil(last) || utils.IsNil(origin) {
			return true
		}
		res := handler(name, ver.GetValue(), origin, last)
		visitSpinBindings(res, func(name string, value T) {
			if !utils.IsNil(condition.spinReplaceFilter) && condition.spinReplaceFilter(value) {
				return
			}
			v := condition.CreateVariable(name, ver.GetLocal())
			condition.AssignVariable(v, value)
		})
		return true
	})
}

func (s *ScopedVersionedTable[T]) SetSpin(create func(string) T) {
	s.spin = true
	s.createEmptyPhi = create
}

func (s *ScopedVersionedTable[T]) SetSpinRaw(b bool) {
	s.spin = b
}
