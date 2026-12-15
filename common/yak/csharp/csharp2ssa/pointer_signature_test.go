package csharp2ssa

import "testing"

func TestFunctionPointerSignatures(t *testing.T) {
	for _, sig := range []string{
		`delegate*<void>`, `delegate* managed<ref int, out int,void>`,
		`delegate* unmanaged[Cdecl, SuppressGCTransition]<void*, int>`,
		`delegate* unmanaged<delegate*<int, int>,ref readonly int>`,
		`delegate*<int, int>[][]`, `delegate*<in int,ref readonly int,ref int>`,
	} {
		if _, err := Frontend("unsafe class Demo { public " + sig + " managed; }"); err != nil {
			t.Errorf("valid %q: %v", sig, err)
		}
	}
	for _, sig := range []string{
		`delegate*<>`, `delegate*<void, int>`, `delegate* other<int>`, `delegate* unmanaged[]<void>`,
		`delegate*<out int>`, `delegate* managed[Cdecl]<int>`, `delegate*<int,>`,
	} {
		if _, err := Frontend("unsafe class Demo { public " + sig + " value; }"); err == nil {
			t.Errorf("accepted %q", sig)
		}
	}
}
