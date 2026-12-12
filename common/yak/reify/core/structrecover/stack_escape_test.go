package structrecover

import (
	"strings"
	"testing"
)

func TestStackEscapeKeepsSparseFieldsInFrame(t *testing.T) {
	// The call receives frame-0x40. Its first observed field is at +0x20.
	// The overlapping store starts before the passed address. Only the
	// disjoint slot ending at frame-0x44 can be promoted to a local.
	_, stack := recoverFixture(t, fixture{LowIR: strings.Split(`target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function send @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rsp [read_register]
  0x1001  v2:i64 = constant 0x40
  0x1002  v3:ptr64 = sub v1, v2
  0x1003  v4:i64 = constant 0x20
  0x1004  v5:ptr64 = add v3, v4
  0x1005  v6:i64 = constant 0x77
  0x1006  store v5, v6 [write_memory]
  0x1007  v7:i64 = constant 0x4
  0x1008  v8:ptr64 = sub v3, v7
  0x1009  store v8, v6 [write_memory]
  0x100a  v9:i64 = constant 0x8
  0x100b  v10:ptr64 = sub v8, v9
  0x100c  store v10, v6 [write_memory]
  0x100d  v11:i64 = call @consume, v3 [call]
  0x100e  return v11`, "\n")})
	assertStack(t, fixture{Name: t.Name(), Expect: fixtureExpect{
		Stack: []fixtureStack{{Offset: -0x4c, Size: 8}},
	}}, stack)
}
