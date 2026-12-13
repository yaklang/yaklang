package csource

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestSSAIntegerWidths(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 4}}
	for _, width := range []int64{8, 16, 32, 64} {
		for _, prefix := range []string{"i", "int"} {
			name := fmt.Sprintf("%s%d", prefix, width)
			typ := e.cType(ssa.NewBasicType(ssa.NumberTypeKind, name))
			if typ.Bits != width || typ.Size != width/8 || typ.Signed != (prefix == "int") {
				t.Errorf("%s has type %+v", name, typ)
			}
		}
	}
	if got := e.cType(nil); got.Size != 4 {
		t.Errorf("32-bit word has type %+v", got)
	}
}

func TestSignedSubregisterComparisons(t *testing.T) {
	for _, tc := range []struct {
		reg   string
		width int
	}{{"dil", 8}, {"di", 16}, {"edi", 32}} {
		for _, op := range []string{"test", "cmp"} {
			rhs, literal := "read_register %"+tc.reg, "0"
			if op == "cmp" {
				rhs, literal = "constant 0x1", "1"
			}
			text := renderControlFlow(t, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:i%[1]d = read_register %%%[2]s
  0x1001  v2:i%[1]d = %[3]s
  0x1002  v3:i64 = intrinsic @flags.%[4]s, v1, v2
  0x1003  v4:i1 = intrinsic @cond.l, v3
  0x1004  return v4`, tc.width, tc.reg, rhs, op))
			want := fmt.Sprintf("(int%d_t)(p0) < %s)", tc.width, literal)
			if !strings.Contains(text, want) {
				t.Errorf("missing signed comparison %s:\n%s", want, text)
			}
		}
	}
}

func TestNarrowTruncateAndExtend(t *testing.T) {
	for _, tc := range []struct{ op, want string }{
		{"zext", "(p0 & 0xffffULL)"},
		{"sext", "(int16_t)(p0)"},
	} {
		text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i32 = trunc v1
  0x1002  v3:i16 = trunc v2
  0x1003  v4:i64 = `+tc.op+` v3
  0x1004  return v4`)
		if !strings.Contains(text, "return "+tc.want+";") {
			t.Errorf("expected %s to preserve the low word:\n%s", tc.op, text)
		}
	}
}

func TestDirectPhiCopyWithMask(t *testing.T) {
	e := copyTestEmitter()
	for _, line := range []string{
		"    v4 = f();",
		"    observe(v4);",
		"    v1 = (v4 & 0xffffffffULL);",
		"    v2 = v1;",
		"    return v2;",
	} {
		e.writeStatement(line)
	}
	e.directPhiWrites(0)
	if got := e.body.String(); !strings.Contains(got, "observe(v1);\n    v1 = (v1 & 0xffffffffULL);") || strings.Contains(got, "v4") {
		t.Fatalf("the full value must reach the observer before truncation:\n%s", got)
	}
}

func TestNestedMasksKeepAllObservedBits(t *testing.T) {
	for _, tc := range []struct {
		first, second, want string
	}{
		{"0xffffffff", "0xffffffff", "0xffffffff"},
		{"0xffffffff", "0xff", "0xff"},
		{"0xff", "0xffffffff", "0xff"},
		{"0xfe", "0x7f", "0x7e"},
		{"0x1", "0x2", "0x0"},
	} {
		body := renderControlFlow(t, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:i64 = read_register %%rdi
  0x1001  v2:i64 = constant %s
  0x1002  v3:i64 = and v1, v2
  0x1003  v4:i64 = constant %s
  0x1004  v5:i64 = and v3, v4
  0x1005  return v5`, tc.first, tc.second))
		if strings.Count(body, " & ") != 1 || !strings.Contains(body, " & "+tc.want+"ULL") {
			t.Fatalf("wrong nested mask %s then %s:\n%s", tc.first, tc.second, body)
		}
	}
}

func TestMaskThroughPhi(t *testing.T) {
	for _, tc := range []struct{ source, width, want string }{
		{"0xffffffff", "i32", "work((p0 & 0xffffffffULL))"},
		{"0xffff", "i16", "work((p0 & 0xffffULL))"},
		{"0x1ffffffff", "i32", "work(((p0 & 0x1ffffffffULL) & 0xffffffffULL))"},
	} {
		source := tc.source
		body := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant `+source+`
  0x1002  v3:i64 = and v1, v2
  0x1003  write_register %rdi, v3
  0x1004  jump -> b2
block b2 @ 0x1005
  0x1005  v4:i64 = read_register %rdi
  0x1006  v5:`+tc.width+` = trunc v4
  0x1007  v6:i64 = zext v5
  0x1008  v7:i64 = call @work, v6 [call]
  0x1009  branch v7 -> b2, b3
block b3 @ 0x100a
  0x100a  return v7`)
		if !strings.Contains(body, tc.want) {
			t.Fatalf("unexpected mask after phi for %s:\n%s", tc.source, body)
		}
	}
}
