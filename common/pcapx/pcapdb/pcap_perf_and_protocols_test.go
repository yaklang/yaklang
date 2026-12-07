package pcapdb

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
)

func referencePacketMetadata(raw []byte, link layers.LinkType) Packet {
	result := Packet{}
	var decoder gopacket.Decoder = link
	if link == layers.LinkTypeLinuxSLL2 {
		decoder = layers.LayerTypeLinuxSLL2
	}
	packet := gopacket.NewPacket(raw, decoder, gopacket.DecodeOptions{Lazy: true, NoCopy: true})
	if ethernet, ok := packet.Layer(layers.LayerTypeEthernet).(*layers.Ethernet); ok {
		result.SourceMAC = ethernet.SrcMAC.String()
		result.DestinationMAC = ethernet.DstMAC.String()
	}
	var vlans []string
	for _, layer := range packet.Layers() {
		if vlan, ok := layer.(*layers.Dot1Q); ok {
			vlans = append(vlans, strconv.Itoa(int(vlan.VLANIdentifier)))
		}
	}
	result.VLANStack = strings.Join(vlans, ",")
	if network := packet.NetworkLayer(); network != nil {
		result.SourceIP, result.DestinationIP = network.NetworkFlow().Src().String(), network.NetworkFlow().Dst().String()
	}
	switch transport := packet.TransportLayer().(type) {
	case *layers.TCP:
		result.Transport = "tcp"
		result.SourcePort, result.DestinationPort = int(transport.SrcPort), int(transport.DstPort)
	case *layers.UDP:
		result.Transport = "udp"
		result.SourcePort, result.DestinationPort = int(transport.SrcPort), int(transport.DstPort)
	case *layers.SCTP:
		result.Transport = "sctp"
		result.SourcePort, result.DestinationPort = int(transport.SrcPort), int(transport.DstPort)
	default:
		if ip, ok := packet.Layer(layers.LayerTypeIPv4).(*layers.IPv4); ok {
			result.Transport = strings.ToLower(ip.Protocol.String())
		}
		if ip, ok := packet.Layer(layers.LayerTypeIPv6).(*layers.IPv6); ok {
			result.Transport = strings.ToLower(ip.NextHeader.String())
		}
		if packet.Layer(layers.LayerTypeARP) != nil {
			result.Transport = "arp"
		}
	}
	if failed := packet.ErrorLayer(); failed != nil {
		result.DecodeError = failed.Error().Error()
	}
	result.Summary = packetFrameSummary(packet, result)
	return result
}

func serializeDBTestLayers(t *testing.T, ls ...gopacket.SerializableLayer) []byte {
	t.Helper()
	buf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, ls...))
	return append([]byte(nil), buf.Bytes()...)
}

