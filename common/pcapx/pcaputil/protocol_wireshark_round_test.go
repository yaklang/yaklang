package pcaputil

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
	"github.com/stretchr/testify/require"
)

func buildTestPCAP(t *testing.T, linkType layers.LinkType, frames ...[]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := pcapgo.NewWriter(&buf)
	require.NoError(t, w.WriteFileHeader(65535, linkType))
	base := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	for i, raw := range frames {
		require.NoError(t, w.WritePacket(gopacket.CaptureInfo{
			Timestamp:     base.Add(time.Duration(i) * time.Millisecond),
			CaptureLength: len(raw),
			Length:        len(raw),
		}, raw))
	}
	return buf.Bytes()
}

func vrrpV3TestChecksum(srcIP, dstIP net.IP, ipv6 bool, w []byte) uint16 {
	if ipv6 {
		var pseudo [40]byte
		copy(pseudo[0:16], srcIP.To16())
		copy(pseudo[16:32], dstIP.To16())
		binary.BigEndian.PutUint32(pseudo[32:36], uint32(len(w)))
		pseudo[39] = 112
		return onesComplementChecksum(pseudo[:], w)
	}
	var pseudo [12]byte
	copy(pseudo[0:4], srcIP.To4())
	copy(pseudo[4:8], dstIP.To4())
	pseudo[9] = 112
	binary.BigEndian.PutUint16(pseudo[10:12], uint16(len(w)))
	return onesComplementChecksum(pseudo[:], w)
}

func serializeTestLayers(t *testing.T, ls ...gopacket.SerializableLayer) []byte {
	t.Helper()
	buf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, ls...))
	return append([]byte(nil), buf.Bytes()...)
}

func testEth(etherType layers.EthernetType) *layers.Ethernet {
	return &layers.Ethernet{
		SrcMAC:       net.HardwareAddr{0x00, 0x11, 0x22, 0x33, 0x44, 0x55},
		DstMAC:       net.HardwareAddr{0x01, 0x00, 0x5e, 0x00, 0x00, 0x12},
		EthernetType: etherType,
	}
}

func buildTCPFlowPCAP(t *testing.T, srcPort, dstPort uint16, chunks []struct {
	client bool
	data   []byte
}) []byte {
	t.Helper()
	cIP := net.IPv4(10, 10, 1, 10)
	sIP := net.IPv4(10, 10, 1, 20)
	cMAC := net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}
	sMAC := net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x02}
	var frames [][]byte
	cSeq, sSeq := uint32(1000), uint32(5000)

	emit := func(client bool, syn, ack, psh, fin bool, seq, ackNum uint32, payload []byte) {
		eth := &layers.Ethernet{SrcMAC: cMAC, DstMAC: sMAC, EthernetType: layers.EthernetTypeIPv4}
		ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: cIP, DstIP: sIP}
		tcp := &layers.TCP{
			SrcPort: layers.TCPPort(srcPort), DstPort: layers.TCPPort(dstPort),
			Seq: seq, Ack: ackNum, DataOffset: 5, Window: 65535,
			SYN: syn, ACK: ack, PSH: psh, FIN: fin,
		}
		if !client {
			eth.SrcMAC, eth.DstMAC = sMAC, cMAC
			ip.SrcIP, ip.DstIP = sIP, cIP
			tcp.SrcPort, tcp.DstPort = layers.TCPPort(dstPort), layers.TCPPort(srcPort)
		}
		require.NoError(t, tcp.SetNetworkLayerForChecksum(ip))
		if len(payload) > 0 {
			frames = append(frames, serializeTestLayers(t, eth, ip, tcp, gopacket.Payload(payload)))
		} else {
			frames = append(frames, serializeTestLayers(t, eth, ip, tcp))
		}
	}

	// 3-way handshake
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
	// FIN teardown
	emit(true, false, true, false, true, cSeq, sSeq, nil)
	cSeq++
	emit(false, false, true, false, true, sSeq, cSeq, nil)
	sSeq++
	emit(true, false, true, false, false, cSeq, sSeq, nil)

	return buildTestPCAP(t, layers.LinkTypeEthernet, frames...)
}

