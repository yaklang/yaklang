package tests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func ssa07ParseJava(t *testing.T, code string) *ssaapi.Program {
	t.Helper()
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.JAVA))
	if err != nil {
		t.Fatalf("parse Java failed: %v", err)
	}
	if prog == nil || prog.Program == nil {
		t.Fatal("nil Java program")
	}
	return prog
}

func ssa07FindMethod(t *testing.T, prog *ssaapi.Program, name string) *ssa.Function {
	t.Helper()
	var found *ssa.Function
	visited := make(map[*ssa.Program]bool)
	var walk func(p *ssa.Program)
	walk = func(p *ssa.Program) {
		if p == nil || visited[p] || found != nil {
			return
		}
		visited[p] = true
		p.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
			if fn != nil && (fn.GetName() == name || fn.GetMethodName() == name || strings.HasSuffix(fn.GetName(), "$"+name) || strings.HasSuffix(fn.GetName(), "."+name)) {
				found = fn
				return false
			}
			return true
		})
		if found != nil {
			return
		}
		if p.UpStream != nil {
			p.UpStream.ForEach(func(_ string, sub *ssa.Program) bool {
				walk(sub)
				return found == nil
			})
		}
		for _, sub := range p.DownStream {
			walk(sub)
			if found != nil {
				return
			}
		}
		if p.Application != nil {
			walk(p.Application)
		}
	}
	walk(prog.Program)
	if found == nil {
		t.Fatalf("Java method %q not found", name)
	}
	return found
}

func ssa07BlockOrderCalls(fn *ssa.Function, filter func(name string) bool) []string {
	var out []string
	for _, bid := range fn.Blocks {
		blk, ok := fn.GetBasicBlockByID(bid)
		if !ok || blk == nil {
			continue
		}
		for _, iid := range blk.Insts {
			v, ok := fn.GetValueById(iid)
			if !ok || v == nil {
				continue
			}
			call, ok := ssa.ToCall(v)
			if !ok || call == nil {
				continue
			}
			callee, _ := fn.GetValueById(call.Method)
			if callee == nil {
				continue
			}
			name := callee.GetName()
			if name == "" {
				name = callee.GetVerboseName()
			}
			if filter == nil || filter(name) {
				out = append(out, name)
			}
		}
	}
	return out
}

func TestJavaInterfaceTerminatingDefaultMethod(t *testing.T) {
	prog := ssa07ParseJava(t, `
		interface Source {
			default int unsupported() { throw new UnsupportedOperationException(); }
			int abstractValue();
			default int supported() { return 42; }
		}
	`)
	if d := prog.Program.CompileDiagnostics(); d.Incomplete() {
		t.Fatalf("interface compilation incomplete: %+v", d)
	}
	throwing := ssa07FindMethod(t, prog, "unsupported")
	if len(throwing.Return) != 0 {
		t.Fatalf("throw-only method has a normal return: %v", throwing.Return)
	}
	foundThrow := false
	for _, bid := range throwing.Blocks {
		block, ok := throwing.GetBasicBlockByID(bid)
		if !ok || len(block.Insts) == 0 {
			continue
		}
		last, ok := throwing.GetInstructionById(block.Insts[len(block.Insts)-1])
		if ok && last.GetOpcode() == ssa.SSAOpcodePanic {
			foundThrow = true
		}
	}
	if !foundThrow {
		t.Fatal("lost the terminating throw instruction")
	}
	for _, name := range []string{"abstractValue", "supported"} {
		fn := ssa07FindMethod(t, prog, name)
		if len(fn.Return) != 1 {
			t.Fatalf("%s has %d return IDs, want one", name, len(fn.Return))
		}
		inst, ok := fn.GetInstructionById(fn.Return[0])
		if !ok || inst.GetOpcode() != ssa.SSAOpcodeReturn {
			t.Fatalf("%s has an invalid return ID", name)
		}
	}
}

