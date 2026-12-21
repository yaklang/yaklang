package wasm_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/wasm"
)

func uleb(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func sleb(v int32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		done := (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0)
		if !done {
			b |= 0x80
		}
		out = append(out, b)
		if done {
			return out
		}
	}
}

func wasmSection(id byte, payload []byte) []byte {
	var buf bytes.Buffer
	buf.WriteByte(id)
	buf.Write(uleb(uint32(len(payload))))
	buf.Write(payload)
	return buf.Bytes()
}

func wasmName(s string) []byte {
	return append(uleb(uint32(len(s))), []byte(s)...)
}

func wasmBody(localDecls [][2]byte, code []byte) []byte {
	var buf bytes.Buffer
	buf.Write(uleb(uint32(len(localDecls))))
	for _, ld := range localDecls {
		buf.Write(uleb(uint32(ld[0])))
		buf.WriteByte(ld[1])
	}
	buf.Write(code)
	buf.WriteByte(0x0b) // end
	raw := buf.Bytes()
	return append(uleb(uint32(len(raw))), raw...)
}

// buildFeatureWasmModule constructs a valid WebAssembly Core 1.0 module with:
//   - Type 0: (i32) -> (i32)
//   - Type 1: (i32, i32) -> (i32)
//   - Memory: 1 page (64 KiB), active Data segment @ offset 0 holding uint32(100)
//   - Table: 2 funcref entries [0]=fn_double, [1]=fn_triple
//   - func 0 (`fn_double`, type 0): x * 2
//   - func 1 (`fn_triple`, type 0): x * 3
//   - func 2 (`sum_loop`, type 0): loop summing 1..n
//   - func 3 (`switch_br_table`, type 0): br_table {0->10, 1->20, default->99}
//   - func 4 (`mem_and_indirect`, type 1): reads mem[0], stores mem[4]=val+arg0,
//     calls table[arg1](mem[4]) via call_indirect!
//   - func 5 (`trap_fn`, type 0): if arg0 == 0 { unreachable } else { return 7 }
func buildFeatureWasmModule() []byte {
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00})

	// Section 1: Type (2 types)
	var typeSec bytes.Buffer
	typeSec.Write(uleb(2))
	// type 0: (i32) -> (i32)
	typeSec.Write([]byte{0x60, 0x01, 0x7f, 0x01, 0x7f})
	// type 1: (i32, i32) -> (i32)
	typeSec.Write([]byte{0x60, 0x02, 0x7f, 0x7f, 0x01, 0x7f})
	mod.Write(wasmSection(1, typeSec.Bytes()))

	// Section 3: Function (6 defined functions)
	mod.Write(wasmSection(3, []byte{6, 0, 0, 0, 0, 1, 0}))

	// Section 4: Table (1 funcref table, min=2)
	mod.Write(wasmSection(4, []byte{1, 0x70, 0x00, 2}))

	// Section 5: Memory (1 page)
	mod.Write(wasmSection(5, []byte{1, 0x00, 1}))

	// Section 7: Export (6 functions)
	var expSec bytes.Buffer
	expSec.Write(uleb(6))
	for idx, name := range []string{"fn_double", "fn_triple", "sum_loop", "switch_br_table", "mem_and_indirect", "trap_fn"} {
		expSec.Write(wasmName(name))
		expSec.WriteByte(0x00) // func
		expSec.Write(uleb(uint32(idx)))
	}
	mod.Write(wasmSection(7, expSec.Bytes()))

	// Section 9: Element (active table 0 @ offset 0: [func 0, func 1])
	elemSec := []byte{
		1,          // 1 segment
		0,          // active, table 0
		0x41, 0x00, // i32.const 0
		0x0b, // end
		2,    // 2 funcs
		0, 1, // func 0, func 1
	}
	mod.Write(wasmSection(9, elemSec))

	// Section 10: Code (6 bodies)
	var codeSec bytes.Buffer
	codeSec.Write(uleb(6))

	// func 0: fn_double(x) = x * 2
	codeSec.Write(wasmBody(nil, []byte{
		0x20, 0x00, // local.get 0
		0x41, 0x02, // i32.const 2
		0x6c, // i32.mul
	}))

	// func 1: fn_triple(x) = x * 3
	codeSec.Write(wasmBody(nil, []byte{
		0x20, 0x00, // local.get 0
		0x41, 0x03, // i32.const 3
		0x6c, // i32.mul
	}))

	// func 2: sum_loop(n): local 1 = acc, local 2 = i
	//   acc = 0; i = 1;
	//   block {
	//     loop {
	//       if (i > n) br 1 (break block)
	//       acc = acc + i
	//       i = i + 1
	//       br 0 (continue loop)
	//     }
	//   }
	//   return acc
	codeSec.Write(wasmBody([][2]byte{{2, 0x7f}}, []byte{
		0x41, 0x01, 0x21, 0x02, // i = 1
		0x02, 0x40, // block
		0x03, 0x40, // loop
		0x20, 0x02, 0x20, 0x00, 0x4a, // i > n (i32.gt_s)
		0x0d, 0x01, // br_if 1 (break outer block)
		0x20, 0x01, 0x20, 0x02, 0x6a, 0x21, 0x01, // acc += i
		0x20, 0x02, 0x41, 0x01, 0x6a, 0x21, 0x02, // i += 1
		0x0c, 0x00, // br 0 (loop)
		0x0b,       // end loop
		0x0b,       // end block
		0x20, 0x01, // local.get acc
	}))

	// func 3: switch_br_table(x):
	//   block $b_def
	//     block $b_1
	//       block $b_0
	//         local.get 0
	//         br_table 0 1 2
	//       end
	//       i32.const 10; return
	//     end
	//     i32.const 20; return
	//   end
	//   i32.const 99
	var sw bytes.Buffer
	sw.Write([]byte{
		0x02, 0x40, // block $b_def
		0x02, 0x40, // block $b_1
		0x02, 0x40, // block $b_0
		0x20, 0x00, // local.get 0
		0x0e, 0x02, 0x00, 0x01, 0x02, // br_table [0, 1] default=2
		0x0b, // end $b_0
	})
	sw.WriteByte(0x41)
	sw.Write(sleb(10))
	sw.Write([]byte{0x0f, 0x0b}) // return; end $b_1
	sw.WriteByte(0x41)
	sw.Write(sleb(20))
	sw.Write([]byte{0x0f, 0x0b}) // return; end $b_def
	sw.WriteByte(0x41)
	sw.Write(sleb(99))
	codeSec.Write(wasmBody(nil, sw.Bytes()))

	// func 4: mem_and_indirect(delta, fnIdx):
	//   mem[4] = mem[0] + delta
	//   return call_indirect(type 0)(mem[4], fnIdx)
	codeSec.Write(wasmBody(nil, []byte{
		0x41, 0x04, // addr = 4
		0x41, 0x00, 0x28, 0x02, 0x00, // i32.load offset=0 (mem[0] == 100)
		0x20, 0x00, // local.get 0 (delta)
		0x6a,             // i32.add
		0x36, 0x02, 0x00, // i32.store offset=0 -> mem[4]
		0x41, 0x04, 0x28, 0x02, 0x00, // load mem[4]
		0x20, 0x01, // fnIdx
		0x11, 0x00, 0x00, // call_indirect type=0 table=0
	}))

	// func 5: trap_fn(x): if (x == 0) unreachable; return 7
	codeSec.Write(wasmBody(nil, []byte{
		0x20, 0x00, 0x45, // i32.eqz
		0x04, 0x40, // if
		0x00,       // unreachable
		0x0b,       // end
		0x41, 0x07, // i32.const 7
	}))

	mod.Write(wasmSection(10, codeSec.Bytes()))

	// Section 11: Data (active @ offset 0: uint32(100) LE)
	var initMem [4]byte
	binary.LittleEndian.PutUint32(initMem[:], 100)
	dataPayload := append([]byte{
		1,          // 1 segment
		0,          // active, mem 0
		0x41, 0x00, // i32.const 0
		0x0b, // end
		4,    // 4 bytes
	}, initMem[:]...)
	mod.Write(wasmSection(11, dataPayload))

	return mod.Bytes()
}

