package match

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/suricata/data/modifier"
)

// DCERPCBinding captures one presentation context binding from a DCE/RPC v5
// Bind/AlterContext PDU or a pcaputil ProtocolEvent.
type DCERPCBinding struct {
	UUID         string
	VersionMajor uint16
	VersionMinor uint16
}

const (
	dcerpcPTypeRequest          uint8 = 0
	dcerpcPTypeResponse         uint8 = 2
	dcerpcPTypeBind             uint8 = 11
	dcerpcPTypeBindAck          uint8 = 12
	dcerpcPTypeAlterContext     uint8 = 14
	dcerpcPTypeAlterContextResp uint8 = 15

	dcerpcFlagFirstFrag  uint8 = 0x01
	dcerpcFlagLastFrag   uint8 = 0x02
	dcerpcFlagObjectUUID uint8 = 0x80
)

type parsedDCERPCPDU struct {
	version    uint8 // 4 (UDP connectionless) or 5 (connection-oriented)
	ptype      uint8
	flags      uint8
	callID     uint32
	ifaceUUID  string
	ifaceVer   uint16
	hasIface   bool
	opnum      uint16
	hasOpnum   bool
	stubData   []byte
	endOffset  int
	boundItems []dcerpcContextBind
}

type dcerpcContextBind struct {
	contextID uint16
	binding   DCERPCBinding
}

// DecodeDCERPCUUID converts a 16-byte wire DCE/RPC UUID (mixed-endian when
// littleEndian is true, big-endian otherwise) into canonical lowercase
// "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" form.
func DecodeDCERPCUUID(raw []byte, littleEndian bool) (string, bool) {
	if len(raw) != 16 {
		return "", false
	}
	var timeLow uint32
	var timeMid, timeHi uint16
	if littleEndian {
		timeLow = binary.LittleEndian.Uint32(raw[0:4])
		timeMid = binary.LittleEndian.Uint16(raw[4:6])
		timeHi = binary.LittleEndian.Uint16(raw[6:8])
	} else {
		timeLow = binary.BigEndian.Uint32(raw[0:4])
		timeMid = binary.BigEndian.Uint16(raw[4:6])
		timeHi = binary.BigEndian.Uint16(raw[6:8])
	}
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		timeLow,
		timeMid,
		timeHi,
		binary.BigEndian.Uint16(raw[8:10]),
		raw[10:16],
	), true
}

// DecodeDCERPCAbstractSyntaxHex converts pcaputil's hex-encoded 16-byte
// "Abstract Syntax" field (stored in little-endian wire order) into canonical
// UUID form.
func DecodeDCERPCAbstractSyntaxHex(hexStr string) (string, bool) {
	raw, err := hex.DecodeString(strings.TrimSpace(hexStr))
	if err != nil || len(raw) != 16 {
		return "", false
	}
	return DecodeDCERPCUUID(raw, true)
}

// LooksLikeDCERPC reports whether payload contains a structurally valid
// DCE/RPC v4 or v5 PDU (directly or wrapped inside SMB1/SMB2).
func LooksLikeDCERPC(payload []byte) bool {
	return len(parseDCERPCPDUs(payload, nil)) > 0
}

