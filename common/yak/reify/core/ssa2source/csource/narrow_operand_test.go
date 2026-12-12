package csource

import (
	"strings"
	"testing"
)

func TestNarrowArithmeticOperand(t *testing.T) {
	const sub = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i32 = trunc v1
  0x1002  v3:i32 = constant 0x2
  0x1003  v4:i32 = sub v2, v3
  0x1004  v5:i64 = zext v4
  0x1005  return v5`
	const sum = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x1
  0x1002  v3:i64 = add v1, v2
  0x1003  v4:i32 = trunc v3
  0x1004  v5:i32 = trunc v1
  0x1005  v6:i32 = add v4, v5
  0x1006  v7:i64 = sext v6
  0x1007  return v7`
	const narrow = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i8 = trunc v1
  0x1002  v3:i32 = zext v2
  0x1003  v4:i32 = constant 0x2
  0x1004  v5:i32 = sub v3, v4
  0x1005  v6:i64 = zext v5
  0x1006  return v6`
	for _, body := range []string{sub, sum} {
		code := renderControlFlow(t, body)
		if strings.Contains(code, "(uint32_t)") {
			t.Errorf("redundant truncation before narrow arithmetic:\n%s", code)
		}
	}
	checkWordCases(t, []wordCase{
		{"wrapped_sub", sub, 0x8000000000000001, 0xffffffff},
		{"signed_sum", sum, 0xdeadbeefffffffff, ^uint64(0)},
		{"narrow_sub", narrow, 0xfefefefefefefeff, 0xfd},
	})
}

func TestNarrowLogicalShift(t *testing.T) {
	const shift = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0xffffffff
  0x1002  v3:i64 = and v1, v2
  0x1003  v4:i32 = trunc v3
  0x1004  v5:i32 = constant 0x1f
  0x1005  v6:i32 = lshr v4, v5
  0x1006  v7:i64 = zext v6
  0x1007  v8:i8 = trunc v7
  0x1008  v9:i64 = zext v8
  0x1009  return v9`
	code := renderControlFlow(t, shift)
	if strings.Contains(code, "(uint64_t)") || strings.Contains(code, "(uint8_t)") || strings.Contains(code, " & 0xffULL") {
		t.Errorf("redundant conversion around bounded logical shift:\n%s", code)
	}
	checkWordCases(t, []wordCase{
		{"sign_bit", shift, 0xffffffff80000000, 1},
		{"clear_bit", shift, 0xffffffff7fffffff, 0},
		{"truncated_shift", strings.Replace(shift, "0x1f", "0x8", 1), 0xffffffff8000ffee, 0xff},
		{"arithmetic_shift", strings.Replace(shift, "lshr", "ashr", 1), 0xffffffffffffffff, 0xff},
	})
}

func TestNarrowConstantExtension(t *testing.T) {
	const word = `block b1 @ 0x1000
  0x1000  v1:i32 = read_register %edi
  0x1001  v2:i64 = constant 0x40000000
  0x1002  write_register %rax, v2
  0x1003  v3:i32 = read_register %eax
  0x1004  v4:i32 = lshr v3, v1
  0x1005  v5:i64 = zext v4
  0x1006  return v5`
	code := renderControlFlow(t, word)
	if !strings.Contains(code, "0x40000000ULL >>") {
		t.Errorf("redundant constant truncation and extension:\n%s", code)
	}
	checkWordCases(t, []wordCase{
		{"small_constant", word, 1, 0x20000000},
		{"large_constant", strings.Replace(word, "0x40000000", "0x800000002", 1), 1, 1},
	})
}
