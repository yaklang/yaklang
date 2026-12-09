package model

import (
	"bytes"
	"database/sql"
	"fmt"
	"strconv"
	"testing"

	"github.com/yaklang/yaklang/common/schema"
)

func BenchmarkHTTPFlowGRPCModelInlinePackets(b *testing.B) {
	jsonLine := []byte("{\"items\":[{\"id\":1,\"name\":\"widget\",\"price\":9.99}],\"message\":\"ordinary response body\"},")
	jsonBody := bytes.Repeat(jsonLine, (64<<10)/len(jsonLine))
	for _, tc := range []struct {
		name      string
		body      []byte
		projected bool
	}{
		{name: "text-64KiB", body: bytes.Repeat([]byte("a"), 64<<10)},
		{name: "text-256KiB", body: bytes.Repeat([]byte("a"), 256<<10)},
		{name: "projected-text-64KiB", body: bytes.Repeat([]byte("a"), 64<<10), projected: true},
		{name: "json-64KiB", body: jsonBody},
		{name: "escaped-64KiB", body: bytes.Repeat([]byte{'"', 'a', '\\', 'b'}, 16<<10)},
		{name: "binary-64KiB", body: bytes.Repeat([]byte{0, 255}, 32<<10)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			response := append(
				[]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", len(tc.body))),
				tc.body...,
			)
			f := &schema.HTTPFlow{
				Hash:          "benchmark",
				Url:           "http://example.test/",
				Path:          "/",
				Method:        "GET",
				BodyLength:    int64(len(tc.body)),
				RequestLength: 43,
				Request:       strconv.Quote("GET / HTTP/1.1\r\nHost: example.test\r\n\r\n"),
				Response:      strconv.Quote(string(response)),
				HtmlTitle:     sql.NullString{Valid: true},
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(response)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				flow, err := buildHTTPFlowGRPCModel(f, false, false, tc.projected, tc.projected)
				if err != nil || len(flow.GetResponse()) != len(response) {
					b.Fatalf("inline packet conversion failed: %v", err)
				}
			}
		})
	}
}
