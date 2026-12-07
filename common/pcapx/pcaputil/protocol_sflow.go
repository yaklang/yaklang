package pcaputil

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
)

// decodeSFlowV5Wire dissects sFlow v5 datagrams (UDP/6343 or explicit DecodeAs).
// Sampled packet headers and counters are reported telemetry observations;
// they never create captured transport sessions or authenticate the agent.
func decodeSFlowV5Wire(w []byte, maxElements int) (map[string]any, string, error) {
	if len(w) < 28 {
		return nil, "", protocolError(ErrNeedMore, "sFlow v5 header requires at least 28 bytes")
	}
	version := binary.BigEndian.Uint32(w[0:4])
	if version != 5 {
		return nil, "", protocolError(ErrUnsupportedFeature, "sFlow version %d is not selected (supported: 5)", version)
	}
	addrType := binary.BigEndian.Uint32(w[4:8])
	var addrLen int
	switch addrType {
	case 1:
		addrLen = 4
	case 2:
		addrLen = 16
	default:
		return nil, "", protocolError(ErrMalformedMessage, "sFlow v5 invalid agent address type %d", addrType)
	}
	hdrLen := 8 + addrLen + 16
	if len(w) < hdrLen {
		return nil, "", protocolError(ErrNeedMore, "sFlow v5 header truncated (need %d, got %d)", hdrLen, len(w))
	}
	agentIP := net.IP(w[8 : 8+addrLen]).String()
	off := 8 + addrLen
	subAgentID := binary.BigEndian.Uint32(w[off : off+4])
	seqNum := binary.BigEndian.Uint32(w[off+4 : off+8])
	uptime := binary.BigEndian.Uint32(w[off+8 : off+12])
	budget := maxElements
	if budget <= 0 {
		budget = 4096
	}
	numSamples := binary.BigEndian.Uint32(w[off+12 : off+16])
	if uint64(numSamples) > uint64(budget) {
		return nil, "", protocolError(ErrResourceExceeded, "sFlow v5 sample count %d exceeds collection budget", numSamples)
	}

	at := hdrLen
	prealloc := int(min(uint64(numSamples), 64))
	samples := make([]map[string]any, 0, prealloc)
	flowSamples, counterSamples := 0, 0
	var firstSamplingRate uint32
	hasSamplingRate := false

	for i := uint32(0); i < numSamples; i++ {
		if len(w)-at < 8 {
			return nil, "", protocolError(ErrNeedMore, "sFlow v5 sample %d header truncated", i)
		}
		sampleFormat := binary.BigEndian.Uint32(w[at : at+4])
		rawSampleLen := binary.BigEndian.Uint32(w[at+4 : at+8])
		at += 8
		if uint64(rawSampleLen) > uint64(len(w)-at) {
			return nil, "", protocolError(ErrMalformedMessage, "sFlow v5 sample %d length %d exceeds datagram", i, rawSampleLen)
		}
		sampleLen := int(rawSampleLen)
		sdata := w[at : at+sampleLen]
		at += sampleLen
		enterprise := sampleFormat >> 12
		format := sampleFormat & 0x0fff
		sample := map[string]any{
			"Enterprise": enterprise,
			"Format":     format,
			"Length":     uint32(sampleLen),
		}
		if enterprise == 0 {
			switch format {
			case 1, 3: // Flow Sample / Expanded Flow Sample
				expanded := format == 3
				minLen := 32
				if expanded {
					minLen = 44
				}
				if len(sdata) < minLen {
					return nil, "", protocolError(ErrMalformedMessage, "sFlow v5 flow sample truncated")
				}
				flowSamples++
				sample["Kind"] = "flow"
				sample["Sequence Number"] = binary.BigEndian.Uint32(sdata[0:4])
				pos := 4
				if expanded {
					sample["Source ID Type"] = binary.BigEndian.Uint32(sdata[pos : pos+4])
					sample["Source ID Index"] = binary.BigEndian.Uint32(sdata[pos+4 : pos+8])
					pos += 8
				} else {
					srcID := binary.BigEndian.Uint32(sdata[pos : pos+4])
					sample["Source ID Type"] = srcID >> 24
					sample["Source ID Index"] = srcID & 0x00ffffff
					pos += 4
				}
				rate := binary.BigEndian.Uint32(sdata[pos : pos+4])
				if !hasSamplingRate {
					firstSamplingRate = rate
					hasSamplingRate = true
				}
				sample["Sampling Rate"] = rate
				sample["Sample Pool"] = binary.BigEndian.Uint32(sdata[pos+4 : pos+8])
				sample["Drops"] = binary.BigEndian.Uint32(sdata[pos+8 : pos+12])
				pos += 12
				if expanded {
					sample["Input Format"] = binary.BigEndian.Uint32(sdata[pos : pos+4])
					sample["Input Interface"] = binary.BigEndian.Uint32(sdata[pos+4 : pos+8])
					sample["Output Format"] = binary.BigEndian.Uint32(sdata[pos+8 : pos+12])
					sample["Output Interface"] = binary.BigEndian.Uint32(sdata[pos+12 : pos+16])
					pos += 16
				} else {
					sample["Input Interface"] = binary.BigEndian.Uint32(sdata[pos : pos+4])
					sample["Output Interface"] = binary.BigEndian.Uint32(sdata[pos+4 : pos+8])
					pos += 8
				}
				recCount := binary.BigEndian.Uint32(sdata[pos : pos+4])
				pos += 4
				if uint64(recCount) > uint64(budget) {
					return nil, "", protocolError(ErrResourceExceeded, "sFlow v5 flow record count exceeds budget")
				}
				records, err := decodeSFlowFlowRecords(sdata[pos:], recCount)
				if err != nil {
					return nil, "", err
				}
				sample["Flow Records"] = records

			case 2, 4: // Counter Sample / Expanded Counter Sample
				expanded := format == 4
				minLen := 12
				if expanded {
					minLen = 16
				}
				if len(sdata) < minLen {
					return nil, "", protocolError(ErrMalformedMessage, "sFlow v5 counter sample truncated")
				}
				counterSamples++
				sample["Kind"] = "counter"
				sample["Sequence Number"] = binary.BigEndian.Uint32(sdata[0:4])
				pos := 4
				if expanded {
					sample["Source ID Type"] = binary.BigEndian.Uint32(sdata[pos : pos+4])
					sample["Source ID Index"] = binary.BigEndian.Uint32(sdata[pos+4 : pos+8])
					pos += 8
				} else {
					srcID := binary.BigEndian.Uint32(sdata[pos : pos+4])
					sample["Source ID Type"] = srcID >> 24
					sample["Source ID Index"] = srcID & 0x00ffffff
					pos += 4
				}
				recCount := binary.BigEndian.Uint32(sdata[pos : pos+4])
				pos += 4
				if uint64(recCount) > uint64(budget) {
					return nil, "", protocolError(ErrResourceExceeded, "sFlow v5 counter record count exceeds budget")
				}
				records, err := decodeSFlowCounterRecords(sdata[pos:], recCount)
				if err != nil {
					return nil, "", err
				}
				sample["Counter Records"] = records
			default:
				sample["Data"] = bytes.Clone(sdata)
			}
		} else {
			sample["Data"] = bytes.Clone(sdata)
		}
		samples = append(samples, sample)
	}
	if at != len(w) {
		return nil, "", protocolError(ErrMalformedMessage, "sFlow v5 has %d trailing bytes after %d samples", len(w)-at, numSamples)
	}

	fields := map[string]any{
		"Version":         version,
		"Agent Address":   agentIP,
		"Sub-Agent ID":    subAgentID,
		"Sequence Number": seqNum,
		"Uptime":          uptime,
		"Sample Count":    numSamples,
		"Flow Samples":    flowSamples,
		"Counter Samples": counterSamples,
		"Samples":         samples,
		"Observation":     "unverified-sflow-telemetry",
	}
	if hasSamplingRate {
		fields["Sampling Rate"] = firstSamplingRate
	}
	summary := fmt.Sprintf("sFlow v5 · agent=%s seq=%d · %d sample(s) (%d flow, %d counter)",
		agentIP, seqNum, numSamples, flowSamples, counterSamples)
	return fields, summary, nil
}