func TestVRRPDissectorAndDisplayFilter(t *testing.T) {
	// 1. VRRPv2 IPv4 valid checksum + 2 VIPs + simple auth
	v2 := make([]byte, 24)
	v2[0] = (2 << 4) | 1 // version 2, type 1 (Advertisement)
	v2[1] = 10           // VRID
	v2[2] = 200          // Priority
	v2[3] = 2            // Count IP Addrs
	v2[4] = 1            // Auth Type = Simple
	v2[5] = 1            // Adver Int = 1s
	copy(v2[8:12], net.IPv4(10, 0, 0, 1).To4())
	copy(v2[12:16], net.IPv4(10, 0, 0, 2).To4())
	copy(v2[16:24], []byte("secretpw"))
	binary.BigEndian.PutUint16(v2[6:8], onesComplementChecksum(v2))

	fV2Valid := serializeTestLayers(t, testEth(layers.EthernetTypeIPv4),
		&layers.IPv4{Version: 4, IHL: 5, TTL: 255, Protocol: 112, SrcIP: net.IPv4(10, 0, 0, 11), DstIP: net.IPv4(224, 0, 0, 18)},
		gopacket.Payload(v2))

	// 2. VRRPv2 bad checksum
	v2Bad := bytes.Clone(v2)
	v2Bad[6] ^= 0xff
	fV2Bad := serializeTestLayers(t, testEth(layers.EthernetTypeIPv4),
		&layers.IPv4{Version: 4, IHL: 5, TTL: 255, Protocol: 112, SrcIP: net.IPv4(10, 0, 0, 12), DstIP: net.IPv4(224, 0, 0, 18)},
		gopacket.Payload(v2Bad))

	// 3. VRRPv3 IPv6 valid pseudo-header checksum
	src6 := net.ParseIP("fe80::10").To16()
	dst6 := net.ParseIP("ff02::12").To16()
	v3 := make([]byte, 8+32)
	v3[0] = (3 << 4) | 1
	v3[1] = 42
	v3[2] = 150
	v3[3] = 2
	binary.BigEndian.PutUint16(v3[4:6], 100) // 100 centiseconds
	copy(v3[8:24], net.ParseIP("fe80::1").To16())
	copy(v3[24:40], net.ParseIP("2001:db8::1").To16())
	binary.BigEndian.PutUint16(v3[6:8], vrrpV3TestChecksum(src6, dst6, true, v3))

	fV3IPv6 := serializeTestLayers(t, testEth(layers.EthernetTypeIPv6),
		&layers.IPv6{Version: 6, HopLimit: 255, NextHeader: 112, SrcIP: src6, DstIP: dst6},
		gopacket.Payload(v3))

	// 4. Truncated VRRP
	fTrunc := serializeTestLayers(t, testEth(layers.EthernetTypeIPv4),
		&layers.IPv4{Version: 4, IHL: 5, TTL: 255, Protocol: 112, SrcIP: net.IPv4(10, 0, 0, 13), DstIP: net.IPv4(224, 0, 0, 18)},
		gopacket.Payload([]byte{0x21, 0x0a, 0x64}))

	pcapData := buildTestPCAP(t, layers.LinkTypeEthernet, fV2Valid, fV2Bad, fV3IPv6, fTrunc)
	var events []*ProtocolEvent
	err := ReplayPcap(bytes.NewReader(pcapData), WithBinParser(func(e *ProtocolEvent) {
		if e.Protocol == "vrrp" {
			events = append(events, e)
		}
	}))
	require.NoError(t, err)
	require.Len(t, events, 4)

	require.Equal(t, "decoded", events[0].Status)
	require.Equal(t, uint8(2), events[0].Session["Version"])
	require.Equal(t, uint8(10), events[0].Session["Virtual Router ID"])
	require.Equal(t, true, events[0].Session["Checksum Valid"])
	require.Equal(t, false, events[0].Session["Authentication Verified"])
	require.Equal(t, []string{"10.0.0.1", "10.0.0.2"}, events[0].Session["IPv4 Addresses"])

	require.Equal(t, "decoded", events[1].Status)
	require.Equal(t, false, events[1].Session["Checksum Valid"])

	require.Equal(t, "decoded", events[2].Status)
	require.Equal(t, uint8(3), events[2].Session["Version"])
	require.Equal(t, true, events[2].Session["Checksum Valid"])
	require.Equal(t, uint16(100), events[2].Session["Adver Interval"])
	require.Equal(t, []string{"fe80::1", "2001:db8::1"}, events[2].Session["IPv6 Addresses"])

	require.NotEqual(t, "decoded", events[3].Status)

	// Display filter checks
	fltV2, err := CompileDisplayFilter(`vrrp.version == 2 and vrrp.virt_rtr_id == 10 and vrrp.prio == 200 and vrrp.ip_addr == 10.0.0.2 and vrrp.checksum_valid == true`)
	require.NoError(t, err)
	require.True(t, fltV2.Match(events[0]))
	require.False(t, fltV2.Match(events[1]))

	fltV3, err := CompileDisplayFilter(`vrrp.version == 3 and vrrp.ipv6_addr == 2001:db8::1 and vrrp.adver_int == 100`)
	require.NoError(t, err)
	require.True(t, fltV3.Match(events[2]))
	require.False(t, fltV3.Match(events[0]))
}

