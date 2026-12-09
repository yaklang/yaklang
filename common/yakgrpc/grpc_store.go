package yakgrpc

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
)

func (s *Server) UpdateFromYakitResource(ctx context.Context, req *ypb.UpdateFromYakitResourceRequest) (*ypb.Empty, error) {
	err := yakit.UpdateYakitStore(s.GetProfileDatabase(), req.GetBaseSourceUrl())
	if err != nil {
		return nil, err
	}
	return &ypb.Empty{}, nil
}

func (s *Server) UpdateFromGithub(ctx context.Context, req *ypb.UpdateFromGithubRequest) (*ypb.Empty, error) {
	return nil, utils.Errorf("not implemeted")
}

func (s *Server) GetKey(ctx context.Context, req *ypb.GetKeyRequest) (*ypb.GetKeyResult, error) {
	// patch
	switch req.GetKey() {
	case "YAKIT_MITMDefaultDnsServers":
		patched := req.GetKey() + "_PATCHED"
		result, _ := strconv.ParseBool(yakit.GetKey(s.GetProfileDatabase(), patched))
		if !result {
			yakit.SetKey(s.GetProfileDatabase(), req.GetKey(), "[]")
			yakit.SetKey(s.GetProfileDatabase(), patched, "true")
		}
	}
	result := yakit.GetKey(s.GetProfileDatabase(), req.GetKey())
	return &ypb.GetKeyResult{
		Value: utils.EscapeInvalidUTF8Byte([]byte(result)),
	}, nil
}

func (s *Server) SetKey(ctx context.Context, req *ypb.SetKeyRequest) (*ypb.Empty, error) {
	if req.GetTTL() > 0 {
		err := yakit.SetKeyWithTTL(s.GetProfileDatabase(), req.GetKey(), req.GetValue(), int(req.GetTTL()))
		if err != nil {
			return nil, err
		}
	} else {
		err := yakit.SetKey(s.GetProfileDatabase(), req.GetKey(), req.GetValue())
		if err != nil {
			return nil, err
		}
	}
	if req.GetKey() == consts.HTTPFlowListInlineMaxContentLengthKey {
		yakit.ApplyHTTPFlowListInlineMaxContentLength(req.GetValue())
	}
	return &ypb.Empty{}, nil
}

type envBuildin struct {
	Key     string
	Value   string
	Verbose string
}

var processEnv = []*envBuildin{
	{Key: "YAKIT_DINGTALK_WEBHOOK", Verbose: "设置钉钉机器人 Webhook，可用于接受漏洞等信息"},
	{Key: "YAKIT_DINGTALK_SECRET", Verbose: "设置钉钉机器人 Webhook 的密码（SecretKey）"},
	{Key: "YAKIT_WORKWX_WEBHOOK", Verbose: "设置企业微信机器人 Webhook，可用于接受漏洞等信息"},
	{Key: "YAKIT_WORKWX_SECRET", Verbose: "设置企业微信机器人 Webhook 的密码（SecretKey）"},
	{Key: "YAKIT_FEISHU_WEBHOOK", Verbose: "设置飞书 Bot Webhook 地址，可用于接受漏洞等信息"},
	{Key: "YAKIT_FEISHU_SECRET", Verbose: "设置飞书 Bot Webhook 地址的密码（SecretKey）"},
	{Key: "YAK_PROXY", Verbose: "设置 Yaklang 引擎的代理配置"},
	{Key: consts.CONST_YAK_EXTRA_DNS_SERVERS, Verbose: "设置 Yaklang 引擎的额外 DNS 服务器（逗号分隔）"},
	{Key: consts.CONST_YAK_OVERRIDE_DNS_SERVERS, Verbose: "是否使用用户配置 DNS 覆盖原有 DNS？（true/false）"},
}
var onceInitProcessEnv = new(sync.Once)

func (s *Server) GetAllProcessEnvKey(ctx context.Context, req *ypb.Empty) (*ypb.GetProcessEnvKeyResult, error) {
	var result []*ypb.GeneralStorage

	onceInitProcessEnv.Do(func() {
		for _, k := range processEnv {
			yakit.InitKey(s.GetProfileDatabase(), k.Key, k.Verbose, true)
		}
	})

	for _, k := range yakit.GetProcessEnvKey(s.GetProfileDatabase()) {
		if k.Key == "" || k.Key == `""` {
			continue
		}
		result = append(result, k.ToGRPCModel())
	}
	return &ypb.GetProcessEnvKeyResult{Results: result}, nil
}