func TestWasmCoreLoopBrTableCallIndirectLinearMemoryAndTrap(t *testing.T) {
	wasmBytes := buildFeatureWasmModule()
	dir := t.TempDir()
	wasmPath := filepath.Join(dir, "feature.wasm")
	if err := os.WriteFile(wasmPath, wasmBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	res, err := reify.Lift(ctx, wasmPath, reify.WithMode(reify.ModeAll))
	if err != nil {
		t.Fatalf("wasm lift failed: %v", err)
	}
	defer res.Close()

	if res.Artifact.Format != core.FormatWASM || res.Artifact.Target.Architecture != core.ArchWASM {
		t.Fatalf("unexpected format/arch: %s/%s", res.Artifact.Format, res.Artifact.Target.Architecture)
	}
	if res.Functions != 6 {
		t.Fatalf("expected 6 lifted wasm functions, got %d", res.Functions)
	}
	for _, want := range []string{"br_table", "call_indirect", "i32.load", "unreachable"} {
		if !strings.Contains(res.Assembly, want) {
			t.Fatalf("disassembly missing %q:\n%s", want, res.Assembly)
		}
	}
	if !strings.Contains(res.Source, "abort()") {
		t.Fatalf("expected unreachable trap to emit abort() in C source:\n%s", res.Source)
	}

	// L2 Semantic Equivalence: compile and run the lifted WASM C code with Clang!
	cc, err := exec.LookPath("clang")
	if err != nil {
		cc, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Log("no C compiler found; skipping L2 execution check")
		return
	}
	driver := res.Source + `
#include <stdio.h>
int main(int argc, char **argv) {
    if (argc > 1 && argv[1][0] == 'T') {
        reify_trap_fn(0); // must abort!
        return 0;
    }
    uint32_t s = (uint32_t)reify_sum_loop(10);                  // 55
    uint32_t b0 = (uint32_t)reify_switch_br_table(0);           // 10
    uint32_t b1 = (uint32_t)reify_switch_br_table(1);           // 20
    uint32_t bd = (uint32_t)reify_switch_br_table(42);          // 99
    uint32_t m0 = (uint32_t)reify_mem_and_indirect(5, 0);       // (100+5)*2 = 210
    uint32_t m1 = (uint32_t)reify_mem_and_indirect(5, 1);       // (100+5)*3 = 315
    uint32_t ok = (uint32_t)reify_trap_fn(1);                   // 7
    printf("%u %u %u %u %u %u %u\n", s, b0, b1, bd, m0, m1, ok);
    return 0;
}
`
	cPath := filepath.Join(dir, "wasm_eval.c")
	exePath := filepath.Join(dir, "wasm_eval")
	if runtime.GOOS == "windows" {
		exePath += ".exe"
	}
	if err := os.WriteFile(cPath, []byte(driver), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-O1", "-Wno-everything", cPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile wasm pseudo-C failed: %v\n%s\nSource:\n%s", err, string(out), res.Source)
	}
	runOut, err := exec.Command(exePath).CombinedOutput()
	if err != nil {
		t.Fatalf("run wasm pseudo-C failed: %v\n%s", err, string(runOut))
	}
	got := strings.TrimSpace(string(runOut))
	want := "55 10 20 99 210 315 7"
	if got != want {
		t.Fatalf("wasm L2 output=%q, want %q\nSource:\n%s", got, want, res.Source)
	}
	// Verify `unreachable` actually aborts with non-zero exit status!
	if trapErr := exec.Command(exePath, "T").Run(); trapErr == nil {
		t.Fatalf("expected unreachable trap_fn(0) to terminate abnormally, but exited 0")
	}
}

