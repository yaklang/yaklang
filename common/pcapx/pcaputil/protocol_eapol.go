package pcaputil

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"unicode/utf8"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
)

func eapolPacketTypeName(t uint8) string {
	switch t {
	case 0:
		return "EAP-Packet"
	case 1:
		return "EAPOL-Start"
	case 2:
		return "EAPOL-Logoff"
	case 3:
		return "EAPOL-Key"
	case 4:
		return "EAPOL-Encapsulated-ASF-Alert"
	case 5:
		return "EAPOL-MKA"
	case 6:
		return "EAPOL-Announcement-Generic"
	case 7:
		return "EAPOL-Announcement-Specific"
	case 8:
		return "EAPOL-Announcement-Req"
	default:
		return fmt.Sprintf("Type(%d)", t)
	}
}

func eapCodeName(code uint8) string {
	switch code {
	case 1:
		return "Request"
	case 2:
		return "Response"
	case 3:
		return "Success"
	case 4:
		return "Failure"
	default:
		return fmt.Sprintf("Code(%d)", code)
	}
}

func eapMethodName(t uint8) string {
	switch t {
	case 1:
		return "Identity"
	case 2:
		return "Notification"
	case 3:
		return "NAK"
	case 4:
		return "MD5-Challenge"
	case 5:
		return "OTP"
	case 6:
		return "GTC"
	case 13:
		return "EAP-TLS"
	case 17:
		return "LEAP"
	case 18:
		return "EAP-SIM"
	case 21:
		return "EAP-TTLS"
	case 23:
		return "EAP-AKA"
	case 25:
		return "PEAP"
	case 26:
		return "EAP-MSCHAPv2"
	case 43:
		return "EAP-FAST"
	case 50:
		return "EAP-AKA'"
	default:
		return fmt.Sprintf("Method(%d)", t)
	}
}

func eapolKeyHandshakeLabel(pairwise, install, ack, mic, secure bool, keyDataLen uint16) string {
	if pairwise {
		switch {
		case ack && !mic && !install && !secure:
			return "Message 1 of 4"
		case !ack && mic && !install && !secure && keyDataLen > 0:
			return "Message 2 of 4"
		case ack && mic && install && secure:
			return "Message 3 of 4"
		case !ack && mic && !install && secure && keyDataLen == 0:
			return "Message 4 of 4"
		}
		return "Pairwise Key"
	}
	if ack && mic && secure {
		return "Group Key Message 1 of 2"
	}
	if !ack && mic && secure {
		return "Group Key Message 2 of 2"
	}
	return "Group Key"
}

