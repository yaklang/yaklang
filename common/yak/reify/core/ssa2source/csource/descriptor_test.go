package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

const descriptorIR = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i32 = constant 0x42
  0x1002  v3:i32 = constant 0x180
  0x1003  v4:i64 = call @open, v1, v2, v3 [call]
  0x1004  write_register %rax, v4
  0x1004  v5:i32 = read_register %eax
  0x1005  v6:i64 = zext v5
  0x1006  v7:ptr64 = call @__errno_location [call]
  0x1007  v8:i32 = load v7 [read_memory]
  0x1008  v9:i64 = zext v8
  0x1009  call @close, v5 [call]
  0x100a  v10:i32 = trunc v9
  0x100b  store v7, v10 [write_memory]
  0x100c  return v6`

func TestDescriptorRoundTrip(t *testing.T) {
	linux := &core.Artifact{Format: core.FormatELF, Target: core.Target{OS: core.OSLinux}}
	text := renderControlFlowIn(t, linux, descriptorIR)
	for _, want := range []string{
		"int open(const char *, int, ...);", "int close(int);", "int *__errno_location(void);",
		"0x180", "    uint32_t v", "int32_t *v", "    int32_t v", " = (*v", "close(v",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q:\n%s", want, text)
			break
		}
	}
	if strings.Contains(text, "(uint32_t *)") || strings.Contains(text, "(uint64_t)(v") {
		t.Errorf("save and restore must use the same int:\n%s", text)
	}
	if other := renderControlFlow(t, descriptorIR); strings.Contains(other, "int open(") {
		t.Fatalf("unknown target picked Linux declarations:\n%s", other)
	}
}

func TestDescriptorKeepWidth(t *testing.T) {
	linux := &core.Artifact{Format: core.FormatELF, Target: core.Target{OS: core.OSLinux}}
	for _, tc := range []struct{ name, replace, with, reject string }{
		{"shift", "return v6", "v11:i64 = shl v6, v6\n  0x100d  return v11", "uint32_t v"},
		{"extra reader", "return v6", "return v9", "int32_t v"},
		{"different address", "store v7", "store v1", "int32_t v"},
		{"narrow intermediate", "v10:i32", "v10:i16", "int32_t v"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := renderControlFlowIn(t, linux, strings.Replace(descriptorIR, tc.replace, tc.with, 1))
			if strings.Contains(text, "    "+tc.reject) {
				t.Errorf("narrowed a shared or different-width value:\n%s", text)
			}
		})
	}
}

func TestRegisterInputs(t *testing.T) {
	const prefix = `block b1 @ 0x1000
  0x1000  v1:i32 = read_register %edx
  0x1001  v2:i32 = read_register %edx
  0x1002  v3:ptr64 = constant 0x8000
  0x1003  `
	for _, tc := range []struct {
		name, tail string
		keep       bool
	}{
		{"unused cast", "return v3", false},
		{"result", "return v2", true},
		{"store", "store v3, v2 [write_memory]\n  0x1004  return v3", true},
		{"address", "store v1, v3 [write_memory]\n  0x1004  return v3", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := renderControlFlow(t, prefix+tc.tail)
			if strings.Contains(text, " p2)") != tc.keep || !tc.keep && !strings.Contains(text, "reify_probe(void)") {
				t.Errorf("unexpected parameter list:\n%s", text)
			}
		})
	}
}
