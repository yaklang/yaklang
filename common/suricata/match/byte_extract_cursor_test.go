package match

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestByteExtractMovesRelativeCursor(t *testing.T) {
	payload := []byte("GET / HTTP/1.1\r\nAuthorization: eyJ.gGLVRqXFRbyc0QQRXWBop5f71ycy7uyGeg2KI81DPI4\r\n\r\n")
	pkt := buildTCPPacket(t, payload)

	ruleVar := `alert tcp-pkt any any -> any 80 (msg:"TEST #1: distance using variable"; content:"Authorization:"; content:"5f71ycy"; distance:0; byte_extract:1,0,option_len,string,relative; content:!"|38|"; distance:option_len; within:1; content:"|37|"; distance:-1; within:1; content:"|49|"; distance:option_len; within:1; sid:1;)`
	ruleScalar := `alert tcp-pkt any any -> any 80 (msg:"TEST #2: distance using scalar value"; content:"Authorization:"; content:"5f71ycy"; distance:0; byte_extract:1,0,option_len,string,relative; content:!"|38|"; distance:7; within:1; content:"|37|"; distance:-1; within:1; content:"|49|"; distance:option_len; within:1; sid:2;)`

	for _, r := range []string{ruleVar, ruleScalar} {
		m := compileTestRule(t, r)
		matched, err := m.MatchPackageWithError(pkt)
		require.NoError(t, err)
		require.True(t, matched)
	}

	negPayload := []byte("GET / HTTP/1.1\r\nAuthorization: eyJ.gGLVRqXFRbyc0QQRXWBop5f71ycy7uyGeg2KX81DPI4\r\n\r\n")
	negPkt := buildTCPPacket(t, negPayload)
	for _, r := range []string{ruleVar, ruleScalar} {
		m := compileTestRule(t, r)
		matched, err := m.MatchPackageWithError(negPkt)
		require.NoError(t, err)
		require.False(t, matched)
	}
}
