package ssautil

import "testing"

// A released version keeps only the instruction id; GetValue materializes a
// fresh object for it. A later Replace made with the original pointer must
// still reach the binding, otherwise a late import/member fixup is dropped.
func TestRetainedReplacementWinsAfterDetach(t *testing.T) {
	for _, reloadBefore := range []bool{false, true} {
		name := "no-read"
		if reloadBefore {
			name = "read-then-replace"
		}
		t.Run(name, func(t *testing.T) {
			old, replacement := &dummySSAValue{id: 10}, &dummySSAValue{id: 11}
			v := NewVersioned[*dummySSAValue](1, "binding", false, nil).(*Versioned[*dummySSAValue])
			if err := v.Assign(old); err != nil {
				t.Fatal(err)
			}
			v.DetachRetained(old.id, func(id int64) (*dummySSAValue, bool) {
				return &dummySSAValue{id: id}, true
			})
			if reloadBefore {
				if got := v.GetValue().GetId(); got != old.id {
					t.Fatalf("reload id = %d, want %d", got, old.id)
				}
			}
			v.Replace(old, replacement)
			if got := v.GetValue().GetId(); got != replacement.id {
				t.Fatalf("replacement was lost: got id %d, want %d", got, replacement.id)
			}
			if got := v.GetId(); got != replacement.id {
				t.Fatalf("GetId after replace = %d, want %d", got, replacement.id)
			}
		})
	}
}

func TestRetainedAssignAndReload(t *testing.T) {
	for _, which := range []string{"same", "other", "replace-during-read", "detach-during-read", "miss"} {
		t.Run(which, func(t *testing.T) {
			old, next := &dummySSAValue{id: 17}, &dummySSAValue{id: 18}
			v := NewVersioned[*dummySSAValue](1, "binding", false, nil).(*Versioned[*dummySSAValue])
			if err := v.Assign(old); err != nil {
				t.Fatal(err)
			}
			reads := 0
			v.DetachRetained(old.id, func(id int64) (*dummySSAValue, bool) {
				reads++
				switch which {
				case "replace-during-read":
					v.Replace(old, next)
				case "detach-during-read":
					v.DetachRetained(next.id, func(int64) (*dummySSAValue, bool) { return next, true })
				case "miss":
					return nil, false
				}
				return &dummySSAValue{id: id}, true
			})
			switch which {
			case "same":
				if err := v.Assign(&dummySSAValue{id: old.id}); err != nil {
					t.Fatal(err)
				}
				if v.GetId() != old.id || reads != 0 || v.GetValue().id != old.id {
					t.Fatal("an idempotent assignment lost its retained value")
				}
			case "other":
				if err := v.Assign(next); err != nil {
					t.Fatal(err)
				}
				if v.GetValue() != next || reads != 0 {
					t.Fatal("old row reloaded after assignment")
				}
			case "miss":
				if v.GetValue() != nil || v.GetId() != old.id {
					t.Fatal("a failed load lost its id")
				}
			default:
				if got := v.GetValue(); got != next || v.GetId() != next.id {
					t.Fatal("a stale load overwrote the new binding")
				}
			}
		})
	}
}