func TestEAPOLDissectorAndDisplayFilter(t *testing.T) {
	paeMAC := net.HardwareAddr{0x01, 0x80, 0xc2, 0x00, 0x00, 0x03}
	supMAC := net.HardwareAddr{0x00, 0xaa, 0xbb, 0xcc, 0xdd, 0xee}

	// 1. EAPOL-Start
	fStart := serializeTestLayers(t, &layers.Ethernet{SrcMAC: supMAC, DstMAC: paeMAC, EthernetType: layers.EthernetTypeEAPOL},
		gopacket.Payload([]byte{0x02, 0x01, 0x00, 0x00}))

	// 2. VLAN-tagged EAP-Response Identity ("alice@corp.local")
	id := "alice@corp.local"
	eapBody := make([]byte, 5+len(id))
	eapBody[0] = 2 // Response
	eapBody[1] = 7 // ID
	binary.BigEndian.PutUint16(eapBody[2:4], uint16(len(eapBody)))
	eapBody[4] = 1 // Identity
	copy(eapBody[5:], id)
	eapolID := append([]byte{0x02, 0x00, byte(len(eapBody) >> 8), byte(len(eapBody))}, eapBody...)
	fVLANID := serializeTestLayers(t,
		&layers.Ethernet{SrcMAC: supMAC, DstMAC: paeMAC, EthernetType: layers.EthernetTypeDot1Q},
		&layers.Dot1Q{VLANIdentifier: 42, Type: layers.EthernetTypeEAPOL},
		gopacket.Payload(eapolID))

	// 3. WPA2/RSN 4-Way Handshake Message 1 of 4
	buildKey := func(keyInfo uint16, replay uint64, keyData []byte) []byte {
		body := make([]byte, 95+len(keyData))
		body[0] = 2 // RSN Key Descriptor
		binary.BigEndian.PutUint16(body[1:3], keyInfo)
		binary.BigEndian.PutUint16(body[3:5], 16) // CCMP 128-bit key len
		binary.BigEndian.PutUint64(body[5:13], replay)
		body[13] = 0xaa // Nonce byte
		binary.BigEndian.PutUint16(body[93:95], uint16(len(keyData)))
		copy(body[95:], keyData)
		out := make([]byte, 4+len(body))
		out[0] = 0x02
		out[1] = 0x03 // EAPOL-Key
		binary.BigEndian.PutUint16(out[2:4], uint16(len(body)))
		copy(out[4:], body)
		return serializeTestLayers(t, &layers.Ethernet{SrcMAC: supMAC, DstMAC: paeMAC, EthernetType: layers.EthernetTypeEAPOL}, gopacket.Payload(out))
	}
	// Msg 1: Pairwise(0x0008) | ACK(0x0080) | Version 2 -> 0x008a
	fMsg1 := buildKey(0x008a, 7, nil)
	// Msg 2: Pairwise(0x0008) | MIC(0x0100) | Version 2 -> 0x010a, with RSN IE key data
	fMsg2 := buildKey(0x010a, 7, []byte{0x30, 0x14, 0x01, 0x00})
	// Msg 3: Pairwise | Install(0x0040) | ACK | MIC | Secure(0x0200) -> 0x03ca
	fMsg3 := buildKey(0x03ca, 8, []byte{0xdd, 0x10})
	// Msg 4: Pairwise | MIC | Secure -> 0x030a, empty key data
	fMsg4 := buildKey(0x030a, 8, nil)

	// 4. Truncated EAPOL-Key (only 20 bytes instead of 95)
	fTrunc := serializeTestLayers(t, &layers.Ethernet{SrcMAC: supMAC, DstMAC: paeMAC, EthernetType: layers.EthernetTypeEAPOL},
		gopacket.Payload(append([]byte{0x02, 0x03, 0x00, 0x14, 0x02}, make([]byte, 19)...)))

	pcapData := buildTestPCAP(t, layers.LinkTypeEthernet, fStart, fVLANID, fMsg1, fMsg2, fMsg3, fMsg4, fTrunc)
	var events []*ProtocolEvent
	err := ReplayPcap(bytes.NewReader(pcapData), WithBinParser(func(e *ProtocolEvent) {
		if e.Protocol == "eapol" {
			events = append(events, e)
		}
	}))
	require.NoError(t, err)
	require.Len(t, events, 7)

	require.Equal(t, "decoded", events[0].Status)
	require.Equal(t, "EAPOL-Start", events[0].Session["Packet Name"])

	require.Equal(t, "decoded", events[1].Status)
	eapMap := events[1].Session["EAP"].(map[string]any)
	require.Equal(t, "alice@corp.local", eapMap["Identity"])

	for idx, want := range []string{"Message 1 of 4", "Message 2 of 4", "Message 3 of 4", "Message 4 of 4"} {
		ev := events[2+idx]
		require.Equal(t, "decoded", ev.Status)
		kd := ev.Session["Key Descriptor"].(map[string]any)
		require.Equal(t, want, kd["Handshake Message"])
		require.Equal(t, false, kd["MIC Verified"])
	}
	require.NotEqual(t, "decoded", events[6].Status)

	fltID, err := CompileDisplayFilter(`eap.code == 2 and eap.identity == "alice@corp.local"`)
	require.NoError(t, err)
	require.True(t, fltID.Match(events[1]))
	require.False(t, fltID.Match(events[2]))

	fltKey, err := CompileDisplayFilter(`eapol.keydes.type == 2 and eapol.keydes.handshake_message == "Message 1 of 4" and eapol.keydes.replay_counter == 7`)
	require.NoError(t, err)
	require.True(t, fltKey.Match(events[2]))
	require.False(t, fltKey.Match(events[3]))
}

