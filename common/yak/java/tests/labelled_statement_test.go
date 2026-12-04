package tests

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestJavaLabelledStatementsEmitSSA(t *testing.T) {
	t.Run("labelled switch emits body and merges labelled break with normal exit", func(t *testing.T) {
		src := `
class LabelledSwitchSample {
    void run(int a, int b) {
        String out = "init";
        SWITCH_1:
        switch (a) {
        case 1:
            switch (b) {
            case 2:
                out = "from-nested-break";
                insideNested("nested-hit");
                break SWITCH_1;
            default:
                out = "from-inner-default";
                break;
            }
            afterInner(out);
            break;
        default:
            out = "from-outer-default";
            break;
        }
        sink(out);
    }
    void insideNested(String s) {}
    void afterInner(String s) {}
    void sink(String s) {}
}
`
		prog, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.JAVA))
		require.NoError(t, err)

		nestedVals, err := prog.SyntaxFlowWithError(`insideNested(* as $a)`)
		require.NoError(t, err)
		require.Contains(t, nestedVals.GetValues("a").String(), "nested-hit")

		sinkVals, err := prog.SyntaxFlowWithError(`sink(* as $a)`)
		require.NoError(t, err)
		sinkText := sinkVals.GetValues("a").String()
		require.Contains(t, sinkText, "from-nested-break")
		require.Contains(t, sinkText, "from-outer-default")
	})

	t.Run("labelled break matches exact label name without prefix collision", func(t *testing.T) {
		src := `
class PrefixLabelCollision {
    void run(int a, int b) {
        String marker = "start";
        SWITCH_1:
        switch (a) {
        case 1:
            SWITCH_10:
            switch (b) {
            case 2:
                marker = "escaped-outer";
                break SWITCH_1;
            default:
                marker = "inner-only";
                break SWITCH_10;
            }
            afterInnerSwitch(marker);
            break;
        default:
            break;
        }
        afterOuterSwitch(marker);
    }
    void afterInnerSwitch(String s) {}
    void afterOuterSwitch(String s) {}
}
`
		prog, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.JAVA))
		require.NoError(t, err)

		innerVals, err := prog.SyntaxFlowWithError(`afterInnerSwitch(* as $a)`)
		require.NoError(t, err)
		innerText := innerVals.GetValues("a").String()
		require.Contains(t, innerText, "inner-only")
		require.NotContains(t, innerText, "escaped-outer")

		outerVals, err := prog.SyntaxFlowWithError(`afterOuterSwitch(* as $a)`)
		require.NoError(t, err)
		outerText := outerVals.GetValues("a").String()
		require.Contains(t, outerText, "escaped-outer")
		require.Contains(t, outerText, "inner-only")
	})

	t.Run("labelled loops preserve body and support labelled break and continue", func(t *testing.T) {
		src := `
class LabelledLoopsSample {
    void run(int n, boolean cond) {
        String s = "none";
        LOOP_1:
        do {
            if (cond) {
                s = "dowhile-hit";
                sinkDoWhile(s);
                break LOOP_1;
            }
        } while (false);

        LOOP_2:
        for (int i = 0; i < n; i++) {
            for (int j = 0; j < n; j++) {
                if (j == 1) {
                    sinkFor("for-continue");
                    continue LOOP_2;
                }
                if (j == 2) {
                    sinkFor("for-break");
                    break LOOP_2;
                }
            }
        }

        LOOP_3:
        while (n > 0) {
            n--;
            sinkWhile("while-hit");
            break LOOP_3;
        }
    }
    void sinkDoWhile(String s) {}
    void sinkFor(String s) {}
    void sinkWhile(String s) {}
}
`
		prog, err := ssaapi.Parse(src, ssaapi.WithLanguage(ssaconfig.JAVA))
		require.NoError(t, err)

		dwVals, err := prog.SyntaxFlowWithError(`sinkDoWhile(* as $a)`)
		require.NoError(t, err)
		require.Contains(t, dwVals.GetValues("a").String(), "dowhile-hit")

		forVals, err := prog.SyntaxFlowWithError(`sinkFor(* as $a)`)
		require.NoError(t, err)
		forText := forVals.GetValues("a").String()
		require.Contains(t, forText, "for-continue")
		require.Contains(t, forText, "for-break")

		whileVals, err := prog.SyntaxFlowWithError(`sinkWhile(* as $a)`)
		require.NoError(t, err)
		require.Contains(t, whileVals.GetValues("a").String(), "while-hit")
	})
}
