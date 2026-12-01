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
