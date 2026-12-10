package parser

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/bin-parser/rules"
)

// extendedStructuredRules pins the exact embedded rule files whose selected
// entries have audited native structured decoders. Any change to a YAML rule
// automatically falls back to normal interpretation.
var extendedStructuredRules = sync.OnceValue(func() map[string]bool {
	eligible := make(map[string]bool)
	for name, want := range map[string]string{
		"application-layer/extended_protocols.yaml": "4c587cd6fda4f53738015a3066240806378ab0cd1e22bcbacf871f8174dfafcf",
		"session_envelopes.yaml":                    "08ecd5c2029b0511c386db636d9008d62f31af8214c0fa76e20b504f10af94d2",
		"application-layer/ftp.yaml":                "b5e470909d72a0a17e10e62fc491e1ab52c1e667be89a239a6f88d9b51d17350",
		"syslog.yaml":                               "4a3475e687c9b8fb882d63839c7465517ebb281b3de3043e0222706752276df2",
		"tftp.yaml":                                 "06582935db399002789cb860d8bd11ef7312e4a8fb91e0e869e1c983b45d990e",
		"rtp.yaml":                                  "7c5c1f11c70604d064ac995e6151feab97a99e98482822d43f3f78a81436aac9",
	} {
		wire, err := rules.RuleFS.ReadFile(name)
		if err == nil {
			eligible[name] = fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(wire, []byte("\r\n"), []byte("\n")))) == want
		}
	}
	return eligible
})

func captureExtendedProtocolStructured(data []byte, entry string) (map[string]any, bool) {
	if !extendedStructuredRules()["application-layer/extended_protocols.yaml"] {
		return nil, false
	}
	switch entry {
	case "CoAP":
		if len(data) < 4 {
			return nil, false
		}
		ver := (data[0] >> 6) & 0x03
		if ver != 1 {
			return nil, false
		}
		typ := (data[0] >> 4) & 0x03
		tkl := data[0] & 0x0f
		if int(tkl) > 8 || int(tkl) > len(data)-4 {
			return nil, false
		}
		fields := map[string]any{
			"Version":      ver,
			"Type":         typ,
			"Token Length": tkl,
			"Code":         data[1],
			"Message ID":   binary.BigEndian.Uint16(data[2:4]),
		}
		pos := 4
		if tkl > 0 {
			fields["Token"] = bytes.Clone(data[pos : pos+int(tkl)])
			pos += int(tkl)
		}
		if pos < len(data) {
			fields["Options and Payload"] = bytes.Clone(data[pos:])
		}
		return fields, true

	case "ModbusTCP":
		if len(data) < 8 {
			return nil, false
		}
		protoID := binary.BigEndian.Uint16(data[2:4])
		if protoID != 0 {
			return nil, false
		}
		length := binary.BigEndian.Uint16(data[4:6])
		if int(length) != len(data)-6 {
			return nil, false
		}
		fields := map[string]any{
			"Transaction ID": binary.BigEndian.Uint16(data[0:2]),
			"Protocol ID":    protoID,
			"Length":         length,
			"Unit ID":        data[6],
			"Function Code":  data[7],
		}
		if len(data) > 8 {
			fields["Function Data"] = bytes.Clone(data[8:])
		}
		return fields, true

	case "S7comm":
		if len(data) < 17 {
			return nil, false
		}
		tpktVer := data[0]
		tpktLen := binary.BigEndian.Uint16(data[2:4])
		if tpktVer != 3 || int(tpktLen) != len(data) || data[7] != 0x32 {
			return nil, false
		}
		fields := map[string]any{
			"TPKT Version":     tpktVer,
			"TPKT Reserved":    data[1],
			"TPKT Length":      tpktLen,
			"COTP Length":      data[4],
			"COTP PDU Type":    data[5],
			"COTP Flags":       data[6],
			"Protocol ID":      data[7],
			"ROSCTR":           data[8],
			"Redundancy ID":    binary.BigEndian.Uint16(data[9:11]),
			"PDU Reference":    binary.BigEndian.Uint16(data[11:13]),
			"Parameter Length": binary.BigEndian.Uint16(data[13:15]),
			"Data Length":      binary.BigEndian.Uint16(data[15:17]),
		}
		if len(data) > 17 {
			fields["Parameters and Data"] = bytes.Clone(data[17:])
		}
		return fields, true

	case "S7commPlus":
		if len(data) < 9 {
			return nil, false
		}
		tpktVer := data[0]
		tpktLen := binary.BigEndian.Uint16(data[2:4])
		if tpktVer != 3 || int(tpktLen) != len(data) || data[7] != 0x72 {
			return nil, false
		}
		fields := map[string]any{
			"TPKT Version":     tpktVer,
			"TPKT Reserved":    data[1],
			"TPKT Length":      tpktLen,
			"COTP Length":      data[4],
			"COTP PDU Type":    data[5],
			"COTP Flags":       data[6],
			"Protocol ID":      data[7],
			"Protocol Version": data[8],
		}
		if len(data) > 9 {
			fields["Message Data"] = bytes.Clone(data[9:])
		}
		return fields, true

	case "BACnetIP":
		if len(data) < 6 {
			return nil, false
		}
		bvlcType := data[0]
		bvlcLen := binary.BigEndian.Uint16(data[2:4])
		if bvlcType != 0x81 || int(bvlcLen) != len(data) {
			return nil, false
		}
		fields := map[string]any{
			"BVLC Type":     bvlcType,
			"BVLC Function": data[1],
			"BVLC Length":   bvlcLen,
			"NPDU Version":  data[4],
			"NPDU Control":  data[5],
		}
		if len(data) > 6 {
			fields["APDU"] = bytes.Clone(data[6:])
		}
		return fields, true
	}
	return nil, false
}

