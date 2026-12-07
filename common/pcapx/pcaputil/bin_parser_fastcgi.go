package pcaputil

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	fcgiVersion1         = 1
	fcgiBeginRequest     = 1
	fcgiAbortRequest     = 2
	fcgiEndRequest       = 3
	fcgiParams           = 4
	fcgiStdin            = 5
	fcgiStdout           = 6
	fcgiStderr           = 7
	fcgiData             = 8
	fcgiGetValues        = 9
	fcgiGetValuesResult  = 10
	fcgiUnknownType      = 11
	fcgiHeaderLen        = 8
	fcgiBodyPreviewLimit = 1024
)

type fcgiRequestState struct {
	role     uint16
	keepConn bool
	method   string
	uri      string
	script   string
}

type binFastCGI struct {
	clientDir  int
	requests   map[uint16]*fcgiRequestState
	maxPending int
}

func fcgiTypeName(t uint8) string {
	switch t {
	case fcgiBeginRequest:
		return "FCGI_BEGIN_REQUEST"
	case fcgiAbortRequest:
		return "FCGI_ABORT_REQUEST"
	case fcgiEndRequest:
		return "FCGI_END_REQUEST"
	case fcgiParams:
		return "FCGI_PARAMS"
	case fcgiStdin:
		return "FCGI_STDIN"
	case fcgiStdout:
		return "FCGI_STDOUT"
	case fcgiStderr:
		return "FCGI_STDERR"
	case fcgiData:
		return "FCGI_DATA"
	case fcgiGetValues:
		return "FCGI_GET_VALUES"
	case fcgiGetValuesResult:
		return "FCGI_GET_VALUES_RESULT"
	case fcgiUnknownType:
		return "FCGI_UNKNOWN_TYPE"
	default:
		return fmt.Sprintf("FCGI_TYPE_%d", t)
	}
}

func fcgiRoleName(role uint16) string {
	switch role {
	case 1:
		return "RESPONDER"
	case 2:
		return "AUTHORIZER"
	case 3:
		return "FILTER"
	default:
		return fmt.Sprintf("Role(%d)", role)
	}
}

func fcgiProtocolStatusName(st uint8) string {
	switch st {
	case 0:
		return "REQUEST_COMPLETE"
	case 1:
		return "CANT_MPX_CONN"
	case 2:
		return "OVERLOADED"
	case 3:
		return "UNKNOWN_ROLE"
	default:
		return fmt.Sprintf("Status(%d)", st)
	}
}

func fcgiReadVarLen(b []byte) (int, int, bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	if b[0]&0x80 == 0 {
		return int(b[0]), 1, true
	}
	if len(b) < 4 {
		return 0, 0, false
	}
	v := binary.BigEndian.Uint32(b[0:4]) & 0x7fffffff
	if v > 1<<20 {
		return 0, 0, false
	}
	return int(v), 4, true
}

func decodeFastCGIParams(content []byte, maxElements int) (map[string]string, error) {
	budget := maxElements
	if budget <= 0 {
		budget = 4096
	}
	params := make(map[string]string)
	pos := 0
	count := 0
	for pos < len(content) {
		if count >= budget {
			return nil, protocolError(ErrResourceExceeded, "FastCGI parameter count exceeds budget")
		}
		nameLen, n1, ok := fcgiReadVarLen(content[pos:])
		if !ok {
			return nil, protocolError(ErrMalformedMessage, "FastCGI parameter name length invalid")
		}
		pos += n1
		valLen, n2, ok := fcgiReadVarLen(content[pos:])
		if !ok {
			return nil, protocolError(ErrMalformedMessage, "FastCGI parameter value length invalid")
		}
		pos += n2
		if nameLen < 0 || valLen < 0 || nameLen+valLen > len(content)-pos {
			return nil, protocolError(ErrMalformedMessage, "FastCGI parameter entry exceeds content length")
		}
		name := string(content[pos : pos+nameLen])
		pos += nameLen
		val := string(content[pos : pos+valLen])
		pos += valLen
		params[name] = val
		count++
	}
	return params, nil
}

