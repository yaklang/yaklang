package reify

import (
	"context"
	"os"
	"testing"
)

func TestVerifyAddressChecks(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skipf("os.Executable: %v", err)
	}
	artifact, _, err := Inspect(context.Background(), exe)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	defer artifact.Close()
	entry, ok := artifact.Image.EntryPoint()
	if !ok {
		t.Skip("test binary has no entry point")
	}
	result, err := VerifyAddress(context.Background(), artifact, entry)
	if err != nil {
		t.Fatalf("VerifyAddress: %v", err)
	}
	if result == nil || result.Address != entry || len(result.Checks) < 3 {
		t.Fatalf("verification = %+v", result)
	}
	seen := map[string]bool{}
	for _, check := range result.Checks {
		seen[check.Name] = true
	}
	for _, name := range []string{"address_mapped", "virtual_file_bytes_equal", "function_boundary"} {
		if !seen[name] {
			t.Fatalf("missing check %q in %+v", name, result.Checks)
		}
	}
	if _, err := VerifyAddress(context.Background(), nil, 0); err == nil {
		t.Fatal("nil artifact accepted")
	}
}
