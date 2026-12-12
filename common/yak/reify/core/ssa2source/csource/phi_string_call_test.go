package csource

import (
	"strings"
	"testing"
)

func TestStringCallPhi(t *testing.T) {
	const ir = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1000  v6:i32 = constant 0x0
  0x1000  v7:i32 = constant 0x3
  0x1001  branch v1 -> b2, b3
block b2 @ 0x1002
  0x1002  v2:ptr64 = call @dcgettext, v6, v1, v7 [call]
  0x1003  write_register %rax, v2
  0x1004  jump -> b4
block b3 @ 0x1005
  0x1005  v3:ptr64 = call @dcgettext, v6, v1, v7 [call]
  0x1006  write_register %rax, v3
  0x1007  jump -> b4
block b4 @ 0x1008
  0x1008  v4:i64 = read_register %rax
  0x1009  v5:i64 = call @use, v4 [call]
  0x100a  return v5`
	text := renderControlFlow(t, ir)
	if strings.Count(text, "char *dcgettext(const char *, const char *, int);") != 1 || strings.Count(text, " = dcgettext(0, ") != 2 || strings.Contains(text, "dcgettext()") || !strings.Contains(text, "char *v") {
		t.Fatalf("expected two typed calls sharing one string result:\n%s", text)
	}
}

func TestNullStringArgumentRequiresPrototype(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8}, declaredExterns: map[string]bool{"unknown": true}}
	ptr := e.bytePointerType()
	const null = "(char *)(0)"
	if got := e.externArgument("unknown", ptr, ptr, null); got != null {
		t.Fatalf("lost argument type: %s", got)
	}
}
