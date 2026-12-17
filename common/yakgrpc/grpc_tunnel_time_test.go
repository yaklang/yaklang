package yakgrpc

import (
	"testing"

	"github.com/yaklang/yaklang/common/utils/orderedmap"
)

func TestFixGobyEventTime(t *testing.T) {
	raw := orderedmap.New()
	raw.Set("create_at", "2026-12-16 17:25:43")
	event := map[string]any{"Raw": raw, "Timestamp": int64(1797441943)}
	fixGobyEventTime("other", event)
	if event["Timestamp"] != int64(1797441943) {
		t.Fatal("changed timestamp for another plugin")
	}
	for range 2 {
		fixGobyEventTime("Goby DnsLog", event)
		if event["Timestamp"] != int64(1797413143) {
			t.Fatalf("unexpected timestamp: %v", event["Timestamp"])
		}
	}
}
