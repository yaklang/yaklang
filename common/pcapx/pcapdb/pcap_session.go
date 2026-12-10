package pcapdb

import (
	"container/list"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"hash"
	"math"
	"net"
	"sort"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
)

const streamChunkBytes = 64 << 10
const maxActiveSessions = 4096

// maxTrackedSessionPackets bounds the flat O(1) packetID -> (session, stream)
// lookup table at 32 MiB (4M packets x 8 bytes). Beyond this cap (e.g. endless
// live capture), association falls back cleanly to an indexed SQL lookup.
const maxTrackedSessionPackets = 4_000_000

// Only live TCP flows and a bounded UDP LRU stay in memory. Closed summaries,
// associations and chunks are flushed in the same transaction as the manifest.
type sessionState struct {
	session PCAPSession
	streams [2]PCAPStream
	last    time.Time
}
type packetSession struct{ session, stream uint }
type packetSessionCompact struct{ session, stream uint32 }
type udpSession struct {
	key   string
	state *sessionState
}
type sessionIndexer struct {
	meta           *PCAPFileDBMetadata
	tcp            map[*pcaputil.TrafficFlow]*sessionState
	udp            map[string]*list.Element
	lru            *list.List
	dirty          map[uint]*sessionState
	packets        []PCAPSessionPacket
	packetLookup   map[uint64]packetSession
	packetSessions []packetSessionCompact
	packetOverflow bool
	chunks         []PCAPStreamChunk
	chunkPackets   []PCAPStreamChunkPacket
	hasher         hash.Hash
	bytes          int
}

func newSessionIndexer(meta *PCAPFileDBMetadata) *sessionIndexer {
	return &sessionIndexer{meta: meta, hasher: sha256.New(), tcp: make(map[*pcaputil.TrafficFlow]*sessionState), udp: make(map[string]*list.Element), lru: list.New(), dirty: make(map[uint]*sessionState), packetLookup: make(map[uint64]packetSession)}
}

func (s *sessionIndexer) recordPacketSession(packetNum uint64, pair packetSession) bool {
	if !s.packetOverflow && packetNum <= maxTrackedSessionPackets && pair.session <= math.MaxUint32 && pair.stream <= math.MaxUint32 {
		idx := int(packetNum)
		if idx < len(s.packetSessions) {
			if s.packetSessions[idx].session != 0 {
				return false
			}
			s.packetSessions[idx] = packetSessionCompact{session: uint32(pair.session), stream: uint32(pair.stream)}
			return true
		}
		newCap := len(s.packetSessions) * 2
		if newCap < 1024 {
			newCap = 1024
		}
		if newCap <= idx {
			newCap = idx + 1024
		}
		if newCap > maxTrackedSessionPackets+1 {
			newCap = maxTrackedSessionPackets + 1
		}
		next := make([]packetSessionCompact, newCap)
		copy(next, s.packetSessions)
		s.packetSessions = next
		s.packetSessions[idx] = packetSessionCompact{session: uint32(pair.session), stream: uint32(pair.stream)}
		return true
	}
	s.packetOverflow = true
	if _, exists := s.packetLookup[packetNum]; exists {
		return false
	}
	s.packetLookup[packetNum] = pair
	return true
}