func TestCDPDissectorAndDisplayFilter(t *testing.T) {
	cdpTLV := func(typ uint16, val []byte) []byte {
		b := make([]byte, 4+len(val))
		binary.BigEndian.PutUint16(b[0:2], typ)
		binary.BigEndian.PutUint16(b[2:4], uint16(len(b)))
		copy(b[4:], val)
		return b
	}
	// Addresses TLV: count=1, protoType=1 (NLPID), protoLen=1, proto=0xcc (IPv4), addrLen=4, 10.10.0.1
	addrVal := []byte{
		0x00, 0x00, 0x00, 0x01,
		0x01, 0x01, 0xcc,
		0x00, 0x04, 10, 10, 0, 1,
	}
	var cdp bytes.Buffer
	cdp.Write([]byte{0x02, 180, 0x00, 0x00}) // version 2, TTL 180, checksum placeholder
	cdp.Write(cdpTLV(0x0001, []byte("core-sw-01")))
	cdp.Write(cdpTLV(0x0002, addrVal))
	cdp.Write(cdpTLV(0x0003, []byte("GigabitEthernet0/1")))
	cdp.Write(cdpTLV(0x0004, []byte{0x00, 0x00, 0x00, 0x29})) // Router + Switch + IGMP
	cdp.Write(cdpTLV(0x0005, []byte("Cisco IOS XE 17.9")))
	cdp.Write(cdpTLV(0x0006, []byte("cisco C9300-48P")))
	cdp.Write(cdpTLV(0x0009, []byte("corp-vtp")))
	cdp.Write(cdpTLV(0x000a, []byte{0x00, 100})) // Native VLAN 100
	cdp.Write(cdpTLV(0x000b, []byte{0x01}))      // Full duplex
	cdp.Write(cdpTLV(0x0099, []byte{0xde, 0xad}))
	cdpBytes := cdp.Bytes()
	binary.BigEndian.PutUint16(cdpBytes[2:4], onesComplementChecksum(cdpBytes))

	// Build 802.3 Ethernet + LLC/SNAP (AA AA 03 00 00 0C 20 00) + CDP
	llcSnap := append([]byte{0xaa, 0xaa, 0x03, 0x00, 0x00, 0x0c, 0x20, 0x00}, cdpBytes...)
	var frame []byte
	frame = append(frame, 0x01, 0x00, 0x0c, 0xcc, 0xcc, 0xcc) // CDP multicast dst
	frame = append(frame, 0x00, 0x11, 0x22, 0x33, 0x44, 0x55) // src
	frame = append(frame, byte(len(llcSnap)>>8), byte(len(llcSnap)))
	frame = append(frame, llcSnap...)

	// Malformed CDP (TLV length 2 < 4)
	badCDP := []byte{0x02, 180, 0x00, 0x00, 0x00, 0x01, 0x00, 0x02}
	badLLC := append([]byte{0xaa, 0xaa, 0x03, 0x00, 0x00, 0x0c, 0x20, 0x00}, badCDP...)
	var badFrame []byte
	badFrame = append(badFrame, 0x01, 0x00, 0x0c, 0xcc, 0xcc, 0xcc, 0x00, 0x11, 0x22, 0x33, 0x44, 0x55)
	badFrame = append(badFrame, byte(len(badLLC)>>8), byte(len(badLLC)))
	badFrame = append(badFrame, badLLC...)

	pcapData := buildTestPCAP(t, layers.LinkTypeEthernet, frame, badFrame)
	var events []*ProtocolEvent
	err := ReplayPcap(bytes.NewReader(pcapData), WithBinParser(func(e *ProtocolEvent) {
		if e.Protocol == "cdp" {
			events = append(events, e)
		}
	}))
	require.NoError(t, err)
	require.Len(t, events, 2)

	require.Equal(t, "decoded", events[0].Status)
	require.Equal(t, "core-sw-01", events[0].Session["Device ID"])
	require.Equal(t, "GigabitEthernet0/1", events[0].Session["Port ID"])
	require.Equal(t, uint16(100), events[0].Session["Native VLAN"])
	require.Equal(t, "Full", events[0].Session["Duplex"])
	require.Equal(t, []string{"10.10.0.1"}, events[0].Session["Addresses"])
	require.Equal(t, "malformed", events[1].Status)

	flt, err := CompileDisplayFilter(`cdp.deviceid == "core-sw-01" and cdp.native_vlan == 100 and cdp.nrgyz.ip_address == 10.10.0.1 and cdp.duplex == "Full"`)
	require.NoError(t, err)
	require.True(t, flt.Match(events[0]))
}

