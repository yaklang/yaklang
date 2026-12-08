package lowhttp

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFixHTTPResponsePreservesDeclaredHTMLForImageMagic(t *testing.T) {
	phpPayload := []byte("<?php echo 'included image'; ?>")
	cases := []struct {
		name        string
		magic       []byte
		sniffedMIME string
	}{
		{
			name:        "jpeg",
			magic:       []byte("\xFF\xD8\xFF\xE0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"),
			sniffedMIME: "image/jpeg",
		},
		{
			name:        "png",
			magic:       []byte("\x89PNG\r\n\x1A\n\x00\x00\x00\rIHDR"),
			sniffedMIME: "image/png",
		},
		{
			name:        "gif",
			magic:       []byte("GIF89a"),
			sniffedMIME: "image/gif",
		},
	}
	fixers := map[string]func([]byte) ([]byte, error){
		"response": func(raw []byte) ([]byte, error) {
			fixed, body, err := FixHTTPResponse(raw)
			if err == nil {
				_, packetBody := SplitHTTPHeadersAndBodyFromPacketView(fixed)
				require.Equal(t, body, packetBody)
			}
			return fixed, err
		},
		"packet":   FixHTTPResponsePacket,
		"borrowed": FixHTTPResponsePacketBorrowed,
	}
	buildResponse := func(contentType string, body []byte) []byte {
		if contentType == "" {
			return append([]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", len(body))), body...)
		}
		return append([]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n", contentType, len(body))), body...)
	}

	for _, tc := range cases {
		body := append(bytes.Clone(tc.magic), phpPayload...)
		t.Run("sniff-control/"+tc.name, func(t *testing.T) {
			fixed, _, err := FixHTTPResponse(buildResponse("", body))
			require.NoError(t, err)
			require.Equal(t, tc.sniffedMIME, GetHTTPPacketHeader(fixed, "Content-Type"))
		})
		for api, fix := range fixers {
			t.Run(tc.name+"/"+api, func(t *testing.T) {
				raw := buildResponse("text/html", body)
				before := bytes.Clone(raw)
				fixed, err := fix(raw)
				require.NoError(t, err)
				require.Equal(t, "text/html", GetHTTPPacketHeader(fixed, "Content-Type"))
				require.Equal(t, before, raw, "input must remain immutable")
				_, packetBody := SplitHTTPHeadersAndBodyFromPacketView(fixed)
				require.Equal(t, body, packetBody)
			})
		}
	}
}
