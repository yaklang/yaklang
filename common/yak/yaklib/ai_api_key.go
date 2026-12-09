package yaklib

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/poc"
	"strings"
)

func (s *OnlineClient) GetAIApiKeyByOnline(ctx context.Context, token string) (string, error) {
	rsp, _, err := poc.DoPOST(
		fmt.Sprintf("%v/%v", consts.GetOnlineBaseUrl(), "api/apikey"),
		poc.WithReplaceHttpPacketHeader("Authorization", token),
		poc.WithReplaceHttpPacketHeader("Content-Type", "application/json"),
		poc.WithProxy(consts.GetOnlineBaseUrlProxy()),
	)
	if err != nil {
		return "", utils.Wrapf(err, "GetAIApiKeyByOnline failed: http error")
	}
	rawResponse := lowhttp.GetHTTPPacketBody(rsp.RawPacket)
	// 线上约定返回 {"ok":true,"apikey":"mf-..."}，成功和失败都走同一个 JSON 信封。
	var body struct {
		OK      *bool  `json:"ok"`
		APIKey  string `json:"apikey"`
		Reason  string `json:"reason"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rawResponse, &body); err != nil {
		if rsp.GetStatusCode() != 200 {
			return "", utils.Errorf("GetAIApiKeyByOnline failed: HTTP %d", rsp.GetStatusCode())
		}
		return "", utils.Errorf("GetAIApiKeyByOnline failed: invalid response: %v", err)
	}
	if rsp.GetStatusCode() != 200 || (body.OK != nil && !*body.OK) {
		return "", utils.Errorf("GetAIApiKeyByOnline failed: %s %s", body.Reason, body.Message)
	}
	apiKey := strings.TrimSpace(body.APIKey)
	if apiKey == "" {
		return "", utils.Error("GetAIApiKeyByOnline failed: response has no apikey")
	}
	return apiKey, nil
}
