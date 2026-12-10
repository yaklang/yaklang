package match

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gopacket/gopacket"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"golang.org/x/net/http2/hpack"
)

var http2ClientPreface = []byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n")

const (
	http2FrameData         uint8 = 0
	http2FrameHeaders      uint8 = 1
	http2FramePriority     uint8 = 2
	http2FrameRSTStream    uint8 = 3
	http2FrameSettings     uint8 = 4
	http2FramePushPromise  uint8 = 5
	http2FramePing         uint8 = 6
	http2FrameGoAway       uint8 = 7
	http2FrameWindowUpdate uint8 = 8
	http2FrameContinuation uint8 = 9
)

// HTTP2Frame represents one decoded RFC 9113 HTTP/2 frame header and
// WindowUpdate increment when FrameType == WINDOW_UPDATE.
type HTTP2Frame struct {
	Type            uint8
	Flags           uint8
	StreamID        uint32
	Length          uint32
	WindowIncrement uint32
	HasWindow       bool
	StartOffset     int
	EndOffset       int
}

// LooksLikeHTTP2ClientPreface reports whether payload starts with the HTTP/2
// client connection preface ("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n").
func LooksLikeHTTP2ClientPreface(payload []byte) bool {
	return bytes.HasPrefix(payload, http2ClientPreface)
}

// LooksLikeHTTP2 performs a cheap structural check for HTTP/2 client preface
// or valid RFC 9113 binary frames so non-HTTP/2 streams fail fast.
func LooksLikeHTTP2(payload []byte) bool {
	if len(payload) < 9 {
		return false
	}
	if bytes.HasPrefix(payload, http2ClientPreface) {
		return true
	}
	// Without the preface (e.g. server->client or mid-connection frames), verify
	// that the leading bytes form at least one structurally valid HTTP/2 frame.
	length := uint32(payload[0])<<16 | uint32(payload[1])<<8 | uint32(payload[2])
	frameType := payload[3]
	streamID := binary.BigEndian.Uint32(payload[5:9]) & 0x7fffffff
	if frameType > http2FrameContinuation {
		return false
	}
	if !validHTTP2FrameHeader(frameType, length, streamID) {
		return false
	}
	if uint64(9)+uint64(length) > uint64(len(payload)) {
		return false
	}
	return true
}

// HasHTTP2HeadersFrame reports whether payload contains at least one HTTP/2
// HEADERS or PUSH_PROMISE frame after any optional client connection preface.
func HasHTTP2HeadersFrame(payload []byte) bool {
	if len(payload) < 9 {
		return false
	}
	off := 0
	if bytes.HasPrefix(payload, http2ClientPreface) {
		off = len(http2ClientPreface)
	}
	for steps := 0; steps < 64 && off+9 <= len(payload); steps++ {
		length := uint32(payload[off])<<16 | uint32(payload[off+1])<<8 | uint32(payload[off+2])
		frameType := payload[off+3]
		streamID := binary.BigEndian.Uint32(payload[off+5:off+9]) & 0x7fffffff
		if !validHTTP2FrameHeader(frameType, length, streamID) {
			return false
		}
		if frameType == http2FrameHeaders || frameType == http2FramePushPromise {
			return true
		}
		next := off + 9 + int(length)
		if next < off+9 || next > len(payload) {
			return false
		}
		off = next
	}
	return false
}

func validHTTP2FrameHeader(frameType uint8, length uint32, streamID uint32) bool {
	switch frameType {
	case http2FramePriority:
		return length == 5 && streamID != 0
	case http2FrameRSTStream:
		return length == 4 && streamID != 0
	case http2FrameSettings:
		return length%6 == 0 && streamID == 0 && length <= 600
	case http2FramePing:
		return length == 8 && streamID == 0
	case http2FrameGoAway:
		return length >= 8 && streamID == 0
	case http2FrameWindowUpdate:
		return length == 4
	case http2FrameData, http2FrameHeaders, http2FramePushPromise, http2FrameContinuation:
		return streamID != 0 && length <= 16777215
	default:
		return false
	}
}