func captureSessionEnvelopeStructured(data []byte, entry string) (map[string]any, bool) {
	if !extendedStructuredRules()["session_envelopes.yaml"] {
		return nil, false
	}
	switch entry {
	case "TPKT":
		if len(data) < 4 {
			return nil, false
		}
		ver, res, length := data[0], data[1], binary.BigEndian.Uint16(data[2:4])
		if ver != 3 || res != 0 || int(length) != len(data) {
			return nil, false
		}
		fields := map[string]any{
			"Version":  ver,
			"Reserved": res,
			"Length":   length,
		}
		if len(data) > 4 {
			fields["COTP"] = bytes.Clone(data[4:])
		}
		return fields, true

	case "UATCP":
		if len(data) < 8 {
			return nil, false
		}
		size := binary.LittleEndian.Uint32(data[4:8])
		if uint64(size) != uint64(len(data)) {
			return nil, false
		}
		fields := map[string]any{
			"Message Type": string(data[0:3]),
			"Chunk Type":   string(data[3:4]),
			"Message Size": size,
		}
		if len(data) > 8 {
			fields["Body"] = bytes.Clone(data[8:])
		}
		return fields, true

	case "RFB":
		if len(data) == 0 {
			return nil, false
		}
		return map[string]any{"Phase Data": bytes.Clone(data)}, true
	}
	return nil, false
}

var ftpCommandPrefixes = []string{
	"USER", "PASS", "QUIT", "SYST", "PWD", "CWD", "LIST", "TYPE",
	"PASV", "PORT", "RETR", "STOR", "DELE", "MKD", "RMD", "NOOP",
	"FEAT", "AUTH", "PBSZ", "PROT", "SIZE", "HELP", "REST", "ABOR",
	"STAT", "NLST", "APPE", "EPSV", "EPRT", "MDTM", "RNFR", "RNTO",
	"ACCT", "SITE",
}

