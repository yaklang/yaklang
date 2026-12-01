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
	A      netip.AddrPort
	B      netip.AddrPort
}

func canonicalUDPTuple(domain pcaputil.CaptureDomain, first, second netip.AddrPort) udpTupleKey {
	if first.Compare(second) > 0 {
		first, second = second, first
	}
	return udpTupleKey{Domain: domain, A: first, B: second}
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
	nowNano := now.UnixNano()

	for attempt := 0; attempt < 2; attempt++ {
		e.udpMu.Lock()
		flow := e.udpIndex[tuple]
		if flow == nil && e.activeFlows.Load() >= int64(e.maxFlows) && !e.nextUDPExpiry.IsZero() && now.After(e.nextUDPExpiry) {
			e.udpMu.Unlock()
			e.cleanupUDPFlows(now)
			e.udpMu.Lock()
			flow = e.udpIndex[tuple]
		}
		if flow == nil && e.activeFlows.Load() >= int64(e.maxFlows) && len(e.udpIndex) > max(1, e.maxFlows/2) {
			e.udpMu.Unlock()
			_ = e.evictOneUnestablishedUDP()
			e.udpMu.Lock()
			flow = e.udpIndex[tuple]
		}
		if flow == nil {
			if !e.tryReserveFlowSlot() {
				e.udpMu.Unlock()
				return event, true
			}
			key := FlowKey{Domain: domain, Generation: e.udpGeneration.Add(1)}
			flow = &flowRuntime{
				transport:       uint8(layers.IPProtocolUDP),
				clientDirection: udpClientDirection(event, udp),
				roleConfirmed:   true,
				udpTuple:        tuple,
				snapshot: FlowSnapshot{
					Key:        key,
					First:      Endpoint{Address: src, Port: srcPort},
					Second:     Endpoint{Address: dst, Port: dstPort},
					IPv4:       ipv4,
					IPv6:       ipv6,
					IPProtocol: uint8(layers.IPProtocolUDP),
				},
			}
			shard := e.shardFor(key)
			shard.mu.Lock()
			shard.flows[key] = flow
			shard.mu.Unlock()
			e.udpIndex[tuple] = flow
			e.udpFlows.Add(1)
			e.udpOrder = append(e.udpOrder, flow)
			if len(e.udpOrder) > e.maxFlows*2 {
				compacted := e.udpOrder[:0]
				for _, candidate := range e.udpOrder {
					if candidate != nil && e.udpIndex[candidate.udpTuple] == candidate {
						compacted = append(compacted, candidate)
					}
				}
				e.udpOrder = compacted
			}
		}
		for {
			prev := flow.lastSeenUnix.Load()
			if prev >= nowNano {
				break
			}
			if flow.lastSeenUnix.CompareAndSwap(prev, nowNano) {
				expiresAt := now.Add(e.udpTimeout)
				if e.nextUDPExpiry.IsZero() || expiresAt.Before(e.nextUDPExpiry) {
					e.nextUDPExpiry = expiresAt
				}
				break
			}
		}
		e.udpMu.Unlock()

		direction := 0
		if src == flow.snapshot.Second.Address && srcPort == flow.snapshot.Second.Port &&
			dst == flow.snapshot.First.Address && dstPort == flow.snapshot.First.Port {
			direction = 1
		}
		flow.mu.Lock()
		closed := flow.closed
		if !closed {
			flow.observeUDP(direction)
		}
		flow.mu.Unlock()
		if closed {
			continue
		}

		event.Flow = flow.snapshot
		event.Direction = direction
		return event, false
	}
	return event, true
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
	cutoffNano := now.Add(-e.udpTimeout).UnixNano()
	e.udpMu.Lock()
	if e.nextUDPExpiry.IsZero() || !now.After(e.nextUDPExpiry) {
		e.udpMu.Unlock()
		return
	}
	e.nextUDPExpiry = time.Time{}
	var expired []*flowRuntime
	for _, flow := range e.udpIndex {
		if flow == nil {
			continue
		}
		ls := flow.lastSeenUnix.Load()
		if ls == 0 {
			continue
		}
		if ls < cutoffNano {
			expired = append(expired, flow)
			continue
		}
		expiresAt := time.Unix(0, ls).Add(e.udpTimeout)
		if e.nextUDPExpiry.IsZero() || expiresAt.Before(e.nextUDPExpiry) {
			e.nextUDPExpiry = expiresAt
		}
	}
	e.udpMu.Unlock()

	for _, flow := range expired {
		// Stream inspection and flow closure acquire locks in this order.
		// Recheck the deadline after taking all locks for retirement.
		flow.mu.Lock()
		snapshot := flow.snapshot
		shard := e.shardFor(snapshot.Key)
		e.udpMu.Lock()
		shard.mu.Lock()
		ls := flow.lastSeenUnix.Load()
		retire := shard.flows[snapshot.Key] == flow && ls < cutoffNano
		if retire {
			flow.closed = true
			delete(shard.flows, snapshot.Key)
			e.activeFlows.Add(-1)
			if e.udpIndex[flow.udpTuple] == flow {
				delete(e.udpIndex, flow.udpTuple)
				e.udpFlows.Add(-1)
			}
		}
		shard.mu.Unlock()
		e.udpMu.Unlock()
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
		e.udpMu.Lock()
		var victim *flowRuntime
		for len(e.udpOrder) > 0 {
			candidate := e.udpOrder[0]
			e.udpOrder = e.udpOrder[1:]
			if candidate != nil && e.udpIndex[candidate.udpTuple] == candidate {
				victim = candidate
				break
			}
		}
		e.udpMu.Unlock()
		if victim == nil {
			return false
		}
		victim.mu.Lock()
		snapshot := victim.snapshot
		shard := e.shardFor(snapshot.Key)
		e.udpMu.Lock()
		shard.mu.Lock()
		retire := shard.flows[snapshot.Key] == victim && victim.transport == uint8(layers.IPProtocolUDP) && !victim.established && !victim.closed
		if retire {
			victim.closed = true
			delete(shard.flows, snapshot.Key)
			e.activeFlows.Add(-1)
			if e.udpIndex[victim.udpTuple] == victim {
				delete(e.udpIndex, victim.udpTuple)
				e.udpFlows.Add(-1)
			}
		} else if shard.flows[snapshot.Key] == victim && victim.transport == uint8(layers.IPProtocolUDP) && !victim.closed {
			e.udpOrder = append(e.udpOrder, victim)
		}
		shard.mu.Unlock()
		e.udpMu.Unlock()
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