// ParseHTTP2Frames walks complete RFC 9113 binary frames in payload.
func ParseHTTP2Frames(payload []byte) []HTTP2Frame {
	if len(payload) < 9 {
		return nil
	}
	off := 0
	hasPreface := false
	if bytes.HasPrefix(payload, http2ClientPreface) {
		hasPreface = true
		off = len(http2ClientPreface)
	}
	var frames []HTTP2Frame
	const maxFrames = 4096
	for off+9 <= len(payload) && len(frames) < maxFrames {
		length := uint32(payload[off])<<16 | uint32(payload[off+1])<<8 | uint32(payload[off+2])
		frameType := payload[off+3]
		flags := payload[off+4]
		streamID := binary.BigEndian.Uint32(payload[off+5:off+9]) & 0x7fffffff

		if !hasPreface && frameType > http2FrameContinuation {
			return nil
		}
		if !validHTTP2FrameHeader(frameType, length, streamID) {
			if len(frames) == 0 && !hasPreface {
				return nil
			}
			break
		}
		next := off + 9 + int(length)
		if next < off+9 || next > len(payload) {
			break
		}
		f := HTTP2Frame{
			Type:        frameType,
			Flags:       flags,
			StreamID:    streamID,
			Length:      length,
			StartOffset: off,
			EndOffset:   next,
		}
		if frameType == http2FrameWindowUpdate && length == 4 {
			f.WindowIncrement = binary.BigEndian.Uint32(payload[off+9:off+13]) & 0x7fffffff
			f.HasWindow = true
		}
		frames = append(frames, f)
		off = next
	}
	return frames
}

func http2Matcher(c *matchContext) error {
	if c.Rule == nil || c.Rule.ContentRuleConfig == nil || c.Rule.ContentRuleConfig.HTTP2Config == nil {
		return nil
	}
	cfg := c.Rule.ContentRuleConfig.HTTP2Config
	payload := c.GetBuffer(modifier.Default)
	frames := ParseHTTP2Frames(payload)
	if !c.Must(len(frames) > 0) {
		return nil
	}
	matched := false
	maxEnd := 0
	for _, f := range frames {
		if cfg.FrameTypeSet {
			typeMatch := f.Type == cfg.FrameType
			if cfg.FrameTypeNegated {
				typeMatch = !typeMatch
			}
			if !typeMatch {
				continue
			}
		}
		if cfg.Window != nil {
			if !f.HasWindow || !cfg.Window.Match(int(f.WindowIncrement)) {
				continue
			}
		}
		matched = true
		if f.EndOffset > maxEnd {
			maxEnd = f.EndOffset
		}
	}
	if c.Must(matched) && maxEnd > c.protocolEvidenceEnd {
		c.protocolEvidenceEnd = maxEnd
	}
	return nil
}

type h2StreamBuffer struct {
	id              uint32
	wireHeaders     []wireHTTPHeader
	headerIdx       map[string]int
	method          string
	rawURI          string
	authority       string
	statusCode      int
	headerBlockBuf  []byte
	headersComplete bool
	endStream       bool
	isResponse      bool
	body            []byte
	emitted         bool
}

func (s *h2StreamBuffer) addRegularHeader(name, val string) {
	if s.headerIdx == nil {
		s.headerIdx = make(map[string]int, 8)
	}
	key := strings.ToLower(name)
	if idx, ok := s.headerIdx[key]; ok {
		s.wireHeaders[idx].values = append(s.wireHeaders[idx].values, val)
		return
	}
	s.headerIdx[key] = len(s.wireHeaders)
	s.wireHeaders = append(s.wireHeaders, wireHTTPHeader{name: name, values: []string{val}})
}

func (s *h2StreamBuffer) buildProvider(pk gopacket.Packet) *HTTPBufferProvider {
	hdr := make(http.Header, len(s.wireHeaders))
	authority := s.authority
	for _, wh := range s.wireHeaders {
		for _, v := range wh.values {
			hdr.Add(wh.name, v)
		}
		if authority == "" && strings.EqualFold(wh.name, "host") && len(wh.values) > 0 {
			authority = wh.values[0]
		}
	}
	hp := &httpProvider{
		PK:      pk,
		isHTTP2: true,
		h2Body:  s.body,
		h2Wire:  s.wireHeaders,
	}
	if s.isResponse {
		hp.res = &http.Response{
			Status:     strconv.Itoa(s.statusCode),
			StatusCode: s.statusCode,
			Proto:      "HTTP/2",
			ProtoMajor: 2,
			ProtoMinor: 0,
			Header:     hdr,
		}
		return &HTTPBufferProvider{inner: hp}
	}
	hp.h2RawURI = []byte(s.rawURI)
	hp.req = &http.Request{
		Method:     s.method,
		RequestURI: s.rawURI,
		Proto:      "HTTP/2",
		ProtoMajor: 2,
		ProtoMinor: 0,
		Host:       authority,
		Header:     hdr,
	}
	return &HTTPBufferProvider{inner: hp}
}