func dcerpcMatcher(c *matchContext) error {
	if c.Rule == nil || c.Rule.ContentRuleConfig == nil {
		return nil
	}
	cfg := c.Rule.ContentRuleConfig.DCERPCConfig
	var usesStub, skipBindOnly bool
	if c.prog != nil {
		usesStub = c.prog.dcerpcUsesStub
		skipBindOnly = c.prog.dcerpcSkipBindOnly
	} else {
		for _, cr := range c.Rule.ContentRuleConfig.ContentRules {
			if cr != nil && cr.Modifier == modifier.DCERPCStubData {
				usesStub = true
				break
			}
		}
		skipBindOnly = (c.Rule.Protocol == "smb" || c.Rule.Protocol == "dcerpc") && len(c.Rule.ContentRuleConfig.ContentRules) == 0
	}
	if cfg == nil && !usesStub {
		return nil
	}

	payload := c.GetBuffer(modifier.Default)
	pdus := parseDCERPCPDUsWithLayout(payload, c.dcerpcBindings, c.dcerpcCallOpnums, c.flowAppProto != "smb")
	if !c.Must(len(pdus) > 0) {
		return nil
	}

	wantsOpnum := cfg != nil && len(cfg.Opnum) > 0
	wantsIface := cfg != nil && cfg.IfaceUUID != ""

	var matchedStubs [][]byte
	matchedAny := false
	maxEnd := 0

	for _, pdu := range pdus {
		if skipBindOnly && (pdu.ptype == dcerpcPTypeBind || pdu.ptype == dcerpcPTypeAlterContext) {
			continue
		}
		if wantsIface {
			ifaceMatch := false
			if pdu.hasIface && strings.EqualFold(pdu.ifaceUUID, cfg.IfaceUUID) {
				if cfg.IfaceVersion == nil || cfg.IfaceVersion.Match(int(pdu.ifaceVer)) {
					ifaceMatch = true
				}
			}
			if !ifaceMatch && len(pdu.boundItems) > 0 {
				for _, item := range pdu.boundItems {
					if strings.EqualFold(item.binding.UUID, cfg.IfaceUUID) {
						if cfg.IfaceVersion == nil || cfg.IfaceVersion.Match(int(item.binding.VersionMajor)) {
							ifaceMatch = true
							break
						}
					}
				}
			}
			if !ifaceMatch {
				continue
			}
		}

		if wantsOpnum {
			if !pdu.hasOpnum {
				continue
			}
			opMatch := false
			for _, nr := range cfg.Opnum {
				if nr != nil && nr.Match(int(pdu.opnum)) {
					opMatch = true
					break
				}
			}
			if cfg.OpnumNegated {
				opMatch = !opMatch
			}
			if !opMatch {
				continue
			}
		}

		if usesStub {
			if len(pdu.stubData) > 0 {
				matchedStubs = append(matchedStubs, pdu.stubData)
				matchedAny = true
				if pdu.endOffset > maxEnd {
					maxEnd = pdu.endOffset
				}
			}
			continue
		}

		matchedAny = true
		if pdu.endOffset > maxEnd {
			maxEnd = pdu.endOffset
		}
	}

	if !c.Must(matchedAny) {
		return nil
	}
	if maxEnd > c.protocolEvidenceEnd {
		c.protocolEvidenceEnd = maxEnd
	}

	if usesStub {
		if len(matchedStubs) == 1 {
			c.SetBuffer(modifier.DCERPCStubData, matchedStubs[0])
		} else {
			total := 0
			for _, s := range matchedStubs {
				total += len(s)
			}
			joined := make([]byte, 0, total)
			for _, s := range matchedStubs {
				joined = append(joined, s...)
			}
			c.SetBuffer(modifier.DCERPCStubData, joined)
		}
	}
	return nil
}

// parseDCERPCPDUs extracts DCE/RPC v4 (UDP) and v5 (TCP / SMB1 / SMB2) PDUs
// from raw, propagating presentation context bindings across PDUs in order.
func parseDCERPCPDUs(raw []byte, initialBindings map[uint16]DCERPCBinding) []parsedDCERPCPDU {
	return parseDCERPCPDUsWithOpnums(raw, initialBindings, nil)
}

func parseDCERPCPDUsWithOpnums(raw []byte, initialBindings map[uint16]DCERPCBinding, initialOpnums map[uint32]uint16) []parsedDCERPCPDU {
	return parseDCERPCPDUsWithLayout(raw, initialBindings, initialOpnums, false)
}

func parseDCERPCPDUsWithLayout(raw []byte, initialBindings map[uint16]DCERPCBinding, initialOpnums map[uint32]uint16, suricataTCPStubLayout bool) []parsedDCERPCPDU {
	if len(raw) < 16 {
		return nil
	}
	bindings := make(map[uint16]DCERPCBinding, len(initialBindings)+2)
	for k, v := range initialBindings {
		bindings[k] = v
	}

	// Fast path 1: raw DCE/RPC v4 (UDP connectionless, 80-byte header).
	if pdu, ok := parseDCERPCv4(raw); ok {
		return []parsedDCERPCPDU{pdu}
	}

	// Fast path 2: raw DCE/RPC v5 stream starting at offset 0.
	if pdus, consumed := parseDCERPCv5Stream(raw, bindings, initialOpnums, suricataTCPStubLayout); len(pdus) > 0 && consumed > 0 {
		return pdus
	}

	// Path 3: SMB1 / SMB2 / NetBIOS-wrapped DCE/RPC v5 frames.
	return scanEmbeddedDCERPCv5(raw, bindings, initialOpnums)
}