func decodeSFlowFlowRecords(data []byte, count uint32) ([]map[string]any, error) {
	records := make([]map[string]any, 0, int(min(uint64(count), 32)))
	pos := 0
	for i := uint32(0); i < count; i++ {
		if len(data)-pos < 8 {
			return nil, protocolError(ErrMalformedMessage, "sFlow v5 flow record %d header truncated", i)
		}
		recFmt := binary.BigEndian.Uint32(data[pos : pos+4])
		rawRecLen := binary.BigEndian.Uint32(data[pos+4 : pos+8])
		pos += 8
		if uint64(rawRecLen) > uint64(len(data)-pos) {
			return nil, protocolError(ErrMalformedMessage, "sFlow v5 flow record %d length exceeds sample", i)
		}
		recLen := int(rawRecLen)
		rdata := data[pos : pos+recLen]
		pos += recLen
		ent, fmtID := recFmt>>12, recFmt&0x0fff
		rec := map[string]any{"Enterprise": ent, "Format": fmtID, "Length": uint32(recLen)}
		if ent == 0 {
			switch fmtID {
			case 1: // Raw Packet Header
				if len(rdata) < 16 {
					return nil, protocolError(ErrMalformedMessage, "sFlow v5 raw packet header record truncated")
				}
				rawHdrLen := binary.BigEndian.Uint32(rdata[12:16])
				if uint64(rawHdrLen) > uint64(len(rdata)-16) {
					return nil, protocolError(ErrMalformedMessage, "sFlow v5 raw packet header bytes exceed record")
				}
				hdrLen := int(rawHdrLen)
				rec["Kind"] = "raw-packet-header"
				rec["Header Protocol"] = binary.BigEndian.Uint32(rdata[0:4])
				rec["Frame Length"] = binary.BigEndian.Uint32(rdata[4:8])
				rec["Stripped"] = binary.BigEndian.Uint32(rdata[8:12])
				rec["Header Size"] = rawHdrLen
				rec["Header Bytes"] = bytes.Clone(rdata[16 : 16+hdrLen])
			case 1001: // Extended Switch
				if len(rdata) != 16 {
					return nil, protocolError(ErrMalformedMessage, "sFlow v5 extended switch record must be 16 bytes")
				}
				rec["Kind"] = "extended-switch"
				rec["Src VLAN"] = binary.BigEndian.Uint32(rdata[0:4])
				rec["Src Priority"] = binary.BigEndian.Uint32(rdata[4:8])
				rec["Dst VLAN"] = binary.BigEndian.Uint32(rdata[8:12])
				rec["Dst Priority"] = binary.BigEndian.Uint32(rdata[12:16])
			case 1002: // Extended Router
				if len(rdata) < 16 {
					return nil, protocolError(ErrMalformedMessage, "sFlow v5 extended router record truncated")
				}
				rec["Kind"] = "extended-router"
				addrType := binary.BigEndian.Uint32(rdata[0:4])
				switch addrType {
				case 1:
					if len(rdata) < 16 {
						return nil, protocolError(ErrMalformedMessage, "sFlow v5 extended router IPv4 truncated")
					}
					rec["Next Hop"] = net.IP(rdata[4:8]).String()
					rec["Src Mask Len"] = binary.BigEndian.Uint32(rdata[8:12])
					rec["Dst Mask Len"] = binary.BigEndian.Uint32(rdata[12:16])
				case 2:
					if len(rdata) < 28 {
						return nil, protocolError(ErrMalformedMessage, "sFlow v5 extended router IPv6 truncated")
					}
					rec["Next Hop"] = net.IP(rdata[4:20]).String()
					rec["Src Mask Len"] = binary.BigEndian.Uint32(rdata[20:24])
					rec["Dst Mask Len"] = binary.BigEndian.Uint32(rdata[24:28])
				}
			default:
				rec["Data"] = bytes.Clone(rdata)
			}
		} else {
			rec["Data"] = bytes.Clone(rdata)
		}
		records = append(records, rec)
	}
	return records, nil
}

