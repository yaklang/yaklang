package model

import (
	"encoding/base64"
	"math/rand"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
)

func FuzzDecodeHTTPFlowPacketMatchesStrconv(f *testing.F) {
	allBytes := make([]byte, 256)
	for i := range allBytes {
		allBytes[i] = byte(i)
	}
	literals := []string{
		"",
		strconv.Quote("你好 🌏"),
		strconv.Quote("HTTP/1.1 200 OK\r\n\r\n你好 🌏\x00"),
		strconv.Quote(string(allBytes)),
		strconv.Quote(strings.Repeat("a", 128) + "\\\"\a\b\f\n\r\t\v"),
		"\"" + strings.Repeat("a", 128) + "\\u4e2d\\U0001f60a\\101\\xff\"",
		"\"" + strings.Repeat("a", 128) + "\\xzz\"",
		"\"\\u4e2d\\U0001f60a\\101\\xff\"",
		"'\\x41'",
		string([]byte{96, 'a', '\r', '\n', 'b', 96}),
		string([]byte{'"', 0xff, '"'}),
		"\"not closed\\\"",
		"\"closed\"trailing",
		"\"unescaped\nnewline\"",
		"\"\\xzz\"",
	}
	rng := rand.New(rand.NewSource(1))
	for range 128 {
		packet := make([]byte, rng.Intn(2048))
		_, _ = rng.Read(packet)
		literals = append(literals, strconv.Quote(string(packet)))
	}

	for _, literal := range literals {
		f.Add(literal)
	}
	f.Fuzz(func(t *testing.T, literal string) {
		want, wantErr := strconv.Unquote(literal)
		got, gotErr := decodeHTTPFlowPacket(literal)
		if wantErr != nil {
			require.ErrorIs(t, gotErr, wantErr)
			return
		}
		require.NoError(t, gotErr)
		require.Equal(t, want, string(got))
	})
}

func TestDecodeHTTPFlowPacketAllocatesOneBufferForJSON(t *testing.T) {
	body := strings.Repeat("{\"id\":1,\"message\":\"ordinary response body\"}\n", 1536)
	packet := "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n" + body
	quoted := strconv.Quote(packet)

	var decoded []byte
	var err error
	allocations := testing.AllocsPerRun(20, func() {
		decoded, err = decodeHTTPFlowPacket(quoted)
	})
	require.NoError(t, err)
	require.Equal(t, packet, string(decoded))
	require.LessOrEqual(t, allocations, 1.0)
}

func TestHTTPFlowModelPreservesOwnedBinaryPackets(t *testing.T) {
	body := []byte{'a', 0xff, 0, 'z'}
	request := append([]byte("POST /upload HTTP/1.1\r\nHost: example.test\r\nContent-Length: 4\r\n\r\n"), body...)
	response := append([]byte("HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\n"), body...)
	f := &schema.HTTPFlow{
		Url:      "http://example.test/upload",
		Method:   "POST",
		Request:  strconv.Quote(string(request)),
		Response: strconv.Quote(string(response)),
	}

	flow, err := buildHTTPFlowGRPCModel(f, false, false, false, false)
	require.NoError(t, err)
	require.Equal(t, request, flow.GetRequest())
	require.Equal(t, response, flow.GetResponse())
	require.Equal(t, "/upload", flow.GetPath())
	require.True(t, flow.GetInvalidForUTF8Request())
	require.True(t, flow.GetInvalidForUTF8Response())
	require.Equal(t, base64.StdEncoding.EncodeToString(body), flow.GetRawRequestBodyBase64())
	require.Equal(t, base64.StdEncoding.EncodeToString(body), flow.GetRawResponseBodyBase64())
	require.Len(t, flow.GetRequestHeader(), 2)
	require.Len(t, flow.GetResponseHeader(), 1)

	flow.Request[len(flow.Request)-1] = 'x'
	flow.Response[len(flow.Response)-1] = 'y'
	require.Equal(t, strconv.Quote(string(request)), f.Request)
	require.Equal(t, strconv.Quote(string(response)), f.Response)
}