func parseDCERPCv4(raw []byte) (parsedDCERPCPDU, bool) {
	if len(raw) < 80 || raw[0] != 4 {
		return parsedDCERPCPDU{}, false
	}
	ptype := raw[1]
	// C706 connectionless ptype values are 0..10.
	if ptype > 10 {
		return parsedDCERPCPDU{}, false
	}
	littleEndian := (raw[4] & 0x10) != 0
	uuid, ok := DecodeDCERPCUUID(raw[24:40], littleEndian)
	if !ok {
		return parsedDCERPCPDU{}, false
	}
	var ifVer uint32
	var opnum uint16
	var bodyLen uint16
	if littleEndian {
		ifVer = binary.LittleEndian.Uint32(raw[60:64])
		opnum = binary.LittleEndian.Uint16(raw[68:70])
		bodyLen = binary.LittleEndian.Uint16(raw[74:76])
	} else {
		ifVer = binary.BigEndian.Uint32(raw[60:64])
		opnum = binary.BigEndian.Uint16(raw[68:70])
		bodyLen = binary.BigEndian.Uint16(raw[74:76])
	}
	stubEnd := 80 + int(bodyLen)
	if stubEnd > len(raw) {
		stubEnd = len(raw)
	}
	var stub []byte
	if stubEnd > 80 {
		stub = raw[80:stubEnd]
	}
	return parsedDCERPCPDU{
		version:   4,
		ptype:     ptype,
		ifaceUUID: uuid,
		ifaceVer:  uint16(ifVer & 0xffff),
		hasIface:  true,
		opnum:     opnum,
		hasOpnum:  ptype == dcerpcPTypeRequest || ptype == dcerpcPTypeResponse,
		stubData:  stub,
		endOffset: stubEnd,
	}, true
}

func parseDCERPCv5Stream(raw []byte, bindings map[uint16]DCERPCBinding, initialOpnums map[uint32]uint16, suricataTCPStubLayout bool) ([]parsedDCERPCPDU, int) {
	var out []parsedDCERPCPDU
	callOpnums := make(map[uint32]uint16, len(initialOpnums)+4)
	for k, v := range initialOpnums {
		callOpnums[k] = v
	}
	off := 0
	for off+16 <= len(raw) {
		pdu, fragLen, ok := parseOneDCERPCv5(raw[off:], bindings, callOpnums, suricataTCPStubLayout)
		if !ok || fragLen < 16 {
			break
		}
		pdu.endOffset = off + fragLen
		out = append(out, pdu)
		off += fragLen
	}
	return coalesceDCERPCv5Fragments(out), off
}

func coalesceDCERPCv5Fragments(pdus []parsedDCERPCPDU) []parsedDCERPCPDU {
	if len(pdus) <= 1 {
		return pdus
	}
	const maxReassembledStub = 1 << 20
	out := make([]parsedDCERPCPDU, 0, len(pdus))
	type fragKey struct {
		ptype  uint8
		callID uint32
	}
	inFlight := make(map[fragKey]int)
	for _, pdu := range pdus {
		if pdu.version != 5 || (pdu.ptype != dcerpcPTypeRequest && pdu.ptype != dcerpcPTypeResponse) {
			out = append(out, pdu)
			continue
		}
		first := pdu.flags&dcerpcFlagFirstFrag != 0
		last := pdu.flags&dcerpcFlagLastFrag != 0
		key := fragKey{ptype: pdu.ptype, callID: pdu.callID}
		if idx, open := inFlight[key]; open && !first {
			base := &out[idx]
			if len(base.stubData)+len(pdu.stubData) <= maxReassembledStub {
				combined := make([]byte, len(base.stubData)+len(pdu.stubData))
				copy(combined, base.stubData)
				copy(combined[len(base.stubData):], pdu.stubData)
				base.stubData = combined
			}
			if pdu.endOffset > base.endOffset {
				base.endOffset = pdu.endOffset
			}
			if last {
				delete(inFlight, key)
			}
			continue
		}
		out = append(out, pdu)
		if first && !last {
			inFlight[key] = len(out) - 1
		}
	}
	return out
}

