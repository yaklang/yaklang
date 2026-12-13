package structrecover

import (
	"fmt"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestAuditStructRecoverValueOfFastPathAndVTableIndex guards ALG-03 & SEM-06:
// 1. valueOf(negativeID) returns immediately without scanning program.Funcs.
// 2. NewVTableIndex looks up 1,000 classes against 20,000 symbols in milliseconds.
func TestAuditStructRecoverValueOfFastPathAndVTableIndex(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("audit-structrecover"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	for i := 0; i < 500; i++ {
		fn := prog.NewFunction(fmt.Sprintf("f_%d", i))
		b := fn.GetOrCreateBuilder()
		c := b.EmitConstInst(int64(i))
		b.EmitReturn([]ssa.Value{c})
		fn.Finish()
	}

	// 1. valueOf on 5,000 negative synthetic IDs must be O(1) per call.
	r := &recovery{program: prog}
	start := time.Now()
	for id := int64(-1); id >= -5000; id-- {
		if fn, v := r.valueOf(id); fn != nil || v != nil {
			t.Fatalf("valueOf(%d) = (%v, %v), want (nil, nil)", id, fn, v)
		}
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("5,000 negative valueOf lookups took %v (want < 100ms)", elapsed)
	}

	// 2. NewVTableIndex against 20,000 symbols + 1,000 class queries.
	syms := make([]symbol.Symbol, 0, 20000)
	for i := 0; i < 20000; i++ {
		syms = append(syms, symbol.Symbol{
			Name:    fmt.Sprintf("sym_%d", i),
			Mangled: fmt.Sprintf("_Z3sym%dv", i),
			Address: uint64(0x10000 + i*8),
		})
	}
	art := &core.Artifact{
		Target: core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image:  &core.Image{Symbols: syms},
	}
	start = time.Now()
	idx := NewVTableIndex(art)
	for i := 0; i < 1000; i++ {
		_ = idx.InfoOf(fmt.Sprintf("_ZN3Pkg5Class%dE", i))
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("VTableIndex build + 1,000 InfoOf queries took %v (want < 200ms)", elapsed)
	}
}
