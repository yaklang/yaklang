package rule

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/data/numrange"
	"github.com/yaklang/yaklang/common/suricata/parser"
	"github.com/yaklang/yaklang/common/suricata/pcre"
)

var flowTokens = map[string]struct{}{
	"to_server": {}, "from_client": {}, "to_client": {}, "from_server": {},
	"established": {}, "not_established": {}, "stateless": {}, "only_stream": {}, "no_stream": {},
}

var commonRuleKeywords = map[string]string{
	"msg": "msg", "sid": "sid", "rev": "rev", "gid": "gid",
	"classtype": "classtype", "reference": "reference", "priority": "priority", "metadata": "metadata",
	"target": "target", "tag": "tag", "content": "content", "nocase": "nocase",
	"depth": "depth", "offset": "offset", "distance": "distance", "within": "within",
	"startswith": "startswith", "endswith": "endswith", "fast_pattern": "fast_pattern",
	"pcre": "pcre", "rawbytes": "rawbytes", "isdataat": "isdataat", "bsize": "bsize", "dsize": "dsize",
	"byte_test": "byte_test", "byte_jump": "byte_jump", "byte_math": "byte_math", "byte_extract": "byte_extract",
	"flow": "flow", "flowbits": "flowbits", "flowint": "flowint", "xbits": "xbits", "noalert": "noalert",
	"threshold": "threshold", "detection_filter": "detection_filter", "stream_size": "stream_size",
	"flow.age": "flow.age", "flow.pkts": "flow.pkts", "flow.bytes": "flow.bytes",
	"flags": "flags", "seq": "seq", "ack": "ack", "window": "window", "ttl": "ttl", "id": "id",
	"tos": "tos", "sameip": "sameip", "ip_proto": "ip_proto", "fragbits": "fragbits", "fragoffset": "fragoffset",
	"itype": "itype", "icode": "icode", "icmp_id": "icmp_id", "icmp_seq": "icmp_seq",
	"http.method": "http.method", "http_method": "http_method", "http.uri": "http.uri", "http_uri": "http_uri",
	"http.uri.raw": "http.uri.raw", "http_raw_uri": "http_raw_uri", "http.header": "http.header", "http_header": "http_header",
	"http.header.raw": "http.header.raw", "http_raw_header": "http_raw_header", "http.header_names": "http.header_names",
	"http.user_agent": "http.user_agent", "http_user_agent": "http_user_agent", "http.host": "http.host", "http_host": "http_host",
	"http.cookie": "http.cookie", "http_cookie": "http_cookie", "http.request_body": "http.request_body",
	"http_client_body": "http_client_body", "http.response_body": "http.response_body", "http_server_body": "http_server_body",
	"http.stat_code": "http.stat_code", "http_stat_code": "http_stat_code", "http.stat_msg": "http.stat_msg", "http_stat_msg": "http_stat_msg",
	"http.request_line": "http.request_line", "http.response_line": "http.response_line", "http.start": "http.start",
	"http.content_type": "http.content_type", "http.content_len": "http.content_len", "http.protocol": "http.protocol",
	"http.referer": "http.referer", "http.accept": "http.accept", "http.accept_enc": "http.accept_enc",
	"http.accept_lang": "http.accept_lang", "http.connection": "http.connection", "http.server": "http.server", "http.location": "http.location",
	"http.request_header": "http.request_header", "http.response_header": "http.response_header",
	"tls.sni": "tls.sni", "tls_sni": "tls_sni", "tls.cert_subject": "tls.cert_subject", "tls.cert_issuer": "tls.cert_issuer",
	"tls.cert_serial": "tls.cert_serial", "tls.cert_fingerprint": "tls.cert_fingerprint", "tls.certs": "tls.certs",
	"tls.cert_chain_len": "tls.cert_chain_len", "tls_cert_expired": "tls_cert_expired", "tls.cert_expired": "tls.cert_expired",
	"tls_cert_valid": "tls_cert_valid", "tls.cert_valid": "tls.cert_valid", "tls.version": "tls.version",
	"ja3.hash": "ja3.hash", "ja3.string": "ja3.string", "ja3s.hash": "ja3s.hash", "ja3s.string": "ja3s.string",
	"dns.query": "dns.query", "dns_query": "dns_query", "dns.queries.rrname": "dns.queries.rrname",
	"dns.opcode": "dns.opcode", "dns.rcode": "dns.rcode", "dns.rrtype": "dns.rrtype",
	"file.data": "file.data", "file_data": "file_data", "file.magic": "file.magic", "filesize": "filesize",
	"app-layer-protocol": "app-layer-protocol", "app-layer-event": "app-layer-event",
	"dcerpc.iface": "dcerpc.iface", "dcerpc.opnum": "dcerpc.opnum", "dcerpc.stub_data": "dcerpc.stub_data",
	"dotprefix": "dotprefix", "to_lowercase": "to_lowercase", "header_lowercase": "header_lowercase",
	"url_decode": "url_decode", "strip_whitespace": "strip_whitespace", "strip_pseudo_headers": "strip_pseudo_headers",
	"to_sha1": "to_sha1", "to_sha256": "to_sha256", "to_md5": "to_md5", "base64_decode": "base64_decode", "base64_data": "base64_data",
	"ssh.proto": "ssh.proto", "ssh.software": "ssh.software", "pkt_data": "pkt_data",
}

func internRuleKeyword(key string) string {
	if s, ok := commonRuleKeywords[key]; ok {
		return s
	}
	return strings.Clone(key)
}

var commonShortSettingValues = map[string]string{
	"":                      "",
	"0":                     "0",
	"1":                     "1",
	"2":                     "2",
	"3":                     "3",
	"4":                     "4",
	"5":                     "5",
	"6":                     "6",
	"7":                     "7",
	"8":                     "8",
	"10":                    "10",
	"established,to_server": "established,to_server",
	"to_server,established": "to_server,established",
	"established,to_client": "established,to_client",
	"to_client,established": "to_client,established",
	"to_server":             "to_server",
	"to_client":             "to_client",
	"from_client":           "from_client",
	"from_server":           "from_server",
	"stateless":             "stateless",
}

func internShortSettingValue(v string) string {
	if s, ok := commonShortSettingValues[v]; ok {
		return s
	}
	return strings.Clone(v)
}

var commonClassTypes = map[string]string{
	"trojan-activity":          "trojan-activity",
	"attempted-admin":          "attempted-admin",
	"attempted-user":           "attempted-user",
	"web-application-attack":   "web-application-attack",
	"web-application-activity": "web-application-activity",
	"policy-violation":         "policy-violation",
	"bad-unknown":              "bad-unknown",
	"misc-activity":            "misc-activity",
	"misc-attack":              "misc-attack",
	"network-scan":             "network-scan",
	"exploit-kit":              "exploit-kit",
	"pup-activity":             "pup-activity",
	"protocol-command-decode":  "protocol-command-decode",
	"not-suspicious":           "not-suspicious",
	"unknown":                  "unknown",
	"denial-of-service":        "denial-of-service",
	"attempted-dos":            "attempted-dos",
	"attempted-recon":          "attempted-recon",
	"shellcode-detect":         "shellcode-detect",
	"successful-admin":         "successful-admin",
	"successful-user":          "successful-user",
	"social-engineering":       "social-engineering",
	"coin-mining":              "coin-mining",
	"domain-c2":                "domain-c2",
	"command-and-control":      "command-and-control",
	"credential-theft":         "credential-theft",
	"exploit":                  "exploit",
	"targeted-activity":        "targeted-activity",
}

func internRuleClassType(v string) string {
	if s, ok := commonClassTypes[v]; ok {
		return s
	}
	return strings.Clone(v)
}

func lowerASCIICloned(s string) string {
	hasUpper := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return strings.ToLower(s)
		}
		if c >= 'A' && c <= 'Z' {
			hasUpper = true
		}
	}
	if !hasUpper {
		return strings.Clone(s)
	}
	if len(s) <= 64 {
		var buf [64]byte
		for i := 0; i < len(s); i++ {
			c := s[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			buf[i] = c
		}
		return string(buf[:len(s)])
	}
	return strings.ToLower(s)
}

