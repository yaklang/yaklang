package rule

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

func TestExecutorHTTPFieldsMatchLegacyExtraction(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"repeated headers", "HTTP/1.1 200 OK\r\nServer: first\r\nserver: exact\r\nSERVER: third\r\nserver: last exact\r\n" +
			"X-Tag: first\r\nX-other-tag: second\r\nX-Tag: third\r\n\r\n<title>fixture</title>"},
		{"folded headers", "HTTP/1.1 200 OK\r\nServer: first\r\nServer: last\r\nX-Tag: first\r\n continuation\r\nX-Tag: last\r\n\r\nbody"},
		{"LF-only headers", "HTTP/1.1 200 OK\nX-Tag: first\nServer: fixture\n\n<title>Example</title>"},
		{"prefixed headers", "  HTTP/1.1 200 OK\r\n  X-Tag: prefixed\r\n  Server: fixture\r\n  \r\nbody"},
		{"unframed", "SSH-2.0-fixture\r\n"},
		{"missing terminator", "HTTP/1.1 200 OK\r\nX-Tag: fixture"},
		{"whitespace body", "HTTP/1.1 204 No Content\r\nServer: fixture\r\n\r\n \t "},
		{"framed whitespace body", "HTTP/1.1 200 OK\r\ncOnTeNt-LeNgTh : 3\r\n\r\n \t "},
		{"binary body", "HTTP/1.1 200 OK\r\nContent-Length: 19\r\n\r\n<title>π</title>\xff\x00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := []byte(tt.raw)
			calls := 0
			executor := NewExecutor(func(path string) (*MatchResource, error) {
				calls++
				require.Equal(t, "/", path)
				return NewHttpResource(data), nil
			})
			header, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(data)
			want := map[resourceField]any{
				{kind: ConstHeader}:  header,
				{kind: ConstHeaders}: header,
				{kind: ConstBody}:    string(body),
				{kind: ConstTitle}:   utils.ExtractTitleFromHTMLTitle(string(body), ""),
				{kind: ConstMd5}:     codec.Md5(body),
				{kind: ConstServer}:  lowhttp.GetHTTPPacketHeader(data, "server"),
				{kind: ConstBanner}:  tt.raw,
			}
			for _, name := range []string{"tag", "x-tag", "server", "absent"} {
				var values []string
				lowhttp.SplitHTTPPacket(data, nil, nil, func(line string) string {
					if key, value := lowhttp.SplitHTTPHeader(line); key != "" && strings.Contains(strings.ToLower(key), name) {
						values = append(values, value)
					}
					return line
				})
				want[resourceField{kind: "header_item", header: name}] = values
			}
			for field, expected := range want {
				actual, err := executor.value("/", field)
				require.NoError(t, err)
				require.Equal(t, expected, actual, "%s %s", field.kind, field.header)
			}
			require.Equal(t, 1, calls)
		})
	}
}
