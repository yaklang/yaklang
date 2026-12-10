package match

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"github.com/yaklang/yaklang/common/utils"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/andybalholm/brotli"
	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/pcapx"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/rule"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"golang.org/x/net/http/httpguts"

	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
)

type HttpFlow struct {
	ReqInstance *http.Request
	Src         string
	SrcPort     int
	Dst         string
	DstPort     int
	Req         []byte
	Rsp         []byte

	TrafficFlow *pcaputil.TrafficFlow
	packets     []gopacket.Packet
	parseOnce   *sync.Once
}

func (h *HttpFlow) ToRequestPacket() []gopacket.Packet {
	if h.parseOnce == nil {
		h.parseOnce = new(sync.Once)
	}
	h.parseOnce.Do(func() {
		h.packets = h.createRequestPacket()
	})
	return h.packets
}

func (h *HttpFlow) createRequestPacket() []gopacket.Packet {
	packets := make([]gopacket.Packet, 0, 2)

	// 如果 TrafficFlow 不为空，优先使用其中的网络信息
	if h.TrafficFlow != nil {
		h.Src = h.TrafficFlow.ClientConn.LocalIP().String()
		h.Dst = h.TrafficFlow.ClientConn.RemoteIP().String()
		h.SrcPort = h.TrafficFlow.ClientConn.LocalPort()
		h.DstPort = h.TrafficFlow.ClientConn.RemotePort()
	}
	if h.Src == "" {
		h.Src = utils.GetLocalIPAddress()
	}

	if h.Dst == "" {
		h.Dst = utils.GetRandomIPAddress()
	}

	if h.DstPort <= 0 {
		h.DstPort = 80
	}

	if h.SrcPort <= 0 {
		h.SrcPort = 10000 + rand.Intn(30000)
	}

	if len(h.Req) > 0 {
		bytes, err := pcapx.PacketBuilder(
			pcapx.WithEthernet_NextLayerType("ip"),
			pcapx.WithEthernet_SrcMac("00:00:00:00:00:00"),
			pcapx.WithEthernet_DstMac("00:00:00:00:00:00"),
			pcapx.WithIPv4_SrcIP(h.Src),
			pcapx.WithIPv4_DstIP(h.Dst),
			pcapx.WithTCP_SrcPort(h.SrcPort),
			pcapx.WithTCP_DstPort(h.DstPort),
			pcapx.WithPayload(h.Req),
		)
		if err != nil {
			log.Errorf("build packet failed: %v", err)
		}
		if len(bytes) > 0 {
			packet := gopacket.NewPacket(bytes, layers.LayerTypeEthernet, gopacket.NoCopy)
			if packet.ErrorLayer() == nil {
				packets = append(packets, packet)
			}
		}
	}

	if len(h.Rsp) > 0 {
		bytes, err := pcapx.PacketBuilder(
			pcapx.WithEthernet_NextLayerType("ip"),
			pcapx.WithEthernet_SrcMac("00:00:00:00:00:00"),
			pcapx.WithEthernet_DstMac("00:00:00:00:00:00"),
			pcapx.WithIPv4_SrcIP(h.Dst),
			pcapx.WithIPv4_DstIP(h.Src),
			pcapx.WithTCP_SrcPort(h.DstPort),
			pcapx.WithTCP_DstPort(h.SrcPort),
			pcapx.WithPayload(h.Rsp),
		)
		if err != nil {
			log.Errorf("build packet failed: %v", err)
		}
		if len(bytes) > 0 {
			packet := gopacket.NewPacket(bytes, layers.LayerTypeEthernet, gopacket.NoCopy)
			if packet.ErrorLayer() == nil {
				packets = append(packets, packet)
			}
		}
	}

	return packets
}

// HTTPBufferProvider exposes a pre-parsed HTTP message so callers such as
// StatefulEngine can parse once per stream event and reuse the extracted
// sticky buffers across prefiltering and candidate rule verification.
type HTTPBufferProvider struct {
	inner *httpProvider
}

// ParseHTTPStream parses a complete HTTP request or response from payload once.
// Returns nil when payload is not a complete HTTP message.
func ParseHTTPStream(pk gopacket.Packet, payload []byte) *HTTPBufferProvider {
	return ParseHTTPStreamFramed(pk, payload, false)
}

// ParseHTTPStreamFramed parses a complete HTTP message framed by the caller,
// honoring headResponse when framing a response to a HEAD request.
func ParseHTTPStreamFramed(pk gopacket.Packet, payload []byte, headResponse bool) *HTTPBufferProvider {
	if !LooksLikeHTTP(payload) {
		return nil
	}
	p := newHTTPBufferProviderFromPayload(pk, payload, true, headResponse)
	if p == nil {
		return nil
	}
	return &HTTPBufferProvider{inner: p}
}

// NewTransactionalHTTPProvider pairs a request and response HTTPBufferProvider
// for Suricata 8 transactional ("=>") HTTP inspection.
func NewTransactionalHTTPProvider(req, resp *HTTPBufferProvider) *HTTPBufferProvider {
	if req == nil && resp == nil {
		return nil
	}
	var reqInner, respInner *httpProvider
	if req != nil {
		reqInner = req.inner
	}
	if resp != nil {
		respInner = resp.inner
	}
	return &HTTPBufferProvider{inner: &httpProvider{txReq: reqInner, txResp: respInner}}
}

// Get returns the extracted bytes for the given HTTP sticky buffer modifier.
func (p *HTTPBufferProvider) Get(mdf modifier.Modifier) []byte {
	if p == nil || p.inner == nil {
		return nil
	}
	return p.inner.Get(mdf)
}

// GetDirected resolves mdf respecting an explicit directional disambiguator
// (to_server / to_client) on transactional HTTP pairs.
func (p *HTTPBufferProvider) GetDirected(mdf modifier.Modifier, subDir uint8) []byte {
	if p == nil || p.inner == nil {
		return nil
	}
	return p.inner.GetDirected(mdf, subDir)
}

// IsRequest reports whether the parsed HTTP message (or transactional pair)
// includes a client request.
func (p *HTTPBufferProvider) IsRequest() bool {
	return p != nil && p.inner != nil && (p.inner.GetRequest() != nil || p.inner.txReq != nil)
}

// IsResponse reports whether the parsed HTTP message (or transactional pair)
// includes a server response.
func (p *HTTPBufferProvider) IsResponse() bool {
	return p != nil && p.inner != nil && (p.inner.GetResponse() != nil || p.inner.txResp != nil)
}

// IsTransactional reports whether the provider pairs both request and response.
func (p *HTTPBufferProvider) IsTransactional() bool {
	return p != nil && p.inner != nil && (p.inner.txReq != nil || p.inner.txResp != nil)
}

// GetHeaderLines returns individual "Name: Value" lines for multi-buffer
// http.request_header / http.response_header inspection.
func (p *HTTPBufferProvider) GetHeaderLines(mdf modifier.Modifier) [][]byte {
	if p == nil || p.inner == nil {
		return nil
	}
	return p.inner.GetHeaderLines(mdf)
}

// WasDecompressed reports whether the HTTP message body was decompressed
// (gzip/deflate) during inspection.
func (p *HTTPBufferProvider) WasDecompressed() bool {
	return p != nil && p.inner != nil && p.inner.decompressed
}

