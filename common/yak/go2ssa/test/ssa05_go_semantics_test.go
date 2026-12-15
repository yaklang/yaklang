package test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func ssa05ParseGo(t *testing.T, code string) *ssaapi.Program {
	t.Helper()
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.GO))
	if err != nil {
		t.Fatalf("parse Go failed: %v", err)
	}
	if prog == nil || prog.Program == nil {
		t.Fatal("nil Go program")
	}
	return prog
}

func ssa05CheckGoProject(t *testing.T, files map[string]string, check func(*ssaapi.Program)) {
	t.Helper()
	fs := filesys.NewVirtualFs()
	for name, content := range files {
		fs.AddFile(name, content)
	}
	ssatest.CheckWithFS(fs, t, func(programs ssaapi.Programs) error {
		if len(programs) == 0 {
			t.Fatal("no Go programs compiled")
		}
		check(programs[0])
		return nil
	}, ssaapi.WithLanguage(ssaconfig.GO))
}

func ssa05FindFunc(t *testing.T, prog *ssaapi.Program, name string) *ssa.Function {
	t.Helper()
	for _, v := range prog.Ref(name) {
		if v == nil {
			continue
		}
		if fn, ok := ssa.ToFunction(v.GetSSAInst()); ok && fn != nil {
			return fn
		}
	}
	t.Fatalf("function %q not found", name)
	return nil
}

func ssa05CallArgs(t *testing.T, prog *ssaapi.Program, callee string) [][]*ssaapi.Value {
	t.Helper()
	var out [][]*ssaapi.Value
	seen := make(map[int64]bool)
	for _, u := range prog.Ref(callee).GetUsers() {
		if u == nil || !u.IsCall() || seen[u.GetId()] {
			continue
		}
		seen[u.GetId()] = true
		out = append(out, u.GetCallArgs())
	}
	return out
}

func ssa05StaticCallCount(prog *ssaapi.Program, callee string) int {
	ids := make(map[int64]bool)
	for _, u := range prog.Ref(callee).GetUsers() {
		if u != nil && u.IsCall() {
			ids[u.GetId()] = true
		}
	}
	return len(ids)
}

func ssa05ConstString(v *ssaapi.Value) (string, bool) {
	if v == nil || !v.IsConstInst() {
		return "", false
	}
	return fmt.Sprint(v.GetConstValue()), true
}

