package lowir2ssa

import (
	"regexp"
	"strings"
	"testing"
)

func TestLoopHeaderReadsCurrentCallResult(t *testing.T) {
	for _, arch := range []struct{ header, reg string }{{x86Header, "%eax"}, {arm64Header, "%w0"}} {
		ir := arch.header + `function poll @ 0x1000
block b1 @ 0x1000
  0x1000  jump -> b2
block b2 @ 0x1004
  0x1004  call @attempt [call]
  0x1008  v1:i32 = read_register ` + arch.reg + `
  0x100c  branch v1 -> b3, b4
block b3 @ 0x1010
  0x1010  call @pause [call]
  0x1014  jump -> b2
block b4 @ 0x1018
  0x1018  return v1`
		text, _, _ := convertAndRender(t, ir)
		result := regexp.MustCompile(`(t[0-9]+)\s+= call <any> attempt `).FindStringSubmatch(text)
		if result == nil || !strings.Contains(text, "type_cast[i32] <any> "+result[1]+"\n") {
			t.Errorf("expected current attempt result for %s:\n%s", arch.reg, text)
		}
	}
}