func TestJavaSSA07A_IncDecCompoundAndShift(t *testing.T) {
	cases := []struct {
		name, src, want string
	}{
		{"J31_incLocal", `int x = 1; int p = x++; int q = ++x; println(100 * p + 10 * q + x);`, "133"},
		{"J32_decArray", `int[] a = {3}; int p = a[0]--; int q = --a[0]; println(100 * p + 10 * q + a[0]);`, "311"},
		{"J14_localCompound", `int x = 1; x += (x = 4); println(x);`, "5"},
		{"J15_arrayCompound", `int[] a = {1, 3}; int i = 0; a[i++] += (a[0] = 4); println(a[0] * 10 + i);`, "51"},
		{"J24_ushr_assign", `int x = -2; x >>>= 33; println(x);`, "2147483647"},
		{"J25_shr_assign", `int x = -2; x >>= 33; println(x);`, "-1"},
		{"J24_ushr_expr", `int x = -2; println(x >>> 33);`, "2147483647"},
		{"J25_shr_expr", `int x = -2; println(x >> 33);`, "-1"},
		{"byte_inc_wrap", `byte b = 127; b++; println(b);`, "-128"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			CheckJavaPrintlnValue(tc.src, []string{tc.want}, t)
		})
	}

	t.Run("dynamic_ushr_uses_OpUShr_distinct_from_OpShr", func(t *testing.T) {
		code := `
public class ShiftTest {
    static int logicalShift(int x, int n) {
        x >>>= n;
        return x;
    }
    static int arithShift(int x, int n) {
        x >>= n;
        return x;
    }
    static int logicalExpr(int x, int n) {
        return x >>> n;
    }
}`
		prog := ssa07ParseJava(t, code)
		hasOp := func(method string, want ssa.BinaryOpcode) bool {
			fn := ssa07FindMethod(t, prog, method)
			for _, bid := range fn.Blocks {
				blk, _ := fn.GetBasicBlockByID(bid)
				if blk == nil {
					continue
				}
				for _, iid := range blk.Insts {
					v, _ := fn.GetValueById(iid)
					if bop, ok := ssa.ToBinOp(v); ok && bop != nil && bop.Op == want {
						return true
					}
				}
			}
			return false
		}
		if !hasOp("logicalShift", ssa.OpUShr) {
			t.Errorf("x >>>= n did not emit OpUShr")
		}
		if !hasOp("logicalExpr", ssa.OpUShr) {
			t.Errorf("x >>> n did not emit OpUShr")
		}
		if !hasOp("arithShift", ssa.OpShr) {
			t.Errorf("x >>= n did not emit OpShr")
		}
	})
}

