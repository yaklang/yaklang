package yakgrpc

import (
	"encoding/json"
	"regexp"

	"github.com/davecgh/go-spew/spew"
)

var dnsLogRequestLine = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]* [^[:space:]]+ HTTP/[0-9]+\.[0-9]+\r?(\n|$)`)

// 自定义平台可通过 RequestRaw 提供原始或重建的 HTTP 请求，其余事件展示完整 JSON。
func customDNSLogDetail(event map[string]any) []byte {
	var request []byte
	switch v := event["RequestRaw"].(type) {
	case string:
		request = []byte(v)
	case []byte:
		request = v
	}
	if dnsLogRequestLine.Match(request) {
		return request
	}
	raw, err := json.MarshalIndent(event, "", "  ")
	if err != nil {
		return []byte(spew.Sdump(event))
	}
	return raw
}
