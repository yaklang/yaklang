package funcdefs

import "testing"

func TestFuncdefsLibraryCoverageAndNormalization(t *testing.T) {
	all := All()
	if len(all) < 450 {
		t.Fatalf("funcdefs count = %d, want >= 450", len(all))
	}
	cases := []struct {
		sym        string
		wantName   string
		wantParams int
	}{
		{"VirtualAlloc", "VirtualAlloc", 4},
		{"__imp_VirtualFree", "VirtualFree", 3},
		{"KERNEL32.dll!GetCurrentProcessId@0", "GetCurrentProcessId", 0},
		{"_imp___strdup", "_strdup", 1},
		{"malloc@GLIBC_2.2.5", "malloc", 1},
		{"mmap@plt", "mmap", 6},
	}
	for _, tc := range cases {
		def, ok := Lookup(tc.sym)
		if !ok {
			t.Fatalf("Lookup(%q) failed", tc.sym)
		}
		if def.Name != tc.wantName || len(def.Params) != tc.wantParams {
			t.Fatalf("Lookup(%q) = (%s, %d params), want (%s, %d)", tc.sym, def.Name, len(def.Params), tc.wantName, tc.wantParams)
		}
	}
}