func (s *Server) SetProcessEnvKey(ctx context.Context, req *ypb.SetKeyRequest) (*ypb.Empty, error) {
	if req.GetKey() == "" {
		return nil, utils.Errorf("empty key")
	}
	_, err := s.SetKey(ctx, req)
	if err != nil {
		return nil, err
	}
	yakit.SetKeyProcessEnv(s.GetProfileDatabase(), req.GetKey(), true)
	yakit.RefreshProcessEnv(s.GetProfileDatabase())
	return &ypb.Empty{}, nil
}

func (s *Server) DelKey(ctx context.Context, req *ypb.GetKeyRequest) (*ypb.Empty, error) {
	key, err := yakit.GetKeyModel(s.GetProfileDatabase(), req.GetKey())
	if err != nil {
		return nil, err
	}

	if key.ProcessEnv {
		s.SetProcessEnvKey(ctx, &ypb.SetKeyRequest{
			Key: req.GetKey(), Value: "",
		})
	}
	yakit.DelKey(s.GetProfileDatabase(), req.GetKey())

	return &ypb.Empty{}, nil
}

func (s *Server) GetProjectKey(ctx context.Context, req *ypb.GetKeyRequest) (*ypb.GetKeyResult, error) {
	db := s.GetProjectDatabase()
	result := ""
	token := ""
	if req.GetKey() == yakit.WebFuzzerCacheProjectKey {
		// Normalize on read without writing back here: a concurrent frontend
		// write must not be overwritten by this read-modify-write. Persistent
		// repair happens on project switch and on the SetProjectKey path.
		normalized, valueHash, normalizeErr := yakit.ReadWebFuzzerWorkspace(db, req.GetIfValueHash())
		token = valueHash
		result = normalized
		if normalizeErr != nil {
			if token == "" {
				return nil, normalizeErr
			}
			log.Warnf("normalize web fuzzer live cache failed: %v", normalizeErr)
		}
	} else {
		result = yakit.GetProjectKey(db, req.GetKey())
	}
	return &ypb.GetKeyResult{
		Value:     utils.EscapeInvalidUTF8Byte([]byte(result)),
		ValueHash: token,
	}, nil
}

func (s *Server) SetProjectKey(ctx context.Context, req *ypb.SetKeyRequest) (*ypb.Empty, error) {
	value := req.GetValue()
	if req.GetKey() == "fuzzer_sequence_cache" {
		if err := yakit.SaveWebFuzzerSequence(s.GetProjectDatabase(), value); err != nil {
			return nil, err
		}
		return &ypb.Empty{}, nil
	}
	if req.GetKey() == yakit.WebFuzzerCacheProjectKey {
		if req.GetTTL() > 0 {
			return nil, grpcstatus.Error(codes.InvalidArgument, "Web Fuzzer workspace cannot expire")
		}
		if err := yakit.CommitWebFuzzerWorkspace(s.GetProjectDatabase(), req.GetExpectedValueHash(), value, nil, nil); err != nil {
			if errors.Is(err, yakit.ErrWebFuzzerWorkspaceConflict) {
				return nil, grpcstatus.Error(codes.Aborted, err.Error())
			}
			return nil, err
		}
		yakit.BroadcastData(yakit.ServerPushType_WebFuzzerTab, &yakit.WebFuzzerTabPush{Action: yakit.WebFuzzerTabPushActionSync})
		return &ypb.Empty{}, nil
	}
	if req.GetTTL() > 0 {
		err := yakit.SetProjectKeyWithTTL(s.GetProjectDatabase(), req.GetKey(), value, int(req.GetTTL()))
		if err != nil {
			return nil, err
		}
	} else {
		err := yakit.SetProjectKey(s.GetProjectDatabase(), req.GetKey(), value)
		if err != nil {
			return nil, err
		}
	}
	return &ypb.Empty{}, nil
}