func TestFastPacketMetadataParityWithGopacket(t *testing.T) {
	eth := func(et layers.EthernetType) *layers.Ethernet {
		return &layers.Ethernet{
			SrcMAC:       net.HardwareAddr{0x00, 0x11, 0x22, 0x33, 0x44, 0x55},
			DstMAC:       net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff},
			EthernetType: et,
		}
	}
	ip4TCP := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: net.IPv4(10, 0, 0, 1), DstIP: net.IPv4(10, 0, 0, 2)}
	tcp := &layers.TCP{
		SrcPort: 44321, DstPort: 8080, Seq: 100, Ack: 200, DataOffset: 5, Window: 65535,
		PSH: true, ACK: true,
		Options: []layers.TCPOption{
			{OptionType: layers.TCPOptionKindMSS, OptionLength: 4, OptionData: []byte{0x05, 0xb4}},
			{OptionType: layers.TCPOptionKindNop},
			{OptionType: layers.TCPOptionKindNop},
		},
	}
	require.NoError(t, tcp.SetNetworkLayerForChecksum(ip4TCP))
	ethIP4TCP := serializeDBTestLayers(t, eth(layers.EthernetTypeIPv4), ip4TCP, tcp, gopacket.Payload([]byte("hello world")))

	ip4UDP := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: net.IPv4(192, 168, 1, 10), DstIP: net.IPv4(192, 168, 1, 20)}
	udp := &layers.UDP{SrcPort: 55000, DstPort: 9001}
	require.NoError(t, udp.SetNetworkLayerForChecksum(ip4UDP))
	qinqUDP := serializeDBTestLayers(t,
		eth(layers.EthernetTypeDot1Q),
		&layers.Dot1Q{VLANIdentifier: 100, Type: layers.EthernetTypeDot1Q},
		&layers.Dot1Q{VLANIdentifier: 200, Type: layers.EthernetTypeIPv4},
		ip4UDP, udp, gopacket.Payload([]byte("udp-payload")),
	)

	ip6TCP := &layers.IPv6{Version: 6, HopLimit: 64, NextHeader: layers.IPProtocolTCP, SrcIP: net.ParseIP("2001:db8::1"), DstIP: net.ParseIP("2001:db8::2")}
	tcp6 := &layers.TCP{SrcPort: 12345, DstPort: 443, Seq: 1, DataOffset: 5, SYN: true, Window: 32768}
	require.NoError(t, tcp6.SetNetworkLayerForChecksum(ip6TCP))
	ethIP6TCP := serializeDBTestLayers(t, eth(layers.EthernetTypeIPv6), ip6TCP, tcp6)

	rawIP4TCP := serializeDBTestLayers(t, ip4TCP, tcp, gopacket.Payload([]byte("raw")))
	sll := make([]byte, 16)
	binary.BigEndian.PutUint16(sll[14:16], uint16(layers.EthernetTypeIPv4))
	sllIP4TCP := append(sll, rawIP4TCP...)

	sll2 := make([]byte, 20)
	binary.BigEndian.PutUint16(sll2[0:2], uint16(layers.EthernetTypeIPv4))
	sll2IP4TCP := append(sll2, rawIP4TCP...)

	nullIP4TCP := append([]byte{0x02, 0x00, 0x00, 0x00}, rawIP4TCP...)
	loopIP4TCP := append([]byte{0x00, 0x00, 0x00, 0x02}, rawIP4TCP...)

	cases := []struct {
		name     string
		link     layers.LinkType
		raw      []byte
		wantFast bool
	}{
		{"Ethernet_IPv4_TCP_Opts", layers.LinkTypeEthernet, ethIP4TCP, true},
		{"Ethernet_QinQ_IPv4_UDP", layers.LinkTypeEthernet, qinqUDP, true},
		{"Ethernet_IPv6_TCP", layers.LinkTypeEthernet, ethIP6TCP, true},
		{"LinuxSLL_IPv4_TCP", layers.LinkTypeLinuxSLL, sllIP4TCP, true},
		{"LinuxSLL2_IPv4_TCP", layers.LinkTypeLinuxSLL2, sll2IP4TCP, true},
		{"Null_IPv4_TCP", layers.LinkTypeNull, nullIP4TCP, true},
		{"Loop_IPv4_TCP", layers.LinkTypeLoop, loopIP4TCP, true},
		{"Raw_IPv4_TCP", layers.LinkTypeRaw, rawIP4TCP, true},
		{"Truncated_Ethernet", layers.LinkTypeEthernet, ethIP4TCP[:20], false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fast, ok := fastPacketMetadata(tc.raw, tc.link)
			require.Equal(t, tc.wantFast, ok)
			if ok {
				ref := referencePacketMetadata(tc.raw, tc.link)
				require.Equal(t, ref, fast)
			}
		})
	}
}