// HTTP2StreamDecoder incrementally parses RFC 9113 HTTP/2 binary frames and
// maintains HPACK dynamic table and active multiplexed stream state across
// compacted TCP stream chunks without O(F^2) re-scanning or lifetime frame caps.
type HTTP2StreamDecoder struct {
	prefaceChecked bool
	dec            *hpack.Decoder
	decodedFields  []hpack.HeaderField
	streams        map[uint32]*h2StreamBuffer
}

// NewHTTP2StreamDecoder creates an empty per-direction HTTP/2 stream decoder.
func NewHTTP2StreamDecoder() *HTTP2StreamDecoder {
	d := &HTTP2StreamDecoder{
		streams: make(map[uint32]*h2StreamBuffer, 8),
	}
	d.dec = hpack.NewDecoder(4096, func(f hpack.HeaderField) {
		d.decodedFields = append(d.decodedFields, f)
	})
	return d
}

// Consume parses all complete HTTP/2 frames in buf, updating HPACK state and
// returning any newly completed HTTP transactions along with the number of
// consumed bytes from buf so callers can advance stream offsets and compact.
func (d *HTTP2StreamDecoder) Consume(pk gopacket.Packet, buf []byte, eof bool) ([]*HTTPBufferProvider, int) {
	if d == nil || len(buf) == 0 {
		if d != nil && eof {
			return d.flushEOF(pk), 0
		}
		return nil, 0
	}
	off := 0
	if !d.prefaceChecked {
		if bytes.HasPrefix(buf, http2ClientPreface) {
			d.prefaceChecked = true
			off = len(http2ClientPreface)
		} else if !bytes.HasPrefix(http2ClientPreface, buf) {
			// buf cannot be an incomplete client preface (e.g. server direction).
			d.prefaceChecked = true
		} else {
			// Wait for more bytes in case this is a fragmented client preface.
			if eof {
				d.prefaceChecked = true
				return d.flushEOF(pk), 0
			}
			return nil, 0
		}
	}

	const maxH2ActiveStreams = 256
	const maxH2BodyBytes = maxHTTPDecompressBytes
	var providers []*HTTPBufferProvider

	flushHeaders := func(st *h2StreamBuffer) bool {
		d.decodedFields = d.decodedFields[:0]
		if _, err := d.dec.Write(st.headerBlockBuf); err != nil {
			st.headerBlockBuf = nil
			return false
		}
		if err := d.dec.Close(); err != nil {
			st.headerBlockBuf = nil
			return false
		}
		st.headerBlockBuf = nil
		for _, f := range d.decodedFields {
			switch f.Name {
			case ":method":
				st.method = f.Value
			case ":path":
				st.rawURI = f.Value
			case ":authority":
				st.authority = f.Value
			case ":status":
				st.isResponse = true
				st.statusCode, _ = strconv.Atoi(f.Value)
			}
			st.addRegularHeader(f.Name, f.Value)
		}
		st.headersComplete = true
		return true
	}

	for off+9 <= len(buf) {
		length := uint32(buf[off])<<16 | uint32(buf[off+1])<<8 | uint32(buf[off+2])
		frameType := buf[off+3]
		flags := buf[off+4]
		streamID := binary.BigEndian.Uint32(buf[off+5:off+9]) & 0x7fffffff
		if !validHTTP2FrameHeader(frameType, length, streamID) {
			break
		}
		next := off + 9 + int(length)
		if next < off+9 || next > len(buf) {
			break
		}
		fp := buf[off+9 : next]
		off = next

		switch frameType {
		case http2FrameSettings:
			// Honour SETTINGS_HEADER_TABLE_SIZE (id 0x1) so HPACK dynamic table stays synchronized.
			for soff := 0; soff+6 <= len(fp); soff += 6 {
				if binary.BigEndian.Uint16(fp[soff:soff+2]) == 0x1 {
					val := binary.BigEndian.Uint32(fp[soff+2 : soff+6])
					if val > 65536 {
						val = 65536
					}
					d.dec.SetMaxDynamicTableSize(val)
				}
			}
		case http2FrameRSTStream:
			if streamID != 0 {
				delete(d.streams, streamID)
			}
		case http2FrameHeaders:
			if streamID == 0 {
				continue
			}
			if flags&0x08 != 0 {
				if len(fp) < 1 {
					continue
				}
				padLen := int(fp[0])
				fp = fp[1:]
				if padLen > len(fp) {
					continue
				}
				fp = fp[:len(fp)-padLen]
			}
			if flags&0x20 != 0 {
				if len(fp) < 5 {
					continue
				}
				fp = fp[5:]
			}
			st := d.streams[streamID]
			if st == nil {
				if len(d.streams) >= maxH2ActiveStreams {
					continue
				}
				st = &h2StreamBuffer{id: streamID}
				d.streams[streamID] = st
			} else if st.emitted {
				// Interim 1xx headers followed by final response headers reset the stream state.
				st = &h2StreamBuffer{id: streamID}
				d.streams[streamID] = st
			}
			if len(st.headerBlockBuf)+len(fp) > 256<<10 {
				continue
			}
			st.headerBlockBuf = append(st.headerBlockBuf, fp...)
			if flags&0x01 != 0 {
				st.endStream = true
			}
			if flags&0x04 != 0 {
				if flushHeaders(st) && (st.endStream || (st.isResponse && st.statusCode >= 100 && st.statusCode < 200)) {
					providers = append(providers, st.buildProvider(pk))
					st.emitted = true
					if st.endStream {
						delete(d.streams, streamID)
					}
				}
			}
		case http2FrameContinuation:
			st := d.streams[streamID]
			if st == nil || st.emitted || st.headersComplete {
				continue
			}
			if len(st.headerBlockBuf)+len(fp) > 256<<10 {
				continue
			}
			st.headerBlockBuf = append(st.headerBlockBuf, fp...)
			if flags&0x04 != 0 {
				if flushHeaders(st) && (st.endStream || (st.isResponse && st.statusCode >= 100 && st.statusCode < 200)) {
					providers = append(providers, st.buildProvider(pk))
					st.emitted = true
					if st.endStream {
						delete(d.streams, streamID)
					}
				}
			}
		case http2FrameData:
			st := d.streams[streamID]
			if st == nil || st.emitted {
				continue
			}
			if flags&0x08 != 0 {
				if len(fp) < 1 {
					continue
				}
				padLen := int(fp[0])
				fp = fp[1:]
				if padLen > len(fp) {
					continue
				}
				fp = fp[:len(fp)-padLen]
			}
			if len(fp) > 0 && len(st.body) < maxH2BodyBytes {
				take := len(fp)
				if len(st.body)+take > maxH2BodyBytes {
					take = maxH2BodyBytes - len(st.body)
				}
				st.body = append(st.body, fp[:take]...)
			}
			if flags&0x01 != 0 {
				st.endStream = true
			}
			if st.headersComplete && st.endStream {
				providers = append(providers, st.buildProvider(pk))
				st.emitted = true
				delete(d.streams, streamID)
			}
		}
	}

	if eof {
		providers = append(providers, d.flushEOF(pk)...)
	}
	return providers, off
}