func (s *sessionIndexer) newSession(kind string, domain pcaputil.CaptureDomain, srcIP, dstIP string, srcPort, dstPort int, midstream bool) *sessionState {
	s.meta.SessionCount++
	id := uint(s.meta.SessionCount)
	state := &sessionState{session: PCAPSession{Model: gorm.Model{ID: id, CreatedAt: time.Now().UTC()}, Transport: kind, Section: int64(domain.Section), Interface: domain.Interface, Encapsulation: domain.Encapsulation, SourceIP: srcIP, DestinationIP: dstIP, SourcePort: srcPort, DestinationPort: dstPort, Midstream: midstream, CloseReason: "open"}}
	for direction := 0; direction < 2; direction++ {
		s.meta.StreamCount++
		streamKind := kind
		if kind == "udp" {
			streamKind = "datagram"
		}
		state.streams[direction] = PCAPStream{Model: gorm.Model{ID: uint(s.meta.StreamCount), CreatedAt: time.Now().UTC()}, SessionID: id, Direction: direction, Kind: streamKind}
	}
	s.dirty[id] = state
	return state
}
func (s *sessionIndexer) tcpPacket(flow *pcaputil.TrafficFlow, conn *pcaputil.TrafficConnection, refs []pcaputil.PacketReference, ts time.Time) error {
	if flow == nil || flow.ClientConn == nil {
		return fmt.Errorf("pcapdb: nil tcp flow")
	}
	state := s.tcp[flow]
	if state == nil {
		state = s.newSession("tcp", flow.CaptureDomain(), flow.ClientConn.LocalIP().String(), flow.ClientConn.RemoteIP().String(), flow.ClientConn.LocalPort(), flow.ClientConn.RemotePort(), flow.IsHalfOpen)
		s.tcp[flow] = state
	}
	direction := 0
	if conn != flow.ClientConn {
		direction = 1
	}
	return s.packet(state, direction, refs, ts)
}
func (s *sessionIndexer) packet(state *sessionState, direction int, refs []pcaputil.PacketReference, ts time.Time) error {
	stamp := timestampNano(ts)
	if state.session.FirstTimestampNS == nil || stamp != nil && *stamp < *state.session.FirstTimestampNS {
		state.session.FirstTimestampNS = stamp
	}
	if state.session.LastTimestampNS == nil || stamp != nil && *stamp > *state.session.LastTimestampNS {
		state.session.LastTimestampNS = stamp
	}
	state.last = ts
	for _, ref := range refs {
		if ref.Number == 0 || ref.Number > uint64(s.meta.PacketCount) {
			return fmt.Errorf("pcapdb: session refers to unknown packet %d", ref.Number)
		}
		pair := packetSession{state.session.ID, state.streams[direction].ID}
		if !s.recordPacketSession(ref.Number, pair) {
			continue
		}
		s.packets = append(s.packets, PCAPSessionPacket{SessionID: pair.session, StreamID: pair.stream, PacketID: uint(ref.Number)})
		state.session.PacketCount++
	}
	s.dirty[state.session.ID] = state
	return nil
}
func (s *sessionIndexer) tcpData(flow *pcaputil.TrafficFlow, conn *pcaputil.TrafficConnection, frame *pcaputil.TrafficFrame) error {
	state := s.tcp[flow]
	if state == nil {
		return fmt.Errorf("pcapdb: reassembled data has no session")
	}
	direction := 0
	if conn != flow.ClientConn {
		direction = 1
	}
	return s.data(state, direction, frame.Payload, frame.Seq, frame.Timestamp, frame.PacketReferences())
}
func (s *sessionIndexer) data(state *sessionState, direction int, data []byte, sequence uint32, ts time.Time, refs []pcaputil.PacketReference) error {
	stream := &state.streams[direction]
	for len(data) > 0 {
		n := min(len(data), streamChunkBytes)
		s.meta.StreamChunkCount++
		id := uint(s.meta.StreamChunkCount)
		s.chunks = append(s.chunks, PCAPStreamChunk{Model: gorm.Model{ID: id}, StreamID: stream.ID, ByteOffset: stream.ByteCount, Length: n, Sequence: sequence, TimestampNS: timestampNano(ts), ReferencesComplete: len(refs) > 0, Data: append([]byte{}, data[:n]...)})
		switch len(refs) {
		case 0:
		case 1:
			num := refs[0].Number
			if num == 0 || num > uint64(s.meta.PacketCount) {
				return fmt.Errorf("pcapdb: stream refers to unknown packet %d", num)
			}
			s.chunkPackets = append(s.chunkPackets, PCAPStreamChunkPacket{ChunkID: id, PacketID: uint(num)})
		case 2:
			n0, n1 := refs[0].Number, refs[1].Number
			if n0 == 0 || n0 > uint64(s.meta.PacketCount) {
				return fmt.Errorf("pcapdb: stream refers to unknown packet %d", n0)
			}
			if n1 == 0 || n1 > uint64(s.meta.PacketCount) {
				return fmt.Errorf("pcapdb: stream refers to unknown packet %d", n1)
			}
			s.chunkPackets = append(s.chunkPackets, PCAPStreamChunkPacket{ChunkID: id, PacketID: uint(n0)})
			if n1 != n0 {
				s.chunkPackets = append(s.chunkPackets, PCAPStreamChunkPacket{ChunkID: id, PacketID: uint(n1)})
			}
		default:
			seen := make(map[uint64]bool, len(refs))
			for _, ref := range refs {
				if ref.Number == 0 || ref.Number > uint64(s.meta.PacketCount) {
					return fmt.Errorf("pcapdb: stream refers to unknown packet %d", ref.Number)
				}
				if !seen[ref.Number] {
					s.chunkPackets = append(s.chunkPackets, PCAPStreamChunkPacket{ChunkID: id, PacketID: uint(ref.Number)})
					seen[ref.Number] = true
				}
			}
		}
		s.hasher.Write(data[:n])
		stream.ByteCount += int64(n)
		stream.ChunkCount++
		state.session.ByteCount += int64(n)
		s.meta.StreamDataSize += int64(n)
		s.bytes += n
		data = data[n:]
		sequence += uint32(n)
	}
	s.dirty[state.session.ID] = state
	return nil
}
func (s *sessionIndexer) closeTCP(reason pcaputil.TrafficFlowCloseReason, flow *pcaputil.TrafficFlow) {
	state := s.tcp[flow]
	if state == nil {
		return
	}
	state.session.HasGaps = flow.HasPendingGaps()
	state.session.CloseReason = string(reason)
	if reason == pcaputil.TrafficFlowCloseReason_CTX_CANCEL {
		state.session.CloseReason = "capture-end"
	}
	state.session.Complete = reason == pcaputil.TrafficFlowCloseReason_FIN && !state.session.Midstream && !state.session.HasGaps
	s.dirty[state.session.ID] = state
	delete(s.tcp, flow)
}
func (s *sessionIndexer) datagram(packet gopacket.Packet) error {
	// Use innermost decoded network/transport endpoints, as reassembly does.
	var srcIP, dstIP string
	var udp *layers.UDP
	for _, layer := range packet.Layers() {
		if network, ok := layer.(gopacket.NetworkLayer); ok {
			srcIP, dstIP = network.NetworkFlow().Src().String(), network.NetworkFlow().Dst().String()
		}
		switch transport := layer.(type) {
		case *layers.UDP:
			udp = transport
		case *layers.TCP:
			udp = nil
		}
	}
	if udp == nil || srcIP == "" {
		return nil
	}
	return s.datagramObservation(pcaputil.UDPDatagramObservation{
		Refs:            pcaputil.CapturePacketReferences(packet),
		SourceIP:        srcIP,
		DestinationIP:   dstIP,
		SourcePort:      uint16(udp.SrcPort),
		DestinationPort: uint16(udp.DstPort),
		Length:          udp.Length,
		Payload:         udp.Payload,
		Truncated:       packet.Metadata().Truncated,
		Timestamp:       packet.Metadata().Timestamp,
	})
}
func (s *sessionIndexer) datagramObservation(obs pcaputil.UDPDatagramObservation) error {
	if len(obs.Refs) == 0 || obs.SourceIP == "" {
		return nil
	}
	ref := obs.Refs[0]
	a := net.JoinHostPort(obs.SourceIP, fmt.Sprint(obs.SourcePort))
	b := net.JoinHostPort(obs.DestinationIP, fmt.Sprint(obs.DestinationPort))
	if a > b {
		a, b = b, a
	}
	key := fmt.Sprintf("%d/%d/%s/%s/%s", ref.Domain.Section, ref.Domain.Interface, ref.Domain.Encapsulation, a, b)
	ts := obs.Timestamp
	element := s.udp[key]
	if element != nil && ts.Sub(element.Value.(*udpSession).state.last) > 30*time.Second {
		s.closeUDP(element, "idle")
		element = nil
	}
	if element == nil {
		if s.lru.Len() >= maxActiveSessions {
			s.closeUDP(s.lru.Back(), "resource-limit")
		}
		state := s.newSession("udp", ref.Domain, obs.SourceIP, obs.DestinationIP, int(obs.SourcePort), int(obs.DestinationPort), false)
		element = s.lru.PushFront(&udpSession{key: key, state: state})
		s.udp[key] = element
	} else {
		s.lru.MoveToFront(element)
	}
	state := element.Value.(*udpSession).state
	if obs.Truncated || int(obs.Length) > len(obs.Payload)+8 {
		state.session.HasGaps = true
	}
	direction := 0
	if state.session.SourceIP != obs.SourceIP || state.session.SourcePort != int(obs.SourcePort) {
		direction = 1
	}
	if err := s.packet(state, direction, obs.Refs, ts); err != nil {
		return err
	}
	return s.data(state, direction, obs.Payload, 0, ts, obs.Refs)
}
func (s *sessionIndexer) closeUDP(element *list.Element, reason string) {
	if element == nil {
		return
	}
	entry := element.Value.(*udpSession)
	entry.state.session.CloseReason = reason
	entry.state.session.Complete = !entry.state.session.HasGaps // completeness is per datagram, not a TCP handshake
	s.dirty[entry.state.session.ID] = entry.state
	delete(s.udp, entry.key)
	s.lru.Remove(element)
}
func (s *sessionIndexer) digest() string { return hex.EncodeToString(s.hasher.Sum(nil)) }
func (s *sessionIndexer) finish() {
	for s.lru.Len() > 0 {
		s.closeUDP(s.lru.Back(), "capture-end")
	}
}
func (s *sessionIndexer) pending() int { return len(s.packets) + len(s.chunks) + len(s.dirty) }
func (s *sessionIndexer) flush(ctx context.Context, db *gorm.DB) error {
	// Sort IDs so insertion/update order is deterministic and page friendly.
	ids := make([]uint, 0, len(s.dirty))
	for id := range s.dirty {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	summaries := make([]PCAPSession, 0, len(ids))
	streams := make([]PCAPStream, 0, len(ids)*2)
	for _, id := range ids {
		state := s.dirty[id]
		summaries = append(summaries, state.session)
		streams = append(streams, state.streams[:]...)
	}
	if err := upsertSessionsBatch(ctx, db, summaries); err != nil {
		return err
	}
	if err := upsertStreamsBatch(ctx, db, streams); err != nil {
		return err
	}
	if err := insertSessionPacketsBatch(ctx, db, s.packets); err != nil {
		return err
	}
	if err := insertStreamChunksBatch(ctx, db, s.chunks); err != nil {
		return err
	}
	if err := insertStreamChunkPacketsBatch(ctx, db, s.chunkPackets); err != nil {
		return err
	}
	return ctx.Err()
}
func (s *sessionIndexer) clearBatch() {
	clear(s.dirty)
	clear(s.packetLookup)
	clear(s.packets)
	s.packets = s.packets[:0]
	clear(s.chunks)
	s.chunks = s.chunks[:0]
	clear(s.chunkPackets)
	s.chunkPackets = s.chunkPackets[:0]
	s.bytes = 0
}
func (s *sessionIndexer) association(ctx context.Context, db *gorm.DB, event *pcaputil.ProtocolEvent) (uint, uint, error) {
	if event == nil {
		return 0, 0, nil
	}
	for _, ref := range event.SourceBytes.PacketRefs {
		if ref.Number == 0 {
			continue
		}
		if !s.packetOverflow {
			if ref.Number < uint64(len(s.packetSessions)) {
				if entry := s.packetSessions[int(ref.Number)]; entry.session != 0 {
					return uint(entry.session), uint(entry.stream), nil
				}
			}
			// Every TCP/UDP session packet seen by this indexer is recorded in
			// packetSessions in O(1); absence means this packet has no session.
			continue
		}
		if pair, exists := s.packetLookup[ref.Number]; exists {
			return pair.session, pair.stream, nil
		}
		if ref.Number < uint64(len(s.packetSessions)) {
			if entry := s.packetSessions[int(ref.Number)]; entry.session != 0 {
				return uint(entry.session), uint(entry.stream), nil
			}
		}
		conn, err := sqlExecutor(db)
		if err != nil {
			return 0, 0, err
		}
		var sessionID, streamID uint
		err = conn.QueryRowContext(ctx, `SELECT session_id, stream_id FROM session_packets WHERE packet_id = ? AND deleted_at IS NULL ORDER BY session_id LIMIT 1`, ref.Number).Scan(&sessionID, &streamID)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		return sessionID, streamID, nil
	}
	return 0, 0, nil
}

func validateStreamContent(ctx context.Context, db *gorm.DB) error {
	scoped := indexWithContext(ctx, db)
	var bad int64
	if err := scoped.Model(&PCAPStream{}).Where("byte_count < 0 OR chunk_count < 0 OR direction NOT IN (0,1) OR byte_count != (SELECT COALESCE(sum(length),0) FROM stream_chunks WHERE stream_id=streams.id AND deleted_at IS NULL) OR chunk_count != (SELECT count(*) FROM stream_chunks WHERE stream_id=streams.id AND deleted_at IS NULL)").Count(&bad).Error; err != nil {
		return err
	}
	if bad != 0 {
		return fmt.Errorf("pcapdb: stream summaries disagree with chunks")
	}
	// Neighbor lookup uses the unique stream/offset index; no quadratic scan.
	if err := scoped.Model(&PCAPStreamChunk{}).Where("byte_offset != 0 AND byte_offset != COALESCE((SELECT previous.byte_offset+previous.length FROM stream_chunks AS previous WHERE previous.stream_id=stream_chunks.stream_id AND previous.byte_offset < stream_chunks.byte_offset AND previous.deleted_at IS NULL ORDER BY previous.byte_offset DESC LIMIT 1),-1)").Count(&bad).Error; err != nil {
		return err
	}
	if bad != 0 {
		return fmt.Errorf("pcapdb: stream chunk offsets are discontinuous")
	}
	if err := scoped.Model(&PCAPSessionPacket{}).Joins("JOIN streams AS st ON st.id=session_packets.stream_id").Where("st.session_id != session_packets.session_id").Count(&bad).Error; err != nil {
		return err
	}
	if bad != 0 {
		return fmt.Errorf("pcapdb: stream/session packet associations disagree")
	}
	if err := scoped.Model(&PCAPSession{}).Where("packet_count != (SELECT count(*) FROM session_packets WHERE session_id=sessions.id AND deleted_at IS NULL) OR byte_count != (SELECT COALESCE(sum(byte_count),0) FROM streams WHERE session_id=sessions.id AND deleted_at IS NULL) OR 2 != (SELECT count(*) FROM streams WHERE session_id=sessions.id AND deleted_at IS NULL)").Count(&bad).Error; err != nil {
		return err
	}
	if bad != 0 {
		return fmt.Errorf("pcapdb: session summaries disagree with associated packets/streams")
	}
	if err := scoped.Model(&PCAPProtocolMessage{}).Joins("LEFT JOIN streams AS st ON st.id=protocol_messages.stream_id").Where("protocol_messages.stream_id IS NOT NULL AND (protocol_messages.session_id IS NULL OR st.session_id != protocol_messages.session_id)").Count(&bad).Error; err != nil {
		return err
	}
	if bad != 0 {
		return fmt.Errorf("pcapdb: protocol session/stream associations disagree")
	}
	return nil
}
