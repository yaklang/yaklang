package ssautil

import (
	"fmt"
	"slices"
	"testing"
)

func collectConstInts(v value) []int {
	seen := map[int]bool{}
	var visit func(value)
	visit = func(x value) {
		switch a := x.(type) {
		case *phi:
			for _, e := range a.edge {
				visit(e)
			}
		case *constsIns:
			if n, ok := a.value.(int); ok {
				seen[n] = true
			}
		}
	}
	visit(v)
	out := make([]int, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func testScopeWrite(s ScopedVersionedTableIF[value], name string, n int, local bool) {
	s.AssignVariable(s.CreateVariable(name, local), NewConsts(n))
}

func testScopeStart(n int) ScopedVersionedTableIF[value] {
	s := NewRootVersionedTable[value]("", NewVersioned[value])
	testScopeWrite(s, "x", n, false)
	return s
}

func TestSSA02SecondConditionWrite(t *testing.T) {
	noop := func(ScopedVersionedTableIF[value]) {}
	same := func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] { return s }

	t.Run("no_else_second_condition_only", func(t *testing.T) {
		b := NewIfStmt(testScopeStart(0))
		b.BuildItem(noop, same)
		b.BuildItem(func(s ScopedVersionedTableIF[value]) { testScopeWrite(s, "x", 2, false) }, same)
		v := b.BuildFinish(GeneratePhi).ReadValue("x")
		got := collectConstInts(v)
		if !slices.Equal(got, []int{0, 2}) {
			t.Fatalf("expected reachable values [0 2], got %v (raw=%v)", got, v)
		}
	})

	t.Run("second_condition_and_body_write", func(t *testing.T) {
		b := NewIfStmt(testScopeStart(0))
		b.BuildItem(noop, same)
		b.BuildItem(
			func(s ScopedVersionedTableIF[value]) { testScopeWrite(s, "x", 2, false) },
			func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
				testScopeWrite(s, "x", 3, false)
				return s
			},
		)
		v := b.BuildFinish(GeneratePhi).ReadValue("x")
		got := collectConstInts(v)
		if !slices.Equal(got, []int{0, 2, 3}) {
			t.Fatalf("expected reachable values [0 2 3], got %v (raw=%v)", got, v)
		}
	})

	t.Run("with_empty_else_preserves_both_0_and_2", func(t *testing.T) {
		b := NewIfStmt(testScopeStart(0))
		b.BuildItem(noop, same)
		b.BuildItem(func(s ScopedVersionedTableIF[value]) { testScopeWrite(s, "x", 2, false) }, same)
		b.BuildElse(same)
		v := b.BuildFinish(GeneratePhi).ReadValue("x")
		got := collectConstInts(v)
		if !slices.Equal(got, []int{0, 2}) {
			t.Fatalf("with else expected reachable values [0 2], got %v (raw=%v)", got, v)
		}
	})
}

func TestSSA02ShadowIsolation(t *testing.T) {
	noop := func(ScopedVersionedTableIF[value]) {}
	b := NewIfStmt(testScopeStart(0))
	b.BuildItem(noop, func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
		testScopeWrite(s, "x", 9, true)
		return s
	})
	b.BuildElse(func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
		testScopeWrite(s, "x", 2, false)
		return s
	})
	v := b.BuildFinish(GeneratePhi).ReadValue("x")
	got := collectConstInts(v)
	if !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("local shadow leaked or outer missing: got %v want [0 2] (raw=%v)", got, v)
	}
}

func TestSSA02ConditionNestedCFGEndScope(t *testing.T) {
	same := func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] { return s }
	b := NewIfStmt(testScopeStart(0))
	b.BuildItem(func(cond ScopedVersionedTableIF[value]) {
		inner := NewIfStmt(cond)
		inner.BuildItem(func(ScopedVersionedTableIF[value]) {}, func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
			testScopeWrite(s, "x", 5, false)
			return s
		})
		end := inner.BuildFinish(GeneratePhi)
		b.SetConditionEndScope(end)
	}, same)
	v := b.BuildFinish(GeneratePhi).ReadValue("x")
	got := collectConstInts(v)
	if !slices.Equal(got, []int{0, 5}) {
		t.Fatalf("nested condition CFG effects lost: got %v want [0 5] (raw=%v)", got, v)
	}
}

func TestLoopConditionContinuation(t *testing.T) {
	loop := NewLoopStmt(testScopeStart(0), NewPhiValue)
	loop.SetCondition(func(entry ScopedVersionedTableIF[value]) {
		// A potentially throwing call advances the scope before assigning
		// its result. The condition's incoming phi still belongs to entry.
		entry.ReadValue("x")
		next := entry.CreateShadowScope()
		testScopeWrite(next, "x", 7, false)
		loop.SetConditionEndScope(next)
	})
	check := func(where string, s ScopedVersionedTableIF[value]) {
		t.Helper()
		if got := collectConstInts(s.ReadValue("x")); !slices.Equal(got, []int{7}) {
			t.Fatalf("%s lost assignment made by condition: %v", where, got)
		}
	}
	loop.SetBody(func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
		check("body", s)
		return s
	})
	loop.SetThird(func(s ScopedVersionedTableIF[value]) { check("latch", s) })
	check("exit", loop.Build(SpinHandler, GeneratePhi, GeneratePhi))
}

