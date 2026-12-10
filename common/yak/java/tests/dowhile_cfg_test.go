package tests

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func findJavaMethodFunc(t *testing.T, prog *ssaapi.Program, suffix string) *ssa.Function {
	t.Helper()
	var found *ssa.Function
	prog.Program.EachFunction(func(fn *ssa.Function) {
		if fn == nil || found != nil {
			return
		}
		if strings.Contains(fn.GetName(), suffix) {
			found = fn
		}
	})
	require.NotNil(t, found, "expected SSA function containing %q", suffix)
	return found
}

func findCallBlock(t *testing.T, fn *ssa.Function, calleeName string) (*ssa.BasicBlock, *ssa.Call) {
	t.Helper()
	for _, bid := range fn.Blocks {
		blk, ok := fn.GetBasicBlockByID(bid)
		if !ok || blk == nil {
			continue
		}
		for _, iid := range blk.Insts {
			inst, ok := fn.GetInstructionById(iid)
			if !ok || inst == nil {
				continue
			}
			if lz, ok := ssa.ToLazyInstruction(inst); ok && lz != nil {
				inst = lz.Self()
			}
			call, ok := ssa.ToCall(inst)
			if !ok || call == nil {
				continue
			}
			if strings.Contains(call.String(), calleeName) {
				return blk, call
			}
			if methodVal, ok := fn.GetValueById(call.Method); ok && methodVal != nil {
				if strings.Contains(methodVal.String(), calleeName) || strings.Contains(methodVal.GetName(), calleeName) {
					return blk, call
				}
			}
		}
	}
	t.Fatalf("call to %q not found in function %s", calleeName, fn.GetName())
	return nil, nil
}

func cfgBlockReaches(fn *ssa.Function, startID, targetID int64) bool {
	if fn == nil || startID <= 0 || targetID <= 0 {
		return false
	}
	seen := map[int64]bool{startID: true}
	queue := []int64{startID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == targetID {
			return true
		}
		blk, ok := fn.GetBasicBlockByID(cur)
		if !ok || blk == nil {
			continue
		}
		for _, succ := range blk.Succs {
			if !seen[succ] {
				seen[succ] = true
				queue = append(queue, succ)
			}
		}
	}
	return false
}

func findBlockLoopInst(fn *ssa.Function, blk *ssa.BasicBlock) *ssa.Loop {
	if fn == nil || blk == nil {
		return nil
	}
	for _, iid := range blk.Insts {
		inst, ok := fn.GetInstructionById(iid)
		if !ok || inst == nil {
			continue
		}
		if loop, ok := inst.(*ssa.Loop); ok && loop != nil {
			return loop
		}
	}
	return nil
}

func findBlocksByNameContains(fn *ssa.Function, substr string) []*ssa.BasicBlock {
	var out []*ssa.BasicBlock
	for _, bid := range fn.Blocks {
		blk, ok := fn.GetBasicBlockByID(bid)
		if !ok || blk == nil {
			continue
		}
		if strings.Contains(blk.GetName(), substr) {
			out = append(out, blk)
		}
	}
	return out
}

