//go:build ssa2llvm_yak_e2e

package tests

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/gopacket/gopacket/pcapgo"
	"github.com/stretchr/testify/require"
)

func TestYakAOTTools(t *testing.T) {
	t.Run("codec", func(t *testing.T) {
		const sha256Yak = "e378e72a75855c08d49b6421b04374a1c16d36f4f1cec3d06a3da38053a8fdcd"
		checkYakFixture(t, "codec", sha256Yak+"\neWFr\nyak\n79616b\nyak\n")
	})
	t.Run("aes", func(t *testing.T) {
		checkYakFixture(t, "aes", "3b84a2fd51a2b43ca3aeefe28c1d0390\nyak\n")
	})
	t.Run("http_post", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Method != http.MethodPost || r.URL.Path != "/echo" || r.Header.Get("X-Probe") != "ssa2llvm" {
				http.Error(w, "unexpected request", http.StatusBadRequest)
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "cannot read request body", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, "echo: %s", body)
		}))
		t.Cleanup(srv.Close)
		for _, key := range []string{"YAK_PROXY", "yak_proxy", "HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "proxy"} {
			t.Setenv(key, "")
		}
		t.Setenv("SSA2LLVM_ECHO_PORT", strconv.Itoa(srv.Listener.Addr().(*net.TCPAddr).Port))
		checkYakFixture(t, "http_post", "201\necho: hello from Yak\n")
		require.EqualValues(t, 1, calls.Load(), "expected one request to the loopback server")
	})
	t.Run("pcap_file", func(t *testing.T) {
		t.Setenv("SSA2LLVM_PCAP_FILE", writeTestPcap(t))
		checkYakFixture(t, "pcap_file", "dns\ndecoded\n1\n")
	})
	t.Run("entry_top_level", func(t *testing.T) {
		checkYakFixture(t, "entry_top_level", "top\nxyz abcd 4\n")
	})
}

// writeTestPcap writes a one-packet Ethernet/IPv4/UDP pcap: a DNS response for
// native.ssa2llvm.example from 198.51.100.53. The wire bytes are fixed, so the
// decoded protocol and status do not depend on time or the host network.
func writeTestPcap(t *testing.T) string {
	t.Helper()

	eth := &layers.Ethernet{
		SrcMAC:       net.HardwareAddr{2, 0, 0, 0, 0, 1},
		DstMAC:       net.HardwareAddr{2, 0, 0, 0, 0, 2},
		EthernetType: layers.EthernetTypeIPv4,
	}
	ip := &layers.IPv4{
		Version:  4,
		TTL:      64,
		Protocol: layers.IPProtocolUDP,
		SrcIP:    net.ParseIP("198.51.100.53"),
		DstIP:    net.ParseIP("198.51.100.10"),
	}
	udp := &layers.UDP{SrcPort: 53, DstPort: 40000}
	require.NoError(t, udp.SetNetworkLayerForChecksum(ip))
	dns := &layers.DNS{
		ID:        0x1234,
		QR:        true,
		Questions: []layers.DNSQuestion{{Name: []byte("native.ssa2llvm.example"), Type: layers.DNSTypeA, Class: layers.DNSClassIN}},
	}

	buf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, eth, ip, udp, dns))

	path := filepath.Join(t.TempDir(), "dns.pcap")
	f, err := os.Create(path)
	require.NoError(t, err)
	w := pcapgo.NewWriter(f)
	require.NoError(t, w.WriteFileHeader(65535, layers.LinkTypeEthernet))
	wire := buf.Bytes()
	require.NoError(t, w.WritePacket(gopacket.CaptureInfo{
		Timestamp:     time.Unix(42, 0),
		CaptureLength: len(wire),
		Length:        len(wire),
	}, wire))
	require.NoError(t, f.Close())
	return path
}