func parseOneDCERPCv5(raw []byte, bindings map[uint16]DCERPCBinding, callOpnums map[uint32]uint16, suricataTCPStubLayout bool) (parsedDCERPCPDU, int, bool) {
	if len(raw) < 16 || raw[0] != 5 || (raw[1] != 0 && raw[1] != 1) {
		return parsedDCERPCPDU{}, 0, false
	}
	ptype := raw[2]
	if ptype > 20 {
		return parsedDCERPCPDU{}, 0, false
	}
	flags := raw[3]
	// Data representation: byte 4 integer/char encoding (0x10 = LE, 0x00 = BE),
	// byte 5 float (0=IEEE, 1=VAX, 2=Cray, 3=IBM), bytes 6..7 reserved (0).
	if (raw[4]&0x0f) > 1 || raw[5] > 3 || raw[6] != 0 || raw[7] != 0 {
		return parsedDCERPCPDU{}, 0, false
	}
	littleEndian := (raw[4] & 0x10) != 0
	var fragLen, authLen uint16
	var callID uint32
	if littleEndian {
		fragLen = binary.LittleEndian.Uint16(raw[8:10])
		authLen = binary.LittleEndian.Uint16(raw[10:12])
		callID = binary.LittleEndian.Uint32(raw[12:16])
	} else {
		fragLen = binary.BigEndian.Uint16(raw[8:10])
		authLen = binary.BigEndian.Uint16(raw[10:12])
		callID = binary.BigEndian.Uint32(raw[12:16])
	}
	if fragLen < 16 || int(fragLen) > len(raw) {
		return parsedDCERPCPDU{}, 0, false
	}
	if int(authLen) > int(fragLen)-16 {
		return parsedDCERPCPDU{}, 0, false
	}
	pduBytes := raw[:fragLen]
	bodyEnd := int(fragLen)
	if authLen > 0 {
		// Auth verifier header (8 bytes) + auth_value (authLen bytes).
		if bodyEnd >= int(authLen)+8 {
			bodyEnd -= int(authLen) + 8
		}
	}

	pdu := parsedDCERPCPDU{
		version: 5,
		ptype:   ptype,
		flags:   flags,
		callID:  callID,
	}

	switch ptype {
	case dcerpcPTypeBind, dcerpcPTypeAlterContext:
		// Body: max_xmit(2) + max_recv(2) + assoc_group(4) + n_context_elem(1) + reserved(3) = 12 bytes -> offset 28.
		if bodyEnd < 28 {
			return parsedDCERPCPDU{}, 0, false
		}
		nCtx := int(pduBytes[24])
		pos := 28
		for i := 0; i < nCtx && pos+24 <= bodyEnd; i++ {
			var ctxID uint16
			if littleEndian {
				ctxID = binary.LittleEndian.Uint16(pduBytes[pos : pos+2])
			} else {
				ctxID = binary.BigEndian.Uint16(pduBytes[pos : pos+2])
			}
			nTrans := int(pduBytes[pos+2])
			pos += 4
			if pos+20 > bodyEnd {
				break
			}
			uuid, ok := DecodeDCERPCUUID(pduBytes[pos:pos+16], littleEndian)
			var major, minor uint16
			if littleEndian {
				major = binary.LittleEndian.Uint16(pduBytes[pos+16 : pos+18])
				minor = binary.LittleEndian.Uint16(pduBytes[pos+18 : pos+20])
			} else {
				major = binary.BigEndian.Uint16(pduBytes[pos+16 : pos+18])
				minor = binary.BigEndian.Uint16(pduBytes[pos+18 : pos+20])
			}
			pos += 20
			pos += nTrans * 20
			if ok {
				b := DCERPCBinding{UUID: uuid, VersionMajor: major, VersionMinor: minor}
				bindings[ctxID] = b
				pdu.boundItems = append(pdu.boundItems, dcerpcContextBind{contextID: ctxID, binding: b})
				if !pdu.hasIface {
					pdu.ifaceUUID = uuid
					pdu.ifaceVer = major
					pdu.hasIface = true
				}
			}
		}
		if len(pdu.boundItems) == 0 && nCtx > 0 {
			return parsedDCERPCPDU{}, 0, false
		}
	case dcerpcPTypeRequest:
		// Body: alloc_hint(4) + p_cont_id(2) + opnum(2) = 8 bytes -> stub starts at 24 (or 40 if PFC_OBJECT_UUID).
		if bodyEnd < 24 {
			return parsedDCERPCPDU{}, 0, false
		}
		var ctxID, opnum uint16
		if littleEndian {
			ctxID = binary.LittleEndian.Uint16(pduBytes[20:22])
			opnum = binary.LittleEndian.Uint16(pduBytes[22:24])
		} else {
			ctxID = binary.BigEndian.Uint16(pduBytes[20:22])
			opnum = binary.BigEndian.Uint16(pduBytes[22:24])
		}
		stubStart := 24
		if flags&dcerpcFlagObjectUUID != 0 {
			stubStart = 40
		}
		pdu.opnum = opnum
		pdu.hasOpnum = true
		if callOpnums != nil {
			callOpnums[callID] = opnum
		}
		if b, ok := bindings[ctxID]; ok {
			pdu.ifaceUUID = b.UUID
			pdu.ifaceVer = b.VersionMajor
			pdu.hasIface = true
		}
		if suricataTCPStubLayout {
			// Suricata's raw-TCP DCE/RPC stub starts after the 24-byte request
			// header and extends through frag_len (keeping object UUID + auth trailer).
			pdu.stubData = pduBytes[24:fragLen]
		} else if stubStart <= bodyEnd {
			pdu.stubData = pduBytes[stubStart:bodyEnd]
		}
	case dcerpcPTypeResponse:
		// Body: alloc_hint(4) + p_cont_id(2) + cancel_count(1) + reserved(1) = 8 bytes -> stub starts at 24.
		if bodyEnd < 24 {
			return parsedDCERPCPDU{}, 0, false
		}
		var ctxID uint16
		if littleEndian {
			ctxID = binary.LittleEndian.Uint16(pduBytes[20:22])
		} else {
			ctxID = binary.BigEndian.Uint16(pduBytes[20:22])
		}
		if callOpnums != nil {
			if op, ok := callOpnums[callID]; ok {
				pdu.opnum = op
				pdu.hasOpnum = true
			}
		}
		if b, ok := bindings[ctxID]; ok {
			pdu.ifaceUUID = b.UUID
			pdu.ifaceVer = b.VersionMajor
			pdu.hasIface = true
		}
		if suricataTCPStubLayout {
			// Suricata's raw-TCP DCE/RPC response stub starts at byte 16 and
			// extends through frag_len (keeping the 8-byte response header + auth trailer).
			pdu.stubData = pduBytes[16:fragLen]
		} else if 24 <= bodyEnd {
			pdu.stubData = pduBytes[24:bodyEnd]
		}
	}

	return pdu, int(fragLen), true
}