func TestJavaDoWhileCFG(t *testing.T) {
	t.Run("executes body at least once before checking false condition and exits to post-loop call", func(t *testing.T) {
		src := `
class DoWhileOnce {
    void run() {
        String state = "before";
        do {
            state = "inside";
            bodyCall(state);
        } while (false);
        afterCall(state);
    }
    void bodyCall(String s) {}
    void afterCall(String s) {}
}
`
		prog, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.JAVA))
		require.NoError(t, err)

		fn := findJavaMethodFunc(t, prog, "DoWhileOnce_run_")
		headers := findBlocksByNameContains(fn, ssa.LoopHeader)
		bodies := findBlocksByNameContains(fn, ssa.LoopBody)
		latches := findBlocksByNameContains(fn, ssa.LoopLatch)
		exits := findBlocksByNameContains(fn, ssa.LoopExit)
		require.Len(t, headers, 1)
		require.Len(t, bodies, 1)
		require.Len(t, latches, 1)
		require.Len(t, exits, 1)

		// Unconditional entry into loop body: no 0-iteration bypass to loop.exit.
		require.Equal(t, []int64{bodies[0].GetId()}, headers[0].Succs)

		// Post-test condition lives on latch and branches true -> body, false -> exit.
		loopInst := findBlockLoopInst(fn, latches[0])
		require.NotNil(t, loopInst, "expected Loop terminator on latch block")
		require.Equal(t, bodies[0].GetId(), loopInst.Body)
		require.Equal(t, exits[0].GetId(), loopInst.Exit)
		condVal, ok := fn.GetValueById(loopInst.Cond)
		require.True(t, ok)
		condConst, ok := ssa.ToConstInst(condVal)
		require.True(t, ok, "expected boolean constant false condition, got %s", condVal)
		require.Equal(t, false, condConst.GetRawValue())

		bodyBlk, _ := findCallBlock(t, fn, "bodyCall")
		afterBlk, _ := findCallBlock(t, fn, "afterCall")
		require.True(t, cfgBlockReaches(fn, bodies[0].GetId(), bodyBlk.GetId()))
		require.True(t, cfgBlockReaches(fn, bodyBlk.GetId(), latches[0].GetId()))
		require.True(t, cfgBlockReaches(fn, loopInst.Exit, afterBlk.GetId()))

		// Dataflow: body must run at least once so post-loop call never sees "before".
		afterVals, err := prog.SyntaxFlowWithError(`afterCall(* as $a)`)
		require.NoError(t, err)
		afterText := afterVals.GetValues("a").String()
		require.Contains(t, afterText, "inside")
		require.NotContains(t, afterText, "before")
	})

	t.Run("natural fallthrough and labelled continue converge at real condition branching true to body and false to exit", func(t *testing.T) {
		src := `
class LabelledDoWhileCFG {
    void run(boolean skip) {
        String state = "before";
        LOOP_1:
        do {
            inBody(state);
            if (skip) {
                state = "from-continue";
                continue LOOP_1;
            }
            state = "from-fallthrough";
        } while (again(state));
        afterLoop(state);
    }
    void inBody(String s) {}
    boolean again(String s) { return false; }
    void afterLoop(String s) {}
}
`
		prog, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.JAVA))
		require.NoError(t, err)

		fn := findJavaMethodFunc(t, prog, "LabelledDoWhileCFG_run_")
		headers := findBlocksByNameContains(fn, ssa.LoopHeader)
		bodies := findBlocksByNameContains(fn, ssa.LoopBody)
		exits := findBlocksByNameContains(fn, ssa.LoopExit)
		require.Len(t, headers, 1)
		require.Len(t, bodies, 1)
		require.Len(t, exits, 1)

		// Unconditional entry into body guarantees at least one iteration.
		require.Equal(t, []int64{bodies[0].GetId()}, headers[0].Succs)

		// The real condition call `again(state)` executes in the labelled latch block.
		againBlk, againCall := findCallBlock(t, fn, "again")
		require.Contains(t, againBlk.GetName(), ssa.LoopLatch+"-LOOP_1")
		// Both the `continue LOOP_1` path and natural fallthrough converge at latch.
		require.GreaterOrEqual(t, len(againBlk.Preds), 2,
			"expected both continue LOOP_1 and natural fallthrough to enter latch %s, got preds=%v",
			againBlk.GetName(), againBlk.Preds)

		// Latch terminates with Loop on the actual `again(...)` result:
		// true -> loop body, false -> loop exit -> afterLoop.
		loopInst := findBlockLoopInst(fn, againBlk)
		require.NotNil(t, loopInst, "expected Loop terminator on latch block %s", againBlk.GetName())
		require.Equal(t, againCall.GetId(), loopInst.Cond,
			"Loop guard must be driven by actual while condition `again(state)`")
		require.Equal(t, bodies[0].GetId(), loopInst.Body,
			"true branch of do-while condition must return to loop body")
		require.Equal(t, exits[0].GetId(), loopInst.Exit,
			"false branch of do-while condition must exit loop")

		bodyCallBlk, _ := findCallBlock(t, fn, "inBody")
		afterCallBlk, _ := findCallBlock(t, fn, "afterLoop")
		require.True(t, cfgBlockReaches(fn, loopInst.Body, bodyCallBlk.GetId()),
			"true branch must reach body call")
		require.True(t, cfgBlockReaches(fn, loopInst.Exit, afterCallBlk.GetId()),
			"false branch must reach post-loop call")

		// Dataflow:
		// - `again(state)` sees both continue and fallthrough states (never pre-loop "before").
		againVals, err := prog.SyntaxFlowWithError(`again(* as $c)`)
		require.NoError(t, err)
		againText := againVals.GetValues("c").String()
		require.Contains(t, againText, "from-continue")
		require.Contains(t, againText, "from-fallthrough")
		require.NotContains(t, againText, "before")

		// - `afterLoop(state)` receives states exiting via false branch (never "before").
		afterVals, err := prog.SyntaxFlowWithError(`afterLoop(* as $a)`)
		require.NoError(t, err)
		afterText := afterVals.GetValues("a").String()
		require.Contains(t, afterText, "from-continue")
		require.Contains(t, afterText, "from-fallthrough")
		require.NotContains(t, afterText, "before")

		// - `inBody(state)` sees initial "before" on 1st iteration plus back-edge states on 2nd+.
		bodyVals, err := prog.SyntaxFlowWithError(`inBody(* as $b)`)
		require.NoError(t, err)
		bodyText := bodyVals.GetValues("b").String()
		require.Contains(t, bodyText, "before")
		require.Contains(t, bodyText, "from-continue")
		require.Contains(t, bodyText, "from-fallthrough")
	})

	t.Run("nested loop continue outer reaches outer do-while condition while break outer bypasses it", func(t *testing.T) {
		src := `
class NestedLabelledDoWhile {
    void run(int n, boolean a, boolean b) {
        String state = "before";
        outer:
        do {
            for (int i = 0; i < n; i++) {
                if (a) {
                    state = "outer-continue";
                    continue outer;
                }
                if (b) {
                    state = "outer-break";
                    break outer;
                }
            }
            state = "outer-fallthrough";
        } while (keepGoing(state));
        afterOuter(state);
    }
    boolean keepGoing(String s) { return false; }
    void afterOuter(String s) {}
}
`
		prog, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.JAVA))
		require.NoError(t, err)

		fn := findJavaMethodFunc(t, prog, "NestedLabelledDoWhile_run_")
		keepBlk, keepCall := findCallBlock(t, fn, "keepGoing")
		afterBlk, _ := findCallBlock(t, fn, "afterOuter")
		require.Contains(t, keepBlk.GetName(), ssa.LoopLatch+"-outer")
		require.GreaterOrEqual(t, len(keepBlk.Preds), 2)

		loopInst := findBlockLoopInst(fn, keepBlk)
		require.NotNil(t, loopInst)
		require.Equal(t, keepCall.GetId(), loopInst.Cond)
		require.True(t, cfgBlockReaches(fn, loopInst.Exit, afterBlk.GetId()))

		keepVals, err := prog.SyntaxFlowWithError(`keepGoing(* as $k)`)
		require.NoError(t, err)
		keepText := keepVals.GetValues("k").String()
		require.Contains(t, keepText, "outer-continue")
		require.Contains(t, keepText, "outer-fallthrough")
		require.NotContains(t, keepText, "outer-break")
		require.NotContains(t, keepText, "before")

		afterVals, err := prog.SyntaxFlowWithError(`afterOuter(* as $a)`)
		require.NoError(t, err)
		afterText := afterVals.GetValues("a").String()
		require.Contains(t, afterText, "outer-continue")
		require.Contains(t, afterText, "outer-fallthrough")
		require.Contains(t, afterText, "outer-break")
		require.NotContains(t, afterText, "before")
	})

	t.Run("continue-only and break-only do-while bodies preserve exit reachability", func(t *testing.T) {
		src := `
class DoWhileTerminatedBody {
    void continueOrReturn(boolean c) {
        String state = "before";
        do {
            if (c) {
                state = "continued";
                continue;
            }
            return;
        } while (again(state));
        afterContinueOnly(state);
    }

    void unconditionalBreak() {
        String state = "before";
        do {
            state = "broke";
            break;
        } while (neverChecked(state));
        afterBreakOnly(state);
    }

    boolean again(String s) { return false; }
    boolean neverChecked(String s) { return true; }
    void afterContinueOnly(String s) {}
    void afterBreakOnly(String s) {}
}
`
		prog, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.JAVA))
		require.NoError(t, err)

		againVals, err := prog.SyntaxFlowWithError(`again(* as $c)`)
		require.NoError(t, err)
		require.Contains(t, againVals.GetValues("c").String(), "continued")
		require.NotContains(t, againVals.GetValues("c").String(), "before")

		afterContVals, err := prog.SyntaxFlowWithError(`afterContinueOnly(* as $a)`)
		require.NoError(t, err)
		require.Contains(t, afterContVals.GetValues("a").String(), "continued")
		require.NotContains(t, afterContVals.GetValues("a").String(), "before")

		afterBreakVals, err := prog.SyntaxFlowWithError(`afterBreakOnly(* as $b)`)
		require.NoError(t, err)
		require.Contains(t, afterBreakVals.GetValues("b").String(), "broke")
		require.NotContains(t, afterBreakVals.GetValues("b").String(), "before")
	})
}
