package yaklib

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDNSCacheOption(t *testing.T) {
	cfg := &_dnsConfig{timeout: 5 * time.Second}
	assert.False(t, cfg.disableCache)

	_dnsConfigOpt_WithCache(false)(cfg)
	assert.True(t, cfg.disableCache)

	_dnsConfigOpt_WithCache(true)(cfg)
	assert.False(t, cfg.disableCache)

	_, ok := DnsExports["cache"]
	assert.True(t, ok, "dns.cache option should be exported")
}