func TestSFlowDissectorAndDisplayFilter(t *testing.T) {
	putU32 := func(b *bytes.Buffer, v uint32) {
		var tmp [4]byte
		binary.BigEndian.PutUint32(tmp[:], v)
		b.Write(tmp[:])
	}
	putU64 := func(b *bytes.Buffer, v uint64) {
		var tmp [8]byte
		binary.BigEndian.PutUint64(tmp[:], v)
		b.Write(tmp[:])
	}

	buildSFlowDatagram := func(agentIP net.IP) []byte {
		var dg bytes.Buffer
		putU32(&dg, 5) // version 5
		if v4 := agentIP.To4(); v4 != nil {
			putU32(&dg, 1)
			dg.Write(v4)
		} else {
			putU32(&dg, 2)
			dg.Write(agentIP.To16())
		}
		putU32(&dg, 0)     // sub-agent ID
		putU32(&dg, 42)    // sequence number
		putU32(&dg, 99000) // uptime ms
		putU32(&dg, 2)     // 2 samples (1 flow sample + 1 counter sample)

		// Sample 1: Flow Sample (format 1) with Raw Packet Header (format 1) + Extended Switch (format 1001)
		var fs bytes.Buffer
		putU32(&fs, 100)  // seq
		putU32(&fs, 1)    // source_id
		putU32(&fs, 512)  // sampling_rate
		putU32(&fs, 5120) // sample_pool
		putU32(&fs, 0)    // drops
		putU32(&fs, 1)    // input if
		putU32(&fs, 2)    // output if
		putU32(&fs, 2)    // 2 flow records

		// Record 1: Raw Packet Header (format 1)
		rawHdr := make([]byte, 14)
		var r1 bytes.Buffer
		putU32(&r1, 1)  // Ethernet
		putU32(&r1, 64) // frame length
		putU32(&r1, 4)  // stripped
		putU32(&r1, uint32(len(rawHdr)))
		r1.Write(rawHdr)
		r1.Write([]byte{0, 0}) // 4-byte padding
		putU32(&fs, 1)
		putU32(&fs, uint32(r1.Len()))
		fs.Write(r1.Bytes())

		// Record 2: Extended Switch (format 1001)
		var r2 bytes.Buffer
		putU32(&r2, 100) // src VLAN
		putU32(&r2, 0)
		putU32(&r2, 200) // dst VLAN
		putU32(&r2, 1)
		putU32(&fs, 1001)
		putU32(&fs, uint32(r2.Len()))
		fs.Write(r2.Bytes())

		putU32(&dg, 1) // Flow Sample format
		putU32(&dg, uint32(fs.Len()))
		dg.Write(fs.Bytes())

		// Sample 2: Counter Sample (format 2) with Generic Interface Counters (format 1, 88 bytes)
		var cs bytes.Buffer
		putU32(&cs, 55) // seq
		putU32(&cs, 1)  // source_id
		putU32(&cs, 1)  // 1 counter record
		var gc bytes.Buffer
		putU32(&gc, 1)           // ifIndex
		putU32(&gc, 6)           // ifType ethernetCsmacd
		putU64(&gc, 10000000000) // 10Gbps
		putU32(&gc, 1)           // full duplex
		putU32(&gc, 3)           // admin+oper up
		putU64(&gc, 1234567)     // inOctets
		for i := 0; i < 6; i++ { // inUcast..inUnknownProtos
			putU32(&gc, uint32(10+i))
		}
		putU64(&gc, 7654321)     // outOctets
		for i := 0; i < 6; i++ { // outUcast..promiscuous
			putU32(&gc, uint32(20+i))
		}
		putU32(&cs, 1)
		putU32(&cs, uint32(gc.Len()))
		cs.Write(gc.Bytes())

		putU32(&dg, 2) // Counter Sample format
		putU32(&dg, uint32(cs.Len()))
		dg.Write(cs.Bytes())
		return dg.Bytes()
	}

	makeUDPFrame := func(dstPort uint16, payload []byte) []byte {
		ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: net.IPv4(10, 0, 0, 1), DstIP: net.IPv4(10, 0, 0, 200)}
		udp := &layers.UDP{SrcPort: 54321, DstPort: layers.UDPPort(dstPort)}
		require.NoError(t, udp.SetNetworkLayerForChecksum(ip))
		return serializeTestLayers(t, testEth(layers.EthernetTypeIPv4), ip, udp, gopacket.Payload(payload))
	}

	fStd := makeUDPFrame(6343, buildSFlowDatagram(net.IPv4(10, 0, 0, 1)))
	fCustom := makeUDPFrame(9999, buildSFlowDatagram(net.ParseIP("2001:db8::9")))
	fBadImplicit := makeUDPFrame(6343, []byte{0x00, 0x00, 0x00, 0x05, 0x00, 0x00, 0x00, 0x01}) // truncated on implicit port -> refused
	fBadExplicit := makeUDPFrame(9999, []byte{0x00, 0x00, 0x00, 0x05, 0x00, 0x00, 0x00, 0x01}) // truncated on explicit DecodeAs -> fail-closed event

	pcapData := buildTestPCAP(t, layers.LinkTypeEthernet, fStd, fCustom, fBadImplicit, fBadExplicit)
	var events []*ProtocolEvent
	err := ReplayPcap(bytes.NewReader(pcapData),
		WithProtocolDecodeAs("udp", 9999, "sflow"),
		WithBinParser(func(e *ProtocolEvent) {
			if e.Protocol == "sflow" {
				events = append(events, e)
			}
		}))
	require.NoError(t, err)
	require.Len(t, events, 3)

	require.Equal(t, "decoded", events[0].Status)
	require.Equal(t, uint32(5), events[0].Session["Version"])
	require.Equal(t, "10.0.0.1", events[0].Session["Agent Address"])
	require.Equal(t, uint32(512), events[0].Session["Sampling Rate"])
	require.Equal(t, 1, events[0].Session["Flow Samples"])
	require.Equal(t, 1, events[0].Session["Counter Samples"])

	require.Equal(t, "decoded", events[1].Status)
	require.Equal(t, "2001:db8::9", events[1].Session["Agent Address"])

	require.NotEqual(t, "decoded", events[2].Status)

	flt, err := CompileDisplayFilter(`sflow.version == 5 and sflow.agent == 10.0.0.1 and sflow.flow_sample.sampling_rate == 512 and sflow.numsamples == 2`)
	require.NoError(t, err)
	require.True(t, flt.Match(events[0]))
	require.False(t, flt.Match(events[1]))
}

