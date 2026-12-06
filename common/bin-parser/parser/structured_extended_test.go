package parser

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtendedStructuredParityWithFallback(t *testing.T) {
	cases := []struct {
		name  string
		rule  string
		entry string
		data  []byte
	}{
		{
			name:  "CoAP with token and payload",
			rule:  "application-layer.extended_protocols",
			entry: "CoAP",
			data:  []byte{0x42, 0x01, 0x12, 0x34, 0xaa, 0xbb, 0xb4, 't', 'e', 's', 't', 0xff, 'o', 'k'},
		},
		{
			name:  "CoAP minimal empty",
			rule:  "application-layer.extended_protocols",
			entry: "CoAP",
			data:  []byte{0x60, 0x00, 0x00, 0x01},
		},
		{
			name:  "ModbusTCP read holding registers",
			rule:  "application-layer.extended_protocols",
			entry: "ModbusTCP",
			data:  []byte{0x00, 0x01, 0x00, 0x00, 0x00, 0x06, 0x01, 0x03, 0x00, 0x00, 0x00, 0x0a},
		},
		{
			name:  "ModbusTCP minimal no data",
			rule:  "application-layer.extended_protocols",
			entry: "ModbusTCP",
			data:  []byte{0x00, 0x02, 0x00, 0x00, 0x00, 0x02, 0x01, 0x03},
		},
		{
			name:  "S7comm setup communication",
			rule:  "application-layer.extended_protocols",
			entry: "S7comm",
			data:  []byte{0x03, 0x00, 0x00, 0x15, 0x02, 0xf0, 0x80, 0x32, 0x01, 0x00, 0x00, 0x00, 0x01, 0x00, 0x04, 0x00, 0x00, 0xf0, 0x00, 0x00, 0x01},
		},
		{
			name:  "S7commPlus",
			rule:  "application-layer.extended_protocols",
			entry: "S7commPlus",
			data:  []byte{0x03, 0x00, 0x00, 0x0b, 0x02, 0xf0, 0x80, 0x72, 0x01, 0xaa, 0xbb},
		},
		{
			name:  "BACnetIP",
			rule:  "application-layer.extended_protocols",
			entry: "BACnetIP",
			data:  []byte{0x81, 0x0a, 0x00, 0x0a, 0x01, 0x04, 0x00, 0x05, 0x01, 0x0c},
		},
		{
			name:  "TPKT with COTP",
			rule:  "session_envelopes",
			entry: "TPKT",
			data:  []byte{0x03, 0x00, 0x00, 0x07, 0x02, 0xf0, 0x80},
		},
		{
			name:  "UATCP HEL",
			rule:  "session_envelopes",
			entry: "UATCP",
			data:  []byte{'H', 'E', 'L', 'F', 0x0c, 0x00, 0x00, 0x00, 0x01, 0x02, 0x03, 0x04},
		},
		{
			name:  "RFB handshake",
			rule:  "session_envelopes",
			entry: "RFB",
			data:  []byte("RFB 003.008\n"),
		},
		{
			name:  "FTP reply",
			rule:  "application-layer.ftp",
			entry: "FTP",
			data:  []byte("220 Welcome to FTP\r\n"),
		},
		{
			name:  "FTP multiline reply",
			rule:  "application-layer.ftp",
			entry: "FTP",
			data:  []byte("211-Features:\r\n"),
		},
		{
			name:  "FTP command",
			rule:  "application-layer.ftp",
			entry: "FTPCommand",
			data:  []byte("USER anonymous\r\n"),
		},
		{
			name:  "FTP AUTH TLS",
			rule:  "application-layer.ftp",
			entry: "FTPAuthTLS",
			data:  []byte("AUTH TLS\r\n"),
		},
		{
			name:  "Syslog RFC5424",
			rule:  "syslog",
			entry: "Syslog",
			data:  []byte("<165>1 2003-10-11T22:14:15.003Z mymachine.example.com evntslog - ID47 - BOMAn application event log entry\n"),
		},
		{
			name:  "Syslog RFC3164",
			rule:  "syslog",
			entry: "Syslog",
			data:  []byte("<34>Oct 11 22:14:15 mymachine su: 'su root' failed for lonvick"),
		},
		{
			name:  "TFTP RRQ with options",
			rule:  "tftp",
			entry: "TFTP",
			data:  []byte{0x00, 0x01, 'a', '.', 't', 'x', 't', 0, 'o', 'c', 't', 'e', 't', 0, 'b', 'l', 'k', 's', 'i', 'z', 'e', 0, '5', '1', '2', 0},
		},
		{
			name:  "TFTP DATA",
			rule:  "tftp",
			entry: "TFTP",
			data:  []byte{0x00, 0x03, 0x00, 0x01, 'h', 'e', 'l', 'l', 'o'},
		},
		{
			name:  "TFTP ACK",
			rule:  "tftp",
			entry: "TFTP",
			data:  []byte{0x00, 0x04, 0x00, 0x01},
		},
		{
			name:  "TFTP ERROR",
			rule:  "tftp",
			entry: "TFTP",
			data:  []byte{0x00, 0x05, 0x00, 0x01, 'n', 'o', 't', ' ', 'f', 'o', 'u', 'n', 'd', 0},
		},
		{
			name:  "TFTP OACK",
			rule:  "tftp",
			entry: "TFTP",
			data:  []byte{0x00, 0x06, 't', 's', 'i', 'z', 'e', 0, '1', '2', '3', 0},
		},
		{
			name:  "RTP basic",
			rule:  "rtp",
			entry: "RTP",
			data:  []byte{0x80, 0x60, 0x12, 0x34, 0x00, 0x00, 0x01, 0x00, 0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03},
		},
		{
			name:  "RTP with CSRC and extension",
			rule:  "rtp",
			entry: "RTP",
			data:  []byte{0x91, 0xe0, 0x00, 0x01, 0x00, 0x00, 0x00, 0x02, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0xbe, 0xde, 0x00, 0x01, 'a', 'b', 'c', 'd', 0xff},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fast, err := ParseStructured(tc.data, tc.rule, tc.entry)
			require.NoError(t, err)
			slow, err := parseStructuredFallback(tc.data, tc.rule, tc.entry)
			require.NoError(t, err)
			require.Equal(t, slow, fast)
		})
	}
}

