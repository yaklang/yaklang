package engine

import (
	"fmt"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
	"github.com/yaklang/yaklang/common/suricata/match"
	"github.com/yaklang/yaklang/common/suricata/state"
)

type flowTag struct {
	plan      *CompiledRulePlan
	remaining uint64
	expiresAt time.Time
	unit      string
}

type flowRuntime struct {
	mu sync.Mutex

	transport       uint8
	clientDirection int
	synDirection    int
	synSequence     uint32
	synAckSequence  uint32
	synSeen         bool
	synAckSeen      bool
	established     bool
	roleConfirmed   bool
	closed          bool
	incomplete      bool
	stream          [2][]byte
	streamOverflow  [2]bool
	streamCursor      map[ruleDirection]int
	streamOnceMatched map[ruleDirection]bool
	tcpLiterals       [2]tcpLiteralCandidates
	tcpMissingLit     [2]map[int]tcpMissingLitState
	tcpMissingReloads [2]uint64
	packetMatches     [2]map[*CompiledRulePlan]*gopacket.PacketMetadata
	tlsMatched       map[ruleDirection]bool
	tlsHandshakeDone [2]bool
	tlsPlaintextEnd  [2]int
	tlsDoneReloads   [2]uint64
	tlsDoneStateVer  [2]uint64
	stateMutations   uint64
	appProto         string
	httpNextOffset     [2]int
	httpPendingHead    [2][]bool
	httpPendingConnect bool
	httpConnectDir     int
	httpTunneled       bool
	socks5Tunneled     bool
	httpTunnelOffset   [2]int
	httpReqQueue       []*match.HTTPBufferProvider
	tlsHandshake       [2]*match.TLSBufferProvider
	tlsTxDoneReloads   uint64
	tlsTxDoneStateVer  uint64
	h2Confirmed        bool
	h2Decoders         [2]*match.HTTP2StreamDecoder
	dnsNextOffset      [2]int
	lastStreamPacket [2]gopacket.Packet
	lastStreamData   [2][]byte
	lastStreamTime   [2]time.Time
	lastStreamRefs   [2][]pcaputil.PacketReference
	dcerpcBindings     map[uint16]match.DCERPCBinding
	smbTracker         *match.SMBStreamTracker
	smbStreamOffset    [2]int
	dcerpcStreamOffset [2]int
	dcerpcState        match.DCERPCFlowState
	tags            []flowTag

	// flow.age / flow.pkts / flow.bytes runtime counters updated per normalized packet.
	firstSeen time.Time
	pktCount  [2]uint64
	byteCount [2]uint64

	// tcpPacketBytes counts unique TCP payload bytes by sequence number. It
	// backs stream_size for tcp-pkt rules, where stream frames arrive after the
	// packet event that triggered the rule.
	tcpPacketBytes [2]uint64
	tcpNextSeq     [2]uint32
	tcpSeqKnown    [2]bool

	// UDP pseudo-flow state. udpTuple and snapshot are immutable. The engine
	// updates lastSeenUnix atomically so cleanup can select expired flows
	// without acquiring any per-flow lock.
	seenDirections [2]bool
	lastSeenUnix   atomic.Int64
	udpTuple       udpTupleKey
	snapshot       FlowSnapshot
}

type ruleDirection struct {
	gid       int
	sid       int
	direction int
}

type tcpMissingLitState struct {
	litIdx     uint16
	checkedLen int
}

func (f *flowRuntime) observeTCP(direction int, tcp *layers.TCP) {
	if tcp == nil {
		return
	}
	f.observeTCPBytes(direction, tcp)
	if tcp.SYN && !tcp.ACK {
		if !f.synSeen {
			f.synDirection = direction
			f.synSequence = tcp.Seq
			f.synSeen = true
			f.roleConfirmed = true
		}
		return
	}
	if f.synSeen && tcp.SYN && tcp.ACK && direction != f.synDirection && tcp.Ack == f.synSequence+1 {
		f.synAckSequence = tcp.Seq
		f.synAckSeen = true
		return
	}
	if f.synSeen && f.synAckSeen && tcp.ACK && !tcp.SYN && direction == f.synDirection && tcp.Ack == f.synAckSequence+1 {
		f.established = true
	}
}