func TestFastCGIDissectorAndDisplayFilter(t *testing.T) {
	fcgiRec := func(recType uint8, reqID uint16, content []byte, padLen uint8) []byte {
		hdr := make([]byte, 8+len(content)+int(padLen))
		hdr[0] = 1
		hdr[1] = recType
		binary.BigEndian.PutUint16(hdr[2:4], reqID)
		binary.BigEndian.PutUint16(hdr[4:6], uint16(len(content)))
		hdr[6] = padLen
		copy(hdr[8:], content)
		return hdr
	}
	fcgiKV := func(k, v string) []byte {
		var b bytes.Buffer
		writeLen := func(n int) {
			if n < 128 {
				b.WriteByte(byte(n))
			} else {
				var tmp [4]byte
				binary.BigEndian.PutUint32(tmp[:], uint32(n)|0x80000000)
				b.Write(tmp[:])
			}
		}
		writeLen(len(k))
		writeLen(len(v))
		b.WriteString(k)
		b.WriteString(v)
		return b.Bytes()
	}

	var paramsBuf bytes.Buffer
	paramsBuf.Write(fcgiKV("REQUEST_METHOD", "POST"))
	paramsBuf.Write(fcgiKV("REQUEST_URI", "/api/v1/login"))
	paramsBuf.Write(fcgiKV("SCRIPT_FILENAME", "/var/www/html/index.php"))
	paramsBuf.Write(fcgiKV("HTTP_HOST", "app.internal"))
	// >127 bytes triggers 4-byte FastCGI value length encoding
	paramsBuf.Write(fcgiKV("X_LONG_HEADER", string(bytes.Repeat([]byte("A"), 140))))

	beginRec := fcgiRec(1, 1, []byte{0x00, 0x01, 0x01, 0, 0, 0, 0, 0}, 0)
	paramsRec := fcgiRec(4, 1, paramsBuf.Bytes(), 2)
	paramsEnd := fcgiRec(4, 1, nil, 0)
	stdinRec := fcgiRec(5, 1, []byte(`{"user":"alice"}`), 0)
	stdinEnd := fcgiRec(5, 1, nil, 0)
	stdoutRec := fcgiRec(6, 1, []byte("Status: 200 OK\r\n\r\nok"), 0)
	endRec := fcgiRec(3, 1, []byte{0, 0, 0, 0, 0, 0, 0, 0}, 0)

	// Concatenate client records and slice into tiny 7-byte segments to test TCP reassembly!
	var clientStream bytes.Buffer
	clientStream.Write(beginRec)
	clientStream.Write(paramsRec)
	clientStream.Write(paramsEnd)
	clientStream.Write(stdinRec)
	clientStream.Write(stdinEnd)

	var chunks []struct {
		client bool
		data   []byte
	}
	rawClient := clientStream.Bytes()
	for i := 0; i < len(rawClient); i += 7 {
		end := min(i+7, len(rawClient))
		chunks = append(chunks, struct {
			client bool
			data   []byte
		}{client: true, data: rawClient[i:end]})
	}
	chunks = append(chunks, struct {
		client bool
		data   []byte
	}{client: false, data: append(stdoutRec, endRec...)})

	// Test on non-standard port 19000 (verifying wire-signature admission without port 9000)
	pcapData := buildTCPFlowPCAP(t, 45678, 19000, chunks)
	var events []*ProtocolEvent
	err := ReplayPcap(bytes.NewReader(pcapData), WithBinParser(func(e *ProtocolEvent) {
		if e.Protocol == "fastcgi" {
			events = append(events, e)
		}
	}))
	require.NoError(t, err)
	require.Len(t, events, 7)

	require.Equal(t, "FCGI_BEGIN_REQUEST", events[0].Session["Packet Name"])
	require.Equal(t, uint16(1), events[0].Session["Role"])
	require.Equal(t, "FCGI_PARAMS", events[1].Session["Packet Name"])
	require.Equal(t, "POST", events[1].Session["Request Method"])
	require.Equal(t, "/var/www/html/index.php", events[1].Session["Script Filename"])
	require.Equal(t, "FCGI_END_REQUEST", events[6].Session["Packet Name"])
	// Correlated from BEGIN_REQUEST + PARAMS via Request ID 1
	require.Equal(t, "/var/www/html/index.php", events[6].Session["Script Filename"])
	require.Equal(t, uint32(0), events[6].Session["App Status"])

	flt, err := CompileDisplayFilter(`fcgi.id == 1 and fcgi.param.script_filename == "/var/www/html/index.php" and fcgi.param.request_method == "POST" and fcgi.param.http_host == "app.internal"`)
	require.NoError(t, err)
	require.True(t, flt.Match(events[1]))
	require.False(t, flt.Match(events[0]))
}

