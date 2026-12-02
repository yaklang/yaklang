package engine

import (
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
)

type AdapterStats struct {
	PhysicalPackets   uint64
	NormalizedPackets uint64
	FlowPackets       uint64
	StreamFrames      uint64
	Transactions      uint64
	FlowsCreated      uint64
	FlowsClosed       uint64
	JoinHits          uint64
	JoinMisses        uint64
	JoinEvictions     uint64
}

type adapterCounters struct {
	physicalPackets   atomic.Uint64
	normalizedPackets atomic.Uint64
	flowPackets       atomic.Uint64
	streamFrames      atomic.Uint64
	transactions      atomic.Uint64
	flowsCreated      atomic.Uint64
	flowsClosed       atomic.Uint64
	joinHits          atomic.Uint64
	joinMisses        atomic.Uint64
	joinEvictions     atomic.Uint64
}

type packetSnapshot struct {
	packet gopacket.Packet
	data   []byte
}

const numFlowHeaderShards = 64

type flowHeaderShard struct {
	mu    sync.RWMutex
	items map[FlowKey][2]packetSnapshot
}

type joinShard struct {
	mu    sync.Mutex
	items map[pcaputil.PacketReference]packetSnapshot
	order []pcaputil.PacketReference
}

type PcapAdapter struct {
	onEvent              func(InspectionEvent)
	fastSkipTransaction  func(*pcaputil.ProtocolEvent) bool
	skipNonTCPReDecode   func(gopacket.Packet) bool
	maxJoin              int
	joinShardCap         int
	physicalMetadataOnly bool
	borrowEventSlices    bool

	joinShards  []joinShard
	flowHeaders [numFlowHeaderShards]flowHeaderShard
	counters    adapterCounters
}

func flowHeaderShardIndex(key FlowKey) int {
	return int((key.Generation ^ uint64(key.Domain.Section) ^ uint64(key.Domain.Interface)) & (numFlowHeaderShards - 1))
}

func (a *PcapAdapter) joinShardFor(ref pcaputil.PacketReference) *joinShard {
	if len(a.joinShards) == 1 {
		return &a.joinShards[0]
	}
	h := ref.Number ^ (ref.Number >> 17)
	return &a.joinShards[h&uint64(len(a.joinShards)-1)]
}

func NewPcapAdapter(maxPendingJoins int, onEvent func(InspectionEvent)) (*PcapAdapter, error) {
	if onEvent == nil {
		return nil, fmt.Errorf("nil inspection callback")
	}
	if maxPendingJoins <= 0 {
		maxPendingJoins = 8192
	}
	shardCount := 1
	if maxPendingJoins >= 256 {
		shardCount = 64
	}
	shardCap := max(1, (maxPendingJoins+shardCount-1)/shardCount)
	adapter := &PcapAdapter{
		onEvent:      onEvent,
		maxJoin:      maxPendingJoins,
		joinShardCap: shardCap,
		joinShards:   make([]joinShard, shardCount),
	}
	for i := range adapter.joinShards {
		adapter.joinShards[i].items = make(map[pcaputil.PacketReference]packetSnapshot)
	}
	for i := range adapter.flowHeaders {
		adapter.flowHeaders[i].items = make(map[FlowKey][2]packetSnapshot)
	}
	return adapter, nil
}

func (a *PcapAdapter) Options() []pcaputil.CaptureOption {
	return []pcaputil.CaptureOption{
		pcaputil.WithEveryPacket(a.onPhysicalPacket),
		pcaputil.WithBeforeTransportPacket(a.onNormalizedPacket),
		pcaputil.WithOnTrafficFlowCreated(a.onFlowCreated),
		pcaputil.WithOnTrafficFlowPacket(a.onFlowPacket),
		pcaputil.WithOnTrafficFlowOnDataFrameArrived(a.onStreamFrame),
		pcaputil.WithOnTrafficFlowClosed(a.onFlowClosed),
		pcaputil.WithOnProtocolMessage(a.onProtocolEvent),
	}
}