// IsDoH reports whether the decoded HTTP transaction carries DNS-over-HTTP
// (/dns-query or application/dns-message content negotiation).
func (p *HTTPBufferProvider) IsDoH() bool {
	if p == nil || p.inner == nil {
		return false
	}
	if req := p.inner.GetRequest(); req != nil {
		if strings.HasPrefix(req.RequestURI, "/dns-query") {
			return true
		}
		if strings.Contains(strings.ToLower(req.Header.Get("Accept")), "application/dns-message") ||
			strings.Contains(strings.ToLower(req.Header.Get("Content-Type")), "application/dns-message") {
			return true
		}
	}
	if res := p.inner.GetResponse(); res != nil {
		if strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "application/dns-message") {
			return true
		}
	}
	return false
}

// LooksLikeHTTP performs a bounded prefix check to fast-fail non-HTTP
// stream payloads before running any HTTP parser or HTTP rule bucket.
func LooksLikeHTTP(payload []byte) bool {
	if bytes.HasPrefix(payload, http2ClientPreface) {
		return false
	}
	if hasCommonHTTPPrefix(payload) {
		return true
	}
	_, ok := httpStartLine(payload[:min(len(payload), 4096)])
	return ok
}

func hasCommonHTTPPrefix(payload []byte) bool {
	if len(payload) < 4 {
		return false
	}
	switch payload[0] {
	case 'H': // HTTP/ or HEAD
		return bytes.HasPrefix(payload, []byte("HTTP/")) || bytes.HasPrefix(payload, []byte("HEAD "))
	case 'G': // GET
		return bytes.HasPrefix(payload, []byte("GET "))
	case 'P': // POST, PUT, PATCH, PROPFIND, PROPPATCH, PURGE, PRI
		return bytes.HasPrefix(payload, []byte("POST ")) ||
			bytes.HasPrefix(payload, []byte("PUT ")) ||
			bytes.HasPrefix(payload, []byte("PATCH ")) ||
			bytes.HasPrefix(payload, []byte("PROPFIND ")) ||
			bytes.HasPrefix(payload, []byte("PROPPATCH ")) ||
			bytes.HasPrefix(payload, []byte("PURGE ")) ||
			bytes.HasPrefix(payload, []byte("PRI "))
	case 'D': // DELETE
		return bytes.HasPrefix(payload, []byte("DELETE "))
	case 'O': // OPTIONS
		return bytes.HasPrefix(payload, []byte("OPTIONS "))
	case 'C': // CONNECT, COPY
		return bytes.HasPrefix(payload, []byte("CONNECT ")) || bytes.HasPrefix(payload, []byte("COPY "))
	case 'T': // TRACE
		return bytes.HasPrefix(payload, []byte("TRACE "))
	case 'M': // MKCOL, MOVE, M-SEARCH
		return bytes.HasPrefix(payload, []byte("MKCOL ")) ||
			bytes.HasPrefix(payload, []byte("MOVE ")) ||
			bytes.HasPrefix(payload, []byte("M-SEARCH "))
	case 'L': // LOCK
		return bytes.HasPrefix(payload, []byte("LOCK "))
	case 'U': // UNLOCK
		return bytes.HasPrefix(payload, []byte("UNLOCK "))
	case 'R': // REPORT
		return bytes.HasPrefix(payload, []byte("REPORT "))
	case 'S': // SEARCH
		return bytes.HasPrefix(payload, []byte("SEARCH "))
	}
	return false
}

// LooksLikeTLS performs a cheap O(1) header check matching parseTLSRecords:
// ChangeCipherSpec (20), Alert (21), Handshake (22), or ApplicationData (23)
// with a complete first record present in payload.
func LooksLikeTLS(payload []byte) bool {
	if len(payload) < 5 {
		return false
	}
	if payload[0] < 20 || payload[0] > 23 {
		return false
	}
	length := int(binary.BigEndian.Uint16(payload[3:5]))
	return length > 0 && 5+length <= len(payload)
}

func httpParser(c *matchContext) error {
	if !c.Must(c.Rule.ContentRuleConfig != nil) {
		return nil
	}

	provider := c.sharedHTTP
	if provider == nil {
		// Stream inspection passes reassembled bytes through overridePayload while
		// the real packet still supplies IP/TCP headers. Packet matching keeps the
		// legacy behavior of accepting header blocks without a trailing blank line.
		payload := c.overridePayload
		requireComplete := len(payload) > 0
		if len(payload) == 0 {
			if c.PK == nil || c.PK.TransportLayer() == nil {
				return nil
			}
			payload = c.PK.TransportLayer().LayerPayload()
		}
		provider = newHTTPBufferProviderFromPayload(c.PK, payload, requireComplete, false)
	}
	if !c.Must(provider != nil) {
		return nil
	}

	// register buffer provider
	c.SetBufferProvider(provider.Get)
	c.SetDirectedBufferProvider(provider.GetDirected)
	c.Value["httpProvider"] = provider
	c.Value["data"] = provider.Parsed()
	c.Value["isReq"] = provider.GetRequest() != nil || provider.txReq != nil

	return nil
}

func attachHTTPMatcher(c *matchContext) {
	if c.Rule.ContentRuleConfig.HTTPConfig != nil {
		c.Attach(httpReqMatcher)
	}
}

func httpReqMatcher(c *matchContext) error {
	if cf := c.Rule.ContentRuleConfig.HTTPConfig; cf != nil {
		isRequest, _ := c.Value["isReq"].(bool)
		if !c.Must(isRequest) {
			return nil
		}
		if cf.Uricontent != "" {
			log.Errorf("uricontent has been deprecated and not implemented yet")
		}
		if !c.Must(cf.Urilen.Match(len(c.GetBuffer(modifier.HTTPUri)))) {
			return nil
		}
	}
	return nil
}

func httpResMatcher(_ *matchContext) error {
	// 没有需要匹配的
	return nil
}

const maxHTTPDecompressBytes = 4 << 20 // 4 MiB hard cap against zip bombs

type httpProvider struct {
	PK gopacket.Packet

	// cache
	raw          []byte
	body         []byte
	bodyCached   bool
	decompressed bool
	headResponse bool
	isHTTP2      bool
	h2Body       []byte
	h2Wire       []wireHTTPHeader
	h2RawURI     []byte
	bufCache     map[modifier.Modifier][]byte
	req          *http.Request
	res          *http.Response
	txReq        *httpProvider
	txResp       *httpProvider
}

// if success, return value not nil
func newHTTPBufferProvider(pk gopacket.Packet) *httpProvider {
	if pk == nil || pk.TransportLayer() == nil {
		return nil
	}
	return newHTTPBufferProviderFromPayload(pk, pk.TransportLayer().LayerPayload(), false, false)
}