func captureFTPStructured(data []byte, entry string) (map[string]any, bool) {
	if !extendedStructuredRules()["application-layer/ftp.yaml"] {
		return nil, false
	}
	switch entry {
	case "FTP":
		if len(data) < 6 {
			return nil, false
		}
		sep := data[3]
		if sep != 0x20 && sep != 0x2d {
			return nil, false
		}
		idx := bytes.Index(data[4:], []byte("\r\n"))
		if idx < 0 || 4+idx+2 != len(data) {
			return nil, false
		}
		return map[string]any{
			"Code":      string(data[0:3]),
			"Separator": sep,
			"Message":   string(data[4 : 4+idx]),
		}, true

	case "FTPCommand":
		idx := bytes.Index(data, []byte("\r\n"))
		if idx < 0 || idx+2 != len(data) {
			return nil, false
		}
		line := string(data[:idx])
		matched := false
		for _, prefix := range ftpCommandPrefixes {
			if strings.HasPrefix(line, prefix) {
				matched = true
				break
			}
		}
		if !matched {
			return nil, false
		}
		return map[string]any{"Line": line}, true

	case "FTPAuthTLS":
		sp := bytes.IndexByte(data, ' ')
		if sp < 0 || string(data[:sp]) != "AUTH" {
			return nil, false
		}
		rest := data[sp+1:]
		idx := bytes.Index(rest, []byte("\r\n"))
		if idx < 0 || idx+2 != len(rest) || string(rest[:idx]) != "TLS" {
			return nil, false
		}
		return map[string]any{"Command": "AUTH", "Mechanism": "TLS"}, true
	}
	return nil, false
}

func captureSyslogStructured(data []byte) (map[string]any, bool) {
	if !extendedStructuredRules()["syslog.yaml"] {
		return nil, false
	}
	if len(data) < 4 || data[0] != '<' {
		return nil, false
	}
	gt := bytes.IndexByte(data[1:], '>')
	if gt <= 0 {
		return nil, false
	}
	pri := string(data[1 : 1+gt])
	pos := 2 + gt
	if pos >= len(data) {
		return nil, false
	}
	fields := map[string]any{
		"Lt":  uint8('<'),
		"PRI": pri,
	}
	readDel := func(del byte) (string, bool) {
		if pos >= len(data) {
			return "", false
		}
		idx := bytes.IndexByte(data[pos:], del)
		if idx < 0 {
			return "", false
		}
		s := string(data[pos : pos+idx])
		pos += idx + 1
		return s, true
	}
	readOptLine := func() (string, bool) {
		if pos > len(data) {
			return "", false
		}
		idx := bytes.IndexByte(data[pos:], '\n')
		if idx >= 0 {
			if pos+idx+1 != len(data) {
				return "", false
			}
			s := string(data[pos : pos+idx])
			pos = len(data)
			return s, true
		}
		s := string(data[pos:])
		pos = len(data)
		return s, true
	}
	first := data[pos]
	if first >= '0' && first <= '9' {
		// RFC 5424
		sub := make(map[string]any, 8)
		for _, name := range []string{"Version", "Timestamp", "Hostname", "App Name", "ProcID", "MsgID", "Structured Data"} {
			v, ok := readDel(' ')
			if !ok {
				return nil, false
			}
			sub[name] = v
		}
		msg, ok := readOptLine()
		if !ok {
			return nil, false
		}
		sub["Message"] = msg
		fields["Syslog5424"] = sub
	} else {
		// RFC 3164
		if len(data)-pos < 16 {
			return nil, false
		}
		sub := make(map[string]any, 4)
		sub["Timestamp"] = string(data[pos : pos+15])
		pos += 15
		sub["Space"] = data[pos]
		pos++
		host, ok := readDel(' ')
		if !ok {
			return nil, false
		}
		sub["Hostname"] = host
		msg, ok := readOptLine()
		if !ok {
			return nil, false
		}
		sub["Message"] = msg
		fields["Syslog3164"] = sub
	}
	if pos != len(data) {
		return nil, false
	}
	return fields, true
}

