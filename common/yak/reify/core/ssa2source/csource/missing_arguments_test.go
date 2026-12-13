package csource

import (
	"strings"
	"testing"
)

func TestMissingLibraryPointerInput(t *testing.T) {
	const prefix = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = constant 0x0
  0x1002  v3:ptr64 = call @strcasestr, v1`
	const suffix = ` [call]
  0x1003  return v3`
	missing := renderControlFlow(t, prefix+suffix)
	if !strings.Contains(missing, "extern char *reify_missing_arg_") || !strings.Contains(missing, ", reify_missing_arg_") {
		t.Errorf("missing pointer argument must remain unknown:\n%s", missing)
	}
	explicit := renderControlFlow(t, prefix+", v2"+suffix)
	if strings.Contains(explicit, "reify_missing_arg_") || !strings.Contains(explicit, ", 0)") {
		t.Errorf("explicit null argument was changed:\n%s", explicit)
	}
}