func normalizeAndInternKeyword(raw string) string {
	start, end := 0, len(raw)
	for start < end && (raw[start] == ' ' || raw[start] == '\t' || raw[start] == '\r' || raw[start] == '\n') {
		start++
	}
	for end > start && (raw[end-1] == ' ' || raw[end-1] == '\t' || raw[end-1] == '\r' || raw[end-1] == '\n') {
		end--
	}
	if start >= end {
		return ""
	}
	trimmed := raw[start:end]
	upperIdx := -1
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c >= 'A' && c <= 'Z' {
			upperIdx = i
			break
		}
		if c >= 0x80 {
			return internRuleKeyword(strings.ToLower(trimmed))
		}
	}
	if upperIdx < 0 {
		return internRuleKeyword(trimmed)
	}
	if len(trimmed) <= 64 {
		var buf [64]byte
		for i := 0; i < len(trimmed); i++ {
			c := trimmed[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			} else if c >= 0x80 {
				return internRuleKeyword(strings.ToLower(trimmed))
			}
			buf[i] = c
		}
		if s, ok := commonRuleKeywords[string(buf[:len(trimmed)])]; ok {
			return s
		}
		return string(buf[:len(trimmed)])
	}
	return internRuleKeyword(strings.ToLower(trimmed))
}

func parseCommaParts(raw string) []string {
	pieces := strings.Split(raw, ",")
	parts := make([]string, 0, len(pieces))
	for _, piece := range pieces {
		parts = append(parts, strings.TrimSpace(piece))
	}
	return parts
}

func parseTagRule(raw string) (*TagRule, error) {
	parts := parseCommaParts(raw)
	if len(parts) != 3 {
		return nil, fmt.Errorf("tag requires scope, count and unit")
	}
	kind := strings.ToLower(parts[0])
	if kind != "session" {
		return nil, fmt.Errorf("unsupported tag scope %q", parts[0])
	}
	count, err := strconv.Atoi(parts[1])
	if err != nil || count <= 0 {
		return nil, fmt.Errorf("tag count %q must be a positive integer", parts[1])
	}
	unit := strings.ToLower(parts[2])
	switch unit {
	case "packets", "seconds":
	default:
		return nil, fmt.Errorf("tag unit %q must be packets or seconds", parts[2])
	}
	return &TagRule{Kind: kind, Count: count, Unit: unit}, nil
}

func normalizeAndInternFlowToken(raw string) (string, uint16, bool) {
	s := trimLineSpace(raw)
	switch {
	case strings.EqualFold(s, "to_server"):
		return "to_server", 1 << 0, true
	case strings.EqualFold(s, "from_client"):
		return "from_client", 1 << 1, true
	case strings.EqualFold(s, "to_client"):
		return "to_client", 1 << 2, true
	case strings.EqualFold(s, "from_server"):
		return "from_server", 1 << 3, true
	case strings.EqualFold(s, "established"):
		return "established", 1 << 4, true
	case strings.EqualFold(s, "not_established"):
		return "not_established", 1 << 5, true
	case strings.EqualFold(s, "stateless"):
		return "stateless", 1 << 6, true
	case strings.EqualFold(s, "only_stream"):
		return "only_stream", 1 << 7, true
	case strings.EqualFold(s, "no_stream"):
		return "no_stream", 1 << 8, true
	default:
		return "", 0, false
	}
}

func parseFlowRule(parts []string) (*FlowRule, error) {
	flow := &FlowRule{Tokens: make([]string, 0, len(parts))}
	var seen uint16
	for _, raw := range parts {
		token, bit, ok := normalizeAndInternFlowToken(raw)
		if !ok {
			return nil, fmt.Errorf("unknown flow token %q", raw)
		}
		if seen&bit != 0 {
			return nil, fmt.Errorf("duplicate flow token %q", token)
		}
		seen |= bit
		flow.Tokens = append(flow.Tokens, token)
		switch token {
		case "to_server", "from_client":
			flow.ToServer = true
		case "to_client", "from_server":
			flow.ToClient = true
		case "established":
			flow.Established = true
		case "not_established":
			flow.NotEstablished = true
		case "stateless":
			flow.Stateless = true
		case "only_stream":
			flow.OnlyStream = true
		case "no_stream":
			flow.NoStream = true
		}
	}
	if flow.ToServer && flow.ToClient {
		return nil, fmt.Errorf("flow direction tokens conflict")
	}
	if flow.Established && flow.NotEstablished {
		return nil, fmt.Errorf("flow established and not_established conflict")
	}
	if flow.Stateless && (flow.Established || flow.NotEstablished || flow.OnlyStream) {
		return nil, fmt.Errorf("flow stateless conflicts with connection or stream state")
	}
	if flow.OnlyStream && flow.NoStream {
		return nil, fmt.Errorf("flow only_stream and no_stream conflict")
	}
	return flow, nil
}

func parseFlowRuleFromRaw(raw string) (*FlowRule, error) {
	capHint := 1 + strings.Count(raw, ",")
	flow := &FlowRule{Tokens: make([]string, 0, capHint)}
	var seen uint16
	rem := raw
	for {
		piece, next, hasComma := strings.Cut(rem, ",")
		token, bit, ok := normalizeAndInternFlowToken(piece)
		if !ok {
			return nil, fmt.Errorf("unknown flow token %q", strings.TrimSpace(piece))
		}
		if seen&bit != 0 {
			return nil, fmt.Errorf("duplicate flow token %q", token)
		}
		seen |= bit
		flow.Tokens = append(flow.Tokens, token)
		switch token {
		case "to_server", "from_client":
			flow.ToServer = true
		case "to_client", "from_server":
			flow.ToClient = true
		case "established":
			flow.Established = true
		case "not_established":
			flow.NotEstablished = true
		case "stateless":
			flow.Stateless = true
		case "only_stream":
			flow.OnlyStream = true
		case "no_stream":
			flow.NoStream = true
		}
		if !hasComma {
			break
		}
		rem = next
	}
	if flow.ToServer && flow.ToClient {
		return nil, fmt.Errorf("flow direction tokens conflict")
	}
	if flow.Established && flow.NotEstablished {
		return nil, fmt.Errorf("flow established and not_established conflict")
	}
	if flow.Stateless && (flow.Established || flow.NotEstablished || flow.OnlyStream) {
		return nil, fmt.Errorf("flow stateless conflicts with connection or stream state")
	}
	if flow.OnlyStream && flow.NoStream {
		return nil, fmt.Errorf("flow only_stream and no_stream conflict")
	}
	return flow, nil
}

func parseFlowBits(raw string, parts []string) (*FlowBitsOption, error) {
	if len(parts) == 0 {
		return nil, fmt.Errorf("flowbits requires an operation")
	}
	operation := FlowBitsOperation(strings.ToLower(parts[0]))
	option := &FlowBitsOption{Raw: raw, Operation: operation}
	switch operation {
	case FlowBitsNoAlert:
		if len(parts) != 1 {
			return nil, fmt.Errorf("flowbits noalert does not accept a name")
		}
	case FlowBitsSet, FlowBitsUnset, FlowBitsToggle, FlowBitsIsSet, FlowBitsIsNotSet:
		if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
			return nil, fmt.Errorf("flowbits %s requires exactly one name", operation)
		}
		option.Name = strings.TrimSpace(parts[1])
	default:
		return nil, fmt.Errorf("unknown flowbits operation %q", parts[0])
	}
	return option, nil
}

func parseFlowBitsOp(raw string) (FlowBitsOperation, bool) {
	s := trimLineSpace(raw)
	switch {
	case strings.EqualFold(s, "set"):
		return FlowBitsSet, true
	case strings.EqualFold(s, "isset"):
		return FlowBitsIsSet, true
	case strings.EqualFold(s, "isnotset"):
		return FlowBitsIsNotSet, true
	case strings.EqualFold(s, "unset"):
		return FlowBitsUnset, true
	case strings.EqualFold(s, "toggle"):
		return FlowBitsToggle, true
	case strings.EqualFold(s, "noalert"):
		return FlowBitsNoAlert, true
	default:
		return "", false
	}
}

func parseFlowBitsFromRaw(raw string) (*FlowBitsOption, error) {
	part0, rest, hasComma := strings.Cut(raw, ",")
	op, ok := parseFlowBitsOp(part0)
	if !ok {
		return nil, fmt.Errorf("unknown flowbits operation %q", strings.TrimSpace(part0))
	}
	option := &FlowBitsOption{Raw: strings.Clone(raw), Operation: op}
	if op == FlowBitsNoAlert {
		if hasComma {
			return nil, fmt.Errorf("flowbits noalert does not accept a name")
		}
		return option, nil
	}
	if !hasComma {
		return nil, fmt.Errorf("flowbits %s requires exactly one name", op)
	}
	if strings.IndexByte(rest, ',') >= 0 {
		return nil, fmt.Errorf("flowbits %s requires exactly one name", op)
	}
	name := trimLineSpace(rest)
	if name == "" {
		return nil, fmt.Errorf("flowbits %s requires exactly one name", op)
	}
	option.Name = strings.Clone(name)
	return option, nil
}

