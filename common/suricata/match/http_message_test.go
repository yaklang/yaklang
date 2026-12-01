package match

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
)

func TestHTTPPacketProviderChecksWireStartLine(t *testing.T) {
	require.Nil(t, newHTTPBufferProviderFromPayload(nil, []byte("220 service ready\r\n"), false, false))
	require.Nil(t, newHTTPBufferProviderFromPayload(nil, []byte("USER guest\r\n"), false, false))
	require.Nil(t, newHTTPBufferProviderFromPayload(nil, http2ClientPreface, false, false))

	request := newHTTPBufferProviderFromPayload(nil, []byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"), false, false)
	require.NotNil(t, request)
	require.NotNil(t, request.GetRequest())
	simpleRequest := newHTTPBufferProviderFromPayload(nil, []byte("GET /\r\n"), false, false)
	require.NotNil(t, simpleRequest)
	require.NotNil(t, simpleRequest.GetRequest())
	response := newHTTPBufferProviderFromPayload(nil, []byte("HTTP/1.1 204 \r\n\r\n"), false, false)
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

func TestHTTPMessageFramingAdversarial(t *testing.T) {
	t.Run("bare-lf-request", func(t *testing.T) {
		raw := []byte("GET /lf HTTP/1.1\nHost: x\n\n")
		length, complete, isResp, isHead, isInterim := HTTPMessageFraming(raw, false, false)
		require.True(t, complete)
		require.Equal(t, len(raw), length)
		require.False(t, isResp)
		require.False(t, isHead)
		require.False(t, isInterim)

		provider := ParseHTTPStream(nil, raw)
		require.NotNil(t, provider)
		require.True(t, provider.IsRequest())
		require.Equal(t, "/lf", string(provider.Get(modifier.HTTPUri)))
	})

	t.Run("cl-te-smuggle-prioritizes-chunked", func(t *testing.T) {
		first := "POST /smuggle HTTP/1.1\r\nHost: x\r\nContent-Length: 4\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n"
		second := "GET /second HTTP/1.1\r\nHost: x\r\n\r\n"
		raw := []byte(first + second)

		length, complete, isResp, _, _ := HTTPMessageFraming(raw, false, false)
		require.True(t, complete)
		require.False(t, isResp)
		require.Equal(t, len(first), length)
		require.Equal(t, second, string(raw[length:]))
	})

	t.Run("head-and-1xx-bodyless-responses", func(t *testing.T) {
		headResp := []byte("HTTP/1.1 200 OK\r\nContent-Length: 999999\r\n\r\n")
		length, complete, isResp, _, isInterim := HTTPMessageFraming(headResp, true, false)
		require.True(t, complete)
		require.True(t, isResp)
		require.False(t, isInterim)
		require.Equal(t, len(headResp), length)

		parsedHead := ParseHTTPStreamFramed(nil, headResp, true)
		require.NotNil(t, parsedHead)
		require.True(t, parsedHead.IsResponse())
		require.Equal(t, "200", string(parsedHead.Get(modifier.HTTPStatCode)))
		require.Empty(t, parsedHead.Get(modifier.HTTPResponseBody))

		interim := []byte("HTTP/1.1 100 Continue\r\n\r\n")
		length, complete, isResp, _, isInterim = HTTPMessageFraming(interim, false, false)
		require.True(t, complete)
		require.True(t, isResp)
		require.True(t, isInterim)
		require.Equal(t, len(interim), length)

		parsedInterim := ParseHTTPStreamFramed(nil, interim, false)
		require.NotNil(t, parsedInterim)
		require.True(t, parsedInterim.IsResponse())
		require.Equal(t, "100", string(parsedInterim.Get(modifier.HTTPStatCode)))
	})

	t.Run("close-delimited-eof-vs-truncated-headers", func(t *testing.T) {
		eofResp := []byte("HTTP/1.0 200 OK\r\nServer: legacy\r\n\r\nsecret-eof-body")
		_, complete, _, _, _ := HTTPMessageFraming(eofResp, false, false)
		require.False(t, complete)

		length, complete, isResp, _, _ := HTTPMessageFraming(eofResp, false, true)
		require.True(t, complete)
		require.True(t, isResp)
		require.Equal(t, len(eofResp), length)

		parsedEOF := ParseHTTPStreamFramed(nil, eofResp, false)
		require.NotNil(t, parsedEOF)
		require.Equal(t, []byte("secret-eof-body"), parsedEOF.Get(modifier.HTTPResponseBody))

		truncated := []byte("HTTP/1.0 200 OK\r\nServer: legacy\r\n")
		_, complete, _, _, _ = HTTPMessageFraming(truncated, false, true)
		require.False(t, complete)
	})
}