func TestWasmMalformedModuleDiagnostics(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		data    []byte
		wantSub string
	}{
		{"truncated_header", []byte{0x00, 'a', 's', 'm', 0x01}, "truncated"},
		{"bad_version", []byte{0x00, 'a', 's', 'm', 0x02, 0x00, 0x00, 0x00}, "unsupported binary version"},
		{"unknown_section_id", []byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00, 99, 0x00}, "unknown section id"},
		{"out_of_order_sections", []byte{
			0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00,
			5, 3, 1, 0, 1, // Memory (5)
			1, 1, 0, // Type (1) AFTER Memory!
		}, "out of order"},
		{"truncated_section", []byte{
			0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00,
			1, 20, 0x01, 0x60,
		}, "truncated"},
		{"func_code_count_mismatch", []byte{
			0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00,
			1, 4, 1, 0x60, 0, 0,
			3, 2, 1, 0, // 1 function declared
			// missing Code section!
		}, "mismatch"},
		{"missing_end_opcode", []byte{
			0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00,
			1, 4, 1, 0x60, 0, 0,
			3, 2, 1, 0,
			10, 4, 1, 2, 0, 0x01, // nop without 0x0b end!
		}, "missing terminating end"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loader.Default.OpenAs(ctx, tc.name+".wasm", bytes.NewReader(tc.data), int64(len(tc.data)), core.FormatWASM)
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("got err=%v, want substring %q", err, tc.wantSub)
			}
		})
	}
}

