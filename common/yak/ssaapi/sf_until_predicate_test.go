package ssaapi

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	sf "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestUntilPredicateVMParity(t *testing.T) {
	prog := NewTmpProgram(t.Name())
	value := fastMatchTestValue(t, prog, 1234)
	for _, text := range []string{"*?{opcode:const}", "*?{opcode:call}", "*?{opcode:add}", "*?{have: \"1234\"}", "*?{have: \"absent\"}", "*?{opcode:const} as $" + sf.RecursiveMagicVariable} {
		t.Run(text, func(t *testing.T) {
			run := func(fast bool) bool {
				cfg := sf.NewConfig(sf.WithContext(WithScanUntilPredicates(context.Background())))
				parent := sf.NewSFResult(nil, cfg)
				parent.SymbolTable.Set("existing", sf.Values{value})
				check := CreateCheck(parent, cfg, &sf.RecursiveConfigItem{Key: sf.RecursiveConfig_Until, Value: text})
				require.NotNil(t, check.untilItem[0].untilPredicate)
				if !fast {
					check.untilItem[0].untilPredicate = nil
				}
				matched := check.CheckUntil(sf.Values{value})
				require.Empty(t, parent.Errors)
				require.Equal(t, []string{"existing"}, parent.SymbolTable.Keys())
				return matched
			}
			require.Equal(t, run(false), run(true))
		})
	}
	bin := ssa.NewBinOp(ssa.OpAdd, value.getValue(), value.getValue())
	bin.SetId(9999)
	sum, err := prog.NewValue(bin)
	require.NoError(t, err)
	for _, fast := range []bool{false, true} {
		cfg := sf.NewConfig(sf.WithContext(WithScanUntilPredicates(context.Background())))
		check := CreateCheck(sf.NewSFResult(nil, cfg), cfg, &sf.RecursiveConfigItem{Key: sf.RecursiveConfig_Until, Value: "*?{opcode:add}"})
		if !fast {
			check.untilItem[0].untilPredicate = nil
		}
		require.True(t, check.CheckUntil(sf.Values{sum}))
	}
	var captured int
	cfg := sf.NewConfig(sf.WithResultCaptured(func(string, sf.Values) error {
		captured++
		return nil
	}))
	check := CreateCheck(sf.NewSFResult(nil, cfg), cfg, &sf.RecursiveConfigItem{Key: sf.RecursiveConfig_Until, Value: "*?{opcode:const}"})
	require.Nil(t, check.untilItem[0].untilPredicate)
	require.True(t, check.CheckUntil(sf.Values{value}))
	require.Positive(t, captured)
	for _, text := range []string{"*?{opcode:call} as $capture", "*?{opcode:call || opcode:const}", "*?{have:/foo/}"} {
		frame, err := sf.NewSyntaxFlowVirtualMachine().Compile(text)
		require.NoError(t, err)
		require.Nil(t, compileUntilPredicate(frame))
	}
}

func TestMyBatisTargetPresence(t *testing.T) {
	require.False(t, hasMyBatisDirective(`<?xml version="1.0"?><web-app/>`))
	require.False(t, hasMyBatisDirective(`<!DOCTYPE web-app SYSTEM "server.dtd"><web-app/>`))
	require.True(t, hasMyBatisDirective(`<!DOCTYPE mapper PUBLIC "-//MyBatis//DTD Mapper 3.0//EN" "mapper.dtd"><mapper/>`))
	require.True(t, hasMyBatisDirective(`<!DOCTYPE sqlMap SYSTEM "ibatis.dtd"><sqlMap/>`))
}
