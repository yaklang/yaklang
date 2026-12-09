package ssaconfig

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// GetScanConcurrency reports DefaultCPUConcurrency when unset, so the scan
// package must be able to tell "unset" from "explicitly set to the default".
func TestHasScanConcurrencyDistinguishesDefault(t *testing.T) {
	cfg := &Config{}
	require.False(t, cfg.HasScanConcurrency())
	require.Equal(t, uint32(DefaultCPUConcurrency()), cfg.GetScanConcurrency(),
		"effective concurrency must follow max(1, GOMAXPROCS-1), not a fixed constant")

	cfg.SyntaxFlowScan = &SyntaxFlowScanConfig{Concurrency: 3}
	require.True(t, cfg.HasScanConcurrency())
	require.Equal(t, uint32(3), cfg.GetScanConcurrency())
}