func decodeSFlowCounterRecords(data []byte, count uint32) ([]map[string]any, error) {
	records := make([]map[string]any, 0, int(min(uint64(count), 32)))
	pos := 0
	for i := uint32(0); i < count; i++ {
		if len(data)-pos < 8 {
			return nil, protocolError(ErrMalformedMessage, "sFlow v5 counter record %d header truncated", i)
		}
		recFmt := binary.BigEndian.Uint32(data[pos : pos+4])
		rawRecLen := binary.BigEndian.Uint32(data[pos+4 : pos+8])
		pos += 8
		if uint64(rawRecLen) > uint64(len(data)-pos) {
			return nil, protocolError(ErrMalformedMessage, "sFlow v5 counter record %d length exceeds sample", i)
		}
		recLen := int(rawRecLen)
		rdata := data[pos : pos+recLen]
		pos += recLen
		ent, fmtID := recFmt>>12, recFmt&0x0fff
		rec := map[string]any{"Enterprise": ent, "Format": fmtID, "Length": uint32(recLen)}
		if ent == 0 && fmtID == 1 && len(rdata) >= 88 {
			// Generic Interface Counters (RFC 2233 / sFlow v5)
			rec["Kind"] = "generic-interface-counters"
			rec["ifIndex"] = binary.BigEndian.Uint32(rdata[0:4])
			rec["ifType"] = binary.BigEndian.Uint32(rdata[4:8])
			rec["ifSpeed"] = binary.BigEndian.Uint64(rdata[8:16])
			rec["ifDirection"] = binary.BigEndian.Uint32(rdata[16:20])
			rec["ifStatus"] = binary.BigEndian.Uint32(rdata[20:24])
			rec["ifInOctets"] = binary.BigEndian.Uint64(rdata[24:32])
			rec["ifInUcastPkts"] = binary.BigEndian.Uint32(rdata[32:36])
			rec["ifInErrors"] = binary.BigEndian.Uint32(rdata[48:52])
			rec["ifOutOctets"] = binary.BigEndian.Uint64(rdata[56:64])
			rec["ifOutUcastPkts"] = binary.BigEndian.Uint32(rdata[64:68])
			rec["ifOutErrors"] = binary.BigEndian.Uint32(rdata[80:84])
		} else {
			rec["Data"] = bytes.Clone(rdata)
		}
		records = append(records, rec)
	}
	return records, nil
}