func TestPCAPDBEndToEndNewWiresharkProtocols(t *testing.T) {
	var frames [][]byte

	eth := func(src, dst net.HardwareAddr, et layers.EthernetType) *layers.Ethernet {
		return &layers.Ethernet{SrcMAC: src, DstMAC: dst, EthernetType: et}
	}
	cMAC := net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}
	sMAC := net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x02}

	// 1. VRRPv2 IPv4
	vrrp := make([]byte, 20)
	vrrp[0] = 0x21 // v2, Advertisement
	vrrp[1] = 77   // VRID
	vrrp[2] = 200  // Priority
	vrrp[3] = 1    // 1 IP
	vrrp[5] = 1    // 1s
	copy(vrrp[8:12], net.IPv4(10, 50, 0, 1).To4())
	frames = append(frames, serializeDBTestLayers(t,
		eth(cMAC, net.HardwareAddr{0x01, 0x00, 0x5e, 0x00, 0x00, 0x12}, layers.EthernetTypeIPv4),
		&layers.IPv4{Version: 4, IHL: 5, TTL: 255, Protocol: 112, SrcIP: net.IPv4(10, 50, 0, 10), DstIP: net.IPv4(224, 0, 0, 18)},
		gopacket.Payload(vrrp),
	))

	// 2. EAPOL EAP-Response Identity
	idStr := "svc-net@corp.local"
	eap := make([]byte, 5+len(idStr))
	eap[0] = 2
	eap[1] = 3
	binary.BigEndian.PutUint16(eap[2:4], uint16(len(eap)))
	eap[4] = 1
	copy(eap[5:], idStr)
	eapol := append([]byte{0x02, 0x00, byte(len(eap) >> 8), byte(len(eap))}, eap...)
	frames = append(frames, serializeDBTestLayers(t,
		eth(cMAC, net.HardwareAddr{0x01, 0x80, 0xc2, 0x00, 0x00, 0x03}, layers.EthernetTypeEAPOL),
		gopacket.Payload(eapol),
	))

	// 3. CDP v2
	cdpTLV := func(typ uint16, val []byte) []byte {
		b := make([]byte, 4+len(val))
		binary.BigEndian.PutUint16(b[0:2], typ)
		binary.BigEndian.PutUint16(b[2:4], uint16(len(b)))
		copy(b[4:], val)
		return b
	}
	var cdp bytes.Buffer
	cdp.Write([]byte{0x02, 180, 0x00, 0x00})
	cdp.Write(cdpTLV(0x0001, []byte("dist-sw-09")))
	cdp.Write(cdpTLV(0x0003, []byte("TenGigabitEthernet1/0/1")))
	cdp.Write(cdpTLV(0x000a, []byte{0x00, 50}))
	llc := append([]byte{0xaa, 0xaa, 0x03, 0x00, 0x00, 0x0c, 0x20, 0x00}, cdp.Bytes()...)
	var cdpFrame []byte
	cdpFrame = append(cdpFrame, 0x01, 0x00, 0x0c, 0xcc, 0xcc, 0xcc)
	cdpFrame = append(cdpFrame, cMAC...)
	cdpFrame = append(cdpFrame, byte(len(llc)>>8), byte(len(llc)))
	cdpFrame = append(cdpFrame, llc...)
	frames = append(frames, cdpFrame)

	// 4. sFlow v5 (UDP/6343)
	var sf bytes.Buffer
	putU32 := func(v uint32) {
		var tmp [4]byte
		binary.BigEndian.PutUint32(tmp[:], v)
		sf.Write(tmp[:])
	}
	putU32(5)
	putU32(1)
	sf.Write(net.IPv4(10, 99, 0, 1).To4())
	putU32(0)
	putU32(1)
	putU32(12000)
	putU32(0) // 0 samples (valid minimal datagram)
	sfIP := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: net.IPv4(10, 99, 0, 1), DstIP: net.IPv4(10, 99, 0, 2)}
	sfUDP := &layers.UDP{SrcPort: 41000, DstPort: 6343}
	require.NoError(t, sfUDP.SetNetworkLayerForChecksum(sfIP))
	frames = append(frames, serializeDBTestLayers(t, eth(cMAC, sMAC, layers.EthernetTypeIPv4), sfIP, sfUDP, gopacket.Payload(sf.Bytes())))

	// Helper to append a complete TCP flow
	addTCPFlow := func(cIP, sIP net.IP, cPort, sPort uint16, chunks []struct {
		client bool
		data   []byte
	}) {
		cSeq, sSeq := uint32(1000), uint32(5000)
		emit := func(client, syn, ack, psh, fin bool, seq, ackNum uint32, payload []byte) {
			e := eth(cMAC, sMAC, layers.EthernetTypeIPv4)
			ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: cIP, DstIP: sIP}
			tcp := &layers.TCP{SrcPort: layers.TCPPort(cPort), DstPort: layers.TCPPort(sPort), Seq: seq, Ack: ackNum, DataOffset: 5, Window: 65535, SYN: syn, ACK: ack, PSH: psh, FIN: fin}
			if !client {
				e.SrcMAC, e.DstMAC = sMAC, cMAC
				ip.SrcIP, ip.DstIP = sIP, cIP
				tcp.SrcPort, tcp.DstPort = layers.TCPPort(sPort), layers.TCPPort(cPort)
			}
			require.NoError(t, tcp.SetNetworkLayerForChecksum(ip))
			if len(payload) > 0 {
				frames = append(frames, serializeDBTestLayers(t, e, ip, tcp, gopacket.Payload(payload)))
			} else {
				frames = append(frames, serializeDBTestLayers(t, e, ip, tcp))
			}
		}
		emit(true, true, false, false, false, cSeq, 0, nil)
		cSeq++
		emit(false, true, true, false, false, sSeq, cSeq, nil)
		sSeq++
		emit(true, false, true, false, false, cSeq, sSeq, nil)
		for _, ch := range chunks {
			if ch.client {
				emit(true, false, true, true, false, cSeq, sSeq, ch.data)
				cSeq += uint32(len(ch.data))
			} else {
				emit(false, false, true, true, false, sSeq, cSeq, ch.data)
				sSeq += uint32(len(ch.data))
			}
		}
		emit(true, false, true, false, true, cSeq, sSeq, nil)
		cSeq++
		emit(false, false, true, false, true, sSeq, cSeq, nil)
		sSeq++
		emit(true, false, true, false, false, cSeq, sSeq, nil)
	}

	// 5. FastCGI v1 on TCP/9000
	fcgiRec := func(t uint8, id uint16, body []byte) []byte {
		h := make([]byte, 8+len(body))
		h[0], h[1] = 1, t
		binary.BigEndian.PutUint16(h[2:4], id)
		binary.BigEndian.PutUint16(h[4:6], uint16(len(body)))
		copy(h[8:], body)
		return h
	}
	kv := func(k, v string) []byte {
		return append(append([]byte{byte(len(k)), byte(len(v))}, k...), v...)
	}
	params := append(kv("REQUEST_METHOD", "GET"), kv("SCRIPT_FILENAME", "/srv/app.php")...)
	addTCPFlow(net.IPv4(10, 20, 0, 1), net.IPv4(10, 20, 0, 2), 40001, 9000, []struct {
		client bool
		data   []byte
	}{
		{client: true, data: append(fcgiRec(1, 1, []byte{0, 1, 1, 0, 0, 0, 0, 0}), append(fcgiRec(4, 1, params), fcgiRec(4, 1, nil)...)...)},
		{client: false, data: append(fcgiRec(6, 1, []byte("Status: 200\r\n\r\nhi")), fcgiRec(3, 1, make([]byte, 8))...)},
	})

	// 6. SOCKS4a -> carried HTTP/1.1
	socksReq := append([]byte{0x04, 0x01, 0x00, 0x50, 0, 0, 0, 1}, []byte("admin\x00backend.corp\x00")...)
	socksRep := []byte{0x00, 0x5a, 0x00, 0x50, 10, 30, 0, 9}
	addTCPFlow(net.IPv4(10, 30, 0, 1), net.IPv4(10, 30, 0, 2), 40002, 1080, []struct {
		client bool
		data   []byte
	}{
		{client: true, data: socksReq},
		{client: false, data: socksRep},
		{client: true, data: []byte("GET /status HTTP/1.1\r\nHost: backend.corp\r\n\r\n")},
		{client: false, data: []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")},
	})

	// Write classic PCAP file
	var pcapBuf bytes.Buffer
	pw := pcapgo.NewWriter(&pcapBuf)
	require.NoError(t, pw.WriteFileHeader(65535, layers.LinkTypeEthernet))
	base := time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC)
	for i, raw := range frames {
		require.NoError(t, pw.WritePacket(gopacket.CaptureInfo{
			Timestamp:     base.Add(time.Duration(i) * time.Millisecond),
			CaptureLength: len(raw),
			Length:        len(raw),
		}, raw))
	}
	inputPath := filepath.Join(t.TempDir(), "wireshark_round.pcap")
	require.NoError(t, os.WriteFile(inputPath, pcapBuf.Bytes(), 0o600))

	m := testManager(t)
	db, err := m.GetOrCreate(inputPath, WithProtocols(true))
	require.NoError(t, err)
	defer db.Close()

	handle, err := m.Acquire(context.Background(), db.ID)
	require.NoError(t, err)
	defer handle.Close()

	// 1. CaptureOverview contains all new protocols + carried HTTP
	ov, err := db.CaptureOverview()
	require.NoError(t, err)
	protoCounts := map[string]int64{}
	for _, p := range ov.Protocols {
		protoCounts[p.Protocol] = p.Count
	}
	for _, want := range []string{"vrrp", "eapol", "cdp", "sflow", "fastcgi", "socks4", "http"} {
		require.Greater(t, protoCounts[want], int64(0), "expected protocol %q in CaptureOverview, got %+v", want, protoCounts)
	}

	// 2. JSONB QueryField queries
	cdpRows, err := db.QueryProtocols(QueryProtocol("cdp"), QueryField(`$."Device ID"`, "dist-sw-09"))
	require.NoError(t, err)
	require.Len(t, cdpRows, 1)

	fcgiRows, err := db.QueryProtocols(QueryProtocol("fastcgi"), QueryField(`$."Script Filename"`, "/srv/app.php"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(fcgiRows), 1)

	sflowRows, err := db.QueryProtocols(QueryProtocol("sflow"), QueryField(`$."Agent Address"`, "10.99.0.1"))
	require.NoError(t, err)
	require.Len(t, sflowRows, 1)

	socksRows, err := db.QueryProtocols(QueryProtocol("socks4"), QueryField(`$."Destination Host"`, "backend.corp"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(socksRows), 1)

	vrrpRows, err := db.QueryProtocols(QueryProtocol("vrrp"), QueryField(`$."Virtual Router ID"`, 77))
	require.NoError(t, err)
	require.Len(t, vrrpRows, 1)

	// 3. QueryPacketView + PacketDetailMessages
	page, err := handle.QueryPacketView(PacketViewFilter{Limit: 100})
	require.NoError(t, err)
	require.Equal(t, len(frames), len(page.Packets))
	completed, _, err := handle.PacketDetailMessages(1, 1<<20)
	require.NoError(t, err)
	require.NotEmpty(t, completed)
	require.Equal(t, "vrrp", completed[0].Protocol)

	// 4. Lossless byte-for-byte Export
	exportPath := filepath.Join(t.TempDir(), "exported.pcap")
	_, err = db.Export(exportPath)
	require.NoError(t, err)
	exported, err := os.ReadFile(exportPath)
	require.NoError(t, err)
	require.Equal(t, pcapBuf.Bytes(), exported, "exported capture must be byte-for-byte identical")

	// 5. Deep validation (SHA-256 + SQLite quick_check)
	val, err := m.Validate(context.Background(), db.ID, true)
	require.NoError(t, err)
	require.True(t, val.Valid, "deep validation failed: %+v", val)
}

func TestFastPacketMetadataStackedVLANNoPanic(t *testing.T) {
	// 10 stacked 4-digit Dot1Q VLAN tags exceed the 32-byte stack scratch buffer
	// in fastPacketMetadata; it must safely fall back to gopacket without panicking
	// and preserve exact metadata parity.
	var frame []byte
	frame = append(frame, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff) // dst MAC
	frame = append(frame, 0x00, 0x11, 0x22, 0x33, 0x44, 0x55) // src MAC
	frame = append(frame, 0x81, 0x00)                         // 802.1Q
	for i := 0; i < 10; i++ {
		var tag [4]byte
		binary.BigEndian.PutUint16(tag[0:2], uint16(1000+i))
		if i < 9 {
			binary.BigEndian.PutUint16(tag[2:4], uint16(layers.EthernetTypeDot1Q))
		} else {
			binary.BigEndian.PutUint16(tag[2:4], uint16(layers.EthernetTypeIPv4))
		}
		frame = append(frame, tag[:]...)
	}
	ip4 := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: net.IPv4(10, 0, 0, 1), DstIP: net.IPv4(10, 0, 0, 2)}
	udp := &layers.UDP{SrcPort: 12345, DstPort: 53}
	require.NoError(t, udp.SetNetworkLayerForChecksum(ip4))
	frame = append(frame, serializeDBTestLayers(t, ip4, udp, gopacket.Payload([]byte("hi")))...)

	_, ok := fastPacketMetadata(frame, layers.LinkTypeEthernet)
	require.False(t, ok, "deeply stacked VLAN frame should safely fall back without panicking")

	got := packetMetadata(frame, layers.LinkTypeEthernet)
	want := referencePacketMetadata(frame, layers.LinkTypeEthernet)
	require.Equal(t, want, got)
	require.Equal(t, "1000,1001,1002,1003,1004,1005,1006,1007,1008,1009", got.VLANStack)
}

