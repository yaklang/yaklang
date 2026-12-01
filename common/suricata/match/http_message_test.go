package match

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHTTPPacketProviderChecksWireStartLine(t *testing.T) {
	require.Nil(t, newHTTPBufferProviderFromPayload(nil, []byte("220 service ready\r\n"), false))
	require.Nil(t, newHTTPBufferProviderFromPayload(nil, []byte("USER guest\r\n"), false))
	require.Nil(t, newHTTPBufferProviderFromPayload(nil, http2ClientPreface, false))

	request := newHTTPBufferProviderFromPayload(nil, []byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"), false)
	require.NotNil(t, request)
	require.NotNil(t, request.GetRequest())
	simpleRequest := newHTTPBufferProviderFromPayload(nil, []byte("GET /\r\n"), false)
	require.NotNil(t, simpleRequest)
	require.NotNil(t, simpleRequest.GetRequest())
	response := newHTTPBufferProviderFromPayload(nil, []byte("HTTP/1.1 204 \r\n\r\n"), false)
	require.NotNil(t, response)
	require.NotNil(t, response.GetResponse())
	require.Equal(t, 204, response.GetResponse().StatusCode)
}

func TestHTTPStreamProviderAcceptsExtensionMethod(t *testing.T) {
	provider := ParseHTTPStream(nil, []byte("PROBE / HTTP/1.1\r\nHost: x\r\n\r\n"))
	require.True(t, provider.IsRequest())
}

func TestHTTPMessageLengthContentLength(t *testing.T) {
	completePayload := []byte("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\n\r\nhello")
	length, complete := HTTPMessageLength(completePayload)
	require.True(t, complete)
	require.Equal(t, len(completePayload), length)

	partialPayload := []byte("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\n\r\nhel")
	_, complete = HTTPMessageLength(partialPayload)
	require.False(t, complete)
}

func TestHTTPMessageLengthChunked(t *testing.T) {
	completePayload := []byte("POST / HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n4\r\npayl\r\n4\r\noade\r\n0\r\n\r\n")
	length, complete := HTTPMessageLength(completePayload)
	require.True(t, complete)
	require.Equal(t, len(completePayload), length)

	partialPayload := []byte("POST / HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n4\r\npayl\r\n")
	_, complete = HTTPMessageLength(partialPayload)
	require.False(t, complete)
}

func TestHTTPMessageLengthHeadersOnly(t *testing.T) {
	payload := []byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	length, complete := HTTPMessageLength(payload)
	require.True(t, complete)
	require.Equal(t, len(payload), length)
}

func TestHTTPMessageLengthOverflow(t *testing.T) {
	payload := []byte("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 9223372036854775807\r\n\r\n")
	length, complete := HTTPMessageLength(payload)
	require.False(t, complete)
	require.Zero(t, length)
}

func TestHTTPUserAgentNegationAndEmpty(t *testing.T) {
	negRule := compileTestRule(t, `alert http any any -> any any (http.user_agent; content:!"DifferentClient"; sid:9915006; rev:1;)`)
	emptyRule := compileTestRule(t, `alert http any any -> any any (http.user_agent; bsize:0; sid:9915099; rev:1;)`)

	cases := []struct {
		name      string
		raw       []byte
		wantNeg   bool
		wantEmpty bool
	}{
		{
			name:      "absent",
			raw:       []byte("GET /ready-b HTTP/1.1\r\nHost: example.test\r\n\r\n"),
			wantNeg:   false,
			wantEmpty: false,
		},
		{
			name:      "explicit-empty-space",
			raw:       []byte("GET /ready-b HTTP/1.1\r\nHost: example.test\r\nUser-Agent: \r\n\r\n"),
			wantNeg:   true,
			wantEmpty: true,
		},
		{
			name:      "explicit-empty-nospace",
			raw:       []byte("GET /ready-b HTTP/1.1\r\nHost: example.test\r\nUser-Agent:\r\n\r\n"),
			wantNeg:   true,
			wantEmpty: true,
		},
		{
			name:      "excluded",
			raw:       []byte("GET /ready-b HTTP/1.1\r\nHost: example.test\r\nUser-Agent: DifferentClient\r\n\r\n"),
			wantNeg:   false,
			wantEmpty: false,
		},
		{
			name:      "normal",
			raw:       []byte("GET /ready-b HTTP/1.1\r\nHost: example.test\r\nUser-Agent: AuditClient\r\n\r\n"),
			wantNeg:   true,
			wantEmpty: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pkt := buildTCPPacket(t, tc.raw)
			shared := ParseHTTPStream(pkt, tc.raw)
			require.NotNil(t, shared)

			gotNegStream, _, err := negRule.MatchStreamEvidenceWithHTTP(pkt, tc.raw, shared)
			require.NoError(t, err)
			require.Equal(t, tc.wantNeg, gotNegStream)

			gotEmptyStream, _, err := emptyRule.MatchStreamEvidenceWithHTTP(pkt, tc.raw, shared)
			require.NoError(t, err)
			require.Equal(t, tc.wantEmpty, gotEmptyStream)

			gotNegPkt, err := negRule.MatchPackageWithError(pkt)
			require.NoError(t, err)
			require.Equal(t, tc.wantNeg, gotNegPkt)

			gotEmptyPkt, err := emptyRule.MatchPackageWithError(pkt)
			require.NoError(t, err)
			require.Equal(t, tc.wantEmpty, gotEmptyPkt)
		})
	}
}
