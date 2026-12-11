package syntaxflow_scan

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnvMegabytes(t *testing.T) {
	t.Setenv("ROUTE_A_TEST_MB", "")
	require.Equal(t, int64(7)<<20, envMegabytes("ROUTE_A_TEST_MB", 7<<20))

	t.Setenv("ROUTE_A_TEST_MB", "512")
	require.Equal(t, int64(512)<<20, envMegabytes("ROUTE_A_TEST_MB", 7<<20))

	t.Setenv("ROUTE_A_TEST_MB", "bogus")
	require.Equal(t, int64(7)<<20, envMegabytes("ROUTE_A_TEST_MB", 7<<20))
}

// A budget that cannot fit one lane next to the live heap must still run one
// rule; the pool is never zero.
func TestAdaptiveScanConcurrencyNeverBelowOne(t *testing.T) {
	t.Setenv("YAK_SCAN_MEMORY_BUDGET", "1MiB")
	t.Setenv("YAK_SCAN_RULE_WORKING_SET_MB", "1024")
	t.Setenv("YAK_SCAN_RULE_RESERVE_MB", "1024")
	require.Equal(t, 1, adaptiveScanConcurrency())
}

// With room to spare the pool is capped by the CPU count, not by the budget.
func TestAdaptiveScanConcurrencyCappedByCores(t *testing.T) {
	t.Setenv("YAK_SCAN_MEMORY_BUDGET", "100GiB")
	t.Setenv("YAK_SCAN_RULE_WORKING_SET_MB", "1")
	t.Setenv("YAK_SCAN_RULE_RESERVE_MB", "1")
	require.Equal(t, runtime.GOMAXPROCS(0), adaptiveScanConcurrency())
}
