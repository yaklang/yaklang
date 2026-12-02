package match

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/andybalholm/brotli"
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

func TestHTTPCLTEBodyChainedEncodingAndResponseStart(t *testing.T) {
	t.Run("cl-te-body-decoded-as-chunked", func(t *testing.T) {
		raw := []byte("POST /clte HTTP/1.1\r\nHost: x\r\nContent-Length: 50\r\nTransfer-Encoding: chunked\r\n\r\n4\r\nevil\r\n0\r\n\r\n")
		parsed := ParseHTTPStream(nil, raw)
		require.NotNil(t, parsed)
		require.Equal(t, []byte("evil"), parsed.Get(modifier.HTTPRequestBody))
	})

	t.Run("chained-deflate-then-gzip-decompression", func(t *testing.T) {
		var zbuf bytes.Buffer
		zw := zlib.NewWriter(&zbuf)
		_, err := zw.Write([]byte("INNER_SECRET_PAYLOAD"))
		require.NoError(t, err)
		require.NoError(t, zw.Close())

		var gzbuf bytes.Buffer
		gw := gzip.NewWriter(&gzbuf)
		_, err = gw.Write(zbuf.Bytes())
		require.NoError(t, err)
		require.NoError(t, gw.Close())

		resp := append([]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Encoding: deflate, gzip\r\nContent-Length: %d\r\n\r\n", gzbuf.Len())), gzbuf.Bytes()...)
		parsed := ParseHTTPStream(nil, resp)
		require.NotNil(t, parsed)
		require.Equal(t, []byte("INNER_SECRET_PAYLOAD"), parsed.Get(modifier.HTTPResponseBody))
		require.True(t, parsed.WasDecompressed())
	})

	t.Run("response-http-start", func(t *testing.T) {
		respRaw := []byte("HTTP/1.1 200 OK\r\nServer: test\r\nContent-Length: 2\r\n\r\nok")
		parsed := ParseHTTPStream(nil, respRaw)
		require.NotNil(t, parsed)
		require.Equal(t, []byte("HTTP/1.1 200 OK\r\nServer: test\r\nContent-Length: 2\r\n\r\n"), parsed.Get(modifier.HTTPStart))
	})

	t.Run("response-brotli-and-chained-gzip-br", func(t *testing.T) {
		var brBuf bytes.Buffer
		bw := brotli.NewWriter(&brBuf)
		_, err := bw.Write([]byte("BROTLI_SECRET_PAYLOAD"))
		require.NoError(t, err)
		require.NoError(t, bw.Close())

		resp := append([]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Encoding: br\r\nContent-Length: %d\r\n\r\n", brBuf.Len())), brBuf.Bytes()...)
		parsed := ParseHTTPStream(nil, resp)
		require.NotNil(t, parsed)
		require.Equal(t, []byte("BROTLI_SECRET_PAYLOAD"), parsed.Get(modifier.HTTPResponseBody))
		require.Equal(t, []byte("BROTLI_SECRET_PAYLOAD"), parsed.Get(modifier.FileData))
		require.True(t, parsed.WasDecompressed())

		var gzBuf bytes.Buffer
		gw := gzip.NewWriter(&gzBuf)
		_, err = gw.Write(brBuf.Bytes())
		require.NoError(t, err)
		require.NoError(t, gw.Close())

		chained := append([]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Encoding: br, gzip\r\nContent-Length: %d\r\n\r\n", gzBuf.Len())), gzBuf.Bytes()...)
		parsedChained := ParseHTTPStream(nil, chained)
		require.NotNil(t, parsedChained)
		require.Equal(t, []byte("BROTLI_SECRET_PAYLOAD"), parsedChained.Get(modifier.HTTPResponseBody))
		require.True(t, parsedChained.WasDecompressed())

		malformed := []byte("HTTP/1.1 200 OK\r\nContent-Encoding: br\r\nContent-Length: 5\r\n\r\n\xff\xfe\xfd\xfc\xfb")
		parsedMalformed := ParseHTTPStream(nil, malformed)
		require.NotNil(t, parsedMalformed)
		require.False(t, parsedMalformed.WasDecompressed())
		require.Equal(t, []byte("\xff\xfe\xfd\xfc\xfb"), parsedMalformed.Get(modifier.HTTPResponseBody))
	})
}

func TestTLSJA3EmptyExtensionsAndServerGrease(t *testing.T) {
	t.Run("clienthello-no-extensions-with-grease-cipher", func(t *testing.T) {
		chBody := make([]byte, 2+32+1+2+4+2)
		binary.BigEndian.PutUint16(chBody[0:2], 0x0303)
		chBody[34] = 0
		binary.BigEndian.PutUint16(chBody[35:37], 4)
		binary.BigEndian.PutUint16(chBody[37:39], 0x0a0a)
		binary.BigEndian.PutUint16(chBody[39:41], 0x1301)
		chBody[41] = 1
		chBody[42] = 0

		hs := append([]byte{1, byte(len(chBody) >> 16), byte(len(chBody) >> 8), byte(len(chBody))}, chBody...)
		rec := append([]byte{22, 0x03, 0x01, byte(len(hs) >> 8), byte(len(hs))}, hs...)

		parsed := ParseTLSStream(nil, rec)
		require.NotNil(t, parsed)
		require.Equal(t, "771,4865,,,", string(parsed.Get(modifier.JA3String)))
		require.Len(t, parsed.Get(modifier.JA3Hash), 32)
	})

	t.Run("serverhello-filters-grease-extension", func(t *testing.T) {
		exts := []byte{
			0x3a, 0x3a, 0x00, 0x00,
			0x00, 0x2b, 0x00, 0x02, 0x03, 0x04,
		}
		shBody := make([]byte, 2+32+1+2+1+2+len(exts))
		binary.BigEndian.PutUint16(shBody[0:2], 0x0303)
		shBody[34] = 0
		binary.BigEndian.PutUint16(shBody[35:37], 0x1301)
		shBody[37] = 0
		binary.BigEndian.PutUint16(shBody[38:40], uint16(len(exts)))
		copy(shBody[40:], exts)

		hs := append([]byte{2, byte(len(shBody) >> 16), byte(len(shBody) >> 8), byte(len(shBody))}, shBody...)
		rec := append([]byte{22, 0x03, 0x03, byte(len(hs) >> 8), byte(len(hs))}, hs...)

		parsed := ParseTLSStream(nil, rec)
		require.NotNil(t, parsed)
		require.Equal(t, "771,4865,43", string(parsed.Get(modifier.JA3SString)))
	})
}

func TestTerminateTruncatedHTTPHeaders(t *testing.T) {
	t.Run("crlf-terminated-header-line", func(t *testing.T) {
		raw := []byte("HTTP/1.0 200 OK\r\nServer:ng1nx\r\n")
		out, ok := TerminateTruncatedHTTPHeaders(raw)
		require.True(t, ok)
		require.Equal(t, []byte("HTTP/1.0 200 OK\r\nServer:ng1nx\r\n\r\n"), out)
	})

	t.Run("bare-lf-terminated-header-line", func(t *testing.T) {
		raw := []byte("HTTP/1.0 200 OK\nServer:ng1nx\n")
		out, ok := TerminateTruncatedHTTPHeaders(raw)
		require.True(t, ok)
		require.Equal(t, []byte("HTTP/1.0 200 OK\nServer:ng1nx\n\n"), out)
	})

	t.Run("partial-last-header-line", func(t *testing.T) {
		raw := []byte("HTTP/1.0 200 OK\r\nServer:ng1nx")
		out, ok := TerminateTruncatedHTTPHeaders(raw)
		require.True(t, ok)
		require.Equal(t, []byte("HTTP/1.0 200 OK\r\nServer:ng1nx\r\n\r\n"), out)
	})

	t.Run("already-complete-or-no-start-line", func(t *testing.T) {
		complete := []byte("HTTP/1.0 200 OK\r\nServer:ng1nx\r\n\r\n")
		_, ok := TerminateTruncatedHTTPHeaders(complete)
		require.False(t, ok)

		incompleteStart := []byte("HTTP/1.0 200 OK")
		_, ok = TerminateTruncatedHTTPHeaders(incompleteStart)
		require.False(t, ok)

		notHTTP := []byte("NOT_HTTP\r\nHeader: val\r\n")
		_, ok = TerminateTruncatedHTTPHeaders(notHTTP)
		require.False(t, ok)
	})
}