// decodeEAPOLWire dissects IEEE 802.1X EAPOL frames (EtherType 0x888E),
// including EAP-Packet (Request/Response/Success/Failure) and WPA/WPA2/WPA3
// EAPOL-Key descriptors. Observed MICs and nonces are never verified.
func decodeEAPOLWire(w []byte) (map[string]any, string, error) {
	if len(w) < 4 {
		return nil, "", protocolError(ErrNeedMore, "EAPOL header requires 4 bytes")
	}
	version := w[0]
	if version == 0 || version > 3 {
		return nil, "", protocolError(ErrUnsupportedFeature, "EAPOL protocol version %d is not selected (supported: 1..3)", version)
	}
	pktType := w[1]
	bodyLen := int(binary.BigEndian.Uint16(w[2:4]))
	if 4+bodyLen > len(w) {
		return nil, "", protocolError(ErrNeedMore, "EAPOL body requires %d bytes, only %d captured", bodyLen, len(w)-4)
	}
	body := w[4 : 4+bodyLen]
	typeName := eapolPacketTypeName(pktType)
	fields := map[string]any{
		"Version":     version,
		"Type":        pktType,
		"Packet Name": typeName,
		"Body Length": uint16(bodyLen),
		"Observation": "unverified-eapol",
	}
	if len(w) > 4+bodyLen {
		fields["Ethernet Trailer"] = bytes.Clone(w[4+bodyLen:])
	}

	summary := fmt.Sprintf("EAPOL v%d %s", version, typeName)

	switch pktType {
	case 0: // EAP-Packet
		if bodyLen < 4 {
			return nil, "", protocolError(ErrMalformedMessage, "EAPOL EAP-Packet body requires at least 4 bytes")
		}
		code := body[0]
		id := body[1]
		eapLen := int(binary.BigEndian.Uint16(body[2:4]))
		if eapLen < 4 || eapLen > bodyLen {
			return nil, "", protocolError(ErrMalformedMessage, "EAP length %d is outside EAPOL body (%d)", eapLen, bodyLen)
		}
		eap := map[string]any{
			"Code":      code,
			"Code Name": eapCodeName(code),
			"ID":        id,
			"Length":    uint16(eapLen),
		}
		summary = fmt.Sprintf("EAP %s · id=%d", eapCodeName(code), id)
		if (code == 1 || code == 2) && eapLen >= 5 {
			method := body[4]
			methodName := eapMethodName(method)
			eap["Type"] = method
			eap["Type Name"] = methodName
			typeData := body[5:eapLen]
			summary = fmt.Sprintf("EAP %s %s · id=%d", eapCodeName(code), methodName, id)
			switch method {
			case 1: // Identity
				if len(typeData) > 0 && utf8.Valid(typeData) {
					eap["Identity"] = string(typeData)
					summary += fmt.Sprintf(" · %s", string(typeData))
				} else if len(typeData) > 0 {
					eap["Type Data"] = bytes.Clone(typeData)
				}
			case 2: // Notification
				if len(typeData) > 0 && utf8.Valid(typeData) {
					eap["Notification"] = string(typeData)
				} else if len(typeData) > 0 {
					eap["Type Data"] = bytes.Clone(typeData)
				}
			case 3: // NAK
				desired := make([]uint8, len(typeData))
				copy(desired, typeData)
				eap["Desired Auth Types"] = desired
			default:
				if len(typeData) > 0 {
					eap["Type Data"] = bytes.Clone(typeData)
				}
			}
		} else if (code == 3 || code == 4) && eapLen != 4 {
			return nil, "", protocolError(ErrMalformedMessage, "EAP %s must have length 4, got %d", eapCodeName(code), eapLen)
		}
		fields["EAP"] = eap

	case 1, 2: // EAPOL-Start / EAPOL-Logoff
		if bodyLen != 0 {
			fields["Body"] = bytes.Clone(body)
		}

	case 3: // EAPOL-Key
		if bodyLen < 1 {
			return nil, "", protocolError(ErrMalformedMessage, "EAPOL-Key body requires descriptor type")
		}
		descType := body[0]
		keyDes := map[string]any{"Descriptor Type": descType}
		switch descType {
		case 2:
			keyDes["Descriptor Name"] = "EAPOL RSN Key (WPA2/WPA3)"
		case 254:
			keyDes["Descriptor Name"] = "EAPOL WPA Key"
		case 1:
			keyDes["Descriptor Name"] = "RC4 Key Descriptor"
		default:
			keyDes["Descriptor Name"] = fmt.Sprintf("Descriptor(%d)", descType)
		}
		if descType == 2 || descType == 254 {
			if bodyLen < 95 {
				return nil, "", protocolError(ErrNeedMore, "EAPOL-Key RSN/WPA descriptor requires at least 95 bytes, got %d", bodyLen)
			}
			keyInfo := binary.BigEndian.Uint16(body[1:3])
			keyLen := binary.BigEndian.Uint16(body[3:5])
			replay := binary.BigEndian.Uint64(body[5:13])
			keyDataLen := binary.BigEndian.Uint16(body[93:95])
			if 95+int(keyDataLen) > bodyLen {
				return nil, "", protocolError(ErrMalformedMessage, "EAPOL-Key data length %d exceeds body length %d", keyDataLen, bodyLen-95)
			}
			pairwise := keyInfo&0x0008 != 0
			install := keyInfo&0x0040 != 0
			ack := keyInfo&0x0080 != 0
			mic := keyInfo&0x0100 != 0
			secure := keyInfo&0x0200 != 0
			errBit := keyInfo&0x0400 != 0
			reqBit := keyInfo&0x0800 != 0
			encrypted := keyInfo&0x1000 != 0
			smk := keyInfo&0x2000 != 0
			hsMsg := eapolKeyHandshakeLabel(pairwise, install, ack, mic, secure, keyDataLen)

			keyDes["Key Information"] = keyInfo
			keyDes["Key Descriptor Version"] = uint8(keyInfo & 0x0007)
			keyDes["Key Type"] = map[bool]string{true: "Pairwise", false: "Group"}[pairwise]
			keyDes["Install"] = install
			keyDes["Key ACK"] = ack
			keyDes["Key MIC Flag"] = mic
			keyDes["Secure"] = secure
			keyDes["Error"] = errBit
			keyDes["Request"] = reqBit
			keyDes["Encrypted Key Data"] = encrypted
			keyDes["SMK Message"] = smk
			keyDes["Key Length"] = keyLen
			keyDes["Replay Counter"] = replay
			keyDes["Key Nonce"] = bytes.Clone(body[13:45])
			keyDes["Key IV"] = bytes.Clone(body[45:61])
			keyDes["Key RSC"] = bytes.Clone(body[61:69])
			keyDes["Key ID"] = bytes.Clone(body[69:77])
			keyDes["Key MIC"] = bytes.Clone(body[77:93])
			keyDes["Key Data Length"] = keyDataLen
			keyDes["Handshake Message"] = hsMsg
			keyDes["MIC Verified"] = false
			if keyDataLen > 0 {
				keyDes["Key Data"] = bytes.Clone(body[95 : 95+int(keyDataLen)])
			}
			summary = fmt.Sprintf("EAPOL-Key (%s) · replay=%d", hsMsg, replay)
		} else if bodyLen > 1 {
			keyDes["Body"] = bytes.Clone(body[1:])
		}
		fields["Key Descriptor"] = keyDes

	default:
		if bodyLen > 0 {
			fields["Body"] = bytes.Clone(body)
		}
	}

	return fields, summary, nil
}