// probeFastCGI validates a complete FastCGI v1 opening record (FCGI_BEGIN_REQUEST
// or FCGI_GET_VALUES). Exact structural checks prevent false positives on random
// TCP streams starting with 0x01.
func probeFastCGI(w []byte, limit int, portHint bool) ProbeResult {
	if len(w) == 0 || w[0] != fcgiVersion1 {
		return ProbeResult{Verdict: ProbeReject}
	}
	if len(w) < fcgiHeaderLen {
		if portHint && (len(w) < 2 || (w[1] >= fcgiBeginRequest && w[1] <= fcgiUnknownType)) {
			return probeNeed("fastcgi", "v1", len(w), fcgiHeaderLen)
		}
		return ProbeResult{Verdict: ProbeReject}
	}
	recType := w[1]
	reqID := binary.BigEndian.Uint16(w[2:4])
	contentLen := int(binary.BigEndian.Uint16(w[4:6]))
	padLen := int(w[6])
	reserved := w[7]
	if reserved != 0 {
		return ProbeResult{Verdict: ProbeReject}
	}
	total := fcgiHeaderLen + contentLen + padLen
	if total > limit {
		return ProbeResult{Verdict: ProbeReject}
	}
	switch recType {
	case fcgiBeginRequest:
		if reqID == 0 || contentLen != 8 {
			return ProbeResult{Verdict: ProbeReject}
		}
		if len(w) < total {
			return probeNeed("fastcgi", "v1", len(w), total)
		}
		body := w[fcgiHeaderLen : fcgiHeaderLen+8]
		role := binary.BigEndian.Uint16(body[0:2])
		flags := body[2]
		if role < 1 || role > 3 || flags&^uint8(1) != 0 {
			return ProbeResult{Verdict: ProbeReject}
		}
		// FastCGI spec requires the 5 reserved bytes in BEGIN_REQUEST body to be zero.
		if body[3] != 0 || body[4] != 0 || body[5] != 0 || body[6] != 0 || body[7] != 0 {
			return ProbeResult{Verdict: ProbeReject}
		}
		// Without port 9000 hint, also require either end of stream chunk matching
		// total or a valid following FastCGI v1 header (typically FCGI_PARAMS).
		if !portHint && len(w) > total {
			if len(w)-total >= 2 && (w[total] != fcgiVersion1 || w[total+1] < fcgiBeginRequest || w[total+1] > fcgiUnknownType) {
				return ProbeResult{Verdict: ProbeReject}
			}
			if len(w)-total >= fcgiHeaderLen && w[total+7] != 0 {
				return ProbeResult{Verdict: ProbeReject}
			}
		}
		return probeAccept("fastcgi", "1", 98)

	case fcgiGetValues:
		if reqID != 0 || contentLen == 0 {
			return ProbeResult{Verdict: ProbeReject}
		}
		if len(w) < total {
			if portHint {
				return probeNeed("fastcgi", "v1", len(w), total)
			}
			return ProbeResult{Verdict: ProbeReject}
		}
		params, err := decodeFastCGIParams(w[fcgiHeaderLen:fcgiHeaderLen+contentLen], 64)
		if err != nil || len(params) == 0 {
			return ProbeResult{Verdict: ProbeReject}
		}
		for k := range params {
			if !strings.HasPrefix(k, "FCGI_") {
				return ProbeResult{Verdict: ProbeReject}
			}
		}
		return probeAccept("fastcgi", "1", 96)
	}
	return ProbeResult{Verdict: ProbeReject}
}

func (f *binFlow) frameFastCGI(wire []byte) (int, *binSpec, error) {
	if len(wire) < fcgiHeaderLen {
		return 0, nil, nil
	}
	if wire[0] != fcgiVersion1 {
		return 0, nil, protocolError(ErrMalformedMessage, "FastCGI unsupported version %d", wire[0])
	}
	recType := wire[1]
	if recType < fcgiBeginRequest || recType > fcgiUnknownType {
		return 0, nil, protocolError(ErrMalformedMessage, "FastCGI unknown record type %d", recType)
	}
	contentLen := int(binary.BigEndian.Uint16(wire[4:6]))
	padLen := int(wire[6])
	total := fcgiHeaderLen + contentLen + padLen
	if total > f.a.config.MaxMessageBytes {
		return 0, nil, protocolError(ErrResourceExceeded, "FastCGI record exceeds parser message limit")
	}
	if len(wire) < total {
		return 0, nil, nil
	}
	return total, &binSpec{}, nil
}

