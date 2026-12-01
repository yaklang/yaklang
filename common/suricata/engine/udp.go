package engine

import (
	"bytes"
	"net/netip"
	"time"

	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
)

// udpTupleKey identifies one UDP pseudo-flow independent of packet direction.
type udpTupleKey struct {
	Domain pcaputil.CaptureDomain
	A      string
	B      string
}

func canonicalUDPTuple(domain pcaputil.CaptureDomain, first, second netip.AddrPort) udpTupleKey {
	a, b := first.String(), second.String()
	if a > b {
		a, b = b, a
	}
	return udpTupleKey{Domain: domain, A: a, B: b}
}

// attachUDPFlow turns a normalized UDP packet into a stable pseudo-flow. The
// first observed endpoint pair defines packet direction; DNS QR identifies the
// semantic client direction, while other UDP traffic keeps the first-packet
// fallback. Reverse packets reuse the same FlowKey and set direction 1. It
// reports true when the flow table capacity was reached and a new UDP flow
// could not be tracked.
func (e *StatefulEngine) attachUDPFlow(event InspectionEvent) (InspectionEvent, bool) {
	if event.View != ViewNormalizedPacket || event.Packet == nil || event.Flow.Key.Generation != 0 {
		return event, false
	}
	udp, ok := event.Packet.Layer(layers.LayerTypeUDP).(*layers.UDP)
	if !ok {
		return event, false
	}

	var src, dst netip.Addr
	var ipv4, ipv6 bool
	switch network := event.Packet.NetworkLayer().(type) {
	case *layers.IPv4:
		src, _ = netip.AddrFromSlice(network.SrcIP)
		dst, _ = netip.AddrFromSlice(network.DstIP)
		ipv4 = true
	case *layers.IPv6:
		src, _ = netip.AddrFromSlice(network.SrcIP)
		dst, _ = netip.AddrFromSlice(network.DstIP)
		ipv6 = true
	default:
		return event, false
	}
	src, dst = src.Unmap(), dst.Unmap()
	if !src.IsValid() || !dst.IsValid() {
		return event, false
	}

	srcPort, dstPort := uint16(udp.SrcPort), uint16(udp.DstPort)
	first := netip.AddrPortFrom(src, srcPort)
	second := netip.AddrPortFrom(dst, dstPort)
	domain := eventUDPDomain(event)
	tuple := canonicalUDPTuple(domain, first, second)
	now := eventTime(event)

	e.flowsMu.Lock()
	key, exists := e.udpIndex[tuple]
	var flow *flowRuntime
	if exists {
		flow = e.flows[key]
	}
	if flow == nil && len(e.flows) >= e.maxFlows && !e.nextUDPExpiry.IsZero() && now.After(e.nextUDPExpiry) {
		e.flowsMu.Unlock()
		e.cleanupUDPFlows(now)
		e.flowsMu.Lock()
		if key, exists = e.udpIndex[tuple]; exists {
			flow = e.flows[key]
		}
	}
	if flow == nil && len(e.flows) >= e.maxFlows && len(e.udpIndex) > max(1, e.maxFlows/2) {
		e.flowsMu.Unlock()
		if e.evictOneUnestablishedUDP() {
			e.flowsMu.Lock()
			if key, exists = e.udpIndex[tuple]; exists {
				flow = e.flows[key]
			}
		} else {
			e.flowsMu.Lock()
		}
	}
	if flow == nil {
		if len(e.flows) >= e.maxFlows {
			e.flowsMu.Unlock()
			return event, true
		}
		key = FlowKey{Domain: domain, Generation: e.udpGeneration.Add(1)}
		flow = &flowRuntime{
			transport:       uint8(layers.IPProtocolUDP),
			clientDirection: udpClientDirection(event, udp),
			roleConfirmed:   true,
			udpTuple:        tuple,
			streamCursor:    make(map[ruleDirection]int),
			snapshot: FlowSnapshot{
				Key:        key,
				First:      Endpoint{Address: src, Port: srcPort},
				Second:     Endpoint{Address: dst, Port: dstPort},
				IPv4:       ipv4,
				IPv6:       ipv6,
				IPProtocol: uint8(layers.IPProtocolUDP),
			},
		}
		e.flows[key] = flow
		e.udpIndex[tuple] = key
		e.udpOrder = append(e.udpOrder, key)
		if len(e.udpOrder) > e.maxFlows*2 {
			compacted := e.udpOrder[:0]
			for _, candidate := range e.udpOrder {
				if _, ok := e.flows[candidate]; ok {
					compacted = append(compacted, candidate)
				}
			}
			e.udpOrder = compacted
		}
	}
	if now.After(flow.lastSeen) {
		flow.lastSeen = now
		expiresAt := now.Add(e.udpTimeout)
		if e.nextUDPExpiry.IsZero() || expiresAt.Before(e.nextUDPExpiry) {
			e.nextUDPExpiry = expiresAt
		}
	}
	e.flowsMu.Unlock()

	direction := 0
	if src == flow.snapshot.Second.Address && srcPort == flow.snapshot.Second.Port &&
		dst == flow.snapshot.First.Address && dstPort == flow.snapshot.First.Port {
		direction = 1
	}
	flow.mu.Lock()
	if !flow.closed {
		flow.observeUDP(direction)
	}
	flow.mu.Unlock()

	event.Flow = flow.snapshot
	event.Direction = direction
	return event, false
}