func TestSOCKS4AndCarriedHTTPTunnel(t *testing.T) {
	// SOCKS4a CONNECT -> internal.service.local:8080, userid="proxyuser"
	req := []byte{
		0x04, 0x01, // VER=4, CMD=CONNECT
		0x1f, 0x90, // port 8080
		0x00, 0x00, 0x00, 0x01, // 0.0.0.1 -> SOCKS4a
	}
	req = append(req, []byte("proxyuser\x00internal.service.local\x00")...)
	reply := []byte{0x00, 0x5a, 0x1f, 0x90, 10, 0, 0, 99} // granted

	httpReq := []byte("GET /healthz HTTP/1.1\r\nHost: internal.service.local:8080\r\n\r\n")
	httpResp := []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")

	pcapData := buildTCPFlowPCAP(t, 51234, 1080, []struct {
		client bool
		data   []byte
	}{
		{client: true, data: req},
		{client: false, data: reply},
		{client: true, data: httpReq},
		{client: false, data: httpResp},
	})

	var socksEvents, httpEvents []*ProtocolEvent
	err := ReplayPcap(bytes.NewReader(pcapData), WithBinParser(func(e *ProtocolEvent) {
		switch e.Protocol {
		case "socks4":
			socksEvents = append(socksEvents, e)
		case "http":
			httpEvents = append(httpEvents, e)
		}
	}))
	require.NoError(t, err)
	require.Len(t, socksEvents, 2)
	require.Equal(t, "decoded", socksEvents[0].Status)
	require.Equal(t, true, socksEvents[0].Session["SOCKS4a"])
	require.Equal(t, "internal.service.local", socksEvents[0].Session["Destination Host"])
	require.Equal(t, "proxyuser", socksEvents[0].Session["User ID"])

	require.Equal(t, "decoded", socksEvents[1].Status)
	require.Equal(t, uint8(0x5a), socksEvents[1].Session["Result"])
	require.Equal(t, "socks4->carried", socksEvents[1].Session["Protocol Transition"])

	// Carried HTTP inside the SOCKS4a CONNECT tunnel must be decoded!
	require.Len(t, httpEvents, 2)
	require.Equal(t, "decoded", httpEvents[0].Status)
	require.Equal(t, "decoded", httpEvents[1].Status)

	flt, err := CompileDisplayFilter(`socks4.version == 4 and socks4.command == 1 and socks4.dstport == 8080 and socks4.dsthost == "internal.service.local" and socks4.userid == "proxyuser"`)
	require.NoError(t, err)
	require.True(t, flt.Match(socksEvents[0]))

	// Rejected SOCKS4 reply (0x5b) must not transition to carried protocol
	rejReq := append([]byte{0x04, 0x01, 0x00, 0x50, 93, 184, 216, 34}, []byte("bob\x00")...)
	rejRep := []byte{0x00, 0x5b, 0, 0, 0, 0, 0, 0}
	rejPcap := buildTCPFlowPCAP(t, 51235, 1080, []struct {
		client bool
		data   []byte
	}{
		{client: true, data: rejReq},
		{client: false, data: rejRep},
	})
	var rejEvents []*ProtocolEvent
	require.NoError(t, ReplayPcap(bytes.NewReader(rejPcap), WithBinParser(func(e *ProtocolEvent) {
		if e.Protocol == "socks4" {
			rejEvents = append(rejEvents, e)
		}
	})))
	require.Len(t, rejEvents, 2)
	require.Equal(t, uint8(0x5b), rejEvents[1].Session["Result"])
	require.Nil(t, rejEvents[1].Session["Protocol Transition"])
}