func (s *binFastCGI) consume(dir int, wire []byte, maxElements int) (map[string]any, string, error) {
	if s == nil {
		return nil, "", sessionContext("FastCGI session state was not initialized")
	}
	if len(wire) < fcgiHeaderLen {
		return nil, "", protocolError(ErrMalformedMessage, "FastCGI record truncated")
	}
	ver := wire[0]
	recType := wire[1]
	reqID := binary.BigEndian.Uint16(wire[2:4])
	contentLen := int(binary.BigEndian.Uint16(wire[4:6]))
	padLen := wire[6]
	reserved := wire[7]
	if fcgiHeaderLen+contentLen+int(padLen) != len(wire) {
		return nil, "", protocolError(ErrMalformedMessage, "FastCGI record length mismatch")
	}
	content := wire[fcgiHeaderLen : fcgiHeaderLen+contentLen]
	typeName := fcgiTypeName(recType)

	fields := map[string]any{
		"Version":        ver,
		"Type":           recType,
		"Packet Name":    typeName,
		"Request ID":     reqID,
		"Content Length": uint16(contentLen),
		"Padding Length": padLen,
		"Reserved":       reserved,
	}
	if s.requests == nil {
		s.requests = make(map[uint16]*fcgiRequestState)
	}
	limit := s.maxPending
	if limit <= 0 {
		limit = maxElements
	}
	if limit <= 0 {
		limit = 1024
	}
	summary := fmt.Sprintf("%s · req=%d len=%d", typeName, reqID, contentLen)

	switch recType {
	case fcgiBeginRequest:
		if contentLen != 8 {
			return nil, "", protocolError(ErrMalformedMessage, "FastCGI BEGIN_REQUEST body must be 8 bytes")
		}
		role := binary.BigEndian.Uint16(content[0:2])
		flags := content[2]
		keepConn := flags&1 != 0
		fields["Role"] = role
		fields["Role Name"] = fcgiRoleName(role)
		fields["Flags"] = flags
		fields["Keep Connection"] = keepConn
		if reqID != 0 {
			if _, exists := s.requests[reqID]; !exists && len(s.requests) < limit {
				s.requests[reqID] = &fcgiRequestState{role: role, keepConn: keepConn}
			}
		}
		summary = fmt.Sprintf("FCGI_BEGIN_REQUEST · req=%d role=%s keep=%v", reqID, fcgiRoleName(role), keepConn)

	case fcgiEndRequest:
		if contentLen != 8 {
			return nil, "", protocolError(ErrMalformedMessage, "FastCGI END_REQUEST body must be 8 bytes")
		}
		appStatus := binary.BigEndian.Uint32(content[0:4])
		protoStatus := content[4]
		fields["App Status"] = appStatus
		fields["Protocol Status"] = protoStatus
		fields["Protocol Status Name"] = fcgiProtocolStatusName(protoStatus)
		if req := s.requests[reqID]; req != nil {
			if req.method != "" {
				fields["Request Method"] = req.method
			}
			if req.uri != "" {
				fields["Request URI"] = req.uri
			}
			if req.script != "" {
				fields["Script Filename"] = req.script
			}
			delete(s.requests, reqID)
		}
		summary = fmt.Sprintf("FCGI_END_REQUEST · req=%d app=%d status=%s", reqID, appStatus, fcgiProtocolStatusName(protoStatus))

	case fcgiParams, fcgiGetValues, fcgiGetValuesResult:
		if contentLen == 0 {
			fields["Empty Terminator"] = true
			summary = fmt.Sprintf("%s · req=%d (end)", typeName, reqID)
		} else {
			params, err := decodeFastCGIParams(content, maxElements)
			if err != nil {
				return nil, "", err
			}
			fields["Params"] = params
			fields["Param Count"] = len(params)
			req := s.requests[reqID]
			if m := params["REQUEST_METHOD"]; m != "" {
				fields["Request Method"] = m
				if req != nil {
					req.method = m
				}
			}
			if u := params["REQUEST_URI"]; u != "" {
				fields["Request URI"] = u
				if req != nil {
					req.uri = u
				}
			}
			if sf := params["SCRIPT_FILENAME"]; sf != "" {
				fields["Script Filename"] = sf
				if req != nil {
					req.script = sf
				}
			}
			if host := params["HTTP_HOST"]; host != "" {
				fields["HTTP Host"] = host
			}
			if qs := params["QUERY_STRING"]; qs != "" {
				fields["Query String"] = qs
			}
			if fields["Request Method"] != nil && fields["Request URI"] != nil {
				summary = fmt.Sprintf("FCGI_PARAMS · req=%d %v %v (%d params)", reqID, fields["Request Method"], fields["Request URI"], len(params))
			} else if fields["Script Filename"] != nil {
				summary = fmt.Sprintf("FCGI_PARAMS · req=%d script=%v (%d params)", reqID, fields["Script Filename"], len(params))
			} else {
				summary = fmt.Sprintf("%s · req=%d (%d params)", typeName, reqID, len(params))
			}
		}

	case fcgiStdin, fcgiStdout, fcgiStderr, fcgiData:
		if contentLen == 0 {
			fields["Empty Terminator"] = true
			summary = fmt.Sprintf("%s · req=%d (end)", typeName, reqID)
		} else {
			preview := content[:min(len(content), fcgiBodyPreviewLimit)]
			if utf8.Valid(preview) {
				fields["Body Preview"] = string(preview)
			} else {
				fields["Body Preview"] = bytes.Clone(preview)
			}
			if len(content) > fcgiBodyPreviewLimit {
				fields["Body Truncated"] = true
			}
		}

	case fcgiAbortRequest:
		delete(s.requests, reqID)

	case fcgiUnknownType:
		if contentLen >= 1 {
			fields["Unknown Type"] = content[0]
		}
	}

	return fields, summary, nil
}