func (d *HTTP2StreamDecoder) flushEOF(pk gopacket.Packet) []*HTTPBufferProvider {
	if len(d.streams) == 0 {
		return nil
	}
	var pending []uint32
	for id, st := range d.streams {
		if st.headersComplete && !st.emitted {
			pending = append(pending, id)
		}
	}
	if len(pending) > 1 {
		sort.Slice(pending, func(i, j int) bool { return pending[i] < pending[j] })
	}
	var providers []*HTTPBufferProvider
	for _, id := range pending {
		st := d.streams[id]
		providers = append(providers, st.buildProvider(pk))
		st.emitted = true
		delete(d.streams, id)
	}
	return providers
}

// ExtractHTTP2Messages decodes completed plaintext HTTP/2 (h2c) stream
// transactions using HPACK so standard alert http rules (http.uri, http.host,
// http.header, http.response_body, file.data, etc.) evaluate each HTTP/2 stream.
func ExtractHTTP2Messages(pk gopacket.Packet, payload []byte, eof bool) ([]*HTTPBufferProvider, bool) {
	if !LooksLikeHTTP2(payload) {
		return nil, false
	}
	dec := NewHTTP2StreamDecoder()
	providers, _ := dec.Consume(pk, payload, eof)
	return providers, len(providers) > 0
}