func httpStartLine(payload []byte) (response, valid bool) {
	line, _, terminated := bytes.Cut(lowhttp.TrimLeftHTTPPacket(payload), []byte("\n"))
	line = bytes.TrimRight(line, "\r \t")
	if bytes.Equal(line, []byte("PRI * HTTP/2.0")) {
		return false, false
	}
	first, rest, ok := bytes.Cut(line, []byte(" "))
	if !ok {
		return false, false
	}
	if bytes.HasPrefix(first, []byte("HTTP/")) {
		_, _, validVersion := http.ParseHTTPVersion(string(first))
		code, _, _ := bytes.Cut(bytes.TrimLeft(rest, " "), []byte(" "))
		return true, validVersion && len(code) == 3 &&
			code[0] >= '1' && code[0] <= '9' &&
			code[1] >= '0' && code[1] <= '9' &&
			code[2] >= '0' && code[2] <= '9'
	}
	// HTTP/0.9 simple requests use GET with an absolute path and no version.
	if terminated && bytes.Equal(first, []byte("GET")) && bytes.HasPrefix(rest, []byte("/")) && bytes.IndexAny(rest, " \t\r") < 0 {
		return false, true
	}
	targetEnd := bytes.LastIndexByte(rest, ' ')
	if targetEnd <= 0 {
		return false, false
	}
	_, _, validVersion := http.ParseHTTPVersion(string(rest[targetEnd+1:]))
	return false, validVersion && httpguts.ValidHeaderFieldName(string(first)) && len(bytes.TrimSpace(rest[:targetEnd])) > 0
}

func newHTTPBufferProviderFromPayload(pk gopacket.Packet, payload []byte, requireComplete bool, headResponse bool) *httpProvider {
	// The lowhttp parsers can repair arbitrary input. Require an HTTP
	// start line on the wire before exposing any detection buffers.
	response, valid := httpStartLine(payload)
	if !valid {
		return nil
	}
	// Do not expose a partial HTTP stream message as matchable. Waiting for
	// the header block and a declared body prevents split request lines or
	// partial bodies from producing early or duplicate matches; packet
	// matching keeps the legacy tolerance.
	if requireComplete {
		if _, complete, _, _, _ := HTTPMessageFraming(payload, headResponse, true); !complete {
			return nil
		}
	}
	if response {
		var res *http.Response
		var err error
		if requireComplete {
			_, headerLen, hasHeaders := findHTTPHeaderEnd(payload)
			if headResponse || (hasHeaders && len(payload) == headerLen) {
				res, err = utils.ReadSingleHTTPResponseFromBufioReader(bytes.NewReader(payload), &http.Request{Method: http.MethodHead})
			} else {
				// The bufio reader decodes a chunked response body; the legacy
				// packet parser intentionally keeps the raw wire body.
				res, err = lowhttp.ReadHTTPResponseFromBufioReader(bytes.NewReader(payload), &http.Request{Method: http.MethodGet})
			}
		} else {
			res, err = lowhttp.ParseBytesToHTTPResponse(payload)
		}
		if err != nil {
			return nil
		}
		return &httpProvider{
			PK:           pk,
			res:          res,
			raw:          payload,
			headResponse: headResponse,
		}
	}
	var request *http.Request
	var err error
	if requireComplete {
		// The bufio reader decodes chunked bodies and stops at Content-Length.
		request, err = lowhttp.ReadHTTPRequestFromBufioReader(bufio.NewReader(bytes.NewReader(payload)))
	} else {
		request, err = lowhttp.ParseBytesToHttpRequest(payload)
	}
	if err != nil {
		// httpStartLine already validated an HTTP request start line; tolerate
		// malformed request targets (e.g. unencoded spaces in URI) that stdlib
		// net/http rejects.
		request = parseTolerantHTTPRequest(payload)
		if request == nil {
			return nil
		}
	}
	return &httpProvider{
		PK:  pk,
		req: request,
		raw: payload,
	}
}

func parseTolerantHTTPRequest(payload []byte) *http.Request {
	trimmed := lowhttp.TrimLeftHTTPPacket(payload)
	firstLine, _, _ := bytes.Cut(trimmed, []byte("\n"))
	firstLine = bytes.TrimSuffix(firstLine, []byte("\r"))
	sp := bytes.IndexByte(firstLine, ' ')
	if sp <= 0 {
		return nil
	}
	method := string(firstLine[:sp])
	rest := bytes.TrimLeft(firstLine[sp+1:], " \t")
	proto := "HTTP/1.1"
	major, minor := 1, 1
	rawURI := rest
	if lastSp := bytes.LastIndexAny(rest, " \t"); lastSp > 0 {
		cand := rest[lastSp+1:]
		if bytes.HasPrefix(cand, []byte("HTTP/")) {
			if m, n, ok := http.ParseHTTPVersion(string(cand)); ok {
				major, minor = m, n
				proto = string(cand)
				rawURI = bytes.TrimRight(rest[:lastSp], " \t")
			}
		}
	}
	hdr := make(http.Header)
	headerEnd, headerLen, hasHdrEnd := findHTTPHeaderEnd(trimmed)
	if !hasHdrEnd {
		headerEnd = len(trimmed)
		headerLen = len(trimmed)
	}
	if st := bytes.IndexByte(trimmed, '\n'); st >= 0 && st+1 <= headerEnd {
		for _, wh := range parseWireHTTPHeaders(trimmed[st+1 : headerEnd]) {
			for _, v := range wh.values {
				hdr.Add(wh.name, v)
			}
		}
	}
	body := trimmed[headerLen:]
	return &http.Request{
		Method:        method,
		RequestURI:    string(rawURI),
		Proto:         proto,
		ProtoMajor:    major,
		ProtoMinor:    minor,
		Host:          hdr.Get("Host"),
		Header:        hdr,
		ContentLength: int64(len(body)),
		Body:          io.NopCloser(bytes.NewReader(body)),
	}
}

func findHTTPHeaderEnd(payload []byte) (headerEnd, headerLength int, ok bool) {
	for i := 0; i < len(payload); i++ {
		if payload[i] != '\n' {
			continue
		}
		end := i
		if end > 0 && payload[end-1] == '\r' {
			end--
		}
		if i+1 < len(payload) && payload[i+1] == '\n' {
			return end, i + 2, true
		}
		if i+2 < len(payload) && payload[i+1] == '\r' && payload[i+2] == '\n' {
			return end, i + 3, true
		}
	}
	return 0, 0, false
}

func nextHTTPLine(b []byte) (line []byte, next int, ok bool) {
	nl := bytes.IndexByte(b, '\n')
	if nl < 0 {
		return nil, 0, false
	}
	line = bytes.TrimSuffix(b[:nl], []byte("\r"))
	return line, nl + 1, true
}

func skipHTTPNewline(b []byte) (int, bool) {
	if bytes.HasPrefix(b, []byte("\r\n")) {
		return 2, true
	}
	if bytes.HasPrefix(b, []byte("\n")) {
		return 1, true
	}
	return 0, false
}

func rawHeaderValue(raw []byte, name string) []byte {
	headerEnd, _, ok := findHTTPHeaderEnd(raw)
	headerBlock := raw
	if ok {
		headerBlock = raw[:headerEnd]
	}
	lines := bytes.Split(headerBlock, []byte("\n"))
	for _, line := range lines[1:] {
		line = bytes.TrimSuffix(line, []byte("\r"))
		key, value, ok := bytes.Cut(line, []byte(":"))
		if !ok {
			continue
		}
		if bytes.EqualFold(bytes.TrimSpace(key), []byte(name)) {
			trimmed := bytes.TrimSpace(value)
			if len(trimmed) == 0 {
				return []byte{}
			}
			return trimmed
		}
	}
	return nil
}

func headerBuffer(hdr http.Header, name string) []byte {
	if len(hdr) == 0 {
		return nil
	}
	if values, ok := hdr[name]; ok && len(values) > 0 {
		if values[0] == "" {
			return []byte{}
		}
		return []byte(values[0])
	}
	canonical := textproto.CanonicalMIMEHeaderKey(name)
	if values, ok := hdr[canonical]; ok && len(values) > 0 {
		if values[0] == "" {
			return []byte{}
		}
		return []byte(values[0])
	}
	for k, values := range hdr {
		if strings.EqualFold(k, name) && len(values) > 0 {
			if values[0] == "" {
				return []byte{}
			}
			return []byte(values[0])
		}
	}
	return nil
}