func parseStateValueOption(keyword, raw string, parts []string) (*StateValueOption, error) {
	if len(parts) < 2 {
		return nil, fmt.Errorf("%s requires operation and name", keyword)
	}
	option := &StateValueOption{Raw: raw}
	if keyword == "flowint" {
		option.Name = strings.TrimSpace(parts[0])
		option.Operation = strings.ToLower(strings.TrimSpace(parts[1]))
	} else {
		option.Operation = strings.ToLower(strings.TrimSpace(parts[0]))
		option.Name = strings.TrimSpace(parts[1])
	}
	for i := 2; i < len(parts); i++ {
		part := strings.TrimSpace(parts[i])
		fields := strings.Fields(part)
		if len(fields) == 2 {
			switch strings.ToLower(fields[0]) {
			case "track":
				option.Track = strings.ToLower(fields[1])
				continue
			case "expire":
				expire, err := strconv.Atoi(fields[1])
				if err != nil || expire < 0 {
					return nil, fmt.Errorf("invalid %s expire %q", keyword, fields[1])
				}
				option.Expire = &expire
				continue
			}
		}
		option.Arguments = append(option.Arguments, part)
	}
	return option, nil
}

func parseStateMetric(keyword, raw string, parts []string) (*StateMetricRule, error) {
	metric := &StateMetricRule{Raw: raw}
	value := ""
	if keyword == "stream_size" {
		if len(parts) != 2 && len(parts) != 3 {
			return nil, fmt.Errorf("stream_size requires direction and range")
		}
		metric.Direction = strings.ToLower(parts[0])
		switch metric.Direction {
		case "client", "server", "both", "either":
		default:
			return nil, fmt.Errorf("invalid stream_size direction %q", parts[0])
		}
		value = strings.Join(parts[1:], "")
	} else {
		switch len(parts) {
		case 1:
			value = parts[0]
		case 2:
			if parts[0] == "<" || parts[0] == ">" || parts[0] == "!" {
				value = strings.Join(parts, "")
			} else {
				metric.Direction = strings.ToLower(parts[0])
				value = parts[1]
			}
		case 3:
			metric.Direction = strings.ToLower(parts[0])
			value = strings.Join(parts[1:], "")
		default:
			return nil, fmt.Errorf("%s requires a range with optional direction", keyword)
		}
	}
	numericRange, err := numrange.ParseNumRange(strings.TrimSpace(value))
	if err != nil {
		return nil, fmt.Errorf("parse %s range %q: %w", keyword, value, err)
	}
	metric.Range = numericRange
	return metric, nil
}

func dnsRRTypeNumber(raw string) string {
	if value, ok := map[string]string{
		"a": "1", "ns": "2", "cname": "5", "soa": "6", "ptr": "12", "mx": "15", "txt": "16",
		"aaaa": "28", "srv": "33", "opt": "41", "rrsig": "46", "dnskey": "48", "svcb": "64", "https": "65",
	}[strings.ToLower(strings.TrimSpace(raw))]; ok {
		return value
	}
	return raw
}

func modifierMapping(str string) modifier.Modifier {
	switch str {
	case "file_data", "file.data":
		return modifier.FileData
	case "file.magic":
		return modifier.FileMagic
	case "dcerpc.stub_data", "dcerpc_stub_data":
		return modifier.DCERPCStubData
	case "http_content_type", "http.content_type":
		return modifier.HTTPContentType
	case "http_content_len", "http.content_len":
		return modifier.HTTPContentLen
	case "http_start", "http.start":
		return modifier.HTTPStart
	case "http_protocol", "http.protocol":
		return modifier.HTTPProtocol
	case "http_header_names", "http.header_names":
		return modifier.HTTPHeaderNames
	case "http_request_line", "http.request_line":
		return modifier.HTTPRequestLine
	case "http_accept", "http.accept":
		return modifier.HTTPAccept
	case "http_accept_enc", "http.accept_enc":
		return modifier.HTTPAcceptEnc
	case "http_accept_lang", "http.accept_lang":
		return modifier.HTTPAcceptLang
	case "http_referer", "http.referer":
		return modifier.HTTPReferer
	case "http_connection", "http.connection":
		return modifier.HTTPConnection
	case "http_response_line", "http.response_line":
		return modifier.HTTPResponseLine
	case "dns_query", "dns.query":
		return modifier.DNSQuery
	case "dns.queries.rrname", "dns.query.name":
		return modifier.DNSQuestionName
	case "http_header", "http.header":
		return modifier.HTTPHeader
	case "http_raw_header", "http.raw_header", "http.header.raw":
		return modifier.HTTPHeaderRaw
	case "http_request_header", "http.request_header":
		return modifier.HTTPRequestHeader
	case "http_response_header", "http.response_header":
		return modifier.HTTPResponseHeader
	case "http_cookie", "http.cookie":
		return modifier.HTTPCookie
	case "http_uri", "http.uri":
		return modifier.HTTPUri
	case "http_raw_uri", "http.uri.raw":
		return modifier.HTTPUriRaw
	case "http_method", "http.method":
		return modifier.HTTPMethod
	case "http_user_agent", "http.user_agent":
		return modifier.HTTPUserAgent
	case "http_host", "http.host":
		return modifier.HTTPHost
	case "http_raw_host", "http.raw_host", "http.host.raw":
		return modifier.HTTPHostRaw
	case "http_stat_msg", "http.stat_msg":
		return modifier.HTTPStatMsg
	case "http_stat_code", "http.stat_code":
		return modifier.HTTPStatCode
	case "http_client_body", "http.client_body", "http_request_body", "http.request_body":
		return modifier.HTTPRequestBody
	case "http_server_body", "http.server_body", "http.response_body":
		return modifier.HTTPResponseBody
	case "http_server", "http.server":
		return modifier.HTTPServer
	case "http_location", "http.location":
		return modifier.HTTPLocation
	case "ipv4.hdr", "ipv4_hdr":
		return modifier.IPv4HDR
	case "ipv6.hdr", "ipv6_hdr":
		return modifier.IPv6HDR
	case "tcp.hdr", "tcp_hdr":
		return modifier.TCPHDR
	case "udp.hdr", "udp_hdr":
		return modifier.UDPHDR
	case "icmpv4.hdr", "icmpv4_hdr":
		return modifier.ICMPV4HDR
	case "icmpv6.hdr", "icmpv6_hdr":
		return modifier.ICMPV6HDR
	case "ja3.hash", "ja3_hash":
		return modifier.JA3Hash
	case "ja3s.hash", "ja3s_hash":
		return modifier.JA3SHash
	case "ja3.string", "ja3_string":
		return modifier.JA3String
	case "ja3s.string", "ja3s_string":
		return modifier.JA3SString
	case "tls.cert_subject", "tls_cert_subject":
		return modifier.TLSCertSubject
	case "tls.cert_issuer", "tls_cert_issuer":
		return modifier.TLSCertIssuer
	case "tls.cert_serial", "tls_cert_serial":
		return modifier.TLSCertSerial
	case "tls.cert_fingerprint", "tls_cert_fingerprint":
		return modifier.TLSCertFingerprint
	case "tls.certs", "tls_certs":
		return modifier.TLSCerts
	case "tls.sni", "tls_sni":
		return modifier.TLSSNI
	case "tls.random", "tls_random":
		return modifier.TLSRandom
	case "tls.random_time", "tls_random_time":
		return modifier.TLSRandomTime
	case "tls.random_bytes", "tls_random_bytes":
		return modifier.TLSRandomBytes
	case "base64_data", "base64.data":
		return modifier.Base64Data
	case "ssh.proto", "ssh_proto":
		return modifier.SSHProto
	case "ssh.software", "ssh_software":
		return modifier.SSHSoftware
	}
	return modifier.Default
}
func (v *RuleSyntaxVisitor) settingTokensText(qTok, nqTok antlr.Token) string {
	switch {
	case nqTok == nil && qTok != nil:
		return trimLineSpace(v.tokenSpan(qTok))
	case qTok == nil && nqTok != nil:
		return trimLineSpace(v.tokenSpan(nqTok))
	case nqTok != nil && qTok != nil:
		if v != nil && v.ChunkASCII {
			s1, e1 := nqTok.GetStart(), nqTok.GetStop()
			s2, e2 := qTok.GetStart(), qTok.GetStop()
			if s1 >= 0 && e1 == s2-1 && e2 >= s2 && e2 < len(v.CompileRaw) {
				return trimLineSpace(v.CompileRaw[s1 : e2+1])
			}
		}
		return trimLineSpace(v.tokenSpan(nqTok) + v.tokenSpan(qTok))
	default:
		return ""
	}
}

