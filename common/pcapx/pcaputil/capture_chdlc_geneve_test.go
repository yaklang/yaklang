package pcaputil

import (
	"encoding/binary"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
	"github.com/stretchr/testify/require"
	"os"
)

func buildCHDLCFrame(ethType layers.EthernetType, payload []byte) []byte {
	hdr := []byte{0x0f, 0x00, 0, 0}
	binary.BigEndian.PutUint16(hdr[2:4], uint16(ethType))
	out := make([]byte, 0, len(hdr)+len(payload))
	out = append(out, hdr...)
	out = append(out, payload...)
	return out
}

func buildTestIPv4TCPBytes(t testing.TB, srcIP, dstIP net.IP, srcPort, dstPort uint16, seq uint32, syn, ack bool, payload []byte) []byte {
	t.Helper()
	ip := &layers.IPv4{
		Version:  4,
		IHL:      5,
		TTL:      64,
		Protocol: layers.IPProtocolTCP,
		SrcIP:    srcIP.To4(),
		DstIP:    dstIP.To4(),
	}
	tcp := &layers.TCP{
		SrcPort: layers.TCPPort(srcPort),
		DstPort: layers.TCPPort(dstPort),
		Seq:     seq,
		SYN:     syn,
		ACK:     ack,
		Window:  65535,
	}
	require.NoError(t, tcp.SetNetworkLayerForChecksum(ip))
	buf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, ip, tcp, gopacket.Payload(payload)))
	return append([]byte(nil), buf.Bytes()...)
}

func TestCiscoHDLCLinkDecoder(t *testing.T) {
	innerTCP := buildTestIPv4TCPBytes(t, net.IPv4(192, 0, 2, 10), net.IPv4(198, 51, 100, 20), 41000, 80, 1, false, true, []byte("GET /chdlc HTTP/1.1\r\nHost: example\r\n\r\n"))
	wireV4 := buildCHDLCFrame(layers.EthernetTypeIPv4, innerTCP)

	p4 := gopacket.NewPacket(wireV4, CaptureLinkDecoder(104), gopacket.Default)
	require.Nil(t, p4.ErrorLayer())
	require.NotNil(t, p4.Layer(captureCiscoHDLCType))
	require.NotNil(t, p4.Layer(layers.LayerTypeIPv4))
	tcp, ok := p4.TransportLayer().(*layers.TCP)
	require.True(t, ok)
	require.Equal(t, []byte("GET /chdlc HTTP/1.1\r\nHost: example\r\n\r\n"), tcp.Payload)

	ip6 := &layers.IPv6{
		Version:    6,
		HopLimit:   64,
		NextHeader: layers.IPProtocolUDP,
		SrcIP:      net.ParseIP("2001:db8::1"),
		DstIP:      net.ParseIP("2001:db8::2"),
	}
	udp := &layers.UDP{SrcPort: 50000, DstPort: 5300}
	require.NoError(t, udp.SetNetworkLayerForChecksum(ip6))
	b6 := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(b6, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, ip6, udp, gopacket.Payload([]byte("hello-chdlc"))))
	p6 := gopacket.NewPacket(buildCHDLCFrame(layers.EthernetTypeIPv6, b6.Bytes()), CaptureLinkDecoder(104), gopacket.Default)
	require.Nil(t, p6.ErrorLayer())
	require.NotNil(t, p6.Layer(layers.LayerTypeIPv6))
	require.NotNil(t, p6.Layer(layers.LayerTypeUDP))

	for truncLen := 0; truncLen < 4; truncLen++ {
		bad := gopacket.NewPacket(wireV4[:truncLen], CaptureLinkDecoder(104), gopacket.Default)
		require.NotNil(t, bad.ErrorLayer())
		require.Nil(t, bad.NetworkLayer())
		require.Nil(t, bad.TransportLayer())
	}

	pcapPath := filepath.Join(t.TempDir(), "chdlc.pcap")
	f, err := os.Create(pcapPath)
	require.NoError(t, err)
	w := pcapgo.NewWriter(f)
	require.NoError(t, w.WriteFileHeader(65535, layers.LinkType(104)))
	require.NoError(t, w.WritePacket(gopacket.CaptureInfo{Timestamp: time.Unix(1700000000, 0), CaptureLength: len(wireV4), Length: len(wireV4)}, wireV4))
	require.NoError(t, f.Close())

	seenInnerTCP := 0
	require.NoError(t, OpenPcapFile(
		pcapPath,
		WithBeforeTransportPacket(func(p gopacket.Packet) {
			if p.Layer(layers.LayerTypeTCP) != nil {
				seenInnerTCP++
			}
		}),
	))
	require.Equal(t, 1, seenInnerTCP)
}

