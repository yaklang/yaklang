package ssaapi

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4yak"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func ssa06YakExterns() map[string]any {
	return map[string]any{
		"planGate":   func() bool { return false },
		"planOther":  func() bool { return true },
		"planMark":   func() bool { return true },
		"planBool":   func(bool) {},
		"planFirst":  func() int { return 11 },
		"planSecond": func() int { return 22 },
		"planIndex":  func() int { return 0 },
		"planNext":   func() int { return 1 },
		"planPair":   func(int, int) {},
	}
}

func ssa06RunYakVM(t *testing.T, src string, g, h bool, want []string, pair *[2]int) {
	t.Helper()
	var got []string
	var result [2]int
	logCall := func(name string) { got = append(got, name) }
	engine := antlr4yak.New()
	engine.ImportLibs(map[string]any{
		"planGate":   func() bool { logCall("planGate"); return g },
		"planOther":  func() bool { logCall("planOther"); return h },
		"planMark":   func() bool { logCall("planMark"); return true },
		"planBool":   func(bool) { logCall("planBool") },
		"planFirst":  func() int { logCall("planFirst"); return 11 },
		"planSecond": func() int { logCall("planSecond"); return 22 },
		"planIndex":  func() int { logCall("planIndex"); return 0 },
		"planNext":   func() int { logCall("planNext"); return 1 },
		"planPair":   func(a, b int) { logCall("planPair"); result = [2]int{a, b} },
	})
	if err := engine.SafeEvalWithoutCache(context.Background(), src); err != nil {
		t.Fatalf("VM error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("VM calls %v, want %v", got, want)
	}
	if pair != nil && result != *pair {
		t.Fatalf("VM pair %v, want %v", result, *pair)
	}
}

func ssa06YakCall(t *testing.T, p *ssaapi.Program, name string) *ssaapi.Value {
	t.Helper()
	byID := make(map[int64]*ssaapi.Value)
	for _, v := range p.Ref(name).GetUsers() {
		if v != nil && v.IsCall() {
			byID[v.GetId()] = v
		}
	}
	if len(byID) != 1 {
		t.Fatalf("%s: need one static call, got %d", name, len(byID))
	}
	for _, v := range byID {
		return v
	}
	return nil
}

func ssa06TraceAcyclic(t *testing.T, fn *ssa.Function, names map[int64]string, input map[string]bool) []string {
	t.Helper()
	seen := make(map[int64]bool)
	var events []string
	pc := fn.EnterBlock
	for {
		if seen[pc] {
			t.Fatalf("unexpected cycle at block %d", pc)
		}
		seen[pc] = true
		b, ok := fn.GetBasicBlockByID(pc)
		if !ok || b == nil {
			t.Fatalf("missing block %d", pc)
		}
		for _, id := range b.Insts {
			if name, exists := names[id]; exists {
				events = append(events, name)
			}
		}
		switch len(b.Succs) {
		case 0:
			return events
		case 1:
			pc = b.Succs[0]
		case 2:
			branch, ok := ssa.ToIfInstruction(b.LastInst())
			if !ok || branch == nil {
				t.Fatalf("expected an If in block %d", pc)
			}
			guard, ok := input[names[branch.Cond]]
			if !ok {
				t.Fatalf("expected direct guard call, got cond %d in block %d", branch.Cond, pc)
			}
			pc = branch.False
			if guard {
				pc = branch.True
			}
		default:
			t.Fatalf("unexpected %d successors at %d", len(b.Succs), pc)
		}
	}
}

func TestSSA06YakShortCircuitAndAssignmentOrder(t *testing.T) {
	t.Run("short_circuit", func(t *testing.T) {
		for _, tc := range []struct {
			name, expr string
			markWhen   bool
			nested     bool
		}{
			{"and", "planGate() && planMark()", true, false},
			{"or", "planGate() || planMark()", false, false},
			{"ternary_true_control", "planGate() ? planMark() : false", true, false},
			{"ternary_false_control", "planGate() ? true : planMark()", false, false},
			{"nested", "planGate() && (planOther() || planMark())", true, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				src := "planBool(" + tc.expr + ")\n"
				ssatest.CheckTestCase(t, ssatest.TestCase{
					Code:        src,
					ExternValue: ssa06YakExterns(),
					Check: func(p *ssaapi.Program, _ []string) {
						sink := ssa06YakCall(t, p, "planBool")
						fn := sink.GetSSAInst().GetFunc()
						names := map[int64]string{sink.GetId(): "planBool"}
						for _, name := range []string{"planGate", "planMark", "planOther"} {
							if name == "planOther" && !tc.nested {
								continue
							}
							names[ssa06YakCall(t, p, name).GetId()] = name
						}
						for _, g := range []bool{false, true} {
							for _, h := range []bool{false, true} {
								if !tc.nested && h {
									continue
								}
								want := []string{"planGate"}
								if g == tc.markWhen {
									if tc.nested {
										want = append(want, "planOther")
									}
									if !tc.nested || !h {
										want = append(want, "planMark")
									}
								}
								want = append(want, "planBool")
								ssa06RunYakVM(t, src, g, h, want, nil)
								got := ssa06TraceAcyclic(t, fn, names, map[string]bool{"planGate": g, "planOther": h})
								if !reflect.DeepEqual(got, want) {
									t.Errorf("gate=%v other=%v: calls %v, want %v", g, h, got, want)
								}
							}
						}
					},
				})
			})
		}
	})

	t.Run("assignment_order_rhs_before_lhs", func(t *testing.T) {
		for _, tc := range []struct {
			name, stmt string
			want       []string
			pair       [2]int
		}{
			{"pure_indices_control", "a[0], a[1] = planFirst(), planSecond()", []string{"planFirst", "planSecond"}, [2]int{11, 22}},
			{"one", "a[planIndex()] = planFirst()", []string{"planFirst", "planIndex"}, [2]int{11, 20}},
			{"compound", "a[planIndex()] += planFirst()", []string{"planFirst", "planIndex"}, [2]int{21, 20}},
			{"two", "a[planIndex()], a[planNext()] = planFirst(), planSecond()", []string{"planFirst", "planSecond", "planIndex", "planNext"}, [2]int{11, 22}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				src := "a = [10, 20]\n" + tc.stmt + "\nplanPair(a[0], a[1])\n"
				ssatest.CheckTestCase(t, ssatest.TestCase{
					Code:        src,
					ExternValue: ssa06YakExterns(),
					Check: func(p *ssaapi.Program, _ []string) {
						sink := ssa06YakCall(t, p, "planPair")
						fn := sink.GetSSAInst().GetFunc()
						names := map[int64]string{sink.GetId(): "planPair"}
						for _, name := range tc.want {
							names[ssa06YakCall(t, p, name).GetId()] = name
						}
						want := append(append([]string{}, tc.want...), "planPair")
						ssa06RunYakVM(t, src, false, false, want, &tc.pair)
						got := ssa06TraceAcyclic(t, fn, names, nil)
						if !reflect.DeepEqual(got, want) {
							t.Fatalf("calls %v, want %v", got, want)
						}
					},
				})
			})
		}
	})

	t.Run("ordered_bindings_and_stateful_rhs", func(t *testing.T) {
		for _, tc := range []struct {
			name, code    string
			first, second int
		}{
			{"control", "a,b = 17,29", 17, 29},
			{"swap", "a,b = 17,29\na,b = b,a", 29, 17},
			{"unpack", "v = [23,41]\na,b = v", 23, 41},
			{"index_and_target_same_stmt", "i = 0\na = [10, 20]\ni, a[i] = 1, 77\na, b = a[0], a[1]", 77, 20},
			{"same_target_written_twice", "a = [10, 20]\na[0], a[0] = 31, 47\na, b = a[0], a[1]", 47, 20},
			{"overlap_mutable_unpack", "v = [23, 41]\nv[0], v[1] = v\na, b = v[0], v[1]", 23, 41},
			{"rhs_mutates_index", "k = 0\na = [10, 20]\nrhs = () => { k = 1; return 77 }\na[k] = rhs()\na, b = a[0], a[1]", 10, 77},
		} {
			t.Run(tc.name, func(t *testing.T) {
				src := tc.code + "\nplanPair(a,b)\n"
				ssatest.CheckTestCase(t, ssatest.TestCase{
					Code:        src,
					ExternValue: ssa06YakExterns(),
					Check: func(p *ssaapi.Program, _ []string) {
						ssa06RunYakVM(t, src, false, false, []string{"planPair"}, &[2]int{tc.first, tc.second})
						args := ssa06YakCall(t, p, "planPair").GetCallArgs()
						if len(args) != 2 {
							t.Fatalf("want two arguments, got %d", len(args))
						}
						for i, want := range []int{tc.first, tc.second} {
							arg := args[i]
							if arg == nil {
								t.Errorf("arg %d: got nil, want %d", i, want)
								continue
							}
							if arg.IsConstInst() {
								if fmt.Sprint(arg.GetConstValue()) != fmt.Sprint(want) {
									t.Errorf("arg %d: got const %v, want %d", i, arg.GetConstValue(), want)
								}
								continue
							}
							if arg.IsCall() {
								// Stateful RHS call result (e.g., rhs() returning 77): confirm return value reaches want.
								found := false
								for _, td := range arg.GetTopDefs() {
									if td != nil && td.IsConstInst() && fmt.Sprint(td.GetConstValue()) == fmt.Sprint(want) {
										found = true
									}
								}
								if !found {
									t.Errorf("arg %d: call %v TopDef did not contain %d", i, arg, want)
								}
								continue
							}
							t.Errorf("arg %d: got %v, want constant %d", i, arg, want)
						}
					},
				})
			})
		}
	})

	t.Run("nested_same_kind_short_circuit_and_non_bool", func(t *testing.T) {
		// Nested same-kind && and ternary with a user variable named and_expression
		// must not collide, and non-boolean operands preserve their original values.
		src := `
and_expression = 99
r1 = (planGate() && planOther()) && planMark()
r2 = planGate() ? (planOther() ? 11 : 22) : 33
r3 = "keep" || planMark()
planBool(r1)
planPair(and_expression, r2)
`
		ssatest.CheckTestCase(t, ssatest.TestCase{
			Code:        src,
			ExternValue: ssa06YakExterns(),
			Check: func(p *ssaapi.Program, _ []string) {
				pairArgs := ssa06YakCall(t, p, "planPair").GetCallArgs()
				if len(pairArgs) != 2 {
					t.Fatalf("expected 2 args to planPair, got %d", len(pairArgs))
				}
				if !pairArgs[0].IsConstInst() || fmt.Sprint(pairArgs[0].GetConstValue()) != "99" {
					t.Fatalf("user variable and_expression was clobbered: got %v, want 99", pairArgs[0])
				}
				// r3 = "keep" || planMark() must preserve the non-bool string operand
				// "keep" on the short-circuited true branch (not coerced to bool true).
				r3Vals := p.Ref("r3")
				if len(r3Vals) == 0 {
					t.Fatalf("missing r3")
				}
				r3Inst := r3Vals[0].GetSSAInst()
				if ci, ok := ssa.ToConstInst(r3Inst); ok {
					if fmt.Sprint(ci.GetRawValue()) != "keep" {
						t.Fatalf("non-bool || const: got %v, want keep", ci.GetRawValue())
					}
				} else if phi, ok := ssa.ToPhi(r3Inst); ok {
					hasKeep := false
					for _, eid := range phi.Edge {
						ev, ok := phi.GetValueById(eid)
						if ok {
							if ci, isC := ssa.ToConstInst(ev); isC && fmt.Sprint(ci.GetRawValue()) == "keep" {
								hasKeep = true
							}
						}
					}
					if !hasKeep {
						t.Fatalf("non-bool || phi did not preserve string operand \"keep\": %v", r3Vals[0])
					}
				} else {
					t.Fatalf("non-bool || unexpected value: got %v", r3Vals[0])
				}
			},
		})
	})

	t.Run("recursive_anon_and_determinism_20x", func(t *testing.T) {
		src := `
fact = (n) => {
	if n <= 1 {
		return 1
	}
	return n * fact(n - 1)
}
res = fact(5)
planPair(res, 1)
`
		var firstSig string
		for iter := 0; iter < 20; iter++ {
			ssatest.CheckTestCase(t, ssatest.TestCase{
				Code:        src,
				ExternValue: ssa06YakExterns(),
				Check: func(p *ssaapi.Program, _ []string) {
					pairCall := ssa06YakCall(t, p, "planPair")
					fn := pairCall.GetSSAInst().GetFunc()
					sig := fmt.Sprintf("blocks=%d", len(fn.Blocks))
					for _, bid := range fn.Blocks {
						blk, ok := fn.GetBasicBlockByID(bid)
						if !ok || blk == nil {
							t.Fatalf("missing block %d", bid)
						}
						sig += fmt.Sprintf("|%d:%d:%d", len(blk.Preds), len(blk.Succs), len(blk.Insts))
					}
					if iter == 0 {
						firstSig = sig
					} else if sig != firstSig {
						t.Fatalf("iter %d nondeterministic structure: got %s, want %s", iter, sig, firstSig)
					}
				},
			})
		}
	})
}
