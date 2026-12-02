package match

import (
	"bytes"
	"strings"

	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

func attachAppLayerMatchers(c *matchContext) {
	if c.Rule == nil || c.Rule.ContentRuleConfig == nil {
		return
	}
	if c.Rule.ContentRuleConfig.AppLayerProtocol != "" || len(c.Rule.ContentRuleConfig.AppLayerProtocols) > 0 {
		c.Attach(appLayerProtocolMatcher)
	}
	if len(c.Rule.ContentRuleConfig.AppLayerEvents) > 0 {
		c.Attach(appLayerEventMatcher)
	}
}

// DetectAppLayerProtocol identifies known application protocols from payload
// prefix bytes (or returns "" when undetermined).
func DetectAppLayerProtocol(payload []byte) string {
	switch {
	case looksLikeHTTP(payload):
		return "http"
	case LooksLikeTLS(payload):
		return "tls"
	case LooksLikeHTTP2(payload):
		return "http2"
	case LooksLikeSSH(payload):
		return "ssh"
	case LooksLikeDCERPC(payload):
		return "dcerpc"
	case looksLikeTelnet(payload):
		return "telnet"
	case looksLikeRDP(payload):
		return "rdp"
	case looksLikeSMTP(payload):
		return "smtp"
	case looksLikeFTP(payload):
		return "ftp"
	default:
		if _, ok := ParseSNMPVersion(payload); ok {
			return "snmp"
		}
		return ""
	}
}

// appLayerProtocolMatcher evaluates app-layer-protocol against flow-locked
// application-protocol state or lightweight stateless detectors (http/http1, tls,
// ssh, dns, ftp, smtp, telnet, rdp, snmp, dcerpc), supporting both positive and
// negated ("!tls", "!http") checks.
func appLayerProtocolMatcher(c *matchContext) error {
	config := c.Rule.ContentRuleConfig
	if config == nil {
		return nil
	}
	checks := config.AppLayerProtocols
	if len(checks) == 0 {
		if config.AppLayerProtocol == "" {
			return nil
		}
		checks = []rule.AppLayerProtocolCheck{{
			Protocol: config.AppLayerProtocol,
			Negated:  config.AppLayerProtocolNegated,
		}}
	}
	if proto := c.flowAppProto; proto != "" {
		if proto == "undetermined" {
			c.Reject()
			return nil
		}
		for _, check := range checks {
			var detected bool
			switch check.Protocol {
			case "http", "http1":
				detected = proto == "http" || proto == "http1"
			case "http2":
				detected = proto == "http2" || proto == "doh2"
			case "dns":
				detected = proto == "dns" || proto == "doh2"
			case "tls", "ssh", "telnet", "rdp", "smtp", "ftp", "snmp", "dcerpc", "doh2":
				detected = proto == check.Protocol
			default:
				c.Reject()
				return nil
			}
			if check.Negated {
				detected = !detected
			}
			if !c.Must(detected) {
				return nil
			}
		}
		return nil
	}
	payload := c.GetBuffer(modifier.Default)
	allDNS := true
	for _, check := range checks {
		if check.Protocol != "dns" {
			allDNS = false
			break
		}
	}
	if len(payload) == 0 && !allDNS && c.PK != nil && c.PK.TransportLayer() != nil {
		// Control/handshake packets with empty transport payload carry no
		// application protocol and must not fire negated rules prematurely.
		c.Reject()
		return nil
	}
	for _, check := range checks {
		var detected bool
		switch check.Protocol {
		case "http", "http1":
			detected = looksLikeHTTP(payload)
		case "http2":
			detected = LooksLikeHTTP2(payload)
		case "tls":
			detected = LooksLikeTLS(payload)
		case "ssh":
			detected = LooksLikeSSH(payload)
		case "dns":
			if c.sharedDNS != nil || c.dns != nil {
				detected = true
			} else {
				_, _, _, detected = ExtractDNSQueryName(c.PK)
				if !detected && len(payload) >= 14 {
					_, wire, complete, invalid := TCPDNSMessageFraming(payload)
					if complete && !invalid && ParseTCPDNSMessage(wire) != nil {
						detected = true
					}
				}
			}
		case "telnet":
			detected = looksLikeTelnet(payload)
		case "rdp":
			detected = looksLikeRDP(payload)
		case "smtp":
			detected = looksLikeSMTP(payload)
		case "ftp":
			detected = looksLikeFTP(payload)
		case "snmp":
			_, detected = ParseSNMPVersion(payload)
		case "dcerpc":
			detected = LooksLikeDCERPC(payload)
		default:
			c.Reject()
			return nil
		}
		if check.Negated {
			detected = !detected
		}
		if !c.Must(detected) {
			return nil
		}
	}
	return nil
}

func looksLikeTelnet(payload []byte) bool {
	// Telnet IAC (0xFF) followed by a valid command byte (WILL/WONT/DO/DONT/SB/etc. 240..255).
	for i := 0; i+1 < len(payload) && i < 64; i++ {
		if payload[i] == 0xff && payload[i+1] >= 0xf0 {
			return true
		}
	}
	return false
}

func looksLikeRDP(payload []byte) bool {
	// TPKT header (version 3, reserved 0) + X.224 COTP length/PDU type.
	return len(payload) >= 7 && payload[0] == 0x03 && payload[1] == 0x00 && (payload[5] == 0xe0 || payload[5] == 0xd0 || payload[5] == 0xf0)
}

func looksLikeSMTP(payload []byte) bool {
	upper := payload
	if len(upper) > 16 {
		upper = upper[:16]
	}
	for _, prefix := range [][]byte{
		[]byte("EHLO "), []byte("HELO "), []byte("MAIL FROM:"), []byte("RCPT TO:"), []byte("220 "),
	} {
		if len(upper) >= len(prefix) && bytes.EqualFold(upper[:len(prefix)], prefix) {
			return true
		}
	}
	return false
}

func looksLikeFTP(payload []byte) bool {
	upper := payload
	if len(upper) > 16 {
		upper = upper[:16]
	}
	for _, prefix := range [][]byte{
		[]byte("USER "), []byte("PASS "), []byte("PORT "), []byte("PASV"), []byte("RETR "), []byte("STOR "), []byte("220 "),
	} {
		if len(upper) >= len(prefix) && bytes.EqualFold(upper[:len(prefix)], prefix) {
			return true
		}
	}
	return false
}

func looksLikeHTTP(payload []byte) bool {
	if len(payload) == 0 {
		return false
	}
	line := payload
	if index := bytes.Index(line, []byte("\r\n")); index >= 0 {
		line = line[:index]
	} else if index := bytes.IndexByte(line, '\n'); index >= 0 {
		line = line[:index]
	}
	fields := bytes.Fields(line)
	if len(fields) == 0 {
		return false
	}
	if bytes.HasPrefix(fields[0], []byte("HTTP/")) {
		return true
	}
	return len(fields) >= 3 && bytes.HasPrefix(fields[2], []byte("HTTP/"))
}

func appLayerEventMatcher(c *matchContext) error {
	config := c.Rule.ContentRuleConfig
	if config == nil || len(config.AppLayerEvents) == 0 {
		return nil
	}
	raw := c.GetBuffer(modifier.Default)
	if len(raw) == 0 {
		raw = c.GetBuffer(modifier.HTTPStart)
	}
	for _, event := range config.AppLayerEvents {
		var present bool
		switch event.Name {
		case "http.invalid_transfer_encoding_value_in_request":
			present = httpInvalidTransferEncodingInRequest(raw)
		case "http.request_auth_unrecognized":
			present = httpRequestAuthUnrecognized(raw)
		case "http.request_line_leading_whitespace":
			present = httpRequestLineLeadingWhitespace(raw)
		case "http.request_header_host_invalid":
			present = httpRequestHeaderHostInvalid(raw)
		case "http.request_header_repetition":
			present = httpHeaderRepetition(raw, true)
		case "http.response_header_repetition":
			present = httpHeaderRepetition(raw, false)
		case "http.response_invalid_status":
			present = httpResponseInvalidStatus(raw)
		case "http.response_header_invalid":
			present = httpResponseHeaderInvalid(raw)
		}
		if event.Negated {
			present = !present
		}
		if !c.Must(present) {
			return nil
		}
	}
	return nil
}

// httpInvalidTransferEncodingInRequest mirrors libhtp's request check: a
// Transfer-Encoding value must be exactly "chunked" and HTTP/1.0 and older
// requests cannot use chunked framing.
func httpInvalidTransferEncodingInRequest(raw []byte) bool {
	headerEnd := bytes.Index(raw, []byte("\r\n\r\n"))
	if headerEnd < 0 {
		headerEnd = bytes.Index(raw, []byte("\n\n"))
	}
	if headerEnd < 0 {
		return false
	}
	lines := bytes.Split(raw[:headerEnd], []byte("\n"))
	if len(lines) == 0 {
		return false
	}
	requestLine := strings.Fields(strings.TrimSuffix(string(lines[0]), "\r"))
	if len(requestLine) < 3 || strings.HasPrefix(requestLine[0], "HTTP/") {
		return false
	}
	http11OrNewer := requestLine[len(requestLine)-1] != "HTTP/1.0" && requestLine[len(requestLine)-1] != "HTTP/0.9"
	chunked := false
	for _, line := range lines[1:] {
		key, value, ok := bytes.Cut(line, []byte(":"))
		if !ok || !bytes.EqualFold(bytes.TrimSpace(key), []byte("Transfer-Encoding")) {
			continue
		}
		value = bytes.TrimSpace(value)
		if !bytes.EqualFold(value, []byte("chunked")) {
			return true
		}
		chunked = true
	}
	return chunked && !http11OrNewer
}

// httpRequestAuthUnrecognized mirrors libhtp's Authorization scheme check:
// fires when an HTTP request carries an Authorization header whose scheme is
// empty or not a recognized standard HTTP authentication scheme (e.g., bare
// tokens or proprietary phishing kit headers).
func httpRequestAuthUnrecognized(raw []byte) bool {
	headerEnd := bytes.Index(raw, []byte("\r\n\r\n"))
	if headerEnd < 0 {
		headerEnd = bytes.Index(raw, []byte("\n\n"))
	}
	if headerEnd < 0 {
		return false
	}
	lines := bytes.Split(raw[:headerEnd], []byte("\n"))
	if len(lines) == 0 {
		return false
	}
	requestLine := strings.Fields(strings.TrimSuffix(string(lines[0]), "\r"))
	if len(requestLine) < 3 || strings.HasPrefix(requestLine[0], "HTTP/") {
		return false
	}
	for _, line := range lines[1:] {
		key, value, ok := bytes.Cut(line, []byte(":"))
		if !ok || !bytes.EqualFold(bytes.TrimSpace(key), []byte("Authorization")) {
			continue
		}
		trimmed := strings.TrimSpace(string(value))
		if trimmed == "" {
			return true
		}
		scheme, _, hasRest := strings.Cut(trimmed, " ")
		if !hasRest {
			// Bare token without scheme (e.g. "Authorization: eyJhbG...") is
			// always unrecognized by libhtp.
			return true
		}
		switch strings.ToLower(strings.TrimSpace(scheme)) {
		case "basic", "digest", "bearer":
			continue
		default:
			return true
		}
	}
	return false
}

func splitHTTPHeaderLines(raw []byte) (firstLine []byte, headers [][]byte, isResponse bool, ok bool) {
	headerEnd := bytes.Index(raw, []byte("\r\n\r\n"))
	if headerEnd < 0 {
		headerEnd = bytes.Index(raw, []byte("\n\n"))
	}
	if headerEnd < 0 {
		return nil, nil, false, false
	}
	lines := bytes.Split(raw[:headerEnd], []byte("\n"))
	if len(lines) == 0 {
		return nil, nil, false, false
	}
	firstLine = bytes.TrimSuffix(lines[0], []byte("\r"))
	trimmed := bytes.TrimLeft(firstLine, " \t")
	isResponse = bytes.HasPrefix(trimmed, []byte("HTTP/"))
	return firstLine, lines[1:], isResponse, true
}

func httpRequestLineLeadingWhitespace(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	firstLine, _, isResp, ok := splitHTTPHeaderLines(raw)
	if !ok || isResp || len(firstLine) == 0 {
		return false
	}
	return firstLine[0] == ' ' || firstLine[0] == '\t'
}

func httpRequestHeaderHostInvalid(raw []byte) bool {
	_, headers, isResp, ok := splitHTTPHeaderLines(raw)
	if !ok || isResp {
		return false
	}
	for _, line := range headers {
		line = bytes.TrimSuffix(line, []byte("\r"))
		key, value, hasColon := bytes.Cut(line, []byte(":"))
		if !hasColon || !bytes.EqualFold(bytes.TrimSpace(key), []byte("Host")) {
			continue
		}
		v := strings.TrimSpace(string(value))
		if v == "" || strings.ContainsAny(v, " \t/\\?@#") {
			return true
		}
		if strings.HasPrefix(v, "[") {
			end := strings.IndexByte(v, ']')
			if end <= 1 {
				return true
			}
			rest := v[end+1:]
			if rest != "" {
				if rest[0] != ':' || !validHTTPPortString(rest[1:]) {
					return true
				}
			}
			continue
		}
		if colon := strings.IndexByte(v, ':'); colon >= 0 {
			if strings.ContainsRune(v[colon+1:], ':') || colon == 0 || !validHTTPPortString(v[colon+1:]) {
				return true
			}
		}
	}
	return false
}

func validHTTPPortString(port string) bool {
	if port == "" || len(port) > 5 {
		return false
	}
	n := 0
	for i := 0; i < len(port); i++ {
		if port[i] < '0' || port[i] > '9' {
			return false
		}
		n = n*10 + int(port[i]-'0')
	}
	return n >= 1 && n <= 65535
}

func httpHeaderRepetition(raw []byte, wantRequest bool) bool {
	_, headers, isResp, ok := splitHTTPHeaderLines(raw)
	if !ok || isResp == wantRequest {
		return false
	}
	seen := make(map[string]struct{}, 8)
	for _, line := range headers {
		line = bytes.TrimSuffix(line, []byte("\r"))
		key, _, hasColon := bytes.Cut(line, []byte(":"))
		if !hasColon {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(string(key)))
		switch name {
		case "host", "content-length", "content-type", "content-encoding",
			"transfer-encoding", "authorization", "user-agent", "referer",
			"connection", "server", "location", "date", "etag", "last-modified":
			if _, dup := seen[name]; dup {
				return true
			}
			seen[name] = struct{}{}
		}
	}
	return false
}

func httpResponseInvalidStatus(raw []byte) bool {
	firstLine, _, isResp, ok := splitHTTPHeaderLines(raw)
	if !ok || !isResp {
		return false
	}
	fields := bytes.Fields(firstLine)
	if len(fields) < 2 {
		return true
	}
	code := fields[1]
	if len(code) != 3 {
		return true
	}
	if code[0] < '1' || code[0] > '5' || code[1] < '0' || code[1] > '9' || code[2] < '0' || code[2] > '9' {
		return true
	}
	return false
}

func httpResponseHeaderInvalid(raw []byte) bool {
	_, headers, isResp, ok := splitHTTPHeaderLines(raw)
	if !ok || !isResp {
		return false
	}
	for _, line := range headers {
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) == 0 {
			continue
		}
		colon := bytes.IndexByte(line, ':')
		if colon <= 0 {
			return true
		}
		name := line[:colon]
		for _, b := range name {
			if b <= ' ' || b >= 0x7f {
				return true
			}
		}
	}
	return false
}