// scanEmbeddedDCERPCv5 locates DCE/RPC v5 PDUs carried inside SMB1 (\xffSMB),
// SMB2 (\xfeSMB), or NetBIOS Session Service frames across a TCP stream.
func scanEmbeddedDCERPCv5(raw []byte, bindings map[uint16]DCERPCBinding, initialOpnums map[uint32]uint16) []parsedDCERPCPDU {
	// Quick gate: only scan embedded offsets if SMB1, SMB2, or a DCE/RPC v5
	// header signature is present in the buffer.
	hasSMB := bytes.Contains(raw, []byte{0xff, 'S', 'M', 'B'}) || bytes.Contains(raw, []byte{0xfe, 'S', 'M', 'B'})
	if !hasSMB && !bytes.Contains(raw, []byte{0x05, 0x00}) {
		return nil
	}

	var out []parsedDCERPCPDU
	callOpnums := make(map[uint32]uint16, len(initialOpnums)+4)
	for k, v := range initialOpnums {
		callOpnums[k] = v
	}
	for i := 0; i+16 <= len(raw); {
		if raw[i] != 5 || (raw[i+1] != 0 && raw[i+1] != 1) {
			next := bytes.IndexByte(raw[i+1:], 5)
			if next < 0 {
				break
			}
			i += 1 + next
			continue
		}
		pdu, fragLen, ok := parseOneDCERPCv5(raw[i:], bindings, callOpnums, false)
		if !ok {
			i++
			continue
		}
		// Require concrete DCE/RPC structure (Bind with valid context, or
		// Request/Response with known binding or explicit stub) to avoid
		// matching coincidental 05 00 bytes inside arbitrary SMB data.
		if pdu.ptype == dcerpcPTypeBind || pdu.ptype == dcerpcPTypeAlterContext ||
			pdu.ptype == dcerpcPTypeRequest || pdu.ptype == dcerpcPTypeResponse {
			pdu.endOffset = i + fragLen
			out = append(out, pdu)
			i += fragLen
			continue
		}
		i++
	}
	return coalesceDCERPCv5Fragments(out)
}