func (a *binParser) decodeEAPOLEthernet(eth *layers.Ethernet, w []byte, evidence captureEvidence, ci gopacket.CaptureInfo) {
	e := &ProtocolEvent{
		Timestamp:            ci.Timestamp,
		Transport:            "ethernet",
		Protocol:             "eapol",
		Rule:                 "eapol",
		Entry:                "EAPOLFields",
		Profile:              "eapol-8021x-wire",
		Admission:            "ether-type-0x888e-and-complete-eapol-grammar",
		Source:               eth.SrcMAC.String(),
		Destination:          eth.DstMAC.String(),
		Domain:               evidence.Ref.Domain,
		Length:               len(w),
		SourceBytes:          networkObservationSource(evidence),
		Completeness:         "message",
		nativeSessionMessage: true,
	}
	limit := min(a.budget.MaxFrameBytes, a.config.MaxMessageBytes)
	if ci.CaptureLength < ci.Length {
		e.Completeness = "incomplete"
		a.finishProtocolDatagram(e, nil, nil, protocolError(ErrNeedMore, "EAPOL capture does not contain the complete Ethernet frame"))
		a.emit(e)
		return
	}
	if len(w) > limit {
		e.Completeness = "limited"
		a.finishProtocolDatagram(e, nil, nil, protocolError(ErrResourceExceeded, "EAPOL frame exceeds parser byte budget"))
		a.messageBytes.Add(uint64(len(w)))
		a.limited.Add(uint64(len(w)))
		a.emit(e)
		return
	}
	fields, summary, err := decodeEAPOLWire(w)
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
	a.emit(e)
}
