package pcaputil

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
)

type socks4Phase uint8

const (
	socks4Request socks4Phase = iota
	socks4Reply
	socks4Complete
)

type binSOCKS4 struct {
	client          int
	phase           socks4Phase
	command         byte
	socks4a         bool
	dstIP           string
	dstHost         string
	dstPort         uint16
	userID          string
	connectAccepted bool
}

func isSOCKS4aIP(b []byte) bool {
	return len(b) == 4 && b[0] == 0 && b[1] == 0 && b[2] == 0 && b[3] != 0
}

func validSOCKS4UserID(b []byte) bool {
	if len(b) > 256 {
		return false
	}
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

func validSOCKS4Domain(b []byte) bool {
	if len(b) == 0 || len(b) > 255 {
		return false
	}
	for _, c := range b {
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '.' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func socks4CommandName(cmd byte) string {
	switch cmd {
	case 1:
		return "CONNECT"
	case 2:
		return "BIND"
	default:
		return fmt.Sprintf("Command(%d)", cmd)
	}
}

func socks4ReplyName(code byte) string {
	switch code {
	case 90:
		return "Request granted"
	case 91:
		return "Request rejected or failed"
	case 92:
		return "Request failed because client is not running identd"
	case 93:
		return "Request failed because client identd could not confirm user ID"
	default:
		return fmt.Sprintf("Reply(%d)", code)
	}
}

// socks4RequestLength validates a SOCKS4 or SOCKS4a client request and returns
// its exact byte length, or 0 when more bytes are needed.
func socks4RequestLength(w []byte, maxBytes int) (int, bool, error) {
	if len(w) < 9 {
		if len(w) >= 1 && w[0] != 4 {
			return 0, false, protocolError(ErrMalformedMessage, "socks4: invalid version %d", w[0])
		}
		if len(w) >= 2 && w[1] != 1 && w[1] != 2 {
			return 0, false, protocolError(ErrMalformedMessage, "socks4: invalid command %d", w[1])
		}
		return 0, false, nil
	}
	if w[0] != 4 || (w[1] != 1 && w[1] != 2) {
		return 0, false, protocolError(ErrMalformedMessage, "socks4: invalid request header")
	}
	port := binary.BigEndian.Uint16(w[2:4])
	if w[1] == 1 && port == 0 {
		return 0, false, protocolError(ErrMalformedMessage, "socks4: CONNECT destination port must be nonzero")
	}
	uidEnd := bytes.IndexByte(w[8:], 0)
	if uidEnd < 0 {
		if len(w)-8 > 256 {
			return 0, false, protocolError(ErrMalformedMessage, "socks4: USERID exceeds 256 bytes without terminator")
		}
		return 0, false, nil
	}
	if !validSOCKS4UserID(w[8 : 8+uidEnd]) {
		return 0, false, protocolError(ErrMalformedMessage, "socks4: non-printable USERID")
	}
	end := 8 + uidEnd + 1
	s4a := isSOCKS4aIP(w[4:8])
	if s4a {
		if end >= len(w) {
			return 0, true, nil
		}
		domEnd := bytes.IndexByte(w[end:], 0)
		if domEnd < 0 {
			if len(w)-end > 255 {
				return 0, true, protocolError(ErrMalformedMessage, "socks4a: domain exceeds 255 bytes without terminator")
			}
			return 0, true, nil
		}
		if !validSOCKS4Domain(w[end : end+domEnd]) {
			return 0, true, protocolError(ErrMalformedMessage, "socks4a: invalid domain name")
		}
		end += domEnd + 1
	}
	if end > maxBytes {
		return 0, s4a, protocolError(ErrResourceExceeded, "socks4: request exceeds message limit")
	}
	return end, s4a, nil
}

// probeSOCKS4 admits a complete SOCKS4/4a request only with strong wire evidence
// (port hint 1080/1081/9050/9150 or a complete SOCKS4a domain request where the
// entire first delivery equals the exact request boundary).
func probeSOCKS4(w []byte, limit int, portHint bool) ProbeResult {
	if limit <= 0 {
		limit = 65535
	}
	if len(w) == 0 || w[0] != 4 {
		return ProbeResult{Verdict: ProbeReject}
	}
	if len(w) >= 2 && w[1] != 1 && w[1] != 2 {
		return ProbeResult{Verdict: ProbeReject}
	}
	n, s4a, err := socks4RequestLength(w, limit)
	if err != nil {
		return ProbeResult{Verdict: ProbeReject}
	}
	if n == 0 {
		if portHint {
			return probeNeed("socks4", "4", len(w), max(9, len(w)+1))
		}
		return ProbeResult{Verdict: ProbeReject}
	}
	// Require exact first-delivery alignment (client waits for server reply
	// before sending tunneled bytes) plus either a service port hint or SOCKS4a.
	if n != len(w) {
		return ProbeResult{Verdict: ProbeReject}
	}
	if !portHint && !s4a {
		return ProbeResult{Verdict: ProbeReject}
	}
	ver := "4"
	if s4a {
		ver = "4a"
	}
	return probeAccept("socks4", ver, 96)
}

func (f *binFlow) frameSOCKS4(dir int, w []byte) (int, *binSpec, error) {
	s := f.socks4
	if s == nil {
		return 0, nil, sessionContext("SOCKS4 session was not observed")
	}
	client := dir == s.client
	switch s.phase {
	case socks4Request:
		if !client {
			return 0, nil, nil
		}
		n, _, err := socks4RequestLength(w, f.a.config.MaxMessageBytes)
		if err != nil || n == 0 {
			return 0, nil, err
		}
		return n, &binSpec{}, nil
	case socks4Reply:
		if client {
			return 0, nil, nil
		}
		if len(w) < 8 {
			return 0, nil, nil
		}
		return 8, &binSpec{}, nil
	default:
		return 0, nil, nil
	}
}

func (s *binSOCKS4) consume(dir int, w []byte) (map[string]any, string, error) {
	if s == nil {
		return nil, "", sessionContext("SOCKS4 session state was not initialized")
	}
	client := dir == s.client
	switch s.phase {
	case socks4Request:
		if !client {
			return nil, "", sessionContext("SOCKS4 request direction mismatch")
		}
		n, s4a, err := socks4RequestLength(w, len(w))
		if err != nil || n != len(w) {
			if err != nil {
				return nil, "", err
			}
			return nil, "", protocolError(ErrMalformedMessage, "socks4: request boundary mismatch")
		}
		cmd := w[1]
		port := binary.BigEndian.Uint16(w[2:4])
		ip := net.IP(w[4:8]).String()
		uidEnd := bytes.IndexByte(w[8:], 0)
		if uidEnd < 0 {
			return nil, "", protocolError(ErrMalformedMessage, "socks4: missing USERID terminator")
		}
		userID := string(w[8 : 8+uidEnd])
		domain := ""
		if s4a {
			domStart := 8 + uidEnd + 1
			if domStart >= len(w) {
				return nil, "", protocolError(ErrMalformedMessage, "socks4a: missing domain")
			}
			domEnd := bytes.IndexByte(w[domStart:], 0)
			if domEnd < 0 {
				return nil, "", protocolError(ErrMalformedMessage, "socks4a: missing domain terminator")
			}
			domain = string(w[domStart : domStart+domEnd])
		}
		s.command = cmd
		s.socks4a = s4a
		s.dstPort = port
		s.dstIP = ip
		s.dstHost = domain
		s.userID = userID
		s.phase = socks4Reply

		ver := uint8(4)
		fields := map[string]any{
			"Version":             ver,
			"SOCKS4a":             s4a,
			"Command":             cmd,
			"Command Name":        socks4CommandName(cmd),
			"Destination Port":    port,
			"Destination Address": ip,
			"User ID":             userID,
			"Packet Name":         "SOCKS4 Request",
		}
		target := fmt.Sprintf("%s:%d", ip, port)
		if s4a {
			fields["Destination Host"] = domain
			fields["Packet Name"] = "SOCKS4a Request"
			target = fmt.Sprintf("%s:%d", domain, port)
		}
		summary := fmt.Sprintf("%s %s %s", fields["Packet Name"], socks4CommandName(cmd), target)
		if userID != "" {
			summary += " user=" + userID
		}
		return fields, summary, nil

	case socks4Reply:
		if client {
			return nil, "", sessionContext("SOCKS4 reply direction mismatch")
		}
		if len(w) != 8 {
			return nil, "", protocolError(ErrMalformedMessage, "socks4: reply must be 8 bytes")
		}
		if w[0] != 0 {
			return nil, "", protocolError(ErrMalformedMessage, "socks4: reply VN must be 0, got %d", w[0])
		}
		code := w[1]
		if code < 90 || code > 93 {
			return nil, "", protocolError(ErrMalformedMessage, "socks4: invalid reply code %d", code)
		}
		port := binary.BigEndian.Uint16(w[2:4])
		ip := net.IP(w[4:8]).String()
		s.phase = socks4Complete
		s.connectAccepted = s.command == 1 && code == 90

		fields := map[string]any{
			"Version":             uint8(4),
			"Reply Version":       w[0],
			"Result":              code,
			"Result Name":         socks4ReplyName(code),
			"Bound Port":          port,
			"Bound Address":       ip,
			"Command":             s.command,
			"Destination Port":    s.dstPort,
			"Destination Address": s.dstIP,
			"Packet Name":         "SOCKS4 Reply",
		}
		if s.dstHost != "" {
			fields["Destination Host"] = s.dstHost
		}
		if s.userID != "" {
			fields["User ID"] = s.userID
		}
		if s.connectAccepted {
			fields["Protocol Transition"] = "socks4->carried"
		}
		summary := fmt.Sprintf("SOCKS4 Reply · %s (%d)", socks4ReplyName(code), code)
		return fields, summary, nil

	default:
		return nil, "", sessionContext("SOCKS4 session already completed")
	}
}