func TestGoSourceSemantics(t *testing.T) {
	t.Run("PartA_ShortCircuitControlFlow", func(t *testing.T) {
		code := `package main

func mark1(v bool) bool { return v }
func mark2(v bool) bool { return v }
func mark3(v bool) bool { return v }
func sinkBool(v bool) {}

func logic(a, b, c bool) {
	r := mark1(a) && mark2(b) || mark3(c)
	sinkBool(r)
}
func main() {}
`
		prog := ssa05ParseGo(t, code)
		fn := ssa05FindFunc(t, prog, "logic")

		callNames := make(map[int64]string)
		for _, name := range []string{"mark1", "mark2", "mark3", "sinkBool"} {
			for _, u := range prog.Ref(name).GetUsers() {
				if u != nil && u.IsCall() && u.GetSSAInst().GetFunc() == fn {
					callNames[u.GetId()] = name
				}
			}
		}

		trace := func(a, b, c bool) []string {
			vals := map[string]bool{"mark1": a, "mark2": b, "mark3": c}
			var events []string
			seen := make(map[int64]bool)
			pc := fn.EnterBlock
			for {
				if seen[pc] {
					t.Fatalf("unexpected cycle at block %d", pc)
				}
				seen[pc] = true
				blk, ok := fn.GetBasicBlockByID(pc)
				if !ok || blk == nil {
					t.Fatalf("missing block %d", pc)
				}
				for _, id := range blk.Insts {
					if name, exists := callNames[id]; exists {
						events = append(events, name)
					}
				}
				switch len(blk.Succs) {
				case 0:
					return events
				case 1:
					pc = blk.Succs[0]
				case 2:
					br, ok := ssa.ToIfInstruction(blk.LastInst())
					if !ok || br == nil {
						t.Fatalf("expected If terminator in block %d", pc)
					}
					var guard bool
					if name, ok := callNames[br.Cond]; ok {
						guard = vals[name]
					} else if phi, ok := ssa.ToPhi(func() ssa.Instruction {
						v, _ := fn.GetValueById(br.Cond)
						return v
					}()); ok && phi != nil {
						// Result of `mark1(a) && mark2(b)` is `a && b`.
						guard = a && b
					} else {
						t.Fatalf("unrecognized branch cond %d in block %d", br.Cond, pc)
					}
					if guard {
						pc = br.True
					} else {
						pc = br.False
					}
				default:
					t.Fatalf("unexpected %d successors in block %d", len(blk.Succs), pc)
				}
			}
		}

		cases := []struct {
			name    string
			a, b, c bool
			want    []string
		}{
			{"L13", false, true, true, []string{"mark1", "mark3", "sinkBool"}},
			{"L12", true, true, false, []string{"mark1", "mark2", "sinkBool"}},
			{"L123", true, false, false, []string{"mark1", "mark2", "mark3", "sinkBool"}},
			{"L13F", false, false, false, []string{"mark1", "mark3", "sinkBool"}},
		}
		for _, tc := range cases {
			got := trace(tc.a, tc.b, tc.c)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s: got calls %v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("PartA_ConstantSkipsPanic", func(t *testing.T) {
		code := `package main
func boom() bool { panic("unreachable"); return true }
func sink(bool) {}
func subject() {
	sink(false && boom())
	sink(true || boom())
}
func main() {}
`
		prog := ssa05ParseGo(t, code)
		if got := ssa05StaticCallCount(prog, "boom"); got != 0 {
			t.Fatalf("constant short-circuit should skip boom(), got %d calls", got)
		}
	})

	t.Run("PartB_LocationsAndSingleEval", func(t *testing.T) {
		code := `package main
func idx() int { return 0 }
func rhs() int { return 4 }
func sink3(a, b, c int) {}
func sink2(a, b int) {}

func incSingleEval() {
	a := []int{10, 20, 30}
	a[idx()]++
	sink3(a[0], a[1], a[2])
}

func assignAndSwap() {
	a := []int{10, 20, 30}
	i := 0
	i, a[i] = 1, 42
	sink3(i, a[0], a[1])
	x, y := 2, 5
	x, y = y, x
	sink2(x, y)
}

func pointerInc() {
	x := 7
	p := &x
	(*p)++
	sink2(x, *p)
}
func main() {}
`
		prog := ssa05ParseGo(t, code)
		if got := ssa05StaticCallCount(prog, "idx"); got != 1 {
			t.Errorf("a[idx()]++ evaluated idx() %d times, want 1", got)
		}
		// Check ASSIGN (i=1, a[0]=42, a[1]=20) and SWAP (x=5, y=2) and PTR_INC (8, 8).
		fnAssign := ssa05FindFunc(t, prog, "assignAndSwap")
		foundAssign, foundSwap := false, false
		for _, u := range prog.Ref("sink3").GetUsers() {
			if u.IsCall() && u.GetSSAInst().GetFunc() == fnAssign {
				args := u.GetCallArgs()
				v0, _ := ssa05ConstString(args[0])
				v1, _ := ssa05ConstString(args[1])
				v2, _ := ssa05ConstString(args[2])
				if v0 != "1" || v1 != "42" || v2 != "20" {
					t.Errorf("ASSIGN got (%s, %s, %s), want (1, 42, 20)", v0, v1, v2)
				}
				foundAssign = true
			}
		}
		if !foundAssign {
			t.Error("missing sink3 call in assignAndSwap")
		}
		for _, u := range prog.Ref("sink2").GetUsers() {
			if u.IsCall() && u.GetSSAInst().GetFunc() == fnAssign {
				args := u.GetCallArgs()
				v0, _ := ssa05ConstString(args[0])
				v1, _ := ssa05ConstString(args[1])
				if v0 != "5" || v1 != "2" {
					t.Errorf("SWAP got (%s, %s), want (5, 2)", v0, v1)
				}
				foundSwap = true
			}
		}
		if !foundSwap {
			t.Error("missing sink2 call in assignAndSwap")
		}
		fnPtr := ssa05FindFunc(t, prog, "pointerInc")
		foundPtr := false
		for _, u := range prog.Ref("sink2").GetUsers() {
			if u.IsCall() && u.GetSSAInst().GetFunc() == fnPtr {
				args := u.GetCallArgs()
				v0, _ := ssa05ConstString(args[0])
				v1, _ := ssa05ConstString(args[1])
				if v0 != "8" || v1 != "8" {
					t.Errorf("PTR_INC got (%s, %s), want (8, 8)", v0, v1)
				}
				foundPtr = true
			}
		}
		if !foundPtr {
			t.Error("missing sink2 call in pointerInc")
		}
	})

	t.Run("PartC_CommaOkAndNonMutatingTypeAssert", func(t *testing.T) {
		code := `package main
func sinkPresent(v int, ok bool) {}
func sinkAbsent(v int, ok bool) {}
func sinkAssert(n int, ok bool, orig any) {}
func sinkChanVal(n int, ok bool) {}
func sinkChanClosed(n int, ok bool) {}

func multi() {
	m := map[string]int{"present": 0}
	v, ok := m["present"]
	sinkPresent(v, ok)
	v, ok = m["absent"]
	sinkAbsent(v, ok)

	var it any = "s"
	n, ok := it.(int)
	sinkAssert(n, ok, it)

	ch := make(chan int, 1)
	ch <- 0
	close(ch)
	n, ok = <-ch
	sinkChanVal(n, ok)
	n, ok = <-ch
	sinkChanClosed(n, ok)
}
func main() {}
`
		prog := ssa05ParseGo(t, code)

		checkPair := func(sink, wantV, wantOK string) {
			calls := ssa05CallArgs(t, prog, sink)
			if len(calls) != 1 || len(calls[0]) < 2 {
				t.Fatalf("%s: expected 1 call with >=2 args, got %d", sink, len(calls))
			}
			v, okV := ssa05ConstString(calls[0][0])
			okStr, okB := ssa05ConstString(calls[0][1])
			if !okV || v != wantV || !okB || okStr != wantOK {
				t.Errorf("%s: got (%v, %v), want (%s, %s)", sink, calls[0][0], calls[0][1], wantV, wantOK)
			}
		}

		checkPair("sinkPresent", "0", "true")
		checkPair("sinkAbsent", "0", "false")
		checkPair("sinkChanClosed", "0", "false")

		// CHANVALUE: receive from buffered channel yields the sent value (0) and ok=true.
		chanValCalls := ssa05CallArgs(t, prog, "sinkChanVal")
		if len(chanValCalls) != 1 || len(chanValCalls[0]) < 2 {
			t.Fatalf("sinkChanVal: expected 1 call with >=2 args, got %d", len(chanValCalls))
		}
		chanOK, okB := ssa05ConstString(chanValCalls[0][1])
		if !okB || chanOK != "true" {
			t.Errorf("sinkChanVal ok: got %v, want true", chanValCalls[0][1])
		}
		if vStr, okV := ssa05ConstString(chanValCalls[0][0]); !okV || vStr != "0" {
			// Also accept UnOp(OpChan) whose Message is OpSend(..., 0).
			uop, isUnOp := ssa.ToUnOp(chanValCalls[0][0].GetSSAInst())
			if !isUnOp || uop == nil || uop.Op != ssa.OpChan || uop.Message <= 0 {
				t.Errorf("sinkChanVal val: got %v, want 0 or OpChan with Message=send(0)", chanValCalls[0][0])
			} else if msg, ok := uop.GetValueById(uop.Message); !ok || msg == nil {
				t.Errorf("sinkChanVal Message %d unresolved", uop.Message)
			} else if send, ok := ssa.ToBinOp(msg); !ok || send.Op != ssa.OpSend {
				t.Errorf("sinkChanVal Message unexpected: %v", msg)
			} else if sentVal, ok := send.GetValueById(send.Y); !ok {
				t.Errorf("sinkChanVal send payload unresolved")
			} else if c, ok := ssa.ToConstInst(sentVal); !ok || fmt.Sprint(c.GetRawValue()) != "0" {
				t.Errorf("sinkChanVal sent payload: got %v, want 0", sentVal)
			}
		}

		assertCalls := ssa05CallArgs(t, prog, "sinkAssert")
		if len(assertCalls) != 1 || len(assertCalls[0]) != 3 {
			t.Fatalf("sinkAssert: expected 1 call with 3 args, got %d", len(assertCalls))
		}
		nStr, _ := ssa05ConstString(assertCalls[0][0])
		okStr, _ := ssa05ConstString(assertCalls[0][1])
		origStr, _ := ssa05ConstString(assertCalls[0][2])
		origVal, _ := assertCalls[0][2].GetSSAInst().(ssa.Value)
		if nStr != "0" || okStr != "false" || origStr != "s" {
			t.Errorf("ASSERT got (n=%v, ok=%v, orig=%v), want (0, false, s)", assertCalls[0][0], assertCalls[0][1], assertCalls[0][2])
		}
		if origVal != nil && origVal.GetType() != nil && origVal.GetType().GetTypeKind() == ssa.NumberTypeKind {
			t.Errorf("ASSERT mutated original interface value type to number: %v", origVal.GetType())
		}
	})

	t.Run("PartC_NoBroadcastArityMismatch", func(t *testing.T) {
		code := `package main
func sink2(a, b int) {}
func bad() {
	a, b := 42
	sink2(a, b)
}
func main() {}
`
		prog := ssa05ParseGo(t, code)
		calls := ssa05CallArgs(t, prog, "sink2")
		if len(calls) != 1 || len(calls[0]) != 2 {
			t.Fatalf("expected sink2 call")
		}
		if bStr, ok := ssa05ConstString(calls[0][1]); ok && bStr == "42" {
			t.Errorf("arity mismatch must NOT broadcast 42 to b, got %v", calls[0][1])
		}
	})

	t.Run("PartC_ShortVarDeclSameAndInnerScope", func(t *testing.T) {
		code := `package main
func sinkSame(p, x, y int) {}
func sinkInner(p, x, y int) {}
func sinkOuter(p, x, y int) {}

func scope() {
	x := 3
	p := &x
	x, y := x+1, x
	sinkSame(*p, x, y)
	{
		x, y := x+10, y+10
		sinkInner(*p, x, y)
	}
	sinkOuter(*p, x, y)
}
func main() {}
`
		prog := ssa05ParseGo(t, code)
		checkTriple := func(sink, w0, w1, w2 string) {
			calls := ssa05CallArgs(t, prog, sink)
			if len(calls) != 1 || len(calls[0]) != 3 {
				t.Fatalf("%s: expected 1 call with 3 args", sink)
			}
			a0, _ := ssa05ConstString(calls[0][0])
			a1, _ := ssa05ConstString(calls[0][1])
			a2, _ := ssa05ConstString(calls[0][2])
			if a0 != w0 || a1 != w1 || a2 != w2 {
				t.Errorf("%s: got (%v, %v, %v), want (%s, %s, %s)", sink, calls[0][0], calls[0][1], calls[0][2], w0, w1, w2)
			}
		}
		checkTriple("sinkSame", "4", "4", "3")
		checkTriple("sinkInner", "4", "14", "13")
		checkTriple("sinkOuter", "4", "4", "3")
	})

	t.Run("PartD_ForRangeSuccessEdgeAndExpressionList", func(t *testing.T) {
		code := `package main
func idx() int { return 0 }
func sinkKV(k, v int) {}

func rangedAssign(src []int) {
	k, v := 9, 99
	for k, v = range src {
	}
	sinkKV(k, v)
}

func rangedIndexLHS(src []int) {
	a := []int{0, 0}
	var v int
	for a[idx()], v = range src {
		_ = v
	}
	sinkKV(a[0], v)
}
func main() {}
`
		prog := ssa05ParseGo(t, code)

		// 1. In rangedAssign: k and v after the loop MUST preserve initial 9 and 99
		// on the 0-iteration path (not overwritten in loop condition) AND include
		// the Next key/field from the body iteration edge (not stuck purely at 9, 99).
		fn := ssa05FindFunc(t, prog, "rangedAssign")
		var sinkCall *ssaapi.Value
		for _, u := range prog.Ref("sinkKV").GetUsers() {
			if u.IsCall() && u.GetSSAInst().GetFunc() == fn {
				sinkCall = u
				break
			}
		}
		if sinkCall == nil {
			t.Fatal("missing sinkKV in rangedAssign")
		}
		args := sinkCall.GetCallArgs()
		for i, wantInit := range []string{"9", "99"} {
			phi, isPhi := ssa.ToPhi(args[i].GetSSAInst())
			if !isPhi || phi == nil {
				t.Errorf("rangedAssign arg %d: expected phi combining init %s and loop body assign, got %v", i, wantInit, args[i])
				continue
			}
			hasInit := false
			hasNonInit := false
			for _, eid := range phi.Edge {
				ev, ok := phi.GetValueById(eid)
				if !ok || ev == nil {
					continue
				}
				if c, ok := ssa.ToConstInst(ev); ok && fmt.Sprint(c.GetRawValue()) == wantInit {
					hasInit = true
				} else {
					hasNonInit = true
				}
			}
			if !hasInit || !hasNonInit {
				t.Errorf("rangedAssign arg %d phi missing init=%v or bodyUpdate=%v: %s", i, hasInit, hasNonInit, ssa.LineDisASM(phi))
			}
		}

		// 2. In rangedIndexLHS: idx() MUST be inside the loop body block (strictly
		// after the loop condition/header), NOT inside the header block!
		fnIdx := ssa05FindFunc(t, prog, "rangedIndexLHS")
		var loopHeaderID int64 = -1
		for _, bid := range fnIdx.Blocks {
			blk, _ := fnIdx.GetBasicBlockByID(bid)
			if blk == nil {
				continue
			}
			for _, iid := range blk.Insts {
				inst, _ := fnIdx.GetValueById(iid)
				if inst != nil && inst.GetOpcode() == ssa.SSAOpcodeLoop {
					loopHeaderID = bid
				}
			}
		}
		var idxBlockID int64 = -1
		for _, u := range prog.Ref("idx").GetUsers() {
			if u.IsCall() && u.GetSSAInst().GetFunc() == fnIdx {
				idxBlockID = u.GetSSAInst().GetBlock().GetId()
			}
		}
		if idxBlockID == -1 {
			t.Fatal("for a[idx()], v = range src dropped idx() completely (ExpressionList ignored)")
		}
		if idxBlockID == loopHeaderID {
			t.Errorf("for a[idx()], v = range src evaluated idx() in loop header block %d instead of body edge", loopHeaderID)
		}
	})

	t.Run("PartD_ForRangeGoVersionBinding", func(t *testing.T) {
		src := `package main
func takePtr(p *int) {}
func fresh(src []int) {
	for _, x := range src {
		takePtr(&x)
	}
}
func main() {}
`
		for _, tc := range []struct {
			name      string
			goMod     string
			wantLocal bool
		}{
			{"go122_per_iter", "module example.com/test\n\ngo 1.22\n", true},
			{"go121_shared", "module example.com/test\n\ngo 1.21\n", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ssa05CheckGoProject(t, map[string]string{
					"go.mod":  tc.goMod,
					"main.go": src,
				}, func(prog *ssaapi.Program) {
					fn := ssa05FindFunc(t, prog, "fresh")
					var ptrCall *ssa.Call
					for _, u := range prog.Ref("takePtr").GetUsers() {
						if u.IsCall() && u.GetSSAInst().GetFunc() == fn {
							ptrCall, _ = ssa.ToCall(u.GetSSAInst())
						}
					}
					if ptrCall == nil || len(ptrCall.Args) != 1 {
						t.Fatalf("missing takePtr call in fresh")
					}
					argVal, _ := fn.GetValueById(ptrCall.Args[0])
					if argVal == nil {
						t.Fatalf("missing &x arg")
					}
					// In Go 1.21 (shared loop var), `x` is declared ONCE in `loop.header`
					// and carried across iterations via a header PHI in `loop.condition`.
					// In Go 1.22+ (per-iteration loop var), `x` is created fresh inside
					// `loop.body`, so `loop.condition` has NO header PHI for `x`.
					hasHeaderPhi := false
					for _, bid := range fn.Blocks {
						blk, _ := fn.GetBasicBlockByID(bid)
						if blk == nil || len(blk.Insts) == 0 {
							continue
						}
						last := blk.LastInst()
						if last == nil || last.GetOpcode() != ssa.SSAOpcodeLoop {
							continue
						}
						for _, iid := range append(append([]int64{}, blk.Phis...), blk.Insts...) {
							inst, _ := fn.GetValueById(iid)
							if phi, ok := ssa.ToPhi(inst); ok && phi != nil && len(phi.Edge) >= 2 {
								hasHeaderPhi = true
							}
						}
					}
					if tc.wantLocal && hasHeaderPhi {
						t.Errorf("go 1.22: expected per-iteration body-local x (no loop-header phi), got:\n%s", fn.String())
					}
					if !tc.wantLocal && !hasHeaderPhi {
						t.Errorf("go 1.21: expected shared outer loop-var x (header phi in loop.condition), got:\n%s", fn.String())
					}
				})
			})
		}
	})
}