// DCERPCFlowState maintains per-flow DCE/RPC context bindings, CallID->Opnum
// mappings, and incremental per-direction named-pipe PDU reassembly buffers.
type DCERPCFlowState struct {
	Bindings   map[uint16]DCERPCBinding
	CallOpnums map[uint32]uint16
	pipeBuf    [2][]byte
}

// FeedPipeBytes appends reassembled SMB named-pipe payload bytes for dir (0/1),
// updates flow-wide Bindings and CallOpnums, and returns complete raw DCE/RPC
// v5 PDUs ready for rule evaluation.
func (s *DCERPCFlowState) FeedPipeBytes(dir int, chunk []byte) [][]byte {
	if s == nil || len(chunk) == 0 || dir < 0 || dir > 1 {
		return nil
	}
	const maxPipeBuf = 512 << 10
	if len(s.pipeBuf[dir])+len(chunk) > maxPipeBuf {
		s.pipeBuf[dir] = nil
		return nil
	}
	if s.Bindings == nil {
		s.Bindings = make(map[uint16]DCERPCBinding, 4)
	}
	if s.CallOpnums == nil {
		s.CallOpnums = make(map[uint32]uint16, 8)
	}
	s.pipeBuf[dir] = append(s.pipeBuf[dir], chunk...)
	buf := s.pipeBuf[dir]
	var pdus [][]byte
	off := 0
	for off+16 <= len(buf) {
		pdu, fragLen, ok := parseOneDCERPCv5(buf[off:], s.Bindings, s.CallOpnums, false)
		if !ok || fragLen < 16 {
			// Check whether enough bytes haven't arrived yet vs invalid header.
			if buf[off] == 5 && (buf[off+1] == 0 || buf[off+1] == 1) && buf[off+2] <= 20 && (buf[off+4]&0x0f) <= 1 && buf[off+5] <= 3 && buf[off+6] == 0 && buf[off+7] == 0 {
				var fl uint16
				if buf[off+4]&0x10 != 0 {
					fl = binary.LittleEndian.Uint16(buf[off+8 : off+10])
				} else {
					fl = binary.BigEndian.Uint16(buf[off+8 : off+10])
				}
				if int(fl) > len(buf)-off && int(fl) <= maxPipeBuf {
					break // wait for remaining bytes of this DCE/RPC PDU
				}
			}
			off++
			continue
		}
		rawPDU := make([]byte, fragLen)
		copy(rawPDU, buf[off:off+fragLen])
		if pdu.ptype == dcerpcPTypeRequest || pdu.ptype == dcerpcPTypeResponse || pdu.ptype == dcerpcPTypeBind || pdu.ptype == dcerpcPTypeAlterContext {
			pdus = append(pdus, rawPDU)
		}
		off += fragLen
	}
	if off > 0 {
		rem := len(buf) - off
		if rem > 0 {
			copy(buf[:rem], buf[off:])
		}
		s.pipeBuf[dir] = buf[:rem]
	}
	return pdus
}