func TestSSA03BreakOnly(t *testing.T) {
	for _, post := range []bool{false, true} {
		t.Run(fmt.Sprintf("post=%t", post), func(t *testing.T) {
			b := NewLoopStmt(testScopeStart(0), NewPhiValue)
			b.SetCondition(func(s ScopedVersionedTableIF[value]) { s.ReadValue("x") })
			b.SetBody(func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
				testScopeWrite(s, "x", 7, false)
				b.Break(s)
				return s
			})
			calls := 0
			b.SetThird(func(s ScopedVersionedTableIF[value]) { calls++ })
			var end ScopedVersionedTableIF[value]
			if post {
				end = b.BuildPostTest(false, SpinHandler, GeneratePhi, GeneratePhi)
			} else {
				end = b.Build(SpinHandler, GeneratePhi, GeneratePhi)
			}
			if calls != 0 {
				t.Fatalf("latch third builder called %d times when body only breaks", calls)
			}
			got := collectConstInts(end.ReadValue("x"))
			if post {
				if !slices.Equal(got, []int{7}) {
					t.Fatalf("post-test break-only exit got %v want [7]", got)
				}
			} else {
				if !slices.Equal(got, []int{0, 7}) {
					t.Fatalf("pre-test break-only exit got %v want [0 7]", got)
				}
			}
		})
	}
}

func TestSSA03ContinueOrBreak(t *testing.T) {
	b := NewLoopStmt(testScopeStart(0), NewPhiValue)
	b.SetCondition(func(s ScopedVersionedTableIF[value]) { s.ReadValue("x") })
	b.SetBody(func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
		arm := s.CreateSubScope()
		testScopeWrite(arm, "x", 4, false)
		b.Continue(arm)
		testScopeWrite(s, "x", 7, false)
		b.Break(s)
		return s
	})
	thirdCalled := 0
	b.SetThird(func(s ScopedVersionedTableIF[value]) {
		thirdCalled++
		got := collectConstInts(s.ReadValue("x"))
		if !slices.Equal(got, []int{4}) {
			t.Fatalf("latch saw %v (raw=%v), want ONLY [4]", got, s.ReadValue("x"))
		}
	})
	end := b.Build(SpinHandler, GeneratePhi, GeneratePhi)
	if thirdCalled != 1 {
		t.Fatalf("expected thirdCalled=1, got %d", thirdCalled)
	}
	exitGot := collectConstInts(end.ReadValue("x"))
	if !slices.Contains(exitGot, 7) || !slices.Contains(exitGot, 0) {
		t.Fatalf("loop exit missing expected values 0/7: got %v", exitGot)
	}
}

func TestSSA03MultipleContinuesAndFallthrough(t *testing.T) {
	b := NewLoopStmt(testScopeStart(0), NewPhiValue)
	b.SetCondition(func(s ScopedVersionedTableIF[value]) { s.ReadValue("x") })
	b.SetBody(func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
		c1 := s.CreateSubScope()
		testScopeWrite(c1, "x", 4, false)
		b.Continue(c1)

		c2 := s.CreateSubScope()
		testScopeWrite(c2, "x", 5, false)
		b.Continue(c2)

		br := s.CreateSubScope()
		testScopeWrite(br, "x", 99, false)
		b.Break(br)

		testScopeWrite(s, "x", 6, false)
		return s
	})
	b.SetThird(func(s ScopedVersionedTableIF[value]) {
		got := collectConstInts(s.ReadValue("x"))
		if !slices.Equal(got, []int{4, 5, 6}) {
			t.Fatalf("latch saw %v, want [4 5 6] (must exclude break=99)", got)
		}
	})
	b.Build(SpinHandler, GeneratePhi, GeneratePhi)
}

func TestLoopExitCombinesCarriedAndConditionWrites(t *testing.T) {
	outer := testScopeStart(0)
	testScopeWrite(outer, "y", 0, true)
	loop := NewLoopStmt(outer, NewPhiValue)
	loop.SetCondition(func(entry ScopedVersionedTableIF[value]) {
		entry.ReadValue("x")
		afterFirstCall := entry.CreateShadowScope()
		testScopeWrite(afterFirstCall, "y", 7, false)
		loop.SetConditionEndScope(afterFirstCall.CreateShadowScope())
	})
	loop.SetBody(func(s ScopedVersionedTableIF[value]) ScopedVersionedTableIF[value] {
		testScopeWrite(s, "x", 1, false)
		return s
	})
	exit := loop.Build(SpinHandler, GeneratePhi, GeneratePhi)
	if got := collectConstInts(exit.ReadValue("x")); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("exit lost the initial or loop-carried value: %v", got)
	}
	if got := collectConstInts(exit.ReadValue("y")); !slices.Equal(got, []int{7}) {
		t.Fatalf("exit lost a write between calls: %v", got)
	}
}