// InspectHTTPFirstLine extracts whether payload starts with an HTTP response
// status line or HTTP request line along with the method or status code.
// It waits for a complete first line ('\n') before reporting ok=true.
func InspectHTTPFirstLine(payload []byte) (isResp bool, method string, statusCode int, ok bool) {
	nl := bytes.IndexByte(payload, '\n')
	if nl < 0 {
		return false, "", 0, false
	}
	line := bytes.TrimSuffix(payload[:nl], []byte("\r"))
	fields := bytes.Fields(line)
	if len(fields) >= 2 && bytes.HasPrefix(fields[0], []byte("HTTP/")) {
		code, err := strconv.Atoi(string(fields[1]))
		if err != nil {
			return false, "", 0, false
		}
		return true, "", code, true
	}
	if len(fields) >= 3 && bytes.HasPrefix(fields[len(fields)-1], []byte("HTTP/")) {
		return false, strings.ToUpper(string(fields[0])), 0, true
	}
	if len(fields) >= 2 && len(fields[0]) > 0 {
		return false, strings.ToUpper(string(fields[0])), 0, true
	}
	return false, "", 0, false
}

// HTTPMessageLength returns the byte length of the first complete HTTP message
// in payload. The boolean is false while the header block or the declared body
// is still incomplete, allowing the engine to wait for more stream bytes.
func HTTPMessageLength(payload []byte) (int, bool) {
	length, complete, _, _, _ := HTTPMessageFraming(payload, false, true)
	return length, complete
}

// HTTPMessageFraming frames the first HTTP/1.x request or response in payload.
// It supports CRLF and bare-LF line endings, prioritizes Transfer-Encoding:
// chunked over Content-Length (defeating CL.TE smuggling), respects bodyless
// HEAD/1xx/204/304 responses, and handles close-delimited responses when eof is
// true.
func HTTPMessageFraming(payload []byte, headResponse bool, eof bool) (length int, complete bool, isResponse bool, isHeadReq bool, isInterimResp bool) {
	headerEnd, headerLength, ok := findHTTPHeaderEnd(payload)
	if !ok {
		return 0, false, false, false, false
	}
	body := payload[headerLength:]
	contentLength := -1
	chunked := false
	lines := bytes.Split(payload[:headerEnd], []byte("\n"))
	request, http11 := false, false
	statusCode := 0
	if len(lines) > 0 {
		startLine := bytes.TrimSuffix(lines[0], []byte("\r"))
		fields := bytes.Fields(startLine)
		if len(fields) >= 2 && bytes.HasPrefix(fields[0], []byte("HTTP/")) {
			isResponse = true
			if code, err := strconv.Atoi(string(fields[1])); err == nil {
				statusCode = code
				isInterimResp = code >= 100 && code < 200 && code != 101
			}
		} else if len(fields) >= 3 {
			request = true
			isHeadReq = bytes.Equal(fields[0], []byte("HEAD"))
			http11 = bytes.Equal(fields[len(fields)-1], []byte("HTTP/1.1"))
		}
	}
	for _, line := range lines[1:] {
		line = bytes.TrimSuffix(line, []byte("\r"))
		name, value, ok := bytes.Cut(line, []byte(":"))
		if !ok {
			continue
		}
		switch {
		case strings.EqualFold(strings.TrimSpace(string(name)), "Content-Length"):
			parsed, err := strconv.Atoi(strings.TrimSpace(string(value)))
			if err != nil || parsed < 0 {
				return 0, false, isResponse, isHeadReq, isInterimResp
			}
			contentLength = parsed
		case strings.EqualFold(strings.TrimSpace(string(name)), "Transfer-Encoding"):
			if request {
				// libhtp only frames a request as chunked when the value is
				// exactly "chunked" and HTTP/1.1 or newer is used. Other
				// values are invalid and do not describe a body.
				if http11 && bytes.EqualFold(bytes.TrimSpace(value), []byte("chunked")) {
					chunked = true
				}
			} else if strings.Contains(strings.ToLower(string(value)), "chunked") {
				chunked = true
			}
		}
	}
	if isResponse && (headResponse || (statusCode >= 100 && statusCode < 200) || statusCode == 204 || statusCode == 304) {
		return headerLength, true, true, false, isInterimResp
	}
	if chunked {
		bodyLength, ok := chunkedBodyLength(body)
		if !ok {
			return 0, false, isResponse, isHeadReq, isInterimResp
		}
		return headerLength + bodyLength, true, isResponse, isHeadReq, isInterimResp
	}
	if contentLength >= 0 {
		if contentLength > len(payload)-headerLength {
			return 0, false, isResponse, isHeadReq, isInterimResp
		}
		return headerLength + contentLength, true, isResponse, isHeadReq, isInterimResp
	}
	if !isResponse {
		return headerLength, true, false, isHeadReq, false
	}
	if eof {
		return len(payload), true, true, false, false
	}
	return 0, false, true, false, false
}

// TerminateTruncatedHTTPHeaders mirrors libhtp finalizing a header block when the
// connection closes mid-headers. It returns a terminated copy of payload, or
// ok=false if payload already has a header terminator or lacks a complete start line.
func TerminateTruncatedHTTPHeaders(payload []byte) ([]byte, bool) {
	if _, _, ok := findHTTPHeaderEnd(payload); ok {
		return nil, false
	}
	if !LooksLikeHTTP(payload) || bytes.IndexByte(payload, '\n') < 0 {
		return nil, false
	}
	var suffix string
	switch {
	case bytes.HasSuffix(payload, []byte("\r\n")):
		suffix = "\r\n"
	case bytes.HasSuffix(payload, []byte("\n")):
		suffix = "\n"
	default:
		suffix = "\r\n\r\n"
	}
	out := make([]byte, len(payload)+len(suffix))
	copy(out, payload)
	copy(out[len(payload):], suffix)
	return out, true
}

func hasChunkedEncoding(values []string) bool {
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), "chunked") {
			return true
		}
	}
	return false
}

// decodeChunkedBody decodes Transfer-Encoding: chunked wire bytes. lowhttp's
// fixed-content-length request reader retains the wire body, so the matcher
// decodes it lazily for HTTP request/response body buffers.
func decodeChunkedBody(body []byte) ([]byte, bool) {
	var decoded bytes.Buffer
	offset := 0
	for {
		line, step, ok := nextHTTPLine(body[offset:])
		if !ok {
			return nil, false
		}
		sizeText := string(line)
		if semi := strings.IndexByte(sizeText, ';'); semi >= 0 {
			sizeText = sizeText[:semi]
		}
		size, err := strconv.ParseInt(strings.TrimSpace(sizeText), 16, 64)
		if err != nil || size < 0 {
			return nil, false
		}
		offset += step
		if size == 0 {
			return decoded.Bytes(), true
		}
		if size > int64(len(body)-offset) {
			return nil, false
		}
		decoded.Write(body[offset : offset+int(size)])
		offset += int(size)
		nlLen, ok := skipHTTPNewline(body[offset:])
		if !ok {
			return nil, false
		}
		offset += nlLen
	}
}

