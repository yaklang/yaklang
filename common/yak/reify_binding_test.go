package yak

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

func TestReifyExtractBinding(t *testing.T) {
	artifact, _, err := reify.Inspect(context.Background(), "/bin/ls")
	if err != nil {
		t.Skipf("no /bin/ls fixture: %v", err)
	}
	var address uint64
	for _, section := range artifact.SectionInfos() {
		if section.Name == ".text" {
			address = section.VirtualAddress
			break
		}
	}
	_ = artifact.Close()
	if address == 0 {
		t.Skip("no .text in fixture")
	}
	engine := NewScriptEngine(1)
	_, err = engine.ExecuteExWithContext(context.Background(), `
kind = reify.ExtractKindByName["u8"]
assert kind == reify.ExtractKindU8
result = reify.Extract("/bin/ls", `+formatAddress(address)+`, kind)
assert result["kind"] == "u8"
println(result["kind"])
`, nil)
	if err != nil {
		t.Fatalf("script: %v", err)
	}
}

func formatAddress(address uint64) string {
	const hex = "0123456789abcdef"
	if address == 0 {
		return "0x0"
	}
	var buf [18]byte
	buf[0] = '0'
	buf[1] = 'x'
	pos := 2
	for shift := 60; shift >= 0; shift -= 4 {
		buf[pos] = hex[(address>>uint(shift))&0xf]
		pos++
	}
	return string(buf[:pos])
}