func captureTFTPStructured(data []byte) (map[string]any, bool) {
	if !extendedStructuredRules()["tftp.yaml"] {
		return nil, false
	}
	if len(data) < 2 {
		return nil, false
	}
	op := binary.BigEndian.Uint16(data[0:2])
	if op < 1 || op > 6 {
		return nil, false
	}
	pos := 2
	readNullStr := func() (string, bool) {
		if pos >= len(data) {
			return "", false
		}
		idx := bytes.IndexByte(data[pos:], 0)
		if idx < 0 {
			return "", false
		}
		s := string(data[pos : pos+idx])
		pos += idx + 1
		return s, true
	}
	parseOptions := func() ([]any, bool) {
		if pos >= len(data) {
			return nil, true
		}
		var opts []any
		for pos < len(data) {
			name, ok := readNullStr()
			if !ok || name == "" {
				return nil, false
			}
			val, ok := readNullStr()
			if !ok {
				return nil, false
			}
			opts = append(opts, map[string]any{"Name": name, "Value": val})
		}
		return opts, true
	}
	fields := map[string]any{"Opcode": op}
	switch op {
	case 1, 2:
		filename, ok := readNullStr()
		if !ok {
			return nil, false
		}
		mode, ok := readNullStr()
		if !ok {
			return nil, false
		}
		fields["Filename"] = filename
		fields["Mode"] = mode
		opts, ok := parseOptions()
		if !ok {
			return nil, false
		}
		if len(opts) > 0 {
			fields["Options"] = opts
		}
	case 3:
		if len(data) < 4 {
			return nil, false
		}
		fields["Block"] = binary.BigEndian.Uint16(data[2:4])
		pos = 4
		if len(data) > 4 && len(data) < 1048576 {
			fields["File Data"] = string(data[4:])
			pos = len(data)
		}
	case 4:
		if len(data) != 4 {
			return nil, false
		}
		fields["Block"] = binary.BigEndian.Uint16(data[2:4])
		pos = 4
	case 5:
		if len(data) < 4 {
			return nil, false
		}
		fields["Error Code"] = binary.BigEndian.Uint16(data[2:4])
		pos = 4
		msg, ok := readNullStr()
		if !ok {
			return nil, false
		}
		fields["Error Message"] = msg
	case 6:
		opts, ok := parseOptions()
		if !ok {
			return nil, false
		}
		if len(opts) > 0 {
			fields["Options"] = opts
		}
	}
	if pos != len(data) {
		return nil, false
	}
	return fields, true
}

func captureRTPStructured(data []byte, entry string) (map[string]any, bool) {
	if !extendedStructuredRules()["rtp.yaml"] || entry != "RTP" {
		return nil, false
	}
	if len(data) < 12 {
		return nil, false
	}
	vpc := data[0]
	if vpc>>6 != 2 {
		return nil, false
	}
	cc := int(vpc & 0x0f)
	pos := 12
	fields := map[string]any{
		"VersionPXPCC":  vpc,
		"MarkerPayload": data[1],
		"Sequence":      binary.BigEndian.Uint16(data[2:4]),
		"Timestamp":     binary.BigEndian.Uint32(data[4:8]),
		"SSRC":          binary.BigEndian.Uint32(data[8:12]),
	}
	if cc > 0 {
		if len(data)-pos < cc*4 {
			return nil, false
		}
		csrcs := make([]any, cc)
		for i := 0; i < cc; i++ {
			csrcs[i] = binary.BigEndian.Uint32(data[pos : pos+4])
			pos += 4
		}
		fields["CSRCs"] = csrcs
	}
	if (vpc>>4)&1 == 1 {
		if len(data)-pos < 4 {
			return nil, false
		}
		extProfile := binary.BigEndian.Uint16(data[pos : pos+2])
		extLen := binary.BigEndian.Uint16(data[pos+2 : pos+4])
		pos += 4
		fields["Ext Profile"] = extProfile
		fields["Ext Length"] = extLen
		if extLen > 0 && extLen < 1024 {
			extBytes := int(extLen) * 4
			if len(data)-pos < extBytes {
				return nil, false
			}
			fields["Extension"] = string(data[pos : pos+extBytes])
			pos += extBytes
		}
	}
	if pos < len(data) {
		rest := len(data) - pos
		if rest >= 1048576 {
			return nil, false
		}
		fields["Payload"] = bytes.Clone(data[pos:])
		pos = len(data)
	}
	if pos != len(data) {
		return nil, false
	}
	return fields, true
}