func (a *PcapAdapter) Stats() AdapterStats {
	return AdapterStats{
		PhysicalPackets:   a.counters.physicalPackets.Load(),
		NormalizedPackets: a.counters.normalizedPackets.Load(),
		FlowPackets:       a.counters.flowPackets.Load(),
		StreamFrames:      a.counters.streamFrames.Load(),
		Transactions:      a.counters.transactions.Load(),
		FlowsCreated:      a.counters.flowsCreated.Load(),
		FlowsClosed:       a.counters.flowsClosed.Load(),
		JoinHits:          a.counters.joinHits.Load(),
		JoinMisses:        a.counters.joinMisses.Load(),
		JoinEvictions:     a.counters.joinEvictions.Load(),
	}
}

func (a *PcapAdapter) onPhysicalPacket(packet gopacket.Packet) {
	if packet == nil {
		return
	}
	a.counters.physicalPackets.Add(1)
	a.emitPacket(ViewPhysicalPacket, packet)
	// pcaputil's normalized callback is transport-oriented. ICMP and other
	// transport-less IP packets only reach the physical lane, so publish a
	// normalized view for them as well.
	if packet.TransportLayer() == nil {
		a.counters.normalizedPackets.Add(1)
		a.emitPacket(ViewNormalizedPacket, packet)
	}
}

func (a *PcapAdapter) onNormalizedPacket(packet gopacket.Packet) {
	if packet == nil {
		return
	}
	a.counters.normalizedPackets.Add(1)
	_, tcp := packet.TransportLayer().(*layers.TCP)
	if tcp && packet.ErrorLayer() != nil {
		// Failed TCP headers cannot reach the flow callback.
		return
	}
	refs := pcaputil.CapturePacketReferences(packet)
	if len(refs) == 0 {
		ref := pcaputil.CapturePacketEvidence(packet)
		if ref.Number != 0 {
			refs = []pcaputil.PacketReference{ref}
		}
	}
	if tcp {
		snapshot := ownPacket(packet)
		for _, ref := range refs {
			a.remember(ref, snapshot)
		}
		return
	}
	var ts time.Time
	if meta := packet.Metadata(); meta != nil {
		ts = meta.Timestamp
	}
	// Non-TCP normalized packets are dispatched synchronously and never
	// retained in the adapter's join/flow tables, so skipping clone (and
	// skipping DNS re-decode when no DNS rules are loaded) avoids per-packet
	// heap churn.
	owned := packet
	if a.skipNonTCPReDecode == nil || !a.skipNonTCPReDecode(packet) {
		owned = decodePacketNoCopy(packet, packet.Data())
	}
	a.onEvent(InspectionEvent{
		View:       ViewNormalizedPacket,
		Timestamp:  ts,
		Packet:     owned,
		PacketData: packet.Data(),
		References: refs,
	})
}

func (a *PcapAdapter) emitPacket(view InspectionView, packet gopacket.Packet) {
	if packet == nil {
		return
	}
	var snapshot packetSnapshot
	var refs []pcaputil.PacketReference
	if view != ViewPhysicalPacket || !a.physicalMetadataOnly {
		snapshot = ownPacket(packet)
		refs = pcaputil.CapturePacketReferences(packet)
	}
	var ts time.Time
	if meta := packet.Metadata(); meta != nil {
		ts = meta.Timestamp
	}
	a.onEvent(InspectionEvent{
		View:       view,
		Timestamp:  ts,
		Packet:     snapshot.packet,
		PacketData: snapshot.data,
		References: refs,
	})
}

func (a *PcapAdapter) activeFlowHeaders() int {
	total := 0
	for i := range a.flowHeaders {
		sh := &a.flowHeaders[i]
		sh.mu.RLock()
		total += len(sh.items)
		sh.mu.RUnlock()
	}
	return total
}

func (a *PcapAdapter) onFlowCreated(flow *pcaputil.TrafficFlow) {
	a.counters.flowsCreated.Add(1)
	snapshot := snapshotFlow(flow)
	sh := &a.flowHeaders[flowHeaderShardIndex(snapshot.Key)]
	sh.mu.Lock()
	sh.items[snapshot.Key] = [2]packetSnapshot{}
	sh.mu.Unlock()
	a.onEvent(InspectionEvent{View: ViewFlowCreated, Flow: snapshot})
}