func TestExtendedGeneveTLVAdmission(t *testing.T) {
	innerEth := &layers.Ethernet{
		SrcMAC:       net.HardwareAddr{2, 0, 0, 0, 0, 1},
		DstMAC:       net.HardwareAddr{2, 0, 0, 0, 0, 2},
		EthernetType: layers.EthernetTypeIPv4,
	}
	innerIPTCP := buildTestIPv4TCPBytes(t, net.IPv4(10, 10, 0, 1), net.IPv4(10, 10, 0, 2), 45000, 8080, 10, false, true, []byte("geneve-tlv-ok"))
	innerBuf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(innerBuf, gopacket.SerializeOptions{FixLengths: true}, innerEth, gopacket.Payload(innerIPTCP)))

	// Geneve header with OptsLen=1 (4 bytes of TLV option: class=0x0102, type=0x03, len=0) + inner Ethernet frame.
	geneveHdr := []byte{
		0x01,       // version 0, opt len 1 (4 bytes)
		0x00,       // flags
		0x65, 0x58, // Trans Ether Bridging (Ethernet)
		0x00, 0x00, 0x2a, 0x00, // VNI 42
		0x01, 0x02, 0x03, 0x00, // 4-byte TLV option
	}
	genevePayload := append(geneveHdr, innerBuf.Bytes()...)
	outerWire := vxlanProfileTestOuter(t, genevePayload, 55555, 6081, false)

	pcapPath := filepath.Join(t.TempDir(), "geneve_tlv.pcap")
	f, err := os.Create(pcapPath)
	require.NoError(t, err)
	w := pcapgo.NewWriter(f)
	require.NoError(t, w.WriteFileHeader(65535, layers.LinkTypeEthernet))
	require.NoError(t, w.WritePacket(gopacket.CaptureInfo{Timestamp: time.Unix(1700000100, 0), CaptureLength: len(outerWire), Length: len(outerWire)}, outerWire))
	require.NoError(t, f.Close())

	// Default strict mode does NOT decapsulate option-bearing Geneve.
	strictInner := 0
	require.NoError(t, OpenPcapFile(
		pcapPath,
		WithBeforeTransportPacket(func(p gopacket.Packet) {
			if tcp, ok := p.TransportLayer().(*layers.TCP); ok && string(tcp.Payload) == "geneve-tlv-ok" {
				strictInner++
			}
		}),
	))
	require.Equal(t, 0, strictInner)

	// Opt-in extended mode decapsulates option-bearing Geneve cleanly.
	extInner := 0
	require.NoError(t, OpenPcapFile(
		pcapPath,
		WithExtendedTunnelDecapsulation(true),
		WithBeforeTransportPacket(func(p gopacket.Packet) {
			if tcp, ok := p.TransportLayer().(*layers.TCP); ok && string(tcp.Payload) == "geneve-tlv-ok" {
				extInner++
			}
		}),
	))
	require.Equal(t, 1, extInner)

	// Truncated Geneve option payload must not panic and must not decapsulate inner TCP.
	truncGeneve := geneveHdr[:10]
	truncWire := vxlanProfileTestOuter(t, truncGeneve, 55556, 6081, false)
	truncPath := filepath.Join(t.TempDir(), "geneve_trunc.pcap")
	tf, err := os.Create(truncPath)
	require.NoError(t, err)
	tw := pcapgo.NewWriter(tf)
	require.NoError(t, tw.WriteFileHeader(65535, layers.LinkTypeEthernet))
	require.NoError(t, tw.WritePacket(gopacket.CaptureInfo{Timestamp: time.Unix(1700000200, 0), CaptureLength: len(truncWire), Length: len(truncWire)}, truncWire))
	require.NoError(t, tf.Close())

	truncInner := 0
	require.NoError(t, OpenPcapFile(
		truncPath,
		WithExtendedTunnelDecapsulation(true),
		WithBeforeTransportPacket(func(p gopacket.Packet) {
			if p.TransportLayer() != nil && p.TransportLayer().LayerType() == layers.LayerTypeTCP {
				truncInner++
			}
		}),
	))
	require.Equal(t, 0, truncInner)
}
