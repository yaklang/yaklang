package pcapx

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/shark/pcaputil"
	yaklang "github.com/yaklang/yaklang/common/yak/antlr4yak"
)

func TestPcapxYakProtocolSubscriptionIntegration(t *testing.T) {
	eth := &layers.Ethernet{
		SrcMAC:       net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x01},
		DstMAC:       net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x02},
		EthernetType: layers.EthernetTypeIPv4,
	}
	ip := &layers.IPv4{
		Version:  4,
		TTL:      64,
		SrcIP:    net.IP{10, 0, 0, 1},
		DstIP:    net.IP{10, 0, 0, 2},
		Protocol: layers.IPProtocolUDP,
	}
	udp := &layers.UDP{SrcPort: 53000, DstPort: 53}
	require.NoError(t, udp.SetNetworkLayerForChecksum(ip))
	dns := &layers.DNS{
		ID:        0x1234,
		RD:        true,
		Questions: []layers.DNSQuestion{{Name: []byte("example.com"), Type: layers.DNSTypeA, Class: layers.DNSClassIN}},
	}
	buf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, eth, ip, udp, dns))

	var raw bytes.Buffer
	w := pcapgo.NewWriterNanos(&raw)
	require.NoError(t, w.WriteFileHeader(65535, layers.LinkTypeEthernet))
	require.NoError(t, w.WritePacket(gopacket.CaptureInfo{
		Timestamp:     time.Unix(1700000000, 0),
		CaptureLength: len(buf.Bytes()),
		Length:        len(buf.Bytes()),
	}, buf.Bytes()))

	capture := filepath.Join(t.TempDir(), "dns.pcap")
	require.NoError(t, os.WriteFile(capture, raw.Bytes(), 0600))

	engine := yaklang.New()
	var events []*pcaputil.ProtocolEvent
	engine.SetVars(map[string]any{
		"pcapx":   Exports,
		"capture": capture,
		"onEvent": func(e *pcaputil.ProtocolEvent) {
			events = append(events, e)
		},
	})
	err := engine.SafeEval(context.Background(), `
pcapx.ReplayPcapFile(capture,
    pcapx.pcap_onProtocolMessage(func(event) { onEvent(event) }),
)~
`)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "dns", events[0].Protocol)
	require.Equal(t, "decoded", events[0].Status)
}