func TestHTTPFlowProjectionExcludesResponseWithoutMutatingCanonicalCache(t *testing.T) {
	prev := consts.GetHTTPFlowListInlineMaxContentLength()
	consts.SetHTTPFlowListInlineMaxContentLength(0)
	t.Cleanup(func() { consts.SetHTTPFlowListInlineMaxContentLength(prev) })

	DropHTTPFlowCacheGRPCModelByFlow()
	t.Cleanup(DropHTTPFlowCacheGRPCModelByFlow)

	flow := &schema.HTTPFlow{
		Url:           "http://example.test/path",
		Path:          "/path",
		Method:        "GET",
		Request:       strconv.Quote("GET /path HTTP/1.1\r\nHost: example.test\r\n\r\n"),
		Response:      strconv.Quote("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n<title>projection</title>body"),
		RequestLength: 49,
		BodyLength:    36,
		StatusCode:    200,
		ContentType:   "text/html",
	}
	flow.ID = 42
	flow.CreatedAt = time.Unix(1, 0)
	flow.UpdatedAt = time.Unix(2, 0)

	projected, err := ToHTTPFlowGRPCModelWithoutResponseRaw(flow, false)
	require.NoError(t, err)
	require.NotEmpty(t, projected.GetRequest())
	require.Empty(t, projected.GetResponse())
	require.Empty(t, projected.GetRawResponseBodyBase64())
	require.Equal(t, "projection", projected.GetHtmlTitle())
	require.Equal(t, int64(36), projected.GetBodyLength())
	require.Nil(t, getCacheHTTPFlowGRPCModel(flow, false), "projected list rows must not retain raw responses in cache")

	packetProjected, err := ToHTTPFlowGRPCModelWithListProjection(flow, true, true, true)
	require.NoError(t, err)
	require.Empty(t, packetProjected.GetRequest())
	require.Empty(t, packetProjected.GetResponse())
	require.Empty(t, packetProjected.GetRequestHeader())
	require.Empty(t, packetProjected.GetResponseHeader())
	require.Empty(t, packetProjected.GetRawRequestBodyBase64())
	require.Empty(t, packetProjected.GetRawResponseBodyBase64())
	require.Equal(t, int64(49), packetProjected.GetRequestLength())
	require.Equal(t, int64(36), packetProjected.GetBodyLength())
	require.Equal(t, "projection", packetProjected.GetHtmlTitle())
	require.Nil(t, getCacheHTTPFlowGRPCModel(flow, false), "packet projections must bypass the canonical cache")

	canonical, err := ToHTTPFlowGRPCModel(flow, false)
	require.NoError(t, err)
	require.NotEmpty(t, canonical.GetRequest(), "projection must not mutate the cached canonical request")
	require.NotEmpty(t, canonical.GetResponse(), "projection must not mutate the cached canonical model")
}

func TestHTTPFlowListCacheDoesNotReuseOmittedPackets(t *testing.T) {
	DropHTTPFlowCacheGRPCModelByFlow()
	t.Cleanup(DropHTTPFlowCacheGRPCModelByFlow)

	flow := &schema.HTTPFlow{
		Hash:     "list-cache-budget",
		Url:      "http://example.test/",
		Path:     "/",
		Method:   "GET",
		Request:  strconv.Quote("GET / HTTP/1.1\r\nHost: example.test\r\n\r\n"),
		Response: strconv.Quote("HTTP/1.1 200 OK\r\n\r\n<title>cache</title>"),
	}
	flow.ID = 7

	omitted := *flow
	omitted.Request = ""
	omitted.Response = ""
	omittedModel, err := ToHTTPFlowGRPCModel(&omitted, false)
	require.NoError(t, err)
	require.Empty(t, omittedModel.GetRequest())
	require.Empty(t, omittedModel.GetResponse())

	restored, err := ToHTTPFlowGRPCModel(flow, false)
	require.NoError(t, err)
	require.NotEmpty(t, restored.GetRequest(), "a later list row that includes the packet must not reuse the omitted cache entry")
	require.NotEmpty(t, restored.GetResponse(), "a later list row that includes the packet must not reuse the omitted cache entry")
}