func (a *PcapAdapter) onFlowPacket(flow *pcaputil.TrafficFlow, conn *pcaputil.TrafficConnection, refs []pcaputil.PacketReference, timestamp time.Time) {
	a.counters.flowPackets.Add(1)
	eventRefs := refs
	if !a.borrowEventSlices {
		eventRefs = append([]pcaputil.PacketReference(nil), refs...)
	}
	event := InspectionEvent{
		View:       ViewNormalizedPacket,
		Timestamp:  timestamp,
		Flow:       snapshotFlow(flow),
		Direction:  flowDirection(flow, conn),
		References: eventRefs,
	}
	for _, ref := range refs {
		if snapshot, ok := a.take(ref); ok {
			event.Packet = snapshot.packet
			event.PacketData = snapshot.data
			a.counters.joinHits.Add(1)
			break
		}
	}
	if event.Packet == nil {
		a.counters.joinMisses.Add(1)
	} else {
		sh := &a.flowHeaders[flowHeaderShardIndex(event.Flow.Key)]
		sh.mu.Lock()
		if headers, active := sh.items[event.Flow.Key]; active {
			// event.PacketData originates from ownPacket's freshly owned slice.
			headers[event.Direction] = packetSnapshot{packet: event.Packet, data: event.PacketData}
			sh.items[event.Flow.Key] = headers
		}
		sh.mu.Unlock()
	}
	a.onEvent(event)
}

func (a *PcapAdapter) onStreamFrame(flow *pcaputil.TrafficFlow, conn *pcaputil.TrafficConnection, frame *pcaputil.TrafficFrame) {
	if frame == nil {
		return
	}
	a.counters.streamFrames.Add(1)
	flowSnapshot := snapshotFlow(flow)
	direction := flowDirection(flow, conn)
	sh := &a.flowHeaders[flowHeaderShardIndex(flowSnapshot.Key)]
	sh.mu.RLock()
	header := sh.items[flowSnapshot.Key][direction]
	sh.mu.RUnlock()
	payload := frame.Payload
	if !a.borrowEventSlices {
		payload = append([]byte(nil), frame.Payload...)
	}
	a.onEvent(InspectionEvent{
		View:       ViewStream,
		Timestamp:  frame.Timestamp,
		Flow:       flowSnapshot,
		Direction:  direction,
		Packet:     header.packet,
		PacketData: header.data,
		Payload:    payload,
		Sequence:   frame.Seq,
		References: frame.PacketReferences(),
	})
}

func (a *PcapAdapter) onFlowClosed(reason pcaputil.TrafficFlowCloseReason, flow *pcaputil.TrafficFlow) {
	a.counters.flowsClosed.Add(1)
	snapshot := snapshotFlow(flow)
	if flow != nil {
		snapshot.PendingGaps = flow.HasPendingGaps()
	}
	a.onEvent(InspectionEvent{View: ViewFlowClosed, Flow: snapshot, CloseReason: reason})
	sh := &a.flowHeaders[flowHeaderShardIndex(snapshot.Key)]
	sh.mu.Lock()
	delete(sh.items, snapshot.Key)
	sh.mu.Unlock()
}

func (a *PcapAdapter) onProtocolEvent(event *pcaputil.ProtocolEvent) {
	if event == nil {
		return
	}
	a.counters.transactions.Add(1)
	if a.fastSkipTransaction != nil && a.fastSkipTransaction(event) {
		return
	}
	rawCopy := append([]byte(nil), event.Raw...)
	refsCopy := append([]pcaputil.PacketReference(nil), event.SourceBytes.PacketRefs...)
	owned := *event
	owned.Raw = rawCopy
	owned.SourceBytes.PacketRefs = refsCopy
	a.onEvent(InspectionEvent{
		View:       ViewTransaction,
		Timestamp:  event.Timestamp,
		Flow:       FlowSnapshot{Key: FlowKey{Domain: event.Domain, Generation: event.TCPFlowID}},
		Direction:  event.Direction,
		Payload:    rawCopy,
		References: refsCopy,
		Protocol:   &owned,
	})
}

