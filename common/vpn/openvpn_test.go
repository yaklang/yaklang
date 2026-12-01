package vpn

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestOpenVPNKeyMethodAndPushedNetwork(t *testing.T) {
	s := newTestServer(t)
	n := testNetwork(t, s, "blue")
	profile, e := n.IssueOpenVPN("client", "10.77.0.3", "127.0.0.1:1194")
	if e != nil {
		t.Fatal(e)
	}
	blocks, e := inlineOpenVPNProfile(profile)
	if e != nil {
		t.Fatal(e)
	}
	pair, e := tls.X509KeyPair([]byte(blocks["cert"]), []byte(blocks["key"]))
	if e != nil {
		t.Fatal(e)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(blocks["ca"]))
	a, b := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	k := &ovKey{app: a, ctx: ctx}
	c := &ovClient{server: s, peerID: 42, out: make(chan ovEvent, 1)}
	done := make(chan struct{})
	go func() { defer close(done); c.negotiate(k) }()
	defer func() { cancel(); a.Close(); b.Close(); <-done }()
	b.SetDeadline(time.Now().Add(5 * time.Second))
	// These self-issued server certificates use OpenVPN's CN pin instead of a DNS SAN.
	client := tls.Client(b, &tls.Config{Certificates: []tls.Certificate{pair}, InsecureSkipVerify: true, VerifyConnection: func(st tls.ConnectionState) error {
		if st.PeerCertificates[0].Subject.CommonName != "yak-vpn-server" {
			return errors.New("unexpected OpenVPN server identity")
		}
		_, err := st.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
		return err
	}})
	if e = client.Handshake(); e != nil {
		t.Fatal(e)
	}
	request := make([]byte, 117)
	request[4] = 2
	if _, e = rand.Read(request[5:]); e != nil {
		t.Fatal(e)
	}
	for _, v := range []string{"V4,dev-type tun,tls-client", "", "", "IV_PROTO=10\nIV_CIPHERS=AES-256-GCM\n"} {
		request = appendOVString(request, v)
	}
	if _, e = client.Write(request); e != nil {
		t.Fatal(e)
	}
	reader := bufio.NewReader(client)
	var header [69]byte
	if _, e = io.ReadFull(reader, header[:]); e != nil || header[4] != 2 {
		t.Fatalf("server key method: %v", e)
	}
	for i := 0; i < 4; i++ {
		if _, e = ovString(reader, 4096); e != nil {
			t.Fatal(e)
		}
	}
	var ready ovEvent
	select {
	case ready = <-c.out:
	case <-time.After(5 * time.Second):
		t.Fatal("no authenticated data keys")
	}
	if ready.peer == nil || ready.peer.info.Name != "client" {
		t.Fatal("missing client identity")
	}
	if _, e = io.WriteString(client, "PUSH_REQUEST\x00"); e != nil {
		t.Fatal(e)
	}
	reply, e := reader.ReadString(0)
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{"topology subnet", "ifconfig 10.77.0.3 255.255.255.0", "peer-id 42", "cipher AES-256-GCM", "key-derivation tls-ekm"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("missing %s", want)
		}
	}
	state := client.ConnectionState()
	material, e := state.ExportKeyingMaterial("EXPORTER-OpenVPN-datakeys", nil, 256)
	if e != nil {
		t.Fatal(e)
	}
	for i, serverAEAD := range []cipher.AEAD{ready.data.rx, ready.data.tx} {
		offset := 128 * i
		block, e := aes.NewCipher(material[offset : offset+32])
		if e != nil {
			t.Fatal(e)
		}
		aead, e := cipher.NewGCM(block)
		if e != nil {
			t.Fatal(e)
		}
		iv := make([]byte, 12)
		binary.BigEndian.PutUint32(iv, 123)
		copy(iv[4:], material[offset+64:offset+72])
		plain := []byte("authenticated payload")
		b, err := serverAEAD.Open(nil, iv, aead.Seal(nil, iv, plain, nil), nil)
		if err != nil || !bytes.Equal(b, plain) {
			t.Fatal("client/server data keys differ")
		}
	}
}

func TestOpenVPNControlBounds(t *testing.T) {
	base := []byte{ovControl << 3, 1, 2, 3, 4, 5, 6, 7, 8, 1}
	for _, invalid := range [][]byte{nil, {0}, base, append(append([]byte(nil), base...), 0, 0, 0, 1, 0, 0, 0)} {
		if _, ok := parseControl(invalid); ok {
			t.Fatal("accepted truncated control frame")
		}
	}
	// An ACK from another address or client session cannot authenticate a reset cookie.
	var secret [32]byte
	rand.Read(secret[:])
	id := ovClientID{addr: netip.MustParseAddrPort("127.0.0.1:5050"), sid: [8]byte{1}}
	first := resetCookie(secret, id, 1)
	id.sid[0]++
	if first == resetCookie(secret, id, 1) {
		t.Fatal("cookie independent of session")
	}
	id.sid[0]--
	id.addr = netip.MustParseAddrPort("127.0.0.1:5051")
	if first == resetCookie(secret, id, 1) {
		t.Fatal("cookie independent of source port")
	}
}
