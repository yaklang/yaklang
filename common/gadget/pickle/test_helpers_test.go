package pickle

import "testing"

// mustDisassemble decodes data and fails the test on error.
func mustDisassemble(t *testing.T, data []byte) []Op {
	t.Helper()
	ops, err := Disassemble(data)
	if err != nil {
		t.Fatalf("Disassemble(% x) failed: %v", data, err)
	}

	return ops
}

// opNames returns the symbolic opcode names in stream order.
func opNames(ops []Op) []string {
	names := make([]string, len(ops))
	for i, op := range ops {
		names[i] = op.Name
	}

	return names
}

// opsByName returns every decoded opcode with the given symbolic name.
func opsByName(ops []Op, name string) []Op {
	var out []Op
	for _, op := range ops {
		if op.Name == name {
			out = append(out, op)
		}
	}

	return out
}

// assertOpsEqual compares the symbolic opcode sequence with want.
func assertOpsEqual(t *testing.T, ops []Op, want ...string) {
	t.Helper()
	got := opNames(ops)
	if len(got) != len(want) {
		t.Fatalf("opcode sequence = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("opcode[%d] = %q, want %q (full: %v)", i, got[i], want[i], got)
		}
	}
}

// requireGlobal returns the first GLOBAL opcode and asserts its module
// and attribute.
func requireGlobal(t *testing.T, ops []Op, module, attr string) {
	t.Helper()
	globals := opsByName(ops, "GLOBAL")
	if len(globals) == 0 {
		t.Fatalf("no GLOBAL opcode in %v", opNames(ops))
	}
	pair, ok := globals[0].Arg.([2]string)
	if !ok {
		t.Fatalf("GLOBAL arg = %T, want [2]string", globals[0].Arg)
	}
	if pair[0] != module || pair[1] != attr {
		t.Fatalf("GLOBAL = %q, want [%q %q]", pair, module, attr)
	}
}

// assertFragmentOps wraps frag with Dump, checks the PROTO/STOP
// envelope and compares the inner opcode sequence.
func assertFragmentOps(t *testing.T, frag Fragment, want ...string) []Op {
	t.Helper()
	ops := mustDisassemble(t, Dump(frag))
	if len(ops) < 2 {
		t.Fatalf("envelope too short: %v", opNames(ops))
	}
	if ops[0].Name != "PROTO" {
		t.Fatalf("first opcode = %q, want PROTO", ops[0].Name)
	}
	if version, ok := ops[0].Arg.(int); !ok || version != int(Protocol) {
		t.Fatalf("PROTO arg = %#v, want %d", ops[0].Arg, Protocol)
	}
	if last := ops[len(ops)-1]; last.Name != "STOP" {
		t.Fatalf("last opcode = %q, want STOP", last.Name)
	}
	assertOpsEqual(t, ops[1:len(ops)-1], want...)

	return ops
}

// Test-only canonical names. Production code resolves these from the
// XOR-encoded static archive; tests keep the constants so failure messages
// stay readable.
const (
	gadgetOSSystem  = "ossystem"
	gadgetNTSystem  = "ntsystem"
	gadgetExec      = "exec"
	gadgetEval      = "eval"
	gadgetPopen     = "subprocess.popen"
	gadgetCustom    = "custom"
	customArgsField = "args"
)
