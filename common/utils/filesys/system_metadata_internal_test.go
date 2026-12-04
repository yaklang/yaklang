package filesys

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseShowSystemMetadataEnv 固定环境变量语义：只有 1/true/yes/on 才关闭默认隐藏。
func TestParseShowSystemMetadataEnv(t *testing.T) {
	for _, raw := range []string{"1", "true", "TRUE", "True", " yes ", "on", "ON"} {
		require.Truef(t, parseShowSystemMetadataEnv(raw), "env %q should disable the default hiding", raw)
	}
	for _, raw := range []string{"", "0", "false", "no", "off", "anything"} {
		require.Falsef(t, parseShowSystemMetadataEnv(raw), "env %q must keep the default hiding", raw)
	}
}