func (a *PcapAdapter) remember(ref pcaputil.PacketReference, snapshot packetSnapshot) {
	if ref.Number == 0 {
		return
	}
	shard := a.joinShardFor(ref)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	if _, exists := shard.items[ref]; !exists {
		shard.order = append(shard.order, ref)
	}
	shard.items[ref] = snapshot
	for len(shard.items) > a.joinShardCap && len(shard.order) > 0 {
		oldest := shard.order[0]
		shard.order = shard.order[1:]
		if _, exists := shard.items[oldest]; exists {
			delete(shard.items, oldest)
			a.counters.joinEvictions.Add(1)
		}
	}
}

func (a *PcapAdapter) take(ref pcaputil.PacketReference) (packetSnapshot, bool) {
	shard := a.joinShardFor(ref)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	snapshot, ok := shard.items[ref]
	if ok {
		delete(shard.items, ref)
	}
	if len(shard.order) > a.joinShardCap*2 {
		compacted := shard.order[:0]
		for _, candidate := range shard.order {
			if _, exists := shard.items[candidate]; exists {
				compacted = append(compacted, candidate)
			}
		}
		shard.order = compacted
	}
	return snapshot, ok
}

func ownPacket(packet gopacket.Packet) packetSnapshot {
	if packet == nil {
		return packetSnapshot{}
	}
	data := append([]byte(nil), packet.Data()...)
	return packetSnapshot{packet: decodePacketNoCopy(packet, data), data: data}
}

func decodePacketNoCopy(packet gopacket.Packet, data []byte) gopacket.Packet {
	decoder := gopacket.Decoder(layers.LayerTypeEthernet)
	if decoded := packet.Layers(); len(decoded) > 0 && decoded[0] != nil {
		if firstType := decoded[0].LayerType(); firstType != 0 && firstType != gopacket.LayerTypeDecodeFailure && firstType != gopacket.LayerTypePayload {
			decoder = firstType
		} else if link := packet.LinkLayer(); link != nil {
			decoder = link.LayerType()
		} else if network := packet.NetworkLayer(); network != nil {
			decoder = network.LayerType()
		}
	} else if link := packet.LinkLayer(); link != nil {
		decoder = link.LayerType()
	} else if packet.Layer(layers.LayerTypeLoopback) != nil {
		// gopacket decodes the loopback header without setting LinkLayer.
		decoder = layers.LayerTypeLoopback
	} else if network := packet.NetworkLayer(); network != nil {
		decoder = network.LayerType()
	}
	owned := gopacket.NewPacket(data, decoder, gopacket.DecodeOptions{Lazy: true, NoCopy: true})
	if packet.Metadata() != nil && owned.Metadata() != nil {
		owned.Metadata().CaptureInfo = packet.Metadata().CaptureInfo
	}
	return owned
}

func snapshotFlow(flow *pcaputil.TrafficFlow) FlowSnapshot {
	if flow == nil {
		return FlowSnapshot{}
	}
	return FlowSnapshot{
		Key:        FlowKey{Domain: flow.CaptureDomain(), Generation: flow.Index},
		First:      snapshotEndpoint(flow.ClientConn),
		Second:     snapshotEndpoint(flow.ServerConn),
		IPv4:       flow.IsIpv4,
		IPv6:       flow.IsIpv6,
		HalfOpen:   flow.IsHalfOpen,
		IPProtocol: uint8(layers.IPProtocolTCP),
	}
}

func snapshotEndpoint(conn *pcaputil.TrafficConnection) Endpoint {
	if conn == nil {
		return Endpoint{}
	}
	var address netip.Addr
	if ip := conn.LocalIP(); ip != nil {
		if parsed, ok := netip.AddrFromSlice(ip); ok {
			address = parsed.Unmap()
		}
	}
	return Endpoint{Address: address, Port: uint16(conn.LocalPort())}
}

func flowDirection(flow *pcaputil.TrafficFlow, conn *pcaputil.TrafficConnection) int {
	if flow != nil && conn == flow.ServerConn {
		return 1
	}
	return 0
}
