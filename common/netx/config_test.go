package netx

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWithDNSDisabledDomainConcurrent(t *testing.T) {
	disable := WithDNSDisabledDomain(" ", " blocked.example.test ", "")
	for i := range 8 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			config := &ReliableDNSConfig{}
			disable(config)
			require.NotNil(t, config.DisabledDomain)
			require.True(t, config.DisabledDomain.Contains("blocked.example.test"))
			require.False(t, config.DisabledDomain.Contains("allowed.example.test"))
		})
	}
}