func chunkedBodyLength(body []byte) (int, bool) {
	offset := 0
	for {
		line, step, ok := nextHTTPLine(body[offset:])
		if !ok {
			return 0, false
		}
		sizeText := string(line)
		if semi := strings.IndexByte(sizeText, ';'); semi >= 0 {
			sizeText = sizeText[:semi]
		}
		size, err := strconv.ParseInt(strings.TrimSpace(sizeText), 16, 64)
		if err != nil || size < 0 {
			return 0, false
		}
		offset += step
		if size == 0 {
			if nlLen, ok := skipHTTPNewline(body[offset:]); ok {
				return offset + nlLen, true
			}
			_, trailerLen, ok := findHTTPHeaderEnd(body[offset:])
			if ok {
				return offset + trailerLen, true
			}
			// Check for a single trailer line followed by blank line right at offset
			if nl := bytes.IndexByte(body[offset:], '\n'); nl >= 0 {
				if nlLen, ok := skipHTTPNewline(body[offset+nl+1:]); ok {
					return offset + nl + 1 + nlLen, true
				}
			}
			return 0, false
		}
		if size > int64(len(body)-offset) {
			return 0, false
		}
		offset += int(size)
		nlLen, ok := skipHTTPNewline(body[offset:])
		if !ok {
			return 0, false
		}
		offset += nlLen
	}
}

func (h *httpProvider) GetRaw() []byte {
	return h.raw
}

func (h *httpProvider) Parsed() any {
	if h.req != nil {
		return h.req
	}
	if h.res != nil {
		return h.res
	}
	return nil
}

func (h *httpProvider) GetRequest() *http.Request {
	if h.req == nil {
		return nil
	}
	return h.req
}

func (h *httpProvider) GetResponse() *http.Response {
	if h.res == nil {
		return nil
	}
	return h.res
}

func (h *httpProvider) bodyBuffer() []byte {
	if h.bodyCached {
		return h.body
	}
	h.bodyCached = true
	if h.headResponse {
		return nil
	}
	var body []byte
	if h.isHTTP2 {
		body = h.h2Body
	} else {
		_, headerLength, ok := findHTTPHeaderEnd(h.raw)
		if !ok {
			return nil
		}
		body = h.raw[headerLength:]
		if length, complete, _, _, _ := HTTPMessageFraming(h.raw, h.headResponse, true); complete && length >= headerLength && length <= len(h.raw) {
			// Keep-alive streams contain subsequent messages after the first one;
			// the body buffer must stop at the first message boundary.
			body = h.raw[headerLength:length]
		}
		chunked := false
		if h.req != nil {
			chunked = hasChunkedEncoding(h.req.TransferEncoding)
		}
		if h.res != nil {
			chunked = hasChunkedEncoding(h.res.TransferEncoding)
		}
		if !chunked {
			chunked = wireUsesChunkedBody(h.raw[:headerLength], h.req != nil)
		}
		if chunked {
			if decoded, ok := decodeChunkedBody(body); ok {
				body = decoded
			}
		}
	}
	var contentEncoding string
	if h.req != nil {
		contentEncoding = h.req.Header.Get("Content-Encoding")
	} else if h.res != nil {
		contentEncoding = h.res.Header.Get("Content-Encoding")
	}
	if contentEncoding != "" && len(body) > 0 {
		if decoded, ok := decompressHTTPBody(body, contentEncoding); ok {
			body = decoded
			h.decompressed = true
		}
	}
	h.body = body
	return body
}

func wireUsesChunkedBody(headerBlock []byte, isRequest bool) bool {
	lines := bytes.Split(headerBlock, []byte("\n"))
	if len(lines) == 0 {
		return false
	}
	http11 := false
	if isRequest {
		fields := bytes.Fields(bytes.TrimSuffix(lines[0], []byte("\r")))
		if len(fields) >= 3 {
			http11 = bytes.Equal(fields[len(fields)-1], []byte("HTTP/1.1"))
		}
	}
	for _, line := range lines[1:] {
		line = bytes.TrimSuffix(line, []byte("\r"))
		name, value, ok := bytes.Cut(line, []byte(":"))
		if !ok || !strings.EqualFold(strings.TrimSpace(string(name)), "Transfer-Encoding") {
			continue
		}
		if isRequest {
			if http11 && bytes.EqualFold(bytes.TrimSpace(value), []byte("chunked")) {
				return true
			}
		} else if strings.Contains(strings.ToLower(string(value)), "chunked") {
			return true
		}
	}
	return false
}

// decompressHTTPBody decodes chained gzip, x-gzip, or deflate (zlib/raw) HTTP
// Content-Encoding layers from outermost (rightmost) to innermost, with a
// strict per-layer cap (maxHTTPDecompressBytes) to protect against zip bombs.
func decompressHTTPBody(body []byte, encoding string) ([]byte, bool) {
	parts := strings.Split(encoding, ",")
	cur := body
	decodedAny := false
	layersDecoded := 0
	const maxDecompressLayers = 4
	for i := len(parts) - 1; i >= 0; i-- {
		enc := strings.ToLower(strings.TrimSpace(parts[i]))
		if enc == "" || enc == "identity" {
			continue
		}
		if layersDecoded >= maxDecompressLayers {
			return nil, false
		}
		next, ok := decompressSingleHTTPEncoding(cur, enc)
		if !ok {
			return nil, false
		}
		cur = next
		decodedAny = true
		layersDecoded++
	}
	if !decodedAny {
		return nil, false
	}
	return cur, true
}

func decompressSingleHTTPEncoding(body []byte, enc string) ([]byte, bool) {
	switch enc {
	case "gzip", "x-gzip":
		gr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, false
		}
		defer gr.Close()
		out, err := io.ReadAll(io.LimitReader(gr, maxHTTPDecompressBytes))
		if len(out) == 0 && err != nil {
			return nil, false
		}
		return out, true
	case "deflate":
		if zr, err := zlib.NewReader(bytes.NewReader(body)); err == nil {
			out, rerr := io.ReadAll(io.LimitReader(zr, maxHTTPDecompressBytes))
			_ = zr.Close()
			if len(out) > 0 || rerr == nil {
				return out, true
			}
		}
		fr := flate.NewReader(bytes.NewReader(body))
		out, err := io.ReadAll(io.LimitReader(fr, maxHTTPDecompressBytes))
		_ = fr.Close()
		if len(out) == 0 && err != nil {
			return nil, false
		}
		return out, true
	case "br":
		br := brotli.NewReader(bytes.NewReader(body))
		out, err := io.ReadAll(io.LimitReader(br, maxHTTPDecompressBytes))
		if err != nil {
			return nil, false
		}
		return out, true
	default:
		return nil, false
	}
}

// Get part of http.
func (h *httpProvider) Get(modi modifier.Modifier) []byte {
	return h.GetDirected(modi, rule.SubDirAny)
}

func isHTTPRequestOnlyModifier(modi modifier.Modifier) bool {
	switch modi {
	case modifier.HTTPUri, modifier.HTTPUriRaw, modifier.HTTPMethod,
		modifier.HTTPRequestLine, modifier.HTTPRequestBody,
		modifier.HTTPHost, modifier.HTTPHostRaw, modifier.HTTPUserAgent,
		modifier.HTTPReferer, modifier.HTTPAccept, modifier.HTTPAcceptEnc,
		modifier.HTTPAcceptLang, modifier.HTTPRequestHeader:
		return true
	default:
		return false
	}
}