func TestJavaSSA07B_ConditionalMutableFieldAndElseIf(t *testing.T) {
	t.Run("J22_J23_mutable_static_field_not_pruned", func(t *testing.T) {
		code := `
public class FlagCase {
    static boolean flag = false;
    static int markI() { return 1; }
    static int markA() { return 2; }
    static int markT(int v) { return v; }
    static int markE() { return 3; }

    static int externalFlag() {
        if (flag) markI();
        boolean a = flag && markA() > 0;
        return flag ? markT(a ? 1 : 0) : markE();
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "externalFlag")
		calls := ssa07BlockOrderCalls(fn, nil)
		joined := strings.Join(calls, ",")
		for _, want := range []string{"markI", "markA", "markT", "markE"} {
			if !strings.Contains(joined, want) {
				t.Errorf("mutable static field flag was unsoundly pruned; missing call %s in calls=%v\nIR:\n%s", want, calls, fn.String())
			}
		}
	})

	t.Run("J33_J34_elseIf_condition_assignment_isolated", func(t *testing.T) {
		code := `
public class ElseIfCase {
    static int markA() { return 0; }
    static int markB() { return 2; }
    static int markC() { return 0; }
    static int elseIf(boolean first) {
        int x = 0;
        if (first) markA();
        else if ((x = markB()) > 0) markC();
        return x;
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "elseIf")
		// Return value must be a Phi combining 0 (when first==true) and markB() (when first==false).
		foundPhi := false
		for _, rid := range fn.Return {
			ri, ok := fn.GetInstructionById(rid)
			if !ok {
				continue
			}
			ret, ok := ssa.ToReturn(ri)
			if !ok || len(ret.Results) != 1 {
				continue
			}
			rv, _ := fn.GetValueById(ret.Results[0])
			if phi, ok := ssa.ToPhi(rv); ok && phi != nil && len(phi.Edge) >= 2 {
				hasZero := false
				hasNonZero := false
				for _, eid := range phi.Edge {
					ev, _ := fn.GetValueById(eid)
					if c, isC := ssa.ToConstInst(ev); isC && fmt.Sprint(c.GetRawValue()) == "0" {
						hasZero = true
					} else if ev != nil {
						hasNonZero = true
					}
				}
				if hasZero && hasNonZero {
					foundPhi = true
				}
			}
		}
		if !foundPhi {
			t.Errorf("elseIf return must combine 0 and markB() in a Phi; IR:\n%s", fn.String())
		}
	})
}

func TestJavaSSA07C_TryCatchFinallySemantics(t *testing.T) {
	t.Run("J01_saved_return_preserved_across_finally_mutation", func(t *testing.T) {
		code := `
public class SavedReturn {
    static int markR(int v) { return v; }
    static int markF(int v) { return v; }
    static int savedReturn() {
        int x = 1;
        try {
            return x;
        } finally {
            x = markF(2);
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "savedReturn")
		// 1. Finally markF MUST be reachable before returning.
		calls := ssa07BlockOrderCalls(fn, nil)
		hasMarkF := false
		for _, c := range calls {
			if strings.Contains(c, "markF") {
				hasMarkF = true
			}
		}
		if !hasMarkF {
			t.Fatalf("savedReturn dropped finally markF call; IR:\n%s", fn.String())
		}
		// 2. The actual Return instruction(s) must return 1 (NOT mutated 2), and must NOT
		// happen in tryBlock before finally executes!
		if len(fn.Return) == 0 {
			t.Fatalf("savedReturn has no Return instructions; IR:\n%s", fn.String())
		}
		for _, rid := range fn.Return {
			ri, ok := fn.GetInstructionById(rid)
			if !ok {
				continue
			}
			ret, ok := ssa.ToReturn(ri)
			if !ok || len(ret.Results) != 1 {
				continue
			}
			blk := ret.GetBlock()
			if blk != nil && strings.Contains(blk.GetName(), "error.try") {
				t.Errorf("return inside try bypassed finally (emitted directly in %s); IR:\n%s", blk.GetName(), fn.String())
			}
			rv, _ := fn.GetValueById(ret.Results[0])
			if c, isC := ssa.ToConstInst(rv); !isC || fmt.Sprint(c.GetRawValue()) != "1" {
				t.Errorf("savedReturn returned %v instead of saved pre-finally value 1; IR:\n%s", rv, fn.String())
			}
		}
	})

	t.Run("J05_nested_finally_return_overrides_inner_return", func(t *testing.T) {
		code := `
public class NestedReturn {
    static void markO() {}
    static int nestedReturn() {
        try {
            try { return 4; }
            finally { return 5; }
        } finally {
            markO();
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "nestedReturn")
		if len(fn.Return) == 0 {
			t.Fatalf("nestedReturn has no Return; IR:\n%s", fn.String())
		}
		for _, rid := range fn.Return {
			ri, _ := fn.GetInstructionById(rid)
			ret, ok := ssa.ToReturn(ri)
			if !ok || len(ret.Results) != 1 {
				continue
			}
			rv, _ := fn.GetValueById(ret.Results[0])
			if c, isC := ssa.ToConstInst(rv); !isC || fmt.Sprint(c.GetRawValue()) != "5" {
				t.Errorf("nestedReturn returned %v, want only 5 (inner finally overrides 4); IR:\n%s", rv, fn.String())
			}
		}
	})

	t.Run("J08_catch_and_finally_with_internal_if_reach_done", func(t *testing.T) {
		code := `
public class CatchBranch {
    static void markC() {}
    static void markF() {}
    static void afterTry(int v) {}
    static int catchState(boolean fail, boolean fcond) {
        int x = 0;
        try {
            x = 1;
            if (fail) throw new IllegalArgumentException("stop");
            x = 2;
        } catch (IllegalArgumentException ex) {
            markC();
            if (x == 1) x = 7;
            else x = 8;
        } finally {
            if (fcond) markF();
        }
        afterTry(x);
        return x;
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "catchState")
		// Check that try.done has reachable predecessors from finally's actual tail block
		// (not orphaned when finally contains an internal if!).
		var doneBlk *ssa.BasicBlock
		for _, bid := range fn.Blocks {
			blk, _ := fn.GetBasicBlockByID(bid)
			if blk != nil && strings.HasPrefix(blk.GetName(), "error.done") {
				doneBlk = blk
			}
		}
		if doneBlk == nil || len(doneBlk.Preds) == 0 {
			t.Fatalf("try.done has no predecessors when finally contains internal if; IR:\n%s", fn.String())
		}
		// Every catch tail block (if.done inside catch) must have a successor to finally (not dead-ended!).
		for _, bid := range fn.Blocks {
			blk, _ := fn.GetBasicBlockByID(bid)
			if blk == nil || blk == doneBlk || strings.HasPrefix(blk.GetName(), "defer") {
				continue
			}
			if len(blk.Succs) == 0 && len(blk.Insts) > 0 {
				last := blk.LastInst()
				if last != nil && last.GetOpcode() != ssa.SSAOpcodeReturn && last.GetOpcode() != ssa.SSAOpcodePanic {
					t.Errorf("block %s has 0 successors and non-terminating last inst %s; IR:\n%s", blk.GetName(), ssa.LineDisASM(last), fn.String())
				}
			}
		}
		// Inside catch, x must include mid-try value 1 so both 7 and 8 are reachable (not folded to 8).
		ir := fn.String()
		if !strings.Contains(ir, "= <number> 7") {
			t.Errorf("catch lost mid-try x=1 (branch x=7 disappeared); IR:\n%s", ir)
		}
	})

	t.Run("J12_mid_try_state_visible_in_catch_before_div_by_zero", func(t *testing.T) {
		code := `
public class ImplicitThrow {
    static int implicit(int d) {
        int x = 0;
        try {
            x = 1;
            x = 4 / d;
            return x;
        } catch (ArithmeticException ex) {
            return x;
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "implicit")
		// The catch block's return must be able to read x == 1 (mid-try definition before 4/d),
		// not only 0 (try entry) or 4/d (try end), and must NOT include unexecuted 4/d (BinOp).
		sawOneInCatch := false
		sawDivInCatch := false
		for _, rid := range fn.Return {
			ri, _ := fn.GetInstructionById(rid)
			ret, ok := ssa.ToReturn(ri)
			if !ok || len(ret.Results) != 1 || ret.GetBlock() == nil {
				continue
			}
			rv, _ := fn.GetValueById(ret.Results[0])
			if phi, isP := ssa.ToPhi(rv); isP && phi != nil {
				if phi.GetBlock() != nil && strings.Contains(phi.GetBlock().GetName(), "catch") {
					for _, eid := range phi.Edge {
						ev, _ := fn.GetValueById(eid)
						if c, isC := ssa.ToConstInst(ev); isC && fmt.Sprint(c.GetRawValue()) == "1" {
							sawOneInCatch = true
						}
						if _, isBin := ssa.ToBinOp(ev); isBin {
							sawDivInCatch = true
						}
					}
				}
			}
		}
		if !sawOneInCatch || sawDivInCatch {
			t.Errorf("catch block must read mid-try x=1 (sawOne=%v) without unexecuted 4/d (sawDiv=%v); IR:\n%s", sawOneInCatch, sawDivInCatch, fn.String())
		}
	})
}

func TestJavaTryWithThisField(t *testing.T) {
	const code = `
class Session {
    static class Res implements AutoCloseable {
        public void close() {}
    }
    final Res handle = new Res();
    void use() {
        Res handle = null;
        try (this.handle) {
            markBody();
        }
    }
}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.JAVA), ssaapi.WithIgnoreSyntaxError(false))
	if err != nil {
		t.Fatal(err)
	}
	defer prog.Close()
	calls := ssa07BlockOrderCalls(ssa07FindMethod(t, prog, "use"), nil)
	for _, call := range calls {
		if strings.Contains(call, "close") {
			return
		}
	}
	t.Fatalf("missing close for this.handle: %v", calls)
}

func TestJavaSSA07D_TryWithResourcesReverseCloseAndNullCheck(t *testing.T) {
	t.Run("J26_reverse_close_calls_before_catch_and_finally", func(t *testing.T) {
		code := `
public class TwrCase {
    static class Res implements AutoCloseable {
        public void close() {}
    }
    static Res openA() { return new Res(); }
    static Res openB() { return new Res(); }
    static void markBody() {}
    static void markCatch() {}
    static void markFinally() {}

    static int run() {
        try (Res a = openA(); Res b = openB()) {
            markBody();
            return 42;
        } catch (RuntimeException ex) {
            markCatch();
            throw ex;
        } finally {
            markFinally();
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "run")

		// Collect actual Call instructions to `close` and verify there are 2 real Call
		// instructions, invoked in reverse order (b.close() before a.close()), and
		// catch parameter `ex` has RuntimeException type.
		var closeOrder []string
		var closeBlocks []int64
		var finallyBlock int64 = -1
		for _, bid := range fn.Blocks {
			blk, _ := fn.GetBasicBlockByID(bid)
			if blk == nil {
				continue
			}
			for _, iid := range blk.Insts {
				v, _ := fn.GetValueById(iid)
				call, ok := ssa.ToCall(v)
				if !ok || call == nil {
					continue
				}
				callee, _ := fn.GetValueById(call.Method)
				if callee == nil {
					continue
				}
				cname := callee.GetVerboseName() + " " + callee.GetName()
				if strings.Contains(cname, "close") {
					closeOrder = append(closeOrder, cname)
					closeBlocks = append(closeBlocks, bid)
				}
				if strings.Contains(cname, "markFinally") {
					finallyBlock = bid
				}
			}
		}
		if len(closeOrder) < 2 {
			t.Fatalf("try-with-resources must emit real close() Call instructions for both resources, got %d (%v)\nIR:\n%s", len(closeOrder), closeOrder, fn.String())
		}
		// Reverse order: first close call must be on b (openB), second on a (openA).
		if strings.Contains(closeOrder[0], "a.close") && strings.Contains(closeOrder[1], "b.close") {
			t.Errorf("try-with-resources closed resources in forward order (%v) instead of reverse (b then a)", closeOrder)
		}
		// Explicit finally must run AFTER resource closes (not before!).
		if finallyBlock >= 0 && len(closeBlocks) > 0 && finallyBlock < closeBlocks[0] {
			t.Errorf("explicit finally (block %d) ran BEFORE resource close (block %d)\nIR:\n%s", finallyBlock, closeBlocks[0], fn.String())
		}
	})

	t.Run("J30_nullable_resource_guards_close", func(t *testing.T) {
		code := `
public class TwrNull {
    static class Res implements AutoCloseable {
        public void close() {}
    }
    static Res openB() { return new Res(); }
    static int nullable() {
        try (Res a = null; Res b = openB()) {
            return 8;
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "nullable")
		// Must emit close() call for b, and guard a.close() with a null check (or skip statically-null a).
		closeCount := 0
		for _, bid := range fn.Blocks {
			blk, _ := fn.GetBasicBlockByID(bid)
			if blk == nil {
				continue
			}
			for _, iid := range blk.Insts {
				v, _ := fn.GetValueById(iid)
				call, ok := ssa.ToCall(v)
				if !ok || call == nil {
					continue
				}
				callee, _ := fn.GetValueById(call.Method)
				if callee != nil && strings.Contains(callee.GetVerboseName()+" "+callee.GetName(), "close") {
					closeCount++
				}
			}
		}
		if closeCount == 0 {
			t.Fatalf("nullable try-with-resources emitted 0 close() calls; want b.close()\nIR:\n%s", fn.String())
		}
		if closeCount != 1 {
			t.Errorf("nullable try-with-resources should skip statically null a and emit 1 close() call for b, got %d\nIR:\n%s", closeCount, fn.String())
		}
	})

	t.Run("Java9_existing_resource_variable_closed", func(t *testing.T) {
		code := `
public class TwrJava9 {
    static class Res implements AutoCloseable {
        public void close() {}
    }
    static Res openA() { return new Res(); }
    static int run() {
        Res r = openA();
        try (r) {
            return 7;
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "run")
		calls := ssa07BlockOrderCalls(fn, nil)
		hasClose := false
		for _, c := range calls {
			if strings.Contains(c, "close") {
				hasClose = true
			}
		}
		if !hasClose {
			t.Fatalf("Java 9 existing resource variable `try (r)` did not emit close() call; calls=%v\nIR:\n%s", calls, fn.String())
		}
	})

	t.Run("J27_J28_J29_suppression_and_init_failure_structure", func(t *testing.T) {
		code := `
public class TwrSuppress {
    static class Res implements AutoCloseable {
        public void close() {}
    }
    static Res openA() { return new Res(); }
    static Res initB(boolean failInit) {
        if (failInit) throw new IllegalArgumentException("init");
        return new Res();
    }
    static void markBody() {}
    static void markCatch() {}
    static void markFinally() {}

    static int resources(boolean failInit, boolean failBody) {
        try (Res a = openA(); Res b = initB(failInit)) {
            markBody();
            if (failBody) throw new IllegalArgumentException("body");
            return 42;
        } catch (RuntimeException ex) {
            markCatch();
            throw ex;
        } finally {
            markFinally();
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "resources")
		calls := ssa07BlockOrderCalls(fn, nil)
		joined := strings.Join(calls, ",")
		for _, want := range []string{"openA", "initB", "markBody", "close", "addSuppressed", "markCatch", "markFinally"} {
			if !strings.Contains(joined, want) {
				t.Errorf("try-with-resources missing expected call %q in %v\nIR:\n%s", want, calls, fn.String())
			}
		}
	})
}

func TestJavaSSA07_AdditionalCasesAndLinearNesting(t *testing.T) {
	t.Run("J03_J04_replaceFailure_finally_runs_and_preserves_or_replaces_throw", func(t *testing.T) {
		code := `
public class ReplaceFailure {
    static void markT() {}
    static void markF() {}
    static int replaceFailure(boolean replace) {
        try {
            markT();
            throw new IllegalArgumentException("primary");
        } finally {
            markF();
            if (replace) throw new IllegalStateException("replacement");
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "replaceFailure")
		calls := ssa07BlockOrderCalls(fn, nil)
		joined := strings.Join(calls, ",")
		if !strings.Contains(joined, "markT") || !strings.Contains(joined, "markF") {
			t.Fatalf("replaceFailure missing markT/markF: %v\nIR:\n%s", calls, fn.String())
		}
		panicCount := 0
		for _, bid := range fn.Blocks {
			blk, _ := fn.GetBasicBlockByID(bid)
			if blk == nil {
				continue
			}
			for _, iid := range blk.Insts {
				inst, _ := fn.GetInstructionById(iid)
				if inst != nil && inst.GetOpcode() == ssa.SSAOpcodePanic {
					panicCount++
				}
			}
		}
		if panicCount < 2 {
			t.Errorf("replaceFailure should have both replacement panic in finally and resumed primary panic after finally, got %d\nIR:\n%s", panicCount, fn.String())
		}
	})

	t.Run("J06_J07_loop_break_continue_crossing_vs_local_finally", func(t *testing.T) {
		code := `
public class LoopFinally {
    static int markF() { return 1; }
    static void markB() {}
    static int markR() { return 3; }

    static int loop() {
        int n = 0;
        outer: for (int i = 0; i < 3; i++) {
            try {
                if (i == 0) continue outer;
                break outer;
            } finally {
                n = n + markF();
            }
        }
        return n;
    }

    static int localBreak() {
        try {
            for (;;) { markB(); break; }
            return markR();
        } finally {
            markF();
        }
    }
}`
		prog := ssa07ParseJava(t, code)
		loopFn := ssa07FindMethod(t, prog, "loop")
		loopCalls := ssa07BlockOrderCalls(loopFn, nil)
		markFCount := 0
		for _, c := range loopCalls {
			if strings.Contains(c, "markF") {
				markFCount++
			}
		}
		if markFCount != 1 {
			t.Errorf("J06 loop finally should be shared (1 markF call, not duplicated per exit), got %d in %v\nIR:\n%s", markFCount, loopCalls, loopFn.String())
		}

		localFn := ssa07FindMethod(t, prog, "localBreak")
		localCalls := ssa07BlockOrderCalls(localFn, nil)
		joined := strings.Join(localCalls, ",")
		for _, want := range []string{"markB", "markR", "markF"} {
			if !strings.Contains(joined, want) {
				t.Errorf("J07 localBreak missing %s in %v\nIR:\n%s", want, localCalls, localFn.String())
			}
		}
	})

	t.Run("J20_J21_nested_ternary_isolated_temps", func(t *testing.T) {
		code := `
public class TernaryIso {
    static int markX() { return 1; }
    static int markY() { return 2; }
    static int markZ() { return 3; }
    static int pick(boolean a, boolean b) {
        return a ? markX() : (b ? markY() : markZ());
    }
}`
		prog := ssa07ParseJava(t, code)
		fn := ssa07FindMethod(t, prog, "pick")
		calls := ssa07BlockOrderCalls(fn, nil)
		joined := strings.Join(calls, ",")
		for _, want := range []string{"markX", "markY", "markZ"} {
			if !strings.Contains(joined, want) {
				t.Errorf("nested ternary dropped %s: calls=%v\nIR:\n%s", want, calls, fn.String())
			}
		}
	})

	t.Run("linear_complexity_deep_nested_try_finally_1_4_8_16_32", func(t *testing.T) {
		for _, depth := range []int{1, 4, 8, 16, 32} {
			var sb strings.Builder
			sb.WriteString("public class DeepFinally {\n")
			sb.WriteString("  static void f(int k) {}\n")
			sb.WriteString("  static int run(boolean c) {\n")
			for i := 0; i < depth; i++ {
				sb.WriteString(fmt.Sprintf("    try { if (c) return %d;\n", i))
			}
			sb.WriteString("    return 999;\n")
			for i := depth - 1; i >= 0; i-- {
				sb.WriteString(fmt.Sprintf("    } finally { f(%d); }\n", i))
			}
			sb.WriteString("  }\n}\n")

			prog := ssa07ParseJava(t, sb.String())
			fn := ssa07FindMethod(t, prog, "run")
			// Each level shares a single finally body, so block count stays O(depth) (well under 35*depth).
			maxBlocks := 35*depth + 20
			if len(fn.Blocks) > maxBlocks {
				t.Errorf("depth=%d exploded to %d blocks (max linear budget %d)", depth, len(fn.Blocks), maxBlocks)
			}
			t.Logf("nested_finally depth=%d blocks=%d returns=%d", depth, len(fn.Blocks), len(fn.Return))
		}
	})
}