func TestBatchInsertSafetyNoPanic(t *testing.T) {
	_, err := sqlExecutor(nil)
	require.Error(t, err)

	err = execBatchedRows(nil, nil, "INSERT INTO x VALUES ", "(?)", "", 0, 1, func([]any, int) {})
	require.Error(t, err)

	err = execBatchedRows(nil, nil, "INSERT INTO x VALUES ", "(?)", "", 1, 0, func([]any, int) {})
	require.NoError(t, err)

	err = execBatchedRows(nil, nil, "INSERT INTO x VALUES ", "(?)", "", 1, 1, func([]any, int) {})
	require.Error(t, err)
}

func TestSessionIndexerLinearAssociationAndOverflow(t *testing.T) {
	meta := &PCAPFileDBMetadata{PacketCount: 100}
	s := newSessionIndexer(meta)
	state := s.newSession("tcp", pcaputil.CaptureDomain{}, "10.0.0.1", "10.0.0.2", 40000, 80, false)
	now := time.Now().UTC()
	require.NoError(t, s.packet(state, 0, []pcaputil.PacketReference{{Number: 7}}, now))
	require.NoError(t, s.packet(state, 1, []pcaputil.PacketReference{{Number: 8}}, now))

	// Clear batch (simulating cross-batch commit boundary) and verify O(1) resolution
	// works with db == nil (proving zero SQL queries for both hits and L2/L3 misses).
	s.clearBatch()

	sid, stid, err := s.association(context.Background(), nil, &pcaputil.ProtocolEvent{
		SourceBytes: pcaputil.ByteSource{PacketRefs: []pcaputil.PacketReference{{Number: 7}}},
	})
	require.NoError(t, err)
	require.Equal(t, state.session.ID, sid)
	require.Equal(t, state.streams[0].ID, stid)

	// Non-session L2/L3 packet (packet #42) returns (0, 0, nil) with zero SQL calls.
	sid, stid, err = s.association(context.Background(), nil, &pcaputil.ProtocolEvent{
		SourceBytes: pcaputil.ByteSource{PacketRefs: []pcaputil.PacketReference{{Number: 42}}},
	})
	require.NoError(t, err)
	require.Zero(t, sid)
	require.Zero(t, stid)

	// Adversarial packet numbers (0, math.MaxUint64) and nil event must not panic.
	sid, stid, err = s.association(context.Background(), nil, nil)
	require.NoError(t, err)
	require.Zero(t, sid)
	require.Zero(t, stid)

	sid, stid, err = s.association(context.Background(), nil, &pcaputil.ProtocolEvent{
		SourceBytes: pcaputil.ByteSource{PacketRefs: []pcaputil.PacketReference{{Number: 0}, {Number: math.MaxUint64}}},
	})
	require.NoError(t, err)
	require.Zero(t, sid)
	require.Zero(t, stid)

	// Verify overflow fallback queries SQLite using session_packets_reverse.
	dbPath := filepath.Join(t.TempDir(), "overflow.sqlite")
	wdb, err := openIndex(dbPath, true, true)
	require.NoError(t, err)
	defer wdb.Close()
	require.NoError(t, createIndex(context.Background(), wdb, &PCAPFileDBMetadata{DatasetID: "overflow-test", State: StateIndexing}))
	require.NoError(t, insertCaptureInterfacesBatch(context.Background(), wdb, []PCAPCaptureInterface{{Model: gorm.Model{ID: 1}, LinkType: int(layers.LinkTypeEthernet)}}))
	require.NoError(t, insertPacketsBatch(context.Background(), wdb, []Packet{{Model: gorm.Model{ID: 15}, CaptureInterfaceID: 1, LinkType: int(layers.LinkTypeEthernet), Data: []byte{0}}}))

	s2 := newSessionIndexer(&PCAPFileDBMetadata{PacketCount: 100})
	st2 := s2.newSession("udp", pcaputil.CaptureDomain{}, "10.0.0.1", "8.8.8.8", 53000, 53, false)
	s2.packetOverflow = true // force overflow path
	require.NoError(t, s2.packet(st2, 0, []pcaputil.PacketReference{{Number: 15}}, now))
	require.NoError(t, s2.flush(context.Background(), wdb))
	s2.clearBatch()

	sid, stid, err = s2.association(context.Background(), wdb, &pcaputil.ProtocolEvent{
		SourceBytes: pcaputil.ByteSource{PacketRefs: []pcaputil.PacketReference{{Number: 15}}},
	})
	require.NoError(t, err)
	require.Equal(t, st2.session.ID, sid)
	require.Equal(t, st2.streams[0].ID, stid)

	sid, stid, err = s2.association(context.Background(), wdb, &pcaputil.ProtocolEvent{
		SourceBytes: pcaputil.ByteSource{PacketRefs: []pcaputil.PacketReference{{Number: 99}}},
	})
	require.NoError(t, err)
	require.Zero(t, sid)
	require.Zero(t, stid)
}

func TestCaptureOverviewEmptyAndSinglePassParity(t *testing.T) {
	// Empty PCAP (valid header, 0 packets)
	var emptyBuf bytes.Buffer
	pw := pcapgo.NewWriter(&emptyBuf)
	require.NoError(t, pw.WriteFileHeader(65535, layers.LinkTypeEthernet))
	emptyPath := filepath.Join(t.TempDir(), "empty.pcap")
	require.NoError(t, os.WriteFile(emptyPath, emptyBuf.Bytes(), 0o600))

	m := testManager(t)
	db, err := m.GetOrCreate(emptyPath, WithProtocols(true))
	require.NoError(t, err)
	defer db.Close()

	ov, err := db.CaptureOverview()
	require.NoError(t, err)
	require.Zero(t, ov.ProtocolKindCount)
	require.Nil(t, ov.FirstTimestampNS)
	require.Nil(t, ov.LastTimestampNS)
	require.Empty(t, ov.Protocols)
	require.Empty(t, ov.Statuses)
	require.Empty(t, ov.Transports)
}