func parseSoloSetting(hasSetting, hasNonQuoted bool, trimmed string) (bool, string) {
	if !hasSetting {
		return false, ""
	}
	if hasNonQuoted && strings.HasPrefix(trimmed, "!") {
		return true, trimLineSpace(strings.TrimPrefix(trimmed, "!"))
	}
	return false, trimmed
}

type MultipleBufferMatching struct {
	last       modifier.Modifier
	subDir     uint8
	instance   uint32
	sticky     bool
	dotPrefix  bool
	transforms []string
}

func parseSubDirection(raw string) (uint8, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return SubDirAny, nil
	case "to_server", "toserver":
		return SubDirToServer, nil
	case "to_client", "toclient":
		return SubDirToClient, nil
	default:
		return SubDirAny, fmt.Errorf("unknown sticky buffer direction %q", raw)
	}
}

func isAlwaysStickyModifier(mdf modifier.Modifier) bool {
	switch mdf {
	case modifier.DNSQuery, modifier.DNSQuestionName, modifier.FileData, modifier.HTTPHeader,
		modifier.HTTPHeaderRaw, modifier.HTTPRequestHeader, modifier.HTTPResponseHeader,
		modifier.HTTPHeaderNames, modifier.HTTPHost, modifier.HTTPHostRaw,
		modifier.TLSSNI, modifier.TLSCertSubject, modifier.TLSCertIssuer,
		modifier.TLSCertSerial, modifier.TLSCertFingerprint, modifier.TLSCerts,
		modifier.TLSRandom, modifier.TLSRandomTime, modifier.TLSRandomBytes,
		modifier.Base64Data, modifier.SSHProto, modifier.SSHSoftware,
		modifier.FileMagic, modifier.DCERPCStubData:
		return true
	default:
		return false
	}
}

// start records a newly selected sticky buffer. Transforms only apply to the
// buffer that follows them, so a new buffer clears pending transforms and any
// previous sticky sub-direction.
func (m *MultipleBufferMatching) start(mdf modifier.Modifier, sticky bool) {
	m.last = mdf
	m.subDir = SubDirAny
	m.instance++
	m.sticky = sticky || isAlwaysStickyModifier(mdf)
	m.dotPrefix = false
	m.transforms = nil
}

// reset returns the active sticky buffer to the default packet/stream payload
// (used by pkt_data).
func (m *MultipleBufferMatching) reset() {
	m.last = modifier.Default
	m.subDir = SubDirAny
	m.sticky = false
	m.dotPrefix = false
	m.transforms = nil
}

func (m *MultipleBufferMatching) addTransform(name string) {
	if name == "dotprefix" {
		m.dotPrefix = true
	}
	m.transforms = append(m.transforms, name)
}

func (m *MultipleBufferMatching) transfer(contentRule *ContentRule) {
	if contentRule.Modifier == modifier.Default {
		contentRule.Modifier = m.last
		if contentRule.SubDirection == SubDirAny {
			contentRule.SubDirection = m.subDir
		}
	} else if !m.sticky && !isAlwaysStickyModifier(contentRule.Modifier) {
		m.last = modifier.Default
		m.subDir = SubDirAny
	}
	if contentRule.Modifier == m.last && contentRule.SubDirection == SubDirAny {
		contentRule.SubDirection = m.subDir
	}
	if contentRule.Modifier == m.last && modifier.IsMultiBuffer(m.last) {
		contentRule.BufferInstance = m.instance
	}
	if m.dotPrefix {
		contentRule.DotPrefix = true
	}
	if len(m.transforms) > 0 {
		contentRule.Transforms = append([]string(nil), m.transforms...)
	}
	if !m.sticky && !isAlwaysStickyModifier(contentRule.Modifier) {
		m.dotPrefix = false
		m.transforms = nil
	}
}

func (v *RuleSyntaxVisitor) VisitParams(i *parser.ParamsContext, rule *Rule) (parseError error) {
	return v.visitParamsTokens(i, rule, len(v.Tokens))
}

