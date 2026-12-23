package php2ssa_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestPHPStringCallbackBuiltin(t *testing.T) {
	prog, err := ssaapi.Parse(`<?php
		$fn = 'UcFirst';
		observe($fn('word'));
	`, ssaapi.WithLanguage(ssaconfig.PHP))
	require.NoError(t, err)
	calls := prog.Ref("observe").GetUsers()
	require.Len(t, calls, 1)
	args := calls[0].GetCallArgs()
	require.Len(t, args, 1)
	require.True(t, args[0].IsCall())
	callee := args[0].GetCallee()
	require.NotNil(t, callee)
	require.True(t, callee.IsExtern())
	require.Equal(t, "ucfirst", callee.GetName())
}

func TestSuperglobalMemberIdentityAndOverwrite(t *testing.T) {
	for _, name := range []string{"$_GET", "$_POST", "$_REQUEST", "$_COOKIE", "$_SERVER"} {
		t.Run(name, func(t *testing.T) {
			code := fmt.Sprintf(`<?php
				$before = %[1]s['left'];
				$other = %[1]s['right'];
				%[1]s['left'] = 'changed';
				$after = %[1]s['left'];
				$still = %[1]s['right'];
				$text = "value=$after" . '!';
				observe($before, $other, $still, $after, $text);
			`, name)
			prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.PHP))
			require.NoError(t, err)
			calls := prog.Ref("observe").GetUsers()
			require.Len(t, calls, 1)
			args := calls[0].GetCallArgs()
			require.Len(t, args, 5)
			left, right := args[0], args[1]
			require.Equal(t, left.GetObject().GetId(), right.GetObject().GetId())
			require.Equal(t, "left", left.GetKey().GetConstValue())
			require.Equal(t, "right", right.GetKey().GetConstValue())
			require.Equal(t, right.GetId(), args[2].GetId())
			require.Equal(t, "changed", args[3].GetConstValue())
			require.Equal(t, "value=changed!", args[4].GetConstValue())
		})
	}
}

func TestPHPConcatenationConvertsScalarParts(t *testing.T) {
	prog, err := ssaapi.Parse(`<?php
		$n = 2;
		println("{$n}{$n}" . true . false . null);
		$s = 7;
		$s .= 8;
		println($s);`, ssaapi.WithLanguage(ssaconfig.PHP))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`println(* as $arg)`)
	require.NoError(t, err)
	var got []any
	for _, arg := range result.GetValues("arg") {
		got = append(got, arg.GetConstValue())
	}
	require.ElementsMatch(t, []any{"221", "78"}, got)
}

func TestPHPConstantBranchAndSwitchFallthrough(t *testing.T) {
	code := `<?php
		if (false) { println(90); } elseif (true) { println(1); } else { println(91); }
		switch (2) {
			case 1: println(92); break;
			case 2: println(2);
			case 3: println(3); break;
			default: println(93);
		}`
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.PHP))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`println(* as $arg)`)
	require.NoError(t, err)
	var got []string
	for _, arg := range result.GetValues("arg") {
		got = append(got, arg.String())
	}
	require.ElementsMatch(t, []string{"1", "2", "3"}, got)
}

func TestThisPropertyOverwriteKeepsSibling(t *testing.T) {
	prog, err := ssaapi.Parse(`<?php
        class Bag {
            public $left, $right;
            function run($input) {
                $this->left = $input;
                $this->right = $input;
                $this->left = 'fixed';
                observe($this->left, $this->right);
            }
        }
    `, ssaapi.WithLanguage(ssaconfig.PHP))
	require.NoError(t, err)
	calls := prog.Ref("observe").GetUsers()
	require.Len(t, calls, 1)
	args := calls[0].GetCallArgs()
	require.Len(t, args, 2)
	require.Equal(t, "fixed", args[0].GetConstValue())
	require.Contains(t, args[1].GetTopDefs().String(), "input")
}
