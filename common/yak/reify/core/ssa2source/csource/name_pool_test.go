package csource

import "testing"

// A reused name stays live until the new value's last read. Leaving the old end
// in place lets a third value take a name that is still live.
func TestPickFreeNameMovesTheEnd(t *testing.T) {
	slots := []*nameSlot{{end: 3, name: "v1"}}
	if name, ok := pickFreeName(slots, 5, 9); !ok || name != "v1" {
		t.Fatalf("first reuse = %q, %v; want v1", name, ok)
	}
	if _, ok := pickFreeName(slots, 7, 8); ok {
		t.Fatal("a value inside the reused range took the name")
	}
	if name, ok := pickFreeName(slots, 10, 12); !ok || name != "v1" {
		t.Fatalf("second reuse = %q, %v; want v1", name, ok)
	}
	if _, ok := pickFreeName(slots, 11, 13); ok {
		t.Fatal("a value inside the second range took the name")
	}
}

func TestPickFreeNameRejectsLiveSlot(t *testing.T) {
	slots := []*nameSlot{{end: 8, name: "v1"}}
	if _, ok := pickFreeName(slots, 8, 9); ok {
		t.Fatal("a slot live at the definition position was reused")
	}
}