func isHTTPResponseOnlyModifier(modi modifier.Modifier) bool {
	switch modi {
	case modifier.HTTPStatCode, modifier.HTTPStatMsg,
		modifier.HTTPResponseLine, modifier.HTTPResponseBody,
		modifier.HTTPServer, modifier.HTTPLocation,
		modifier.HTTPResponseHeader:
		return true
	default:
		return false
	}
}

func (h *httpProvider) GetDirected(modi modifier.Modifier, subDir uint8) []byte {
	if h == nil {
		return nil
	}
	if h.txReq != nil || h.txResp != nil {
		switch subDir {
		case rule.SubDirToServer:
			if h.txReq != nil {
				return h.txReq.Get(modi)
			}
			return nil
		case rule.SubDirToClient:
			if h.txResp != nil {
				return h.txResp.Get(modi)
			}
			return nil
		}
		if isHTTPRequestOnlyModifier(modi) {
			if h.txReq != nil {
				return h.txReq.Get(modi)
			}
			return nil
		}
		if isHTTPResponseOnlyModifier(modi) || modi == modifier.FileData || modi == modifier.FileMagic {
			if h.txResp != nil {
				if out := h.txResp.Get(modi); len(out) > 0 || isHTTPResponseOnlyModifier(modi) {
					return out
				}
			}
			if h.txReq != nil {
				return h.txReq.Get(modi)
			}
			return nil
		}
		if h.txResp != nil {
			if out := h.txResp.Get(modi); len(out) > 0 {
				return out
			}
		}
		if h.txReq != nil {
			return h.txReq.Get(modi)
		}
		return nil
	}
	if subDir == rule.SubDirToServer && h.req == nil {
		return nil
	}
	if subDir == rule.SubDirToClient && h.res == nil {
		return nil
	}
	if h.bufCache != nil {
		if cached, ok := h.bufCache[modi]; ok {
			return cached
		}
	}
	var out []byte
	if h.req != nil {
		out = h.getReq(modi)
	} else if h.res != nil {
		out = h.getRes(modi)
	}
	if h.bufCache == nil {
		h.bufCache = make(map[modifier.Modifier][]byte, 12)
	}
	h.bufCache[modi] = out
	return out
}

func (h *httpProvider) fileSizeForDir(dir uint8) (int, bool) {
	if h == nil {
		return 0, false
	}
	if h.txReq != nil || h.txResp != nil {
		switch dir {
		case rule.SubDirToServer:
			if h.txReq == nil {
				return 0, false
			}
			b := h.txReq.Get(modifier.FileData)
			return len(b), len(b) > 0
		case rule.SubDirToClient:
			if h.txResp == nil {
				return 0, false
			}
			b := h.txResp.Get(modifier.FileData)
			return len(b), len(b) > 0
		default:
			if h.txResp != nil {
				if b := h.txResp.Get(modifier.FileData); len(b) > 0 {
					return len(b), true
				}
			}
			if h.txReq != nil {
				if b := h.txReq.Get(modifier.FileData); len(b) > 0 {
					return len(b), true
				}
			}
			return 0, false
		}
	}
	if dir == rule.SubDirToServer && h.req == nil {
		return 0, false
	}
	if dir == rule.SubDirToClient && h.res == nil {
		return 0, false
	}
	b := h.Get(modifier.FileData)
	return len(b), len(b) > 0
}

func rawHTTPHeaderValue(raw []byte, name string) []byte {
	lines := bytes.Split(raw, []byte("\r\n"))
	for _, line := range lines[1:] {
		index := bytes.IndexByte(line, ':')
		if index <= 0 || !strings.EqualFold(string(line[:index]), name) {
			continue
		}
		return bytes.TrimSpace(line[index+1:])
	}
	return nil
}

func (h *httpProvider) getReq(modi modifier.Modifier) []byte {
	switch modi {
	case modifier.HTTPUri:
		if h.isHTTP2 {
			return h.h2RawURI
		}
		rawURI := extractRawRequestURI(h.raw)
		if rawURI == nil && h.req.RequestURI != "" {
			rawURI = []byte(h.req.RequestURI)
		}
		return normalizeHTTPUri(h.req.Method, rawURI)
	case modifier.HTTPUriRaw:
		if h.isHTTP2 {
			return h.h2RawURI
		}
		if rawURI := extractRawRequestURI(h.raw); rawURI != nil {
			return rawURI
		}
		if h.req.RequestURI != "" {
			return []byte(h.req.RequestURI)
		}
		return nil
	case modifier.HTTPMethod:
		return []byte(h.req.Method)
	case modifier.HTTPRequestLine:
		idx := bytes.IndexByte(h.raw, '\n')
		if idx == -1 {
			return nil
		}
		return h.raw[:idx+1]
	case modifier.HTTPRequestBody, modifier.FileData:
		return h.bodyBuffer()
	case modifier.FileMagic:
		return []byte(DetectFileMagic(h.bodyBuffer()))
	case modifier.HTTPUserAgent:
		return headerBuffer(h.req.Header, "User-Agent")
	case modifier.HTTPHost:
		host := h.req.Host
		if host == "" {
			if rawHeaderValue(h.raw, "Host") == nil {
				return nil
			}
			return []byte{}
		}
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			host = parsedHost
		} else if index := strings.LastIndexByte(host, ':'); index > 0 && !strings.Contains(host[index+1:], "]") {
			if _, err := strconv.Atoi(host[index+1:]); err == nil {
				host = host[:index]
			}
		}
		if host == "" {
			return []byte{}
		}
		return []byte(strings.ToLower(host))
	case modifier.HTTPHostRaw:
		if h.isHTTP2 {
			if h.req.Host == "" {
				return nil
			}
			return []byte(h.req.Host)
		}
		return rawHeaderValue(h.raw, "Host")
	case modifier.HTTPAccept:
		return headerBuffer(h.req.Header, "Accept")
	case modifier.HTTPAcceptLang:
		return headerBuffer(h.req.Header, "Accept-Language")
	case modifier.HTTPAcceptEnc:
		return headerBuffer(h.req.Header, "Accept-Encoding")
	case modifier.HTTPReferer:
		return headerBuffer(h.req.Header, "Referer")
	case modifier.HTTPHeader:
		return formatHTTPHeaderBuffer(h.wireHeaders(), "Cookie")
	case modifier.HTTPRequestHeader:
		if len(h.req.Header) == 0 {
			return nil
		}
		var bb bytes.Buffer
		var strs []string
		for k := range h.req.Header {
			strs = append(strs, k)
		}
		sort.Strings(strs)
		for _, k := range strs {
			bb.WriteString(k)
			bb.WriteString(": ")
			bb.WriteString(h.req.Header[k][0])
			for i := 1; i < len(h.req.Header[k]); i++ {
				bb.WriteString(", ")
				bb.WriteString(h.req.Header[k][i])
			}
			bb.WriteString("\r\n")
		}
		return bb.Bytes()
	case modifier.HTTPHeaderRaw:
		ed, _, ok := findHTTPHeaderEnd(h.raw)
		st := bytes.IndexByte(h.raw, '\n')
		if !ok || st < 0 || ed <= st+1 {
			return nil
		}
		end := ed + 1
		if ed < len(h.raw) && h.raw[ed] == '\r' && ed+1 < len(h.raw) && h.raw[ed+1] == '\n' {
			end = ed + 2
		}
		return h.raw[st+1 : end]
	case modifier.HTTPCookie:
		return headerBuffer(h.req.Header, "Cookie")
	case modifier.HTTPConnection:
		return headerBuffer(h.req.Header, "Connection")
	case modifier.HTTPContentType:
		return headerBuffer(h.req.Header, "Content-Type")
	case modifier.HTTPContentLen:
		if value := rawHeaderValue(h.raw, "Content-Length"); value != nil {
			return value
		}
		return headerBuffer(h.req.Header, "Content-Length")
	case modifier.HTTPStart:
		_, headerLen, ok := findHTTPHeaderEnd(h.raw)
		if !ok {
			return nil
		}
		return lowhttp.FixHTTPRequest(h.raw[:headerLen])
	case modifier.HTTPProtocol:
		return []byte(h.req.Proto)
	case modifier.HTTPHeaderNames:
		return formatHTTPHeaderNames(h.wireHeaders())
	case modifier.Default:
		return h.raw
	}
	return nil
}