func udpClientDirection(event InspectionEvent, udp *layers.UDP) int {
	layer := event.Packet.Layer(layers.LayerTypeDNS)
	dns, ok := layer.(*layers.DNS)
	if !ok || !bytes.Equal(dns.LayerContents(), udp.Payload) {
		return 0
	}
	if dns.QR {
		return 1
	}
	return 0
}

func eventUDPDomain(event InspectionEvent) pcaputil.CaptureDomain {
	for _, reference := range event.References {
		return reference.Domain
	}
	return event.Flow.Key.Domain
}

// cleanupUDPFlows removes idle UDP pseudo-flows and their state-store entries.
func (e *StatefulEngine) cleanupUDPFlows(now time.Time) {
	cutoff := now.Add(-e.udpTimeout)
	e.flowsMu.Lock()
	if e.nextUDPExpiry.IsZero() || !now.After(e.nextUDPExpiry) {
		e.flowsMu.Unlock()
		return
	}
	e.nextUDPExpiry = time.Time{}
	var expired []*flowRuntime
	for _, key := range e.udpIndex {
		flow := e.flows[key]
		if flow == nil || flow.lastSeen.IsZero() {
			continue
		}
		if flow.lastSeen.Before(cutoff) {
			expired = append(expired, flow)
			continue
		}
		expiresAt := flow.lastSeen.Add(e.udpTimeout)
		if e.nextUDPExpiry.IsZero() || expiresAt.Before(e.nextUDPExpiry) {
			e.nextUDPExpiry = expiresAt
		}
	}
	e.flowsMu.Unlock()

	for _, flow := range expired {
		// Stream inspection and flow closure acquire locks in this order.
		// Recheck the deadline after taking both locks for retirement.
		flow.mu.Lock()
		snapshot := flow.snapshot
		e.flowsMu.Lock()
		retire := e.flows[snapshot.Key] == flow && flow.lastSeen.Before(cutoff)
		if retire {
			flow.closed = true
			delete(e.flows, snapshot.Key)
			if e.udpIndex[flow.udpTuple] == snapshot.Key {
				delete(e.udpIndex, flow.udpTuple)
			}
		}
		e.flowsMu.Unlock()
		flow.mu.Unlock()
		if !retire {
			continue
		}
		if key, err := stateFlowKey(e.epoch, snapshot); err == nil {
			_, _ = e.store.DeleteFlow(key)
		}
	}
}

// evictOneUnestablishedUDP retires the oldest single-direction (unestablished)
// UDP pseudo-flow when the flow table reaches MaxFlows, preventing high-rate
// UDP scan floods from starving new TCP/UDP sessions.
func (e *StatefulEngine) evictOneUnestablishedUDP() bool {
	for attempts := 0; attempts < 16; attempts++ {
		e.flowsMu.Lock()
		var victimKey FlowKey
		var victim *flowRuntime
		for len(e.udpOrder) > 0 {
			candidateKey := e.udpOrder[0]
			e.udpOrder = e.udpOrder[1:]
			if f := e.flows[candidateKey]; f != nil {
				victimKey = candidateKey
				victim = f
				break
			}
		}
		e.flowsMu.Unlock()
		if victim == nil {
			return false
		}
		victim.mu.Lock()
		e.flowsMu.Lock()
		retire := e.flows[victimKey] == victim && victim.transport == uint8(layers.IPProtocolUDP) && !victim.established && !victim.closed
		var snapshot FlowSnapshot
		if retire {
			victim.closed = true
			snapshot = victim.snapshot
			delete(e.flows, victimKey)
			if e.udpIndex[victim.udpTuple] == victimKey {
				delete(e.udpIndex, victim.udpTuple)
			}
		} else if e.flows[victimKey] == victim && victim.transport == uint8(layers.IPProtocolUDP) && !victim.closed {
			e.udpOrder = append(e.udpOrder, victimKey)
		}
		e.flowsMu.Unlock()
		victim.mu.Unlock()
		if retire {
			if stateKey, err := stateFlowKey(e.epoch, snapshot); err == nil {
				_, _ = e.store.DeleteFlow(stateKey)
			}
			return true
		}
	}
	return false
}