func (a *binParser) decodeSFlowDatagram(e *ProtocolEvent, w []byte, src, dst uint16, explicit string) bool {
	if e == nil {
		return false
	}
	selected := explicit == "sflow"
	if !selected && (explicit != "" || (src != 6343 && dst != 6343) || len(w) < 28 || binary.BigEndian.Uint32(w[0:4]) != 5) {
		return false
	}
	fields, summary, err := decodeSFlowV5Wire(w, a.budget.MaxCollectionElements)
	if err != nil && !selected {
		return false
	}
	e.Protocol, e.Rule, e.Entry = "sflow", "sflow", "SFlowV5Fields"
	e.Profile, e.Admission, e.Completeness = "sflow-v5-udp-telemetry", "complete-sflow-v5-grammar-and-service-hint", "message"
	if selected {
		e.Admission = "explicit-decode-as"
	}
	e.FlowID, e.ResponseTo, e.TransactionID, e.Direction = 0, 0, 0, 0
	e.nativeNetFlowObservation, e.nativeSessionMessage = true, true
	if fields != nil {
		e.Session = fields
		e.semanticFields = cloneSession(fields)
		e.semanticSession = cloneSession(fields)
	}
	a.finishProtocolDatagram(e, w, nil, err)
	if err != nil {
		e.Completeness = e.Status
	} else {
		e.Summary = summary
	}
	return true
}