func (h *httpProvider) getRes(modi modifier.Modifier) []byte {
	switch modi {
	case modifier.HTTPStatMsg:
		ss := strings.SplitN(h.res.Status, " ", 2)
		if len(ss) != 2 {
			return nil
		}
		return []byte(ss[1])
	case modifier.HTTPStatCode:
		return []byte(strconv.Itoa(h.res.StatusCode))
	case modifier.HTTPResponseLine:
		ed := bytes.IndexByte(h.raw, '\n')
		if ed == -1 {
			return nil
		}
		return h.raw[:ed+1]
	case modifier.HTTPHeader:
		return formatHTTPHeaderBuffer(h.wireHeaders(), "Set-Cookie")
	case modifier.HTTPResponseHeader:
		if len(h.res.Header) == 0 {
			return nil
		}
		var bb bytes.Buffer
		var strs []string
		for k := range h.res.Header {
			strs = append(strs, k)
		}
		sort.Strings(strs)
		for _, k := range strs {
			bb.WriteString(k)
			bb.WriteString(": ")
			bb.WriteString(h.res.Header[k][0])
			for i := 1; i < len(h.res.Header[k]); i++ {
				bb.WriteString(", ")
				bb.WriteString(h.res.Header[k][i])
			}
			bb.WriteString("\r\n")
		}
		return bb.Bytes()
	case modifier.HTTPHeaderRaw:
		ed, _, ok := findHTTPHeaderEnd(h.raw)
		st := bytes.IndexByte(h.raw, '\n')
		if !ok || st < 0 || ed <= st+1 {
			return nil
		}
		end := ed + 1
		if ed < len(h.raw) && h.raw[ed] == '\r' && ed+1 < len(h.raw) && h.raw[ed+1] == '\n' {
			end = ed + 2
		}
		return h.raw[st+1 : end]
	case modifier.HTTPCookie:
		return headerBuffer(h.res.Header, "Set-Cookie")
	case modifier.HTTPResponseBody, modifier.FileData:
		return h.bodyBuffer()
	case modifier.FileMagic:
		return []byte(DetectFileMagic(h.bodyBuffer()))
	case modifier.HTTPServer:
		return headerBuffer(h.res.Header, "Server")
	case modifier.HTTPLocation:
		return headerBuffer(h.res.Header, "Location")
	case modifier.HTTPContentType:
		return headerBuffer(h.res.Header, "Content-Type")
	case modifier.HTTPContentLen:
		if value := rawHeaderValue(h.raw, "Content-Length"); value != nil {
			return value
		}
		return headerBuffer(h.res.Header, "Content-Length")
	case modifier.HTTPStart:
		_, headerLen, ok := findHTTPHeaderEnd(h.raw)
		if !ok {
			return nil
		}
		return h.raw[:headerLen]
	case modifier.HTTPProtocol:
		return []byte(h.res.Proto)
	case modifier.HTTPHeaderNames:
		return formatHTTPHeaderNames(h.wireHeaders())
	case modifier.HTTPConnection:
		return headerBuffer(h.res.Header, "Connection")
	case modifier.Default:
		return h.raw
	}
	return nil
}

// GetHeaderLines returns individual "Name: Value" header lines (without trailing
// CRLF) for Suricata 7/8 multi-buffer http.request_header / http.response_header.
func (h *httpProvider) GetHeaderLines(modi modifier.Modifier) [][]byte {
	if h == nil {
		return nil
	}
	if modi == modifier.HTTPRequestHeader && h.txReq != nil {
		return h.txReq.GetHeaderLines(modi)
	}
	if modi == modifier.HTTPResponseHeader && h.txResp != nil {
		return h.txResp.GetHeaderLines(modi)
	}
	if modi == modifier.HTTPRequestHeader && h.req == nil {
		return nil
	}
	if modi == modifier.HTTPResponseHeader && h.res == nil {
		return nil
	}
	if h.isHTTP2 && len(h.h2Wire) > 0 {
		lines := make([][]byte, 0, len(h.h2Wire))
		for _, hdr := range h.h2Wire {
			for _, v := range hdr.values {
				lines = append(lines, []byte(hdr.name+": "+v))
			}
		}
		return lines
	}
	rawHeaders := h.getRawHeaderBlock()
	if len(rawHeaders) > 0 {
		var lines [][]byte
		for pos := 0; pos < len(rawHeaders); {
			nl := bytes.IndexByte(rawHeaders[pos:], '\n')
			var line []byte
			if nl < 0 {
				line = rawHeaders[pos:]
				pos = len(rawHeaders)
			} else {
				line = rawHeaders[pos : pos+nl]
				pos += nl + 1
			}
			line = bytes.TrimSuffix(line, []byte("\r"))
			if len(line) > 0 && bytes.IndexByte(line, ':') > 0 {
				lines = append(lines, line)
			}
		}
		if len(lines) > 0 {
			return lines
		}
	}
	var hdr http.Header
	if modi == modifier.HTTPRequestHeader {
		hdr = h.req.Header
	} else {
		hdr = h.res.Header
	}
	keys := make([]string, 0, len(hdr))
	for k := range hdr {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([][]byte, 0, len(keys))
	for _, k := range keys {
		for _, v := range hdr[k] {
			lines = append(lines, []byte(k+": "+v))
		}
	}
	return lines
}

func (h *httpProvider) getRawHeaderBlock() []byte {
	st := bytes.IndexByte(h.raw, '\n')
	if st < 0 {
		return nil
	}
	rest := h.raw[st+1:]
	if ed, _, ok := findHTTPHeaderEnd(h.raw); ok && ed >= st+1 {
		return h.raw[st+1 : ed]
	}
	if bytes.HasSuffix(rest, []byte("\r\n")) {
		return rest[:len(rest)-2]
	}
	return bytes.TrimSuffix(rest, []byte("\n"))
}

type wireHTTPHeader struct {
	name   string
	values []string
}

func (h *httpProvider) wireHeaders() []wireHTTPHeader {
	if h.isHTTP2 {
		return h.h2Wire
	}
	rawBlock := h.getRawHeaderBlock()
	if len(rawBlock) > 0 {
		return parseWireHTTPHeaders(rawBlock)
	}
	if len(h.raw) > 0 {
		return nil
	}
	var hdr http.Header
	if h.req != nil {
		hdr = h.req.Header
	} else if h.res != nil {
		hdr = h.res.Header
	}
	if len(hdr) == 0 {
		return nil
	}
	keys := make([]string, 0, len(hdr))
	for k := range hdr {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]wireHTTPHeader, 0, len(keys))
	for _, k := range keys {
		out = append(out, wireHTTPHeader{name: k, values: append([]string(nil), hdr[k]...)})
	}
	return out
}