func TestWasmFloatAndConversionOpcodes(t *testing.T) {
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00})

	// Type 0: (i64, i32) -> (i64)
	// Type 1: (f64) -> (f32)
	// Type 2: (f32, f32) -> (i32)
	var typeSec bytes.Buffer
	typeSec.Write(uleb(3))
	typeSec.Write([]byte{0x60, 0x02, 0x7e, 0x7f, 0x01, 0x7e})
	typeSec.Write([]byte{0x60, 0x01, 0x7c, 0x01, 0x7d})
	typeSec.Write([]byte{0x60, 0x02, 0x7d, 0x7d, 0x01, 0x7f})
	mod.Write(wasmSection(1, typeSec.Bytes()))

	// 3 functions
	mod.Write(wasmSection(3, []byte{3, 0, 1, 2}))
	// Memory: 1 page
	mod.Write(wasmSection(5, []byte{1, 0x00, 1}))
	// Exports
	var expSec bytes.Buffer
	expSec.Write(uleb(3))
	for idx, name := range []string{"cvt_chain", "demote_f64", "f32_cmp_add"} {
		expSec.Write(wasmName(name))
		expSec.WriteByte(0x00)
		expSec.Write(uleb(uint32(idx)))
	}
	mod.Write(wasmSection(7, expSec.Bytes()))

	var codeSec bytes.Buffer
	codeSec.Write(uleb(3))
	// func 0: f64.reinterpret_i64 (0xbf), i64.trunc_f64_u (0xb1),
	//         f32.convert_i64_s (0xb4), i64.trunc_f32_s (0xae), drop,
	//         f32.convert_i32_s (0xb2), f64.promote_f32 (0xbb), i64.trunc_f64_s (0xb0)
	codeSec.Write(wasmBody(nil, []byte{
		0x20, 0x00, // local.get 0 (i64)
		0xbf,       // f64.reinterpret_i64 -> f64
		0xb1,       // i64.trunc_f64_u -> i64
		0xb4,       // f32.convert_i64_s -> f32
		0xae,       // i64.trunc_f32_s -> i64
		0x1a,       // drop
		0x20, 0x01, // local.get 1 (i32)
		0xb2, // f32.convert_i32_s -> f32
		0xbb, // f64.promote_f32 -> f64
		0xb0, // i64.trunc_f64_s -> i64
	}))
	// func 1: demote_f64(x) = f32.demote_f64(x) (0xb6 must pop once as 64-bit)
	codeSec.Write(wasmBody(nil, []byte{
		0x20, 0x00,
		0xb6,
	}))
	// func 2: f32_cmp_add(a, b): store a at 0, load f32 from 0, add b, compare lt
	codeSec.Write(wasmBody(nil, []byte{
		0x41, 0x00, 0x20, 0x00, 0x38, 0x02, 0x00, // f32.store mem[0], a
		0x41, 0x00, 0x2a, 0x02, 0x00, // f32.load mem[0]
		0x20, 0x01, // local.get b
		0x92,       // f32.add
		0x20, 0x00, // local.get a
		0x5d, // f32.lt
	}))
	mod.Write(wasmSection(10, codeSec.Bytes()))

	dir := t.TempDir()
	wasmPath := filepath.Join(dir, "fp_ops.wasm")
	if err := os.WriteFile(wasmPath, mod.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := reify.Lift(context.Background(), wasmPath, reify.WithMode(reify.ModeAll))
	if err != nil {
		t.Fatalf("wasm fp lift failed: %v", err)
	}
	defer res.Close()
	for _, d := range res.Diagnostics {
		if d.Code == "wasm-unsupported-opcode" || d.Code == "wasm-stack-underflow" {
			t.Fatalf("unexpected diagnostic: %+v", d)
		}
	}
	for _, want := range []string{"f64.reinterpret_i64", "i64.trunc_f64_u", "f32.convert_i64_s", "i64.trunc_f32_s", "f32.demote_f64", "f32.add", "f32.lt", "f32.store", "f32.load"} {
		if !strings.Contains(res.Assembly, want) {
			t.Fatalf("disassembly missing %q:\n%s", want, res.Assembly)
		}
	}
}