// observeProtocolEvent bridges structured protocol state decoded by pcaputil
// (such as DCE/RPC presentation context bindings across SMB/TCP fragments)
// into per-flow Suricata rule evaluation.
func (f *flowRuntime) observeProtocolEvent(ev *pcaputil.ProtocolEvent) {
	if f == nil || ev == nil || ev.Protocol != "dcerpc" || len(ev.Fields) == 0 {
		return
	}
	const maxBindingsPerFlow = 64
	record := func(ctxID uint16, abstractHex string, major, minor uint16) {
		if abstractHex == "" {
			return
		}
		uuid, ok := match.DecodeDCERPCAbstractSyntaxHex(abstractHex)
		if !ok {
			return
		}
		if f.dcerpcBindings == nil {
			f.dcerpcBindings = make(map[uint16]match.DCERPCBinding, 4)
		}
		if _, exists := f.dcerpcBindings[ctxID]; !exists && len(f.dcerpcBindings) >= maxBindingsPerFlow {
			return
		}
		b := match.DCERPCBinding{
			UUID:         uuid,
			VersionMajor: major,
			VersionMinor: minor,
		}
		f.dcerpcBindings[ctxID] = b
		if f.dcerpcState.Bindings == nil {
			f.dcerpcState.Bindings = make(map[uint16]match.DCERPCBinding, 4)
		}
		if _, exists := f.dcerpcState.Bindings[ctxID]; exists || len(f.dcerpcState.Bindings) < maxBindingsPerFlow {
			f.dcerpcState.Bindings[ctxID] = b
		}
	}
	toUint16 := func(v any) (uint16, bool) {
		switch n := v.(type) {
		case uint16:
			return n, true
		case int:
			if n >= 0 && n <= 0xffff {
				return uint16(n), true
			}
		case int64:
			if n >= 0 && n <= 0xffff {
				return uint16(n), true
			}
		case uint64:
			if n <= 0xffff {
				return uint16(n), true
			}
		case float64:
			if n >= 0 && n <= 0xffff {
				return uint16(n), true
			}
		}
		return 0, false
	}

	if ctxID, ok := toUint16(ev.Fields["Context ID"]); ok {
		if hexStr, ok := ev.Fields["Abstract Syntax"].(string); ok {
			maj, _ := toUint16(ev.Fields["Interface Version Major"])
			min, _ := toUint16(ev.Fields["Interface Version Minor"])
			record(ctxID, hexStr, maj, min)
		}
	}
	if list, ok := ev.Fields["Presentation Contexts"].([]map[string]any); ok {
		for _, item := range list {
			ctxID, ok := toUint16(item["Context ID"])
			if !ok {
				continue
			}
			hexStr, _ := item["Abstract Syntax"].(string)
			maj, _ := toUint16(item["Interface Version Major"])
			min, _ := toUint16(item["Interface Version Minor"])
			record(ctxID, hexStr, maj, min)
		}
	}
}

func (f *flowRuntime) observeTCPBytes(direction int, tcp *layers.TCP) {
	if tcp == nil || direction < 0 || direction > 1 {
		return
	}
	payload := tcp.Payload
	if tcp.SYN {
		next := tcp.Seq + 1
		f.tcpNextSeq[direction] = next
		f.tcpSeqKnown[direction] = true
		if len(payload) > 0 {
			f.tcpPacketBytes[direction] += uint64(len(payload))
			f.tcpNextSeq[direction] = next + uint32(len(payload))
		}
		if tcp.FIN {
			f.tcpNextSeq[direction]++
		}
		return
	}
	if len(payload) == 0 {
		if tcp.FIN && f.tcpSeqKnown[direction] && int32(tcp.Seq-f.tcpNextSeq[direction]) >= 0 {
			f.tcpNextSeq[direction] = tcp.Seq + 1
		}
		return
	}
	if !f.tcpSeqKnown[direction] {
		f.tcpNextSeq[direction] = tcp.Seq
		f.tcpSeqKnown[direction] = true
	}
	next := f.tcpNextSeq[direction]
	if int32(tcp.Seq-next) >= 0 {
		f.tcpPacketBytes[direction] += uint64(len(payload))
		f.tcpNextSeq[direction] = tcp.Seq + uint32(len(payload))
		if tcp.FIN {
			f.tcpNextSeq[direction]++
		}
		return
	}
	end := tcp.Seq + uint32(len(payload))
	if overlap := int32(end - next); overlap > 0 {
		f.tcpPacketBytes[direction] += uint64(overlap)
		f.tcpNextSeq[direction] = end
	}
	if tcp.FIN && int32(end+1-f.tcpNextSeq[direction]) > 0 {
		f.tcpNextSeq[direction] = end + 1
	}
}

func (f *flowRuntime) clientDirectionIndex() int {
	if f.transport == uint8(layers.IPProtocolUDP) {
		return f.clientDirection
	}
	return f.synDirection
}

func (f *flowRuntime) observeFlowPacket(direction int, wireBytes int, ts time.Time) {
	if f == nil || direction < 0 || direction > 1 {
		return
	}
	if f.firstSeen.IsZero() && !ts.IsZero() {
		f.firstSeen = ts
	}
	f.pktCount[direction]++
	if wireBytes > 0 {
		f.byteCount[direction] += uint64(wireBytes)
	}
}

func (f *flowRuntime) toServer(direction int) (bool, bool) {
	if !f.roleConfirmed {
		return false, false
	}
	if f.transport == uint8(layers.IPProtocolUDP) {
		return direction == f.clientDirection, true
	}
	return direction == f.synDirection, true
}

func (f *flowRuntime) observeUDP(direction int) {
	if direction < 0 || direction > 1 {
		return
	}
	if !f.roleConfirmed {
		f.clientDirection = 0
		f.roleConfirmed = true
	}
	f.seenDirections[direction] = true
	f.established = f.seenDirections[0] && f.seenDirections[1]
}