func BenchmarkExtendedStructuredVsFallback(b *testing.B) {
	cases := []struct {
		name  string
		rule  string
		entry string
		data  []byte
	}{
		{"CoAP", "application-layer/extended_protocols", "CoAP", []byte{0x44, 0x01, 0x12, 0x34, 0xaa, 0xbb, 0xcc, 0xdd, 0xb4, 't', 'e', 'm', 'p', 0xff, 'o', 'k'}},
		{"ModbusTCP", "application-layer/extended_protocols", "ModbusTCP", []byte{0x00, 0x01, 0x00, 0x00, 0x00, 0x06, 0x01, 0x03, 0x00, 0x00, 0x00, 0x0a}},
		{"Syslog5424", "syslog", "Syslog", []byte("<34>1 2026-04-01T12:00:00Z host app 123 ID47 - hello world")},
		{"RTP", "rtp", "RTP", []byte{0x80, 0x60, 0x12, 0x34, 0x00, 0x00, 0x01, 0x00, 0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03}},
		{"FTP", "application-layer/ftp", "FTP", []byte("220 welcome.example.com ESMTP ready\r\n")},
		{"TFTP", "tftp", "TFTP", []byte{0x00, 0x03, 0x00, 0x01, 'h', 'e', 'l', 'l', 'o'}},
	}
	for _, tc := range cases {
		b.Run(tc.name+"/fast", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := ParseStructured(tc.data, tc.rule, tc.entry); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(tc.name+"/fallback", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := parseStructuredFallback(tc.data, tc.rule, tc.entry); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