func TestWasmTenArgFunction(t *testing.T) {
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	// type 0: (i32 x 10) -> (i32)
	typeBody := []byte{0x01, 0x60, 0x0a}
	for i := 0; i < 10; i++ {
		typeBody = append(typeBody, 0x7f)
	}
	typeBody = append(typeBody, 0x01, 0x7f)
	mod.Write(wasmSection(1, typeBody))
	mod.Write(wasmSection(3, []byte{0x01, 0x00}))
	// sum param 0 + param 9
	codeSec := bytes.NewBuffer([]byte{0x01})
	codeSec.Write(wasmBody(nil, []byte{
		0x20, 0x00, // local.get 0
		0x20, 0x09, // local.get 9
		0x6a, // i32.add
	}))
	mod.Write(wasmSection(10, codeSec.Bytes()))

	dir := t.TempDir()
	wasmPath := filepath.Join(dir, "ten_args.wasm")
	if err := os.WriteFile(wasmPath, mod.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := reify.Lift(context.Background(), wasmPath, reify.WithMode(reify.ModeLowIR))
	if err != nil {
		t.Fatalf("wasm 10-arg lift failed: %v", err)
	}
	defer res.Close()
	if res.IR == nil || len(res.IR.Functions) == 0 {
		t.Fatal("expected lifted wasm function")
	}
	sawP9 := false
	for _, blk := range res.IR.Functions[0].Blocks {
		for _, ins := range blk.Instructions {
			for _, op := range ins.Operands {
				if op.Kind == core.OperandRegister && op.Name == "p9" {
					sawP9 = true
				}
			}
		}
	}
	if !sawP9 {
		t.Fatal("expected p9 register read in 10-argument wasm function LowIR")
	}
}

func TestWasmRawInstructionStream(t *testing.T) {
	// Raw instructions without a local-declaration count prefix:
	// local.get 0; local.get 1; i32.const 32; call 201; i32.eqz; end
	raw := []byte{0x20, 0x00, 0x20, 0x01, 0x41, 0x20, 0x10, 0xc9, 0x01, 0x45, 0x0b}
	rd, err := core.NewByteReader("wasm-raw", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	dis, err := (wasm.Parser{}).Disassemble(context.Background(), core.ParseRequest{
		Target:  core.Target{Architecture: core.ArchWASM, Bits: 32, ByteOrder: core.LittleEndian},
		Address: 0x1000,
		Reader:  rd,
	})
	if err != nil {
		t.Fatalf("raw wasm disassemble failed: %v", err)
	}
	if len(dis.Lines) != 6 {
		t.Fatalf("expected 6 lines, got %d:\n%s", len(dis.Lines), dis.Text)
	}
}
