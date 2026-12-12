package csource

import (
	"strings"
	"testing"
)

func TestDropUnreadStackTemporaries(t *testing.T) {
	e := copyTestEmitter()
	e.phiValues = nil
	e.frameSize = 64
	e.frameUsed = true
	e.declNameTypes["slot_28"] = signedType(4)
	for _, line := range []string{
		"    v1 = (frame - 0x8);",
		"    v2 = (void *)(slot_28);",
		"    v3 = (frame - 0x18);",
		"    consume(v3);",
	} {
		e.writeStatement(line)
	}
	e.stripDeadPhiCopies(0)
	if got := e.body.String(); got != "    v3 = (frame - 0x18);\n    consume(v3);\n" {
		t.Fatalf("unexpected stack temporaries:\n%s", got)
	}
}

func TestKeepStackReadsAndEscapes(t *testing.T) {
	for _, line := range []string{
		"    v1 = (*((uint64_t *)((frame - 0x8))));",
		"    v1 = (frame - size());",
		"    v1 = (void *)(slot_28);",
		"    v1 = (void *)(slot_30);",
		"    v1 = (frame - 0x8);",
	} {
		e := copyTestEmitter()
		e.frameSize = 64
		e.frameUsed = true
		e.declNameTypes["slot_28"] = &CType{Kind: TypeUInt, Alias: "volatile uint64_t"}
		e.writeStatement(line)
		if strings.Contains(line, "(frame - 0x8);") {
			e.writeStatement("    consume(&v1);")
		}
		before := e.body.String()
		e.stripDeadPhiCopies(0)
		if got := e.body.String(); got != before {
			t.Errorf("lost observable operation %q: %q", before, got)
		}
	}
}
