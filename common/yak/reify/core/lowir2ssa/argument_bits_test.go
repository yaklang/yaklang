package lowir2ssa

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestArgumentRegisterBitCoverageByArchitecture(t *testing.T) {
	tests := []struct {
		name     string
		model    core.RegisterModel
		args     []string
		alias    string
		aliasBit int
	}{
		{
			name:     "sysv amd64",
			model:    core.RegisterModel{Naming: core.RegisterNamingX86, Width: 64, Arguments: []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9"}},
			args:     []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9"},
			alias:    "edi",
			aliasBit: 0,
		},
		{
			name:     "win64",
			model:    core.RegisterModel{Naming: core.RegisterNamingX86, Width: 64, Arguments: []string{"rcx", "rdx", "r8", "r9"}},
			args:     []string{"rcx", "rdx", "r8", "r9"},
			alias:    "r8d",
			aliasBit: 2,
		},
		{
			name:     "aarch64",
			model:    core.RegisterModel{Naming: core.RegisterNamingAArch64, Width: 64, Arguments: []string{"x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"}},
			args:     []string{"x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"},
			alias:    "w4",
			aliasBit: 4,
		},
		{
			name:     "riscv64",
			model:    core.RegisterModel{Naming: core.RegisterNamingPlain, Width: 64, Arguments: []string{"a0", "a1", "a2", "a3", "a4", "a5", "a6", "a7"}},
			args:     []string{"a0", "a1", "a2", "a3", "a4", "a5", "a6", "a7"},
			alias:    "a7",
			aliasBit: 7,
		},
		{
			name:     "ppc64",
			model:    core.RegisterModel{Naming: core.RegisterNamingPlain, Width: 64, Arguments: []string{"r3", "r4", "r5", "r6", "r7", "r8", "r9", "r10"}},
			args:     []string{"r3", "r4", "r5", "r6", "r7", "r8", "r9", "r10"},
			alias:    "r10",
			aliasBit: 7,
		},
		{
			name:     "s390x",
			model:    core.RegisterModel{Naming: core.RegisterNamingPlain, Width: 64, Arguments: []string{"r2", "r3", "r4", "r5", "r6"}},
			args:     []string{"r2", "r3", "r4", "r5", "r6"},
			alias:    "r6",
			aliasBit: 4,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := &converter{facts: core.ArchFacts{Registers: tc.model}}
			c.resolveABIRegisters()
			for i, name := range tc.args {
				want := uint32(1) << uint(i)
				if got := c.argumentBitFor(name); got != want {
					t.Fatalf("%s bit = %#x, want %#x", name, got, want)
				}
			}
			if got, want := c.argumentBitFor(tc.alias), uint32(1)<<uint(tc.aliasBit); got != want {
				t.Fatalf("alias %s bit = %#x, want %#x", tc.alias, got, want)
			}
			for i, name := range tc.args {
				c.arguments |= c.argumentBitFor(name)
				if !c.hasArgumentBit(name) || c.arguments != (uint32(1)<<uint(i+1))-1 {
					t.Fatalf("state after %s = %#x", name, c.arguments)
				}
			}
		})
	}
}

func TestArgumentBitmaskStateResetAndLimit(t *testing.T) {
	args := make([]string, 40)
	for i := range args {
		args[i] = "r" + string(rune('0'+i/10)) + string(rune('0'+i%10))
	}
	c := &converter{facts: core.ArchFacts{Registers: core.RegisterModel{
		Naming: core.RegisterNamingPlain, Width: 64, Arguments: args,
	}}}
	c.resolveABIRegisters()
	for i := 0; i < 32; i++ {
		if got, want := c.argumentBitFor(args[i]), uint32(1)<<uint(i); got != want {
			t.Fatalf("slot %d bit = %#x, want %#x", i, got, want)
		}
		c.arguments |= c.argumentBitFor(args[i])
	}
	if c.argumentBitFor(args[32]) != 0 || c.argRegBit[args[32]] != 0 {
		t.Fatalf("slot 32 must not shift or alias: %#x", c.argumentBitFor(args[32]))
	}
	if c.arguments != ^uint32(0) {
		t.Fatalf("all 32 slots set = %#x", c.arguments)
	}
	c.resetFunctionState()
	if c.arguments != 0 {
		t.Fatalf("function reset left argument bits %#x", c.arguments)
	}
	c.arguments = ^uint32(0)
	c.enterArgumentState(7, map[core.BlockID][]argumentState{
		7: {argumentClobbered, argumentWritten, argumentConsumed, argumentRead},
	})
	if c.arguments != (uint32(1)<<1)|(uint32(1)<<2) || !c.calledInPath || c.localArgs != 0 {
		t.Fatalf("edge state = %#x called=%v local=%d", c.arguments, c.calledInPath, c.localArgs)
	}
}

func TestArgumentBitmaskFollowsArchitectureReset(t *testing.T) {
	c := &converter{facts: core.ArchFacts{Registers: core.RegisterModel{
		Naming: core.RegisterNamingX86, Width: 64, Arguments: []string{"rdi", "rsi"},
	}}}
	c.resolveABIRegisters()
	c.arguments = c.argumentBitFor("rdi") | c.argumentBitFor("rsi")
	if c.arguments != 3 {
		t.Fatalf("x86 arguments = %#x", c.arguments)
	}
	c.facts.Registers = core.RegisterModel{
		Naming: core.RegisterNamingPlain, Width: 64, Arguments: []string{"a0", "a1"},
	}
	c.resetFunctionState()
	c.resolveABIRegisters()
	if c.arguments != 0 || c.argumentBitFor("rdi") != 0 || c.argumentBitFor("rsi") != 0 {
		t.Fatalf("stale x86 argument bits: args=%#x rdi=%#x rsi=%#x", c.arguments, c.argumentBitFor("rdi"), c.argumentBitFor("rsi"))
	}
	if c.argumentBitFor("a0") != 1 || c.argumentBitFor("a1") != 2 {
		t.Fatalf("new architecture argument bits: a0=%#x a1=%#x", c.argumentBitFor("a0"), c.argumentBitFor("a1"))
	}
}
