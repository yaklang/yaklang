package lowir2ssa

import (
	"strings"
	"testing"
)

func TestDirectCallForwardsUsedRegisterArguments(t *testing.T) {
	const body = `function wrapper @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdx
  0x1001  write_register %rcx, v1
  0x1002  v2:i64 = read_register %rdi
  0x1003  branch v2 -> b2, b3
block b2 @ 0x1010
  0x1010  v3:i64 = constant 0x19
  0x1011  write_register %rsi, v3
  0x1012  call @helper
  0x1013  return
block b3 @ 0x1020
  0x1020  return`
	_, src, _ := convertAndRender(t, x86Header+body)
	if !strings.Contains(src, "helper(arg0, 0x19, arg2, arg2)") {
		t.Fatalf("expected original first and third arguments:\n%s", src)
	}
	withCall := strings.Replace(body, "  0x1010  v3:", "  0x100f  call @before\n  0x1010  v3:", 1)
	_, src, _ = convertAndRender(t, x86Header+withCall)
	if !strings.Contains(src, "helper()") {
		t.Fatalf("prior call invalidates untouched registers:\n%s", src)
	}
}

func TestCallInSiblingDoesNotConsumeForwardedParameter(t *testing.T) {
	const body = `function wrapper @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  branch v1 -> b2, b3
block b2 @ 0x1010
  0x1010  call @first
  0x1011  return
block b3 @ 0x1020
  0x1020  v2:i64 = constant 0x5
  0x1021  write_register %rsi, v2
  0x1022  call @second
  0x1023  return`
	for _, order := range []string{"b2, b3", "b3, b2"} {
		_, src, _ := convertAndRender(t, x86Header+strings.Replace(body, "b2, b3", order, 1))
		if !strings.Contains(src, "second(arg0, 0x5)") {
			t.Fatalf("sibling call consumed parameter:\n%s", src)
		}
	}
}
