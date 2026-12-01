package match

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"

	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
)

// smtpParser exposes the SMTP DATA body as file data, decoding RFC 5322 / MIME
// base64 and quoted-printable bodies (single-part and multipart) when present,
// falling back to the raw DATA payload for non-MIME bodies.
func smtpParser(c *matchContext) error {
	tcp, ok := c.PK.Layer(layers.LayerTypeTCP).(*layers.TCP)
	if !ok {
		c.Reject()
		return nil
	}
	raw := tcp.Payload
	if len(c.overridePayload) > 0 {
		raw = c.overridePayload
	}
	data, startOff, endOff := extractSMTPFileData(raw)
	if len(data) > 0 {
		c.fileDataOffset = startOff
		if endOff > c.protocolEvidenceEnd {
			c.protocolEvidenceEnd = endOff
		}
	}
	c.SetBufferProvider(func(mdf modifier.Modifier) []byte {
		switch mdf {
		case modifier.Default:
			return raw
		case modifier.FileData:
			return data
		case modifier.FileMagic:
			return []byte(DetectFileMagic(data))
		case modifier.TCPHDR:
			return tcp.Contents
		}
		return nil
	})
	return nil
}

func extractSMTPFileData(raw []byte) ([]byte, int, int) {
	data, startOff, endOff := extractSMTPDataSpan(raw)
	if len(data) == 0 {
		return data, startOff, endOff
	}
	if decoded, ok := decodeSMTPMIMEBody(data); ok {
		return decoded, startOff, endOff
	}
	return data, startOff, endOff
}

func decodeSMTPMIMEBody(data []byte) ([]byte, bool) {
	msg, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	header := textproto.MIMEHeader(msg.Header)
	ct := header.Get("Content-Type")
	cte := header.Get("Content-Transfer-Encoding")
	if ct == "" && cte == "" {
		return nil, false
	}
	var out bytes.Buffer
	if !collectMIMEPart(header, msg.Body, &out, 0) || out.Len() == 0 {
		return nil, false
	}
	return out.Bytes(), true
}

func collectMIMEPart(header textproto.MIMEHeader, body io.Reader, out *bytes.Buffer, depth int) bool {
	if depth > 4 || out.Len() >= maxHTTPDecompressBytes {
		return false
	}
	ct := strings.TrimSpace(header.Get("Content-Type"))
	if ct != "" {
		mediaType, params, err := mime.ParseMediaType(ct)
		if err == nil && strings.HasPrefix(mediaType, "multipart/") {
			boundary := params["boundary"]
			if boundary != "" {
				mr := multipart.NewReader(body, boundary)
				anyDecoded := false
				for parts := 0; parts < 64 && out.Len() < maxHTTPDecompressBytes; parts++ {
					part, err := mr.NextPart()
					if err != nil {
						break
					}
					if collectMIMEPart(part.Header, part, out, depth+1) {
						anyDecoded = true
					}
					_ = part.Close()
				}
				return anyDecoded
			}
		}
	}
	cte := strings.ToLower(strings.TrimSpace(header.Get("Content-Transfer-Encoding")))
	remaining := int64(maxHTTPDecompressBytes - out.Len())
	if remaining <= 0 {
		return false
	}
	switch cte {
	case "base64":
		rawBytes, err := io.ReadAll(io.LimitReader(body, remaining*2+1024))
		if err != nil && len(rawBytes) == 0 {
			return false
		}
		dec := base64.NewDecoder(base64.StdEncoding, &asciiSpaceStripReader{data: rawBytes})
		decoded, _ := io.ReadAll(io.LimitReader(dec, remaining))
		if len(decoded) == 0 {
			return false
		}
		out.Write(decoded)
		return true
	case "quoted-printable":
		qp := quotedprintable.NewReader(io.LimitReader(body, remaining*3+1024))
		decoded, err := io.ReadAll(io.LimitReader(qp, remaining))
		if err != nil && len(decoded) == 0 {
			return false
		}
		if len(decoded) == 0 {
			return false
		}
		out.Write(decoded)
		return true
	default:
		if depth == 0 {
			// Single-part without encoded Content-Transfer-Encoding: let raw fallback handle if needed,
			// unless Content-Type/MIME headers cleanly frame a body.
			return false
		}
		plain, _ := io.ReadAll(io.LimitReader(body, remaining))
		if len(plain) == 0 {
			return false
		}
		out.Write(plain)
		return true
	}
}

type asciiSpaceStripReader struct {
	data []byte
	pos  int
}

func (r *asciiSpaceStripReader) Read(p []byte) (int, error) {
	n := 0
	for r.pos < len(r.data) && n < len(p) {
		b := r.data[r.pos]
		r.pos++
		if b == ' ' || b == '\t' || b == '\r' || b == '\n' {
			continue
		}
		p[n] = b
		n++
	}
	if n == 0 && r.pos >= len(r.data) {
		return 0, io.EOF
	}
	return n, nil
}

func extractSMTPDataSpan(raw []byte) ([]byte, int, int) {
	offset := 0
	for offset < len(raw) {
		lineEnd := bytes.IndexByte(raw[offset:], '\n')
		if lineEnd < 0 {
			return nil, 0, 0
		}
		line := bytes.TrimSuffix(raw[offset:offset+lineEnd], []byte("\r"))
		if bytes.EqualFold(bytes.TrimSpace(line), []byte("DATA")) {
			startOff := offset + lineEnd + 1
			body := raw[startOff:]
			if index := bytes.Index(body, []byte("\r\n.\r\n")); index >= 0 {
				return body[:index], startOff, startOff + index + len("\r\n.\r\n")
			}
			if index := bytes.Index(body, []byte("\n.\n")); index >= 0 {
				return body[:index], startOff, startOff + index + len("\n.\n")
			}
			return nil, 0, 0
		}
		offset += lineEnd + 1
	}
	return nil, 0, 0
}