func (v *RuleSyntaxVisitor) visitParamsTokens(prm *parser.ParamsContext, rule *Rule, nextRuleStartTok int) (parseError error) {
	const (
		HasNone = iota
		HasContent
		HasModif
		ModifContent
		ContentModif
		SavingPCRE
	)
	if prm == nil || prm.GetStart() == nil {
		return nil
	}
	startTok := prm.GetStart()
	tokStart := startTok.GetTokenIndex() + 1
	if tokStart < 0 {
		tokStart = 0
	}
	tokLimit := nextRuleStartTok
	if tokLimit < 0 || tokLimit > len(v.Tokens) {
		tokLimit = len(v.Tokens)
	}
	if stopTok := prm.GetStop(); stopTok != nil {
		if si := stopTok.GetTokenIndex(); si >= startTok.GetTokenIndex() && si <= len(v.Tokens) {
			if stopTok.GetTokenType() == parser.SuricataRuleParserParamEnd {
				if si < tokLimit {
					tokLimit = si
				}
			} else if si+1 < tokLimit {
				tokLimit = si + 1
			}
		}
	}

	paramCount := 0
	for k := tokStart; k < tokLimit; k++ {
		tok := v.Tokens[k]
		if tok.GetChannel() != antlr.TokenDefaultChannel {
			continue
		}
		tt := tok.GetTokenType()
		if tt == parser.SuricataRuleParserParamEnd || tt == antlr.TokenEOF {
			tokLimit = k
			break
		}
		if tt == parser.SuricataRuleParserParamCommonString {
			paramCount++
		}
	}

	allocContentRule := v.allocContentRule

	STATUS := HasNone
	var contents []*ContentRule
	var multipleBufferMatching MultipleBufferMatching
	contentRule := allocContentRule()

	if rule.SettingMap == nil && paramCount > 0 {
		mapCap := paramCount
		if mapCap > 8 {
			mapCap = 8
		}
		rule.SettingMap = make(map[string]string, mapCap)
	}
	tokens := v.Tokens
	for idx := tokStart; idx < tokLimit; {
		tok := tokens[idx]
		if tok.GetChannel() != antlr.TokenDefaultChannel {
			idx++
			continue
		}
		tt := tok.GetTokenType()
		if tt == parser.SuricataRuleParserParamEnd || tt == antlr.TokenEOF {
			break
		}
		if tt != parser.SuricataRuleParserParamCommonString {
			idx++
			continue
		}
		kwTok := tok
		idx++

		var hasSetting bool
		var qTok, nqTok antlr.Token
		for idx < tokLimit && tokens[idx].GetChannel() != antlr.TokenDefaultChannel {
			idx++
		}
		if idx < tokLimit && tokens[idx].GetTokenType() == parser.SuricataRuleParserParamColon {
			hasSetting = true
			idx++
			for idx < tokLimit && tokens[idx].GetChannel() != antlr.TokenDefaultChannel {
				idx++
			}
			if idx < tokLimit {
				switch tokens[idx].GetTokenType() {
				case parser.SuricataRuleParserQuotedString:
					qTok = tokens[idx]
					idx++
				case parser.SuricataRuleParserNonQuotedString:
					nqTok = tokens[idx]
					idx++
					for idx < tokLimit && tokens[idx].GetChannel() != antlr.TokenDefaultChannel {
						idx++
					}
					if idx < tokLimit && tokens[idx].GetTokenType() == parser.SuricataRuleParserQuotedString {
						qTok = tokens[idx]
						idx++
					}
				}
			}
		}

		// Suricata resolves rule keyword names case-insensitively. Normalizing
		// here also keeps SettingMap/capability lookups consistent for rules
		// such as "Content:".
		key := normalizeAndInternKeyword(v.tokenSpan(kwTok))
		if key == "" {
			continue
		}

		var vStr string
		largeTypedKey := key == "content" || key == "msg" || key == "metadata" || key == "reference" || key == "pcre"
		if hasSetting {
			vStr = v.settingTokensText(qTok, nqTok)
			if v.ChunkASCII && vStr != "" && !largeTypedKey {
				vStr = internShortSettingValue(vStr)
			}
		}
		if rule.SettingMap == nil {
			rule.SettingMap = make(map[string]string)
		}
		// Preserve option values in SettingMap for keys whose values are queried
		// (bsize/dsize) or short; large option values already live in typed Rule
		// fields (Message, PCRE, Metadata, Content, Reference).
		if key == "bsize" || key == "dsize" || len(vStr) <= 32 {
			if largeTypedKey || !v.ChunkASCII {
				rule.SettingMap[key] = internShortSettingValue(vStr)
			} else {
				rule.SettingMap[key] = vStr
			}
		} else {
			rule.SettingMap[key] = ""
		}
		if key == "pkt_data" {
			if STATUS != HasNone {
				multipleBufferMatching.transfer(contentRule)
				contents = append(contents, contentRule)
				contentRule = allocContentRule()
				STATUS = HasNone
			}
			multipleBufferMatching.reset()
			continue
		}
		switch STATUS {
		case HasNone:
			if modifierMapping(key) != modifier.Default {
				STATUS = HasModif
			} else if key == "content" {
				STATUS = HasContent
			} else if key == "pcre" {
				STATUS = SavingPCRE
			} else {
				STATUS = HasNone
			}
		case HasContent:
			if mdf := modifierMapping(key); mdf != modifier.Default {
				if key == "base64_data" || multipleBufferMatching.sticky || modifier.IsMultiBuffer(mdf) || mdf == modifier.FileData || mdf == modifier.FileMagic || mdf == modifier.DCERPCStubData || vStr != "" {
					// Active sticky buffers and base64_data open a new buffer
					// rather than attaching backwards to the preceding content.
					multipleBufferMatching.transfer(contentRule)
					contents = append(contents, contentRule)
					contentRule = allocContentRule()
					STATUS = HasModif
				} else {
					STATUS = ContentModif
				}
			} else if key == "content" {
				multipleBufferMatching.transfer(contentRule)
				contents = append(contents, contentRule)
				contentRule = allocContentRule()
				STATUS = HasContent
			} else if key == "pcre" {
				multipleBufferMatching.transfer(contentRule)
				contents = append(contents, contentRule)
				contentRule = allocContentRule()
				STATUS = SavingPCRE
			} else {
				STATUS = HasContent
			}
		case SavingPCRE:
			multipleBufferMatching.transfer(contentRule)
			contents = append(contents, contentRule)
			contentRule = allocContentRule()
			if modifierMapping(key) != modifier.Default {
				STATUS = HasModif
			} else if key == "content" {
				STATUS = HasContent
			} else if key == "pcre" {
				STATUS = SavingPCRE
			} else {
				STATUS = HasNone
			}
		case HasModif:
			if modifierMapping(key) != modifier.Default {
				multipleBufferMatching.transfer(contentRule)
				contents = append(contents, contentRule)
				contentRule = allocContentRule()
				STATUS = HasModif
			} else if key == "content" {
				STATUS = ModifContent
			} else if key == "pcre" {
				STATUS = SavingPCRE
			}
		case ModifContent, ContentModif:
			if modifierMapping(key) != modifier.Default {
				multipleBufferMatching.transfer(contentRule)
				contents = append(contents, contentRule)
				contentRule = allocContentRule()
				STATUS = HasModif
			} else if key == "content" {
				multipleBufferMatching.transfer(contentRule)
				contents = append(contents, contentRule)
				contentRule = allocContentRule()
				STATUS = HasContent
			} else if key == "pcre" {
				multipleBufferMatching.transfer(contentRule)
				contents = append(contents, contentRule)
				contentRule = allocContentRule()
				STATUS = SavingPCRE
			}
		}

		switch key {
		// meta keywords
		case "sid":
			rule.Sid, _ = strconv.Atoi(vStr)
		case "rev":
			rule.Rev, _ = strconv.Atoi(vStr)
		case "gid":
			rule.Gid, _ = strconv.Atoi(vStr)
		case "classtype":
			rule.ClassType = internRuleClassType(vStr)
		case "reference":
			if rule.Reference == nil {
				rule.Reference = make(map[string]string, 1)
			}
			if hasSetting {
				rule.Reference[strings.Clone(vStr)] = ""
			}
		case "msg":
			if msg, ok := asciiUnquoteFast(vStr); ok {
				rule.Message = strings.Clone(msg)
			} else {
				msg, _ := strconv.Unquote(vStr)
				rule.Message = strings.Clone(msg)
			}
		case "priority":
			rule.Priority, _ = strconv.Atoi(vStr)
		case "metadata":
			if hasSetting {
				if rule.Metadata == nil {
					rule.Metadata = make([]string, 0, 1)
				}
				rule.Metadata = append(rule.Metadata, strings.Clone(vStr))
			}
		case "target":
			// target only selects which endpoint an alert points at; it does
			// not change matching. Keep the normalized Suricata spelling.
			rule.Target = lowerASCIICloned(vStr)
		case "tag":
			if rule.ContentRuleConfig.Tag != nil {
				v.Errorf("parse tag %q: duplicate tag option", vStr)
				parseError = fmt.Errorf("parse tag %q: duplicate tag option", vStr)
				return
			}
			tag, err := parseTagRule(vStr)
			if err != nil {
				v.Errorf("parse tag %q: %v", vStr, err)
				parseError = fmt.Errorf("parse tag %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.Tag = tag
		case "content":
			neg, content := parseSoloSetting(hasSetting, nqTok != nil, vStr)
			contentRule.Content = unquoteAndParseHexBytes(content)
			contentRule.Negative = neg
		case "tls.version", "tls_version":
			if rule.ContentRuleConfig.TLSConfig == nil {
				rule.ContentRuleConfig.TLSConfig = &TLSRule{}
			}
			rule.ContentRuleConfig.TLSConfig.Version = strings.ToLower(strings.TrimSpace(vStr))
		case "tls.cert_chain_len", "tls_cert_chain_len":
			trimmed := strings.TrimSpace(vStr)
			if trimmed == "" {
				v.Errorf("parse %s: missing numeric range", key)
				parseError = fmt.Errorf("parse %s: missing numeric range", key)
				return
			}
			nr, err := numrange.ParseNumRange(trimmed)
			if err != nil {
				v.Errorf("parse %s %q: %v", key, vStr, err)
				parseError = fmt.Errorf("parse %s %q: %w", key, vStr, err)
				return
			}
			if rule.ContentRuleConfig.TLSConfig == nil {
				rule.ContentRuleConfig.TLSConfig = &TLSRule{}
			}
			rule.ContentRuleConfig.TLSConfig.CertChainLen = nr
		case "tls_cert_expired", "tls.cert_expired":
			if strings.TrimSpace(vStr) != "" {
				v.Errorf("parse %s %q: unexpected argument", key, vStr)
				parseError = fmt.Errorf("parse %s %q: unexpected argument", key, vStr)
				return
			}
			if rule.ContentRuleConfig.TLSConfig == nil {
				rule.ContentRuleConfig.TLSConfig = &TLSRule{}
			}
			expired := true
			rule.ContentRuleConfig.TLSConfig.CertExpired = &expired
		case "tls_cert_valid", "tls.cert_valid":
			if strings.TrimSpace(vStr) != "" {
				v.Errorf("parse %s %q: unexpected argument", key, vStr)
				parseError = fmt.Errorf("parse %s %q: unexpected argument", key, vStr)
				return
			}
			if rule.ContentRuleConfig.TLSConfig == nil {
				rule.ContentRuleConfig.TLSConfig = &TLSRule{}
			}
			valid := true
			rule.ContentRuleConfig.TLSConfig.CertValid = &valid
		case "dns.opcode", "dns_opcode":
			neg, content := parseSoloSetting(hasSetting, nqTok != nil, vStr)
			if rule.ContentRuleConfig.DNS == nil {
				rule.ContentRuleConfig.DNS = &DNSRule{}
			}
			opcode, err := strconv.Atoi(content)
			if err != nil {
				v.Errorf("parse dns opcode %q: %v", content, err)
				parseError = fmt.Errorf("parse dns opcode %q: %w", content, err)
				return
			}
			rule.ContentRuleConfig.DNS.OpcodeNegative = neg
			rule.ContentRuleConfig.DNS.OpcodeSet = true
			rule.ContentRuleConfig.DNS.Opcode = opcode
		case "dns.rcode", "dns_rcode":
			if rule.ContentRuleConfig.DNS == nil {
				rule.ContentRuleConfig.DNS = &DNSRule{}
			}
			rcode, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse dns rcode %q: %v", vStr, err)
				parseError = fmt.Errorf("parse dns rcode %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.DNS.RCode = rcode
		case "dns.rrtype", "dns_rrtype":
			if rule.ContentRuleConfig.DNS == nil {
				rule.ContentRuleConfig.DNS = &DNSRule{}
			}
			rrtypeValue := dnsRRTypeNumber(vStr)
			rrtype, err := numrange.ParseNumRange(rrtypeValue)
			if err != nil {
				v.Errorf("parse dns rrtype %q: %v", vStr, err)
				parseError = fmt.Errorf("parse dns rrtype %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.DNS.RRType = rrtype
		case "flow":
			flow, err := parseFlowRuleFromRaw(vStr)
			if err != nil {
				v.Errorf("parse flow %q: %v", vStr, err)
				parseError = fmt.Errorf("parse flow %q: %w", vStr, err)
				return
			}
			if rule.ContentRuleConfig.Flow != nil {
				v.Errorf("parse flow %q: duplicate flow option", vStr)
				parseError = fmt.Errorf("parse flow %q: duplicate flow option", vStr)
				return
			}
			rule.ContentRuleConfig.Flow = flow
			rule.StateOptions = append(rule.StateOptions, StateOption{Keyword: key, Raw: internShortSettingValue(vStr), Flow: flow})
		case "ttl":
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			ttl, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse ttl %q: %v", vStr, err)
				parseError = fmt.Errorf("parse ttl %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.IPConfig.TTL = ttl
		case "sameip":
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			rule.ContentRuleConfig.IPConfig.Sameip = true
		case "ipopts":
			/*
				rr	Record Route
				eol	End of List
				nop	No Op
				ts	Time Stamp
				sec	IP Security
				esec	IP Extended Security
				lsrr	Loose Source Routing
				ssrr	Strict Source Routing
				satid	Stream Identifier
				any	any IP options are set
			*/
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			rule.ContentRuleConfig.IPConfig.IPOpts = vStr
		case "ip_proto":
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			rule.ContentRuleConfig.IPConfig.IPProto = vStr //number or name
		case "id":
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			id, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse id %q: %v", vStr, err)
				parseError = fmt.Errorf("parse id %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.IPConfig.Id = id
		case "geoip":
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			rule.ContentRuleConfig.IPConfig.Geoip = vStr
		case "fragbits":
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			rule.ContentRuleConfig.IPConfig.FragBits = vStr
		case "fragoffset":
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			fragOffset, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse fragoffset %q: %v", vStr, err)
				parseError = fmt.Errorf("parse fragoffset %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.IPConfig.FragOffset = fragOffset
		case "tos":
			if rule.ContentRuleConfig.IPConfig == nil {
				rule.ContentRuleConfig.IPConfig = &IPLayerRule{}
			}
			tos, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse tos %q: %v", vStr, err)
				parseError = fmt.Errorf("parse tos %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.IPConfig.Tos = tos
		case "flags", "tcp.flags":
			/*
				S: 匹配TCP SYN标志位
				F: 匹配TCP FIN标志位
				R: 匹配TCP RST标志位
				P: 匹配TCP PUSH标志位
				U: 匹配TCP URG标志位
				E: 匹配TCP ECE标志位
				C: 匹配TCP CWR标志位
			*/
			if rule.ContentRuleConfig.TcpConfig == nil {
				rule.ContentRuleConfig.TcpConfig = &TCPLayerRule{}
			}
			rule.ContentRuleConfig.TcpConfig.Flags = vStr
		case "seq":
			if rule.ContentRuleConfig.TcpConfig == nil {
				rule.ContentRuleConfig.TcpConfig = &TCPLayerRule{}
			}
			seq, err := strconv.Atoi(vStr)
			if err != nil {
				v.Errorf("parse seq %q: %v", vStr, err)
				parseError = fmt.Errorf("parse seq %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.TcpConfig.Seq = &seq
		case "ack":
			if rule.ContentRuleConfig.TcpConfig == nil {
				rule.ContentRuleConfig.TcpConfig = &TCPLayerRule{}
			}
			ack, err := strconv.Atoi(vStr)
			if err != nil {
				v.Errorf("parse ack %q: %v", vStr, err)
				parseError = fmt.Errorf("parse ack %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.TcpConfig.Ack = &ack
		case "window":
			if rule.ContentRuleConfig.TcpConfig == nil {
				rule.ContentRuleConfig.TcpConfig = &TCPLayerRule{}
			}
			neg, content := parseSoloSetting(hasSetting, nqTok != nil, vStr)
			window, err := strconv.Atoi(content)
			if err != nil {
				v.Errorf("parse window %q: %v", content, err)
				parseError = fmt.Errorf("parse window %q: %w", content, err)
				return
			}
			rule.ContentRuleConfig.TcpConfig.NegativeWindow, rule.ContentRuleConfig.TcpConfig.Window = neg, &window
		case "threshold", "detection_filter":
			config, err := parseThresholding(key, vStr, parseCommaParts(vStr))
			if err != nil {
				v.Errorf("parse %s %q: %v", key, vStr, err)
				parseError = fmt.Errorf("parse %s %q: %w", key, vStr, err)
				return
			}
			rule.ContentRuleConfig.Thresholding = config
			rule.StateOptions = append(rule.StateOptions, StateOption{Keyword: key, Raw: vStr, Threshold: config})
		case "stream_size", "flow.age", "flow.pkts", "flow.bytes":
			metric, err := parseStateMetric(key, vStr, parseCommaParts(vStr))
			if err != nil {
				v.Errorf("parse %s %q: %v", key, vStr, err)
				parseError = fmt.Errorf("parse %s %q: %w", key, vStr, err)
				return
			}
			switch key {
			case "stream_size":
				rule.ContentRuleConfig.StreamSize = metric
			case "flow.age":
				rule.ContentRuleConfig.FlowAge = metric
			case "flow.pkts":
				rule.ContentRuleConfig.FlowPkts = metric
			case "flow.bytes":
				rule.ContentRuleConfig.FlowBytes = metric
			}
			rule.StateOptions = append(rule.StateOptions, StateOption{Keyword: key, Raw: vStr, Metric: metric})
		case "icode":
			/*
				icode:min<>max;
				icode:[<|>]<number>;
			*/
			if rule.ContentRuleConfig.IcmpConfig == nil {
				rule.ContentRuleConfig.IcmpConfig = &ICMPLayerRule{}
			}
			numRange, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse icmp icode %q: %v", vStr, err)
				parseError = fmt.Errorf("parse icmp icode %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.IcmpConfig.ICode = numRange
		case "itype":
			/*
				itype:min<>max;
				itype:[<|>]<number>;
			*/
			if rule.ContentRuleConfig.IcmpConfig == nil {
				rule.ContentRuleConfig.IcmpConfig = &ICMPLayerRule{}
			}
			numRange, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse icmp itype %q: %v", vStr, err)
				parseError = fmt.Errorf("parse icmp itype %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.IcmpConfig.IType = numRange
		case "icmp_id":
			if rule.ContentRuleConfig.IcmpConfig == nil {
				rule.ContentRuleConfig.IcmpConfig = &ICMPLayerRule{}
			}
			num, err := strconv.Atoi(vStr)
			if err != nil {
				v.Errorf("parse icmp_id %q: %v", vStr, err)
				parseError = fmt.Errorf("parse icmp_id %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.IcmpConfig.ICMPId = &num
		case "icmp_seq":
			if rule.ContentRuleConfig.IcmpConfig == nil {
				rule.ContentRuleConfig.IcmpConfig = &ICMPLayerRule{}
			}
			num, err := strconv.Atoi(vStr)
			if err != nil {
				v.Errorf("parse icmp_seq %q: %v", vStr, err)
				parseError = fmt.Errorf("parse icmp_seq %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.IcmpConfig.ICMPSeq = &num
		case "urilen":
			if rule.ContentRuleConfig.HTTPConfig == nil {
				rule.ContentRuleConfig.HTTPConfig = &HTTPConfig{}
			}
			numRange, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse urilen %q: %v", vStr, err)
				parseError = fmt.Errorf("parse urilen %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.HTTPConfig.Urilen = numRange
		case "nocase":
			contentRule.Nocase = true
		case "depth":
			value, variable, err := parseOptionalIntOrVar(vStr)
			if err != nil {
				v.Errorf("parse depth %q: %v", vStr, err)
				parseError = fmt.Errorf("parse depth %q: %w", vStr, err)
				return
			}
			contentRule.Depth, contentRule.DepthVar = value, variable
		case "offset":
			value, variable, err := parseOptionalIntOrVar(vStr)
			if err != nil {
				v.Errorf("parse offset %q: %v", vStr, err)
				parseError = fmt.Errorf("parse offset %q: %w", vStr, err)
				return
			}
			contentRule.Offset, contentRule.OffsetVar = value, variable
		case "startswith":
			contentRule.StartsWith = true
		case "endswith":
			contentRule.EndsWith = true
		case "dotprefix", "to_lowercase", "to_uppercase", "header_lowercase",
			"url_decode", "strip_whitespace", "strip_pseudo_headers",
			"to_sha1", "to_sha256", "to_md5":
			multipleBufferMatching.addTransform(key)
		case "distance":
			value, variable, err := parseOptionalIntOrVar(vStr)
			if err != nil {
				v.Errorf("parse distance %q: %v", vStr, err)
				parseError = fmt.Errorf("parse distance %q: %w", vStr, err)
				return
			}
			contentRule.Distance, contentRule.DistanceVar = value, variable
		case "within":
			value, variable, err := parseOptionalIntOrVar(vStr)
			if err != nil {
				v.Errorf("parse within %q: %v", vStr, err)
				parseError = fmt.Errorf("parse within %q: %w", vStr, err)
				return
			}
			contentRule.Within, contentRule.WithinVar = value, variable
		case "rawbytes":
			contentRule.RawBytes = true
		case "isdataat":
			contentRule.IsDataAt = vStr
			if STATUS == HasNone {
				STATUS = HasContent
			}
		case "bsize":
			contentRule.BSize = vStr
		case "dsize":
			contentRule.DSize = vStr
		case "byte_test":
			contentRule.ByteTest = vStr
			contentRule.ByteTests = append(contentRule.ByteTests, vStr)
			contentRule.ByteOps = append(contentRule.ByteOps, ByteOp{Kind: "test", Raw: vStr})
			if STATUS == HasNone {
				STATUS = HasContent
			}
		case "byte_math":
			contentRule.ByteMath = vStr
			contentRule.ByteOps = append(contentRule.ByteOps, ByteOp{Kind: "math", Raw: vStr})
			if STATUS == HasNone {
				STATUS = HasContent
			}
		case "byte_extract":
			contentRule.ByteExtract = vStr
			contentRule.ByteOps = append(contentRule.ByteOps, ByteOp{Kind: "extract", Raw: vStr})
			if STATUS == HasNone {
				STATUS = HasContent
			}
		case "byte_jump":
			contentRule.ByteJump = vStr
			contentRule.ByteJumps = append(contentRule.ByteJumps, vStr)
			contentRule.ByteOps = append(contentRule.ByteOps, ByteOp{Kind: "jump", Raw: vStr})
			if STATUS == HasNone {
				STATUS = HasContent
			}
		case "rpc":
			contentRule.RPC = vStr
		case "replace":
			contentRule.Replace = unquoteAndParseHexBytes(vStr)
		case "pcre":
			negative, pcreValue := parseSoloSetting(hasSetting, nqTok != nil, vStr)
			contentRule.Negative = negative
			contentRule.PCRE = strings.Clone(unquotePCREString(pcreValue))
			parsed, err := pcre.ParsePCREStr(contentRule.PCRE)
			if err != nil {
				v.Errorf("parsePCREStr err:%v", err)
				parseError = fmt.Errorf("parsePCREStr err:%v", err)
				return
			}
			contentRule.PCREParsed = parsed
			if parsed.Modifier() != modifier.Default {
				contentRule.Modifier = parsed.Modifier()
			}
		case "tcp.mss":
			if rule.ContentRuleConfig.TcpConfig == nil {
				rule.ContentRuleConfig.TcpConfig = &TCPLayerRule{}
			}
			numRange, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse tcp.mss %q: %v", vStr, err)
				parseError = fmt.Errorf("parse tcp.mss %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.TcpConfig.TCPMss = numRange
		case "fast_pattern":
			contentRule.FastPattern = true
		case "flowbits":
			flowBits, err := parseFlowBitsFromRaw(vStr)
			if err != nil {
				v.Errorf("parse flowbits %q: %v", vStr, err)
				parseError = fmt.Errorf("parse flowbits %q: %w", vStr, err)
				return
			}
			contentRule.FlowBits = strings.Clone(vStr)
			if flowBits.Operation == FlowBitsNoAlert {
				contentRule.NoAlert = true
			}
			rule.StateOptions = append(rule.StateOptions, StateOption{Keyword: key, Raw: strings.Clone(vStr), FlowBits: flowBits})
		case "noalert":
			contentRule.NoAlert = true
			rule.StateOptions = append(rule.StateOptions, StateOption{Keyword: key, NoAlert: true})
		case "base64_decode":
			contentRule.Base64Decode = vStr
		case "base64_data":
			contentRule.Base64Data = true
			contentRule.Modifier = modifier.Base64Data
			multipleBufferMatching.start(modifier.Base64Data, true)
		case "flowint":
			flowInt, err := parseStateValueOption(key, vStr, parseCommaParts(vStr))
			if err != nil {
				v.Errorf("parse flowint %q: %v", vStr, err)
				parseError = fmt.Errorf("parse flowint %q: %w", vStr, err)
				return
			}
			contentRule.FlowInt = vStr
			rule.StateOptions = append(rule.StateOptions, StateOption{Keyword: key, Raw: vStr, FlowInt: flowInt})
		case "xbits":
			xBits, err := parseStateValueOption(key, vStr, parseCommaParts(vStr))
			if err != nil {
				v.Errorf("parse xbits %q: %v", vStr, err)
				parseError = fmt.Errorf("parse xbits %q: %w", vStr, err)
				return
			}
			contentRule.XBits = vStr
			rule.StateOptions = append(rule.StateOptions, StateOption{Keyword: key, Raw: vStr, XBits: xBits})
		case "app-layer-protocol":
			negative, value := parseSoloSetting(hasSetting, nqTok != nil, vStr)
			if value == "" {
				value = vStr
			}
			protoName := strings.ToLower(strings.TrimSpace(value))
			rule.ContentRuleConfig.AppLayerProtocol = protoName
			rule.ContentRuleConfig.AppLayerProtocolNegated = negative
			rule.ContentRuleConfig.AppLayerProtocols = append(rule.ContentRuleConfig.AppLayerProtocols, AppLayerProtocolCheck{
				Protocol: protoName,
				Negated:  negative,
			})
		case "app-layer-event":
			negative, value := parseSoloSetting(hasSetting, nqTok != nil, vStr)
			if value == "" {
				value = vStr
			}
			rule.ContentRuleConfig.AppLayerEvents = append(rule.ContentRuleConfig.AppLayerEvents, AppLayerEvent{
				Name:    strings.ToLower(strings.TrimSpace(value)),
				Negated: negative,
			})
		case "ftpbounce":
			rule.ContentRuleConfig.FTPBounce = true
		case "asn1":
			config, err := parseASN1Rule(vStr)
			if err != nil {
				v.Errorf("parse asn1 %q: %v", vStr, err)
				parseError = fmt.Errorf("parse asn1 %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.ASN1 = config
		case "filemagic":
			if vStr == "" {
				if STATUS != HasNone {
					multipleBufferMatching.transfer(contentRule)
					contents = append(contents, contentRule)
					contentRule = allocContentRule()
				}
				contentRule.Modifier = modifier.FileMagic
				multipleBufferMatching.start(modifier.FileMagic, true)
				STATUS = HasModif
			} else {
				pattern := vStr
				if unquoted, err := strconv.Unquote(vStr); err == nil {
					pattern = unquoted
				}
				if STATUS != HasNone {
					multipleBufferMatching.transfer(contentRule)
					contents = append(contents, contentRule)
					contentRule = allocContentRule()
					STATUS = HasNone
				}
				contents = append(contents, &ContentRule{
					Content:  []byte(pattern),
					Modifier: modifier.FileMagic,
				})
			}
		case "filesize":
			parts := parseCommaParts(vStr)
			dir := SubDirAny
			rangeSpec := vStr
			if len(parts) > 1 {
				var rem []string
				for _, part := range parts {
					if d, err := parseSubDirection(part); err == nil && d != SubDirAny {
						dir = d
						continue
					}
					if part != "" {
						rem = append(rem, part)
					}
				}
				rangeSpec = strings.Join(rem, ",")
			}
			nr, err := numrange.ParseNumRange(rangeSpec)
			if err != nil {
				v.Errorf("parse filesize %q: %v", vStr, err)
				parseError = fmt.Errorf("parse filesize %q: %w", vStr, err)
				return
			}
			rule.ContentRuleConfig.FileSize = nr
			rule.ContentRuleConfig.FileSizeDir = dir
		case "http2.frametype", "http2_frametype":
			ft, neg, err := parseHTTP2FrameType(vStr)
			if err != nil {
				v.Errorf("parse http2.frametype %q: %v", vStr, err)
				parseError = fmt.Errorf("parse http2.frametype %q: %w", vStr, err)
				return
			}
			if rule.ContentRuleConfig.HTTP2Config == nil {
				rule.ContentRuleConfig.HTTP2Config = &HTTP2Rule{}
			}
			rule.ContentRuleConfig.HTTP2Config.FrameType = ft
			rule.ContentRuleConfig.HTTP2Config.FrameTypeSet = true
			rule.ContentRuleConfig.HTTP2Config.FrameTypeNegated = neg
		case "http2.window", "http2_window":
			nr, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse http2.window %q: %v", vStr, err)
				parseError = fmt.Errorf("parse http2.window %q: %w", vStr, err)
				return
			}
			if rule.ContentRuleConfig.HTTP2Config == nil {
				rule.ContentRuleConfig.HTTP2Config = &HTTP2Rule{}
			}
			rule.ContentRuleConfig.HTTP2Config.Window = nr
		case "snmp.version", "snmp_version":
			nr, err := numrange.ParseNumRange(vStr)
			if err != nil {
				v.Errorf("parse snmp.version %q: %v", vStr, err)
				parseError = fmt.Errorf("parse snmp.version %q: %w", vStr, err)
				return
			}
			if rule.ContentRuleConfig.SNMPConfig == nil {
				rule.ContentRuleConfig.SNMPConfig = &SNMPRule{}
			}
			rule.ContentRuleConfig.SNMPConfig.Version = nr
		case "dcerpc.iface", "dcerpc_iface":
			uuid, ver, anyFrag, err := parseDCERPCIface(vStr)
			if err != nil {
				v.Errorf("parse dcerpc.iface %q: %v", vStr, err)
				parseError = fmt.Errorf("parse dcerpc.iface %q: %w", vStr, err)
				return
			}
			if rule.ContentRuleConfig.DCERPCConfig == nil {
				rule.ContentRuleConfig.DCERPCConfig = &DCERPCRule{}
			}
			rule.ContentRuleConfig.DCERPCConfig.IfaceUUID = uuid
			rule.ContentRuleConfig.DCERPCConfig.IfaceVersion = ver
			rule.ContentRuleConfig.DCERPCConfig.IfaceAnyFrag = anyFrag
		case "dcerpc.opnum", "dcerpc_opnum":
			ranges, neg, err := parseDCERPCOpnum(vStr)
			if err != nil {
				v.Errorf("parse dcerpc.opnum %q: %v", vStr, err)
				parseError = fmt.Errorf("parse dcerpc.opnum %q: %w", vStr, err)
				return
			}
			if rule.ContentRuleConfig.DCERPCConfig == nil {
				rule.ContentRuleConfig.DCERPCConfig = &DCERPCRule{}
			}
			rule.ContentRuleConfig.DCERPCConfig.Opnum = ranges
			rule.ContentRuleConfig.DCERPCConfig.OpnumNegated = neg
		default:
			if mdf := modifierMapping(key); mdf != modifier.Default {
				subDir, err := parseSubDirection(vStr)
				if err != nil {
					v.Errorf("parse %s %q: %v", key, vStr, err)
					parseError = fmt.Errorf("parse %s %q: %w", key, vStr, err)
					return
				}
				contentRule.Modifier = mdf
				multipleBufferMatching.start(mdf, STATUS == HasModif || subDir != SubDirAny)
				multipleBufferMatching.subDir = subDir
				contentRule.SubDirection = subDir
				break
			}
			// fallback
			contentRule.ExtraFlags = append(contentRule.ExtraFlags, fmt.Sprintf("%v:%v", key, vStr))
			if key != "metad" {
				log.Debugf("unknown content rule params: %s\n%v\n\n", key, rule.Raw)
			} else {
				log.Warnf("BAD RULE:\n\n%v\n\n", rule.Raw)
			}
		}
	}

	if STATUS != HasNone {
		multipleBufferMatching.transfer(contentRule)
		contents = append(contents, contentRule)
	} else {
		v.reclaimContentRule(contentRule)
	}

	rule.ContentRuleConfig.ContentRules = append(rule.ContentRuleConfig.ContentRules, contents...)
	return
}

func parseHTTP2FrameType(raw string) (uint8, bool, error) {
	s := strings.TrimSpace(raw)
	neg := false
	if strings.HasPrefix(s, "!") {
		neg = true
		s = strings.TrimSpace(s[1:])
	}
	if s == "" {
		return 0, false, fmt.Errorf("empty http2.frametype")
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n < 0 || n > 255 {
			return 0, false, fmt.Errorf("http2.frametype %d out of range", n)
		}
		return uint8(n), neg, nil
	}
	switch strings.ToUpper(s) {
	case "DATA":
		return 0, neg, nil
	case "HEADERS":
		return 1, neg, nil
	case "PRIORITY":
		return 2, neg, nil
	case "RST_STREAM", "RSTSTREAM":
		return 3, neg, nil
	case "SETTINGS":
		return 4, neg, nil
	case "PUSH_PROMISE", "PUSHPROMISE":
		return 5, neg, nil
	case "PING":
		return 6, neg, nil
	case "GOAWAY":
		return 7, neg, nil
	case "WINDOW_UPDATE", "WINDOWUPDATE":
		return 8, neg, nil
	case "CONTINUATION":
		return 9, neg, nil
	default:
		return 0, false, fmt.Errorf("unknown http2.frametype %q", raw)
	}
}

func normalizeDCERPCUUID(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.Trim(s, "{}")
	hexOnly := strings.ReplaceAll(s, "-", "")
	if len(hexOnly) != 32 {
		return "", fmt.Errorf("invalid dcerpc.iface uuid %q", raw)
	}
	for i := 0; i < len(hexOnly); i++ {
		c := hexOnly[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", fmt.Errorf("invalid dcerpc.iface uuid %q", raw)
		}
	}
	return hexOnly[0:8] + "-" + hexOnly[8:12] + "-" + hexOnly[12:16] + "-" + hexOnly[16:20] + "-" + hexOnly[20:32], nil
}

func parseDCERPCIface(raw string) (string, *numrange.NumRange, bool, error) {
	parts := parseCommaParts(raw)
	if len(parts) == 0 {
		return "", nil, false, fmt.Errorf("empty dcerpc.iface")
	}
	uuid, err := normalizeDCERPCUUID(parts[0])
	if err != nil {
		return "", nil, false, err
	}
	var ver *numrange.NumRange
	var anyFrag bool
	for _, p := range parts[1:] {
		tok := strings.ToLower(strings.TrimSpace(p))
		if tok == "" {
			continue
		}
		if tok == "any_frag" {
			anyFrag = true
			continue
		}
		nr, err := numrange.ParseNumRange(tok)
		if err != nil {
			return "", nil, false, fmt.Errorf("invalid dcerpc.iface option %q: %w", p, err)
		}
		ver = nr
	}
	return uuid, ver, anyFrag, nil
}

func parseDCERPCOpnum(raw string) ([]*numrange.NumRange, bool, error) {
	s := strings.TrimSpace(raw)
	neg := false
	if strings.HasPrefix(s, "!") {
		neg = true
		s = strings.TrimSpace(s[1:])
	}
	parts := parseCommaParts(s)
	if len(parts) == 0 {
		return nil, false, fmt.Errorf("empty dcerpc.opnum")
	}
	ranges := make([]*numrange.NumRange, 0, len(parts))
	for _, p := range parts {
		tok := strings.TrimSpace(p)
		if tok == "" {
			continue
		}
		nr, err := numrange.ParseNumRange(tok)
		if err != nil {
			return nil, false, fmt.Errorf("invalid dcerpc.opnum %q: %w", p, err)
		}
		ranges = append(ranges, nr)
	}
	if len(ranges) == 0 {
		return nil, false, fmt.Errorf("empty dcerpc.opnum")
	}
	return ranges, neg, nil
}
