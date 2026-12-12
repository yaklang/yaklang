package csource

import "testing"

func slotCopyEmitter() *ssaEmitter {
	e := copyTestEmitter()
	e.model = &Model{}
	e.phiValues = nil
	e.frameUsed = true
	e.frameSize = 128
	e.declNameTypes["slot_20"] = signedType(8)
	return e
}

func TestDropUnreadStackWrites(t *testing.T) {
	e := slotCopyEmitter()
	e.writeStatement("    slot_20 = (int64_t)(p0);")
	e.writeStatement("    slot_20 = (v2 & 0x7fULL);")
	e.writeStatement("    v1 = (void *)(slot_20);")
	e.writeStatement("    consume(p0);")
	e.stripDeadPhiCopies(0)
	if got := e.body.String(); got != "    consume(p0);\n" {
		t.Fatalf("dead stack copies survived: %q", got)
	}
}

func TestKeepObservableStackWrites(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
	}{
		{"read", []string{"slot_20 = v2;", "slot_20 = v3;", "return slot_20;"}},
		{"address", []string{"slot_20 = v2;", "consume(&slot_20);"}},
		{"frame displacement", []string{"slot_20 = v2;", "v3 = (frame - 0x8);", "consume(v3 - 0x18);"}},
		{"escaped frame", []string{"slot_20 = v2;", "consume(frame);"}},
		{"direct frame", []string{"slot_20 = v2;", "consume((frame - 0x24));"}},
		{"call", []string{"slot_20 = read_value();"}},
		{"load", []string{"slot_20 = *((int64_t *)p0);"}},
		{"mask with effects", []string{"slot_20 = (next() & 0x7fULL);"}},
		{"unknown type", []string{"slot_20 = v33;"}},
		{"volatile", []string{"slot_20 = v2;"}},
		{"debug name", []string{"slot_20 = v2;"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := slotCopyEmitter()
			if tc.name == "volatile" {
				e.declNameTypes["v2"] = &CType{Kind: TypeUInt, Alias: "volatile uint64_t"}
			}
			e.model.HasDWARF = tc.name == "debug name"
			for _, line := range tc.lines {
				e.writeStatement("    " + line)
			}
			before := e.body.String()
			e.stripDeadPhiCopies(0)
			if got := e.body.String(); got != before {
				t.Fatalf("changed observable code %q to %q", before, got)
			}
		})
	}
}