func TestBuildFrameDisplayNodesExtendedLayers(t *testing.T) {
	// 1. LinuxSLL2 -> IPv4 -> ICMPv4
	ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolICMPv4, SrcIP: net.IPv4(10, 0, 0, 1), DstIP: net.IPv4(10, 0, 0, 2)}
	icmp := &layers.ICMPv4{TypeCode: layers.CreateICMPv4TypeCode(layers.ICMPv4TypeEchoRequest, 0), Id: 0x1234, Seq: 5}
	ipBytes := serializeTestLayers(t, ip, icmp, gopacket.Payload([]byte("ping")))
	sll2 := make([]byte, 20)
	binary.BigEndian.PutUint16(sll2[0:2], uint16(layers.EthernetTypeIPv4))
	binary.BigEndian.PutUint32(sll2[4:8], 3) // ifindex 3
	binary.BigEndian.PutUint16(sll2[8:10], 1)
	sll2[10] = 0 // Host
	sll2[11] = 6 // MAC len
	copy(sll2[12:18], []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff})
	rawSLL2 := append(sll2, ipBytes...)

	nodes := BuildFrameDisplayNodes(FrameDisplayInput{Raw: rawSLL2, LinkType: int(layers.LinkTypeLinuxSLL2), PacketID: 1, CapturedLength: len(rawSLL2), OriginalLength: len(rawSLL2)})
	sll2Node := findDisplayRoot(nodes, "Linux SLL2")
	require.NotNil(t, sll2Node)
	require.Contains(t, sll2Node.DisplayValue, "if=3")
	icmpNode := findDisplayRoot(nodes, "ICMPv4")
	require.NotNil(t, icmpNode)
	require.Contains(t, displayNodeNames(icmpNode.Children), "Identifier")
	require.Contains(t, displayNodeNames(icmpNode.Children), "Sequence number")

	// 2. Ethernet -> Dot1Q -> ARP
	arpRaw := serializeTestLayers(t,
		&layers.Ethernet{SrcMAC: net.HardwareAddr{1, 2, 3, 4, 5, 6}, DstMAC: net.HardwareAddr{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, EthernetType: layers.EthernetTypeDot1Q},
		&layers.Dot1Q{Priority: 5, VLANIdentifier: 123, Type: layers.EthernetTypeARP},
		&layers.ARP{
			AddrType: layers.LinkTypeEthernet, Protocol: layers.EthernetTypeIPv4,
			HwAddressSize: 6, ProtAddressSize: 4, Operation: layers.ARPRequest,
			SourceHwAddress: []byte{1, 2, 3, 4, 5, 6}, SourceProtAddress: []byte{192, 168, 1, 10},
			DstHwAddress: []byte{0, 0, 0, 0, 0, 0}, DstProtAddress: []byte{192, 168, 1, 1},
		},
	)
	arpNodes := BuildFrameDisplayNodes(FrameDisplayInput{Raw: arpRaw, LinkType: int(layers.LinkTypeEthernet), PacketID: 2, CapturedLength: len(arpRaw), OriginalLength: len(arpRaw)})
	dot1qNode := findDisplayRoot(arpNodes, "Dot1Q")
	require.NotNil(t, dot1qNode)
	// Verify bit-accurate Dot1Q VLAN ID range: starts at eth(14*8=112) + 4 bits = 116, len 12 bits
	var vlanRange []DisplayRange
	for _, c := range dot1qNode.Children {
		if c.Name == "VLAN ID" {
			vlanRange = c.Ranges
		}
	}
	require.Equal(t, []DisplayRange{{BitOffset: 116, BitLength: 12}}, vlanRange)
	arpNode := findDisplayRoot(arpNodes, "ARP")
	require.NotNil(t, arpNode)
	require.Contains(t, displayNodeNames(arpNode.Children), "Sender IP address")
	require.Contains(t, displayNodeNames(arpNode.Children), "Target IP address")

	// 3. Ethernet -> IPv4 -> UDP -> VXLAN -> inner Ethernet
	outerIP := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: net.IPv4(10, 1, 1, 1), DstIP: net.IPv4(10, 1, 1, 2)}
	outerUDP := &layers.UDP{SrcPort: 47890, DstPort: 4789}
	require.NoError(t, outerUDP.SetNetworkLayerForChecksum(outerIP))
	vxlanRaw := serializeTestLayers(t, testEth(layers.EthernetTypeIPv4), outerIP, outerUDP,
		&layers.VXLAN{ValidIDFlag: true, VNI: 5000},
		testEth(layers.EthernetTypeIPv4),
		&layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolICMPv4, SrcIP: net.IPv4(172, 16, 0, 1), DstIP: net.IPv4(172, 16, 0, 2)},
		icmp)
	vxNodes := BuildFrameDisplayNodes(FrameDisplayInput{Raw: vxlanRaw, LinkType: int(layers.LinkTypeEthernet), PacketID: 3, CapturedLength: len(vxlanRaw), OriginalLength: len(vxlanRaw)})
	vxNode := findDisplayRoot(vxNodes, "VXLAN")
	require.NotNil(t, vxNode)
	require.Equal(t, "VNI 5000", vxNode.DisplayValue)
	require.Contains(t, displayNodeNames(vxNode.Children), "Valid VNI flag")
}

func TestLinuxSLLAndSLL2FastPathAndUDPDatagram(t *testing.T) {
	// Build a minimal DNS query UDP packet
	dnsQuery := []byte{
		0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x07, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 0x03, 'c', 'o', 'm', 0x00,
		0x00, 0x01, 0x00, 0x01,
	}
	ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, Protocol: layers.IPProtocolUDP, SrcIP: net.IPv4(10, 20, 0, 1), DstIP: net.IPv4(8, 8, 8, 8)}
	udp := &layers.UDP{SrcPort: 53000, DstPort: 53}
	require.NoError(t, udp.SetNetworkLayerForChecksum(ip))
	ipWire := serializeTestLayers(t, ip, udp, gopacket.Payload(dnsQuery))

	// LinuxSLL (16 bytes)
	sll := make([]byte, 16)
	binary.BigEndian.PutUint16(sll[14:16], uint16(layers.EthernetTypeIPv4))
	sllPcap := buildTestPCAP(t, layers.LinkTypeLinuxSLL, append(sll, ipWire...))

	// LinuxSLL2 (20 bytes)
	sll2 := make([]byte, 20)
	binary.BigEndian.PutUint16(sll2[0:2], uint16(layers.EthernetTypeIPv4))
	sll2Pcap := buildTestPCAP(t, layers.LinkTypeLinuxSLL2, append(sll2, ipWire...))

	for _, tc := range []struct {
		name string
		wire []byte
	}{
		{"LinuxSLL", sllPcap},
		{"LinuxSLL2", sll2Pcap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var udpObs []UDPDatagramObservation
			var dnsEvents []*ProtocolEvent
			err := ReplayPcap(bytes.NewReader(tc.wire),
				WithOnUDPDatagram(func(obs UDPDatagramObservation) {
					udpObs = append(udpObs, obs)
				}),
				WithBinParser(func(e *ProtocolEvent) {
					if e.Protocol == "dns" {
						dnsEvents = append(dnsEvents, e)
					}
				}))
			require.NoError(t, err)
			require.Len(t, udpObs, 1)
			require.Equal(t, uint16(53000), udpObs[0].SourcePort)
			require.Equal(t, uint16(53), udpObs[0].DestinationPort)
			require.Equal(t, "10.20.0.1", udpObs[0].SourceIP)
			require.Equal(t, "8.8.8.8", udpObs[0].DestinationIP)
			require.Equal(t, len(dnsQuery), len(udpObs[0].Payload))
			require.Len(t, dnsEvents, 1)
			require.Equal(t, "decoded", dnsEvents[0].Status)
		})
	}
}
