package yakgrpc

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/utils/orderedmap"
)

func TestCustomDNSLogDetail(t *testing.T) {
	const request = "POST /callback HTTP/1.1\r\nHost: example.test\r\n\r\nhello\n"
	for _, value := range []any{request, []byte(request)} {
		if got := customDNSLogDetail(map[string]any{"RequestRaw": value}); string(got) != request {
			t.Fatalf("changed request: %q", got)
		}
	}
	raw := orderedmap.New()
	raw.Set("path", "/回调")
	event := map[string]any{"Type": "HTTP", "Raw": raw, "Timestamp": int64(9007199254740993)}
	if got := customDNSLogDetail(event); !strings.Contains(string(got), `"Timestamp": 9007199254740993`) || !json.Valid(got) {
		t.Fatalf("expected JSON without RequestRaw, got %s", got)
	}
	for _, value := range []any{nil, "", "GET invalid", "   ", 42} {
		event["RequestRaw"] = value
		got := customDNSLogDetail(event)
		var detail struct {
			Type string
			Raw  struct{ Path string }
		}
		if json.Unmarshal(got, &detail) != nil || detail.Type != "HTTP" || detail.Raw.Path != "/回调" || !strings.Contains(string(got), "\n  \"Raw\"") {
			t.Fatalf("expected formatted event JSON, got %s", got)
		}
	}
	if got := customDNSLogDetail(map[string]any{"Type": "DNS", "Raw": make(chan int)}); !strings.Contains(string(got), "DNS") {
		t.Fatalf("missing dump fallback: %q", got)
	}
}