func parseWireHTTPHeaders(rawBlock []byte) []wireHTTPHeader {
	var headers []wireHTTPHeader
	seen := make(map[string]int, 16)
	for pos := 0; pos < len(rawBlock); {
		nl := bytes.IndexByte(rawBlock[pos:], '\n')
		var line []byte
		if nl < 0 {
			line = rawBlock[pos:]
			pos = len(rawBlock)
		} else {
			line = rawBlock[pos : pos+nl]
			pos += nl + 1
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) == 0 {
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && len(headers) > 0 {
			cont := strings.TrimSpace(string(line))
			if cont != "" {
				last := &headers[len(headers)-1]
				if len(last.values) > 0 {
					last.values[len(last.values)-1] += " " + cont
				} else {
					last.values = []string{cont}
				}
			}
			continue
		}
		colon := bytes.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		name := string(bytes.TrimSpace(line[:colon]))
		if name == "" {
			continue
		}
		val := string(bytes.TrimSpace(line[colon+1:]))
		key := strings.ToLower(name)
		if idx, ok := seen[key]; ok {
			headers[idx].values = append(headers[idx].values, val)
		} else {
			seen[key] = len(headers)
			headers = append(headers, wireHTTPHeader{name: name, values: []string{val}})
		}
	}
	return headers
}

func formatHTTPHeaderNames(headers []wireHTTPHeader) []byte {
	if len(headers) == 0 {
		return nil
	}
	var bb bytes.Buffer
	for _, hdr := range headers {
		bb.WriteString("\r\n")
		bb.WriteString(hdr.name)
	}
	bb.WriteString("\r\n\r\n")
	return bb.Bytes()
}

func formatHTTPHeaderBuffer(headers []wireHTTPHeader, excludeName string) []byte {
	if len(headers) == 0 {
		return nil
	}
	var bb bytes.Buffer
	for _, hdr := range headers {
		if excludeName != "" && strings.EqualFold(hdr.name, excludeName) {
			continue
		}
		bb.WriteString(hdr.name)
		bb.WriteString(": ")
		bb.WriteString(strings.Join(hdr.values, ", "))
		bb.WriteString("\r\n")
	}
	if bb.Len() == 0 {
		return []byte{}
	}
	return bb.Bytes()
}

func extractRawRequestURI(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	line := raw
	if nl := bytes.IndexByte(line, '\n'); nl >= 0 {
		line = line[:nl]
	}
	line = bytes.TrimSuffix(line, []byte("\r"))
	sp := bytes.IndexAny(line, " \t")
	if sp < 0 {
		return nil
	}
	i := sp
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if i >= len(line) {
		return nil
	}
	tail := line[i:]
	if lastSp := bytes.LastIndexAny(tail, " \t"); lastSp > 0 && bytes.HasPrefix(tail[lastSp+1:], []byte("HTTP/")) {
		return bytes.TrimRight(tail[:lastSp], " \t")
	}
	end := bytes.IndexAny(tail, " \t")
	if end < 0 {
		return tail
	}
	return tail[:end]
}

func isHTTPScheme(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		default:
			return false
		}
	}
	return true
}

func normalizeHTTPUri(method string, rawURI []byte) []byte {
	if len(rawURI) == 0 {
		return nil
	}
	if strings.EqualFold(method, "CONNECT") && rawURI[0] != '/' {
		return nil
	}
	if bytes.Equal(rawURI, []byte("*")) {
		return rawURI
	}
	target := rawURI
	if idx := bytes.Index(target, []byte("://")); idx > 0 && isHTTPScheme(target[:idx]) {
		rest := target[idx+3:]
		if p := bytes.IndexAny(rest, "/?#"); p >= 0 {
			if rest[p] == '/' {
				target = rest[p:]
			} else {
				target = append([]byte{'/'}, rest[p:]...)
			}
		} else {
			return []byte("/")
		}
	}
	if len(target) > 0 && target[0] == '/' &&
		!bytes.ContainsAny(target, "%\\") &&
		!bytes.Contains(target, []byte("//")) &&
		!bytes.Contains(target, []byte("/.")) {
		return target
	}

	qIdx := bytes.IndexByte(target, '?')
	fIdx := bytes.IndexByte(target, '#')
	var pathPart, queryPart, fragPart []byte
	switch {
	case fIdx >= 0 && (qIdx < 0 || fIdx < qIdx):
		pathPart = target[:fIdx]
		fragPart = target[fIdx:]
	case qIdx >= 0 && fIdx > qIdx:
		pathPart = target[:qIdx]
		queryPart = target[qIdx:fIdx]
		fragPart = target[fIdx:]
	case qIdx >= 0:
		pathPart = target[:qIdx]
		queryPart = target[qIdx:]
	default:
		pathPart = target
	}

	normPath := normalizeHTTPPath(decodePercentEscapes(pathPart))
	var out []byte
	out = make([]byte, 0, len(normPath)+len(queryPart)+len(fragPart))
	out = append(out, normPath...)
	if len(queryPart) > 0 {
		out = append(out, '?')
		out = append(out, decodePercentEscapes(queryPart[1:])...)
	}
	if len(fragPart) > 0 {
		out = append(out, fragPart...)
	}
	return out
}

func decodePercentEscapes(src []byte) []byte {
	if bytes.IndexByte(src, '%') < 0 {
		return src
	}
	dst := make([]byte, 0, len(src))
	for i := 0; i < len(src); i++ {
		if src[i] == '%' && i+2 < len(src) {
			hi, ok1 := hexNibble(src[i+1])
			lo, ok2 := hexNibble(src[i+2])
			if ok1 && ok2 {
				dst = append(dst, (hi<<4)|lo)
				i += 2
				continue
			}
		}
		dst = append(dst, src[i])
	}
	return dst
}

func normalizeHTTPPath(path []byte) []byte {
	if len(path) == 0 {
		return []byte("/")
	}
	replaced := path
	if bytes.IndexByte(path, '\\') >= 0 {
		replaced = bytes.ReplaceAll(append([]byte(nil), path...), []byte{'\\'}, []byte{'/'})
	}
	trailingSlash := bytes.HasSuffix(replaced, []byte("/")) ||
		bytes.Equal(replaced, []byte(".")) ||
		bytes.Equal(replaced, []byte("..")) ||
		bytes.HasSuffix(replaced, []byte("/.")) ||
		bytes.HasSuffix(replaced, []byte("/.."))

	var segs [][]byte
	for _, seg := range bytes.Split(replaced, []byte{'/'}) {
		if len(seg) == 0 || bytes.Equal(seg, []byte(".")) {
			continue
		}
		if bytes.Equal(seg, []byte("..")) {
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
			continue
		}
		segs = append(segs, seg)
	}
	if len(segs) == 0 {
		return []byte("/")
	}
	var bb bytes.Buffer
	for _, seg := range segs {
		bb.WriteByte('/')
		bb.Write(seg)
	}
	if trailingSlash {
		bb.WriteByte('/')
	}
	return bb.Bytes()
}