func socks5AddressPayloadLen(b []byte) (int, bool) {
	if len(b) < 4 {
		return 0, false
	}
	switch b[3] {
	case 0x01: // IPv4 + port
		if len(b) < 10 {
			return 0, false
		}
		return 10, true
	case 0x03: // 1-byte domain len + domain + port
		if len(b) < 5 {
			return 0, false
		}
		dLen := int(b[4])
		if dLen == 0 || len(b) < 5+dLen+2 {
			return 0, false
		}
		return 5 + dLen + 2, true
	case 0x04: // IPv6 + port
		if len(b) < 22 {
			return 0, false
		}
		return 22, true
	default:
		return 0, false
	}
}

func parseSOCKS5ClientPrefix(cStream []byte, method byte) (int, bool) {
	if len(cStream) < 3 || cStream[0] != 0x05 {
		return 0, false
	}
	nMethods := int(cStream[1])
	if nMethods < 1 || nMethods > 16 || len(cStream) < 2+nMethods {
		return 0, false
	}
	cOff := 2 + nMethods
	if method == 0x02 {
		// RFC 1929 username/password subnegotiation: 0x01 ulen uname plen passwd
		if len(cStream) < cOff+2 || cStream[cOff] != 0x01 {
			return 0, false
		}
		uLen := int(cStream[cOff+1])
		if len(cStream) < cOff+2+uLen+1 {
			return 0, false
		}
		pLen := int(cStream[cOff+2+uLen])
		cOff += 2 + uLen + 1 + pLen
	}
	if len(cStream) < cOff+4 || cStream[cOff] != 0x05 || cStream[cOff+1] != 0x01 || cStream[cOff+2] != 0x00 {
		return 0, false
	}
	reqLen, ok := socks5AddressPayloadLen(cStream[cOff:])
	if !ok {
		return 0, false
	}
	return cOff + reqLen, true
}

func parseSOCKS5ServerPrefix(sStream []byte) (method byte, sOff int, ok bool) {
	if len(sStream) < 2 || sStream[0] != 0x05 {
		return 0, 0, false
	}
	method = sStream[1]
	sOff = 2
	switch method {
	case 0x00:
	case 0x02:
		if len(sStream) < 4 || sStream[2] != 0x01 || sStream[3] != 0x00 {
			return 0, 0, false
		}
		sOff = 4
	default:
		return 0, 0, false
	}
	if len(sStream) < sOff+4 || sStream[sOff] != 0x05 || sStream[sOff+1] != 0x00 || sStream[sOff+2] != 0x00 {
		return 0, 0, false
	}
	repLen, ok := socks5AddressPayloadLen(sStream[sOff:])
	if !ok {
		return 0, 0, false
	}
	return method, sOff + repLen, true
}

// observeSOCKS5Tunnel detects completed SOCKS5 CONNECT handshakes and advances
// per-direction tunnel offsets so inner TLS and HTTP streams are inspected.
func observeSOCKS5Tunnel(flow *flowRuntime) {
	if flow == nil || flow.httpTunneled || flow.socks5Tunneled || flow.httpNextOffset[0] > 0 || flow.httpNextOffset[1] > 0 {
		return
	}
	tryPair := func(cDir, sDir int) bool {
		method, sOff, ok := parseSOCKS5ServerPrefix(flow.stream[sDir])
		if !ok {
			return false
		}
		cOff, ok := parseSOCKS5ClientPrefix(flow.stream[cDir], method)
		if !ok {
			return false
		}
		flow.httpTunneled = true
		flow.socks5Tunneled = true
		flow.httpTunnelOffset[cDir] = cOff
		flow.httpTunnelOffset[sDir] = sOff
		flow.httpNextOffset[cDir] = max(flow.httpNextOffset[cDir], cOff)
		flow.httpNextOffset[sDir] = max(flow.httpNextOffset[sDir], sOff)
		return true
	}
	if flow.roleConfirmed {
		tryPair(flow.synDirection, 1-flow.synDirection)
		return
	}
	if !tryPair(0, 1) {
		tryPair(1, 0)
	}
}

func stateFlowKey(epoch uint64, flow FlowSnapshot) (state.FlowKey, error) {
	first := netip.AddrPortFrom(flow.First.Address, flow.First.Port)
	second := netip.AddrPortFrom(flow.Second.Address, flow.Second.Port)
	if !first.IsValid() || !second.IsValid() || flow.Key.Generation == 0 {
		return state.FlowKey{}, fmt.Errorf("invalid flow snapshot")
	}
	protocol := flow.IPProtocol
	if protocol == 0 {
		protocol = uint8(layers.IPProtocolTCP)
	}
	return state.NewFlowKey(epoch, stateCaptureDomain(flow.Key.Domain), flow.Key.Generation, protocol, first, second), nil
}

func stateCaptureDomain(domain pcaputil.CaptureDomain) state.CaptureDomain {
	return state.CaptureDomain{
		Sensor:    domain.Encapsulation,
		Interface: strconv.Itoa(domain.Interface),
		ID:        uint64(domain.Section),
	}
}
