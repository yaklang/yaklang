package cli

import "testing"

func TestWS4NilFlagSetDoesNotPanic(t *testing.T) {
	ctx := &Context{}
	if n := ctx.NumFlags(); n != 0 {
		t.Fatalf("NumFlags = %d, want 0", n)
	}
	if ctx.IsSet("unknown") {
		t.Fatal("IsSet on nil flagSet must return false")
	}
	if err := ctx.Set("foo", "bar"); err == nil {
		t.Fatal("Set on nil flagSet must return error")
	}
	if err := ctx.GlobalSet("foo", "bar"); err == nil {
		t.Fatal("GlobalSet on nil flagSet must return error")
	}
	if args := ctx.Args(); len(args) != 0 {
		t.Fatalf("Args = %v, want empty", args)
	}
	if v := ctx.value("foo"); v != nil {
		t.Fatalf("value = %v, want nil", v)
	}
	if fs := lookupGlobalFlagSet("foo", ctx); fs != nil {
		t.Fatalf("lookupGlobalFlagSet = %v, want nil", fs)
	}
}
