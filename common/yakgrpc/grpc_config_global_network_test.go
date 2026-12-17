package yakgrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"google.golang.org/protobuf/proto"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/utils/spacengine/base"

	"github.com/yaklang/yaklang/common/ai"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"github.com/yaklang/yaklang/common/ai/aispec"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/poc"
	"github.com/yaklang/yaklang/common/utils/tlsutils"

	"github.com/davecgh/go-spew/spew"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/secvectag"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type GatewayClient struct {
	valid              bool
	functionCallHandle func(msg string) (map[string]any, error)
	config             *aispec.AIConfig
}

func (g *GatewayClient) GetConfig() *aispec.AIConfig {
	return g.config
}

func (g *GatewayClient) SupportedStructuredStream() bool {
	return false
}

func (g *GatewayClient) GetModelList() ([]*aispec.ModelMeta, error) {
	return nil, nil
}

func (g *GatewayClient) StructuredStream(s string, function ...any) (chan *aispec.StructuredData, error) {
	//TODO implement me
	panic("implement me")
}

func (g *GatewayClient) CheckValid() error {
	if g.valid {
		return nil
	}
	return errors.New("invalid")
}

func (g *GatewayClient) Chat(s string, function ...any) (string, error) {
	if g.valid && g.functionCallHandle != nil {
		result, err := g.functionCallHandle(s)
		if err != nil {
			return "", err
		}
		arguments, err := json.Marshal(result)
		if err != nil {
			return "", err
		}
		projected := aiprojection.ProjectAndObserve("priority-mock", s)
		if g.config != nil && projected != nil && len(projected.Tools) == 1 && g.config.ToolCallCallback != nil {
			g.config.ToolCallCallback([]*aispec.ToolCall{{ID: "priority-output", Function: aispec.FuncReturn{
				Name: projected.Tools[0].Function.Name, Arguments: string(arguments),
			}}})
			if g.config.ToolCallArgumentsStreamHandler != nil {
				g.config.ToolCallArgumentsStreamHandler(strings.NewReader(string(arguments)))
			}
			if g.config.FinishReasonCallback != nil {
				g.config.FinishReasonCallback("tool_calls", nil)
			}
			return "", nil
		}
		return string(arguments), nil
	}
	if g.valid {
		return "ok", nil
	}
	return "", errors.New("invalid")
}

func (g *GatewayClient) ExtractData(msg string, desc string, fields map[string]any) (map[string]any, error) {
	return g.functionCallHandle(msg)
}

func (g *GatewayClient) ChatStream(s string) (io.Reader, error) {
	return nil, nil
}

func (g *GatewayClient) LoadOption(opt ...aispec.AIConfigOption) {
	g.config = aispec.NewDefaultAIConfig(opt...)
}

func (g *GatewayClient) BuildHTTPOptions() ([]poc.PocConfigOption, error) {
	return nil, nil
}

func TestAiApiPriority(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClientWithTempDatabase(t)
	if err != nil {
		t.Fatal(err)
	}
	client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	// Disable tiered AI config to test legacy AiApiPriority functionality
	client.SetAIGlobalConfig(context.Background(), &ypb.AIGlobalConfig{
		Enabled: false,
	})
	config.AiApiPriority = []string{"test", "test1", "test2"}
	var ok, test1, test2 bool
	aispec.Register("test", func() aispec.AIClient {
		ok = true
		return nil
	})
	aispec.Register("test1", func() aispec.AIClient {
		test1 = true
		return &GatewayClient{valid: false}
	})
	aispec.Register("test2", func() aispec.AIClient {
		test2 = true
		return &GatewayClient{valid: true}
	})
	client.SetGlobalNetworkConfig(context.Background(), config)

	// if not set ai type, use default config ai type
	ai.Chat("test")
	if !ok {
		t.Fatal("ai api priority failed")
	}

	// if not set ai type, use default config ai type and auto select valid ai type
	ok = false
	msg, err := ai.Chat("test")
	if !ok || !test1 || !test2 {
		t.Fatal("ai api priority failed")
	}
	if err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, "ok", msg)

	// is set ai type, but not registered, use default config ai type
	aispec.Register("ai", func() aispec.AIClient {
		return &GatewayClient{valid: false}
	})
	ok = false
	ai.Chat("test", aispec.WithType("ai"))
	if !ok {
		t.Fatal("ai api priority failed")
	}

	// is set ai type, and registered, and is valid
	ok = false
	var ok1 bool
	aispec.Register("ai", func() aispec.AIClient {
		ok1 = true
		return &GatewayClient{valid: true}
	})
	ai.Chat("test", aispec.WithType("ai"))
	if !(ok1 && !ok) {
		t.Fatal("ai api priority failed")
	}

	// is set ai type, and registered, and is invalid
	ok = false
	aispec.Register("ai", func() aispec.AIClient {
		ok1 = true
		return &GatewayClient{valid: false}
	})
	ai.Chat("test", aispec.WithType("ai"))
	if !(ok1 && ok) {
		t.Fatal("ai api priority failed")
	}

	functionCallOk := false
	times := 0
	aispec.Register("functionCall", func() aispec.AIClient {
		functionCallOk = true
		return &GatewayClient{valid: true, functionCallHandle: func(msg string) (map[string]any, error) {
			defer func() {
				times++
			}()
			if times != 3 {
				return nil, errors.New("error")
			} else {
				return map[string]any{
					"translate": "ok",
				}, nil
			}
		}}
	})
	res, err := ai.FunctionCall("test", map[string]any{"translate": "翻译为英文"}, aispec.WithType("functionCall"))
	require.NoError(t, err)
	if !functionCallOk {
		t.Fatal("ai api priority failed")
	}
	assert.Equal(t, "ok", res["translate"])
	assert.Equal(t, 4, times)
}

func TestGRPCMUSTPASS_COMMON_THIRDPARTY_APP(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	if err != nil {
		t.Fatal(err)
	}

	client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	if err != nil {
		t.Fatal(err)
	}
	token := utils.RandSecret(100)
	config.AppConfigs = []*ypb.ThirdPartyApplicationConfig{
		{
			Type:   "github",
			APIKey: token,
		},
	}
	client.SetGlobalNetworkConfig(context.Background(), config)
	cfg := &aispec.AIConfig{}
	consts.GetThirdPartyApplicationConfig("github", cfg)
	if cfg.APIKey != token {
		t.Fatal("set thirdparty app config failed")
	}
}

func TestGRPCMUSTPASS_COMMON_GLOBAL_NETWORK_DNS_CONFIG(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	if err != nil {
		panic(err)
	}

	client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})

	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	if err != nil {
		t.Fatal(err)
	}
	config.CustomDNSServers = []string{"127.0.0.1"}
	defer client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	check := false
	for _, i := range netx.NewDefaultReliableDNSConfig().SpecificDNSServers {
		if !check {
			if i == "127.0.0.1" {
				check = true
			}
		}
	}
	if !check {
		t.Fatal("set global network dns config failed")
	}
	client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	check = false
	for _, i := range netx.NewDefaultReliableDNSConfig().SpecificDNSServers {
		if !check {
			if i == "127.0.0.1" {
				check = true
			}
		}
	}
	if check {
		t.Fatal("set (reset) global network dns config failed")
	}
}

func TestGRPCMUSTPASS_COMMON_RPOXY_FROM_ENV(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	if err != nil {
		panic(err)
	}

	triggerProxy := false
	host, port := utils.DebugMockHTTPEx(func(req []byte) []byte {
		spew.Dump(req)
		if strings.Contains(string(req), "CONNECT 8.8.8.8:80") {
			triggerProxy = true
		}
		return nil
	})

	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	if err != nil {
		panic(err)
	}

	config.GlobalProxy = nil
	config.EnableSystemProxyFromEnv = true
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	if err != nil {
		panic(err)
	}
	defer func() {
		_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	}()
	os.Unsetenv("http_proxy")
	os.Unsetenv("https_proxy")
	os.Unsetenv("all_proxy")
	os.Unsetenv("proxy")
	os.Unsetenv("HTTP_PROXY")
	os.Unsetenv("HTTPS_PROXY")
	os.Unsetenv("ALL_PROXY")

	os.Setenv("HTTP_PROXY", "http://"+utils.HostPort(host, port))
	_, err = yak.Execute(`
try {
	poc.Get("http://8.8.8.8")~
	die("unexpected result")
} catch e {
	if f"${e}".Contains("no proxy available") {
		dump(e)
		return
	} else{
		die(e)
	}
}
`)
	if err != nil {
		log.Error(err)
		t.FailNow()
	}

	if !triggerProxy {
		t.Fatal("proxy not triggered")
	}
	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
}

func TestGRPCMUSTPASS_COMMON_GLOBAL_RPOXY(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	if err != nil {
		panic(err)
	}

	triggerProxy := false
	host, port := utils.DebugMockHTTPEx(func(req []byte) []byte {
		spew.Dump(req)
		if strings.Contains(string(req), "CONNECT 8.8.8.8:80") {
			triggerProxy = true
		}
		return nil
	})

	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	if err != nil {
		panic(err)
	}

	config.GlobalProxy = []string{"http://" + utils.HostPort(host, port)}
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	if err != nil {
		panic(err)
	}
	defer func() {
		_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	}()
	os.Unsetenv("http_proxy")
	os.Unsetenv("https_proxy")
	os.Unsetenv("all_proxy")
	os.Unsetenv("proxy")
	os.Unsetenv("HTTP_PROXY")
	os.Unsetenv("HTTPS_PROXY")
	os.Unsetenv("ALL_PROXY")

	_, err = yak.Execute(`
try {
	poc.Get("http://8.8.8.8")~
	die("unexpected result")
} catch e {
	if f"${e}".Contains("no proxy available") {
		dump(e)
		return
	} else{
		die(e)
	}
}
`)
	if err != nil {
		log.Error(err)
		t.FailNow()
	}

	if !triggerProxy {
		t.Fatal("proxy not triggered")
	}
}

func TestGRPCMUSTPASS_COMMON_DISALLOW_ADDRESS(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	if err != nil {
		panic(err)
	}
	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	if err != nil {
		panic(err)
	}

	config.DisallowIPAddress = []string{"8.8.8.8"}
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	if err != nil {
		panic(err)
	}
	defer func() {
		_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	}()
	os.Unsetenv("http_proxy")
	os.Unsetenv("https_proxy")
	os.Unsetenv("all_proxy")
	os.Unsetenv("proxy")
	os.Unsetenv("HTTP_PROXY")
	os.Unsetenv("HTTPS_PROXY")
	os.Unsetenv("ALL_PROXY")

	_, err = yak.Execute(`
try {
	poc.Get("http://8.8.8.8")~
	die("unexpected result")
} catch e {
	if f"${e}".Contains("disallow address") {
		dump(e)
		return
	} else{
		die(e)
	}
}
`)
	if err != nil {
		log.Error(err)
		t.FailNow()
	}
	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
}

func TestGRPCMUSTPASS_COMMON_DISALLOW_DOMAIN(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	if err != nil {
		panic(err)
	}
	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	if err != nil {
		panic(err)
	}

	config.DisallowDomain = []string{"a.com"}
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	if err != nil {
		panic(err)
	}
	defer func() {
		_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	}()
	os.Unsetenv("http_proxy")
	os.Unsetenv("https_proxy")
	os.Unsetenv("all_proxy")
	os.Unsetenv("proxy")
	os.Unsetenv("HTTP_PROXY")
	os.Unsetenv("HTTPS_PROXY")
	os.Unsetenv("ALL_PROXY")

	_, err = yak.Execute(`
try {
	poc.Get("http://a.com",poc.proxy("http://127.0.0.1:9999"))~
	die("unexpected result")
} catch e {
	if f"${e}".Contains("disallow domain") {
		dump(e)
		return
	} else{
		die(e)
	}
}
`)
	if err != nil {
		log.Error(err)
		t.FailNow()
	}
	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
}

func TestValidP12PassWord(t *testing.T) {
	client, err := NewLocalClient()
	if err != nil {
		panic(err)
	}
	ca, key, err := tlsutils.GenerateSelfSignedCertKey("127.0.0.1", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cert, sKey, err := tlsutils.SignServerCrtNKeyEx(ca, key, "", false)
	if err != nil {
		t.Fatal(err)
	}
	p12Bytes, err := tlsutils.BuildP12(cert, sKey, "123456", ca)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ValidP12PassWord(context.Background(), &ypb.ValidP12PassWordRequest{Pkcs12Bytes: p12Bytes, Pkcs12Password: []byte("123456")})
	if err != nil {
		log.Error(err)
		t.FailNow()
	}
}

func TestGRPCMUSTPASS_COMMON_HTTPAuth(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	username, passwd := "test", "test"
	host, port := utils.DebugMockHTTPHandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		u, p, ok := request.BasicAuth()
		if ok && u == username && p == passwd {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="restricted", charset="UTF-8"`)
		w.WriteHeader(http.StatusUnauthorized)
	})

	client, err := NewLocalClient(true)
	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	if err != nil {
		panic(err)
	}
	target := fmt.Sprintf("%s:%d", host, port)
	config.AuthInfos = []*ypb.AuthInfo{{
		AuthType:     "any",
		AuthUsername: "test",
		AuthPassword: "test",
		Host:         target,
		Forbidden:    false,
	}, {
		AuthType:     "negotiate",
		AuthUsername: "test",
		AuthPassword: "test",
		Host:         target,
		Forbidden:    false,
	}, {
		AuthType:     "ntlm",
		AuthUsername: "test",
		AuthPassword: "testfasdf",
		Host:         target,
		Forbidden:    false,
	}}
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	if err != nil {
		panic(err)
	}

	rsp, err := lowhttp.HTTPWithoutRedirect(lowhttp.WithPacketBytes([]byte("GET / HTTP/1.1\r\nHost: " + target + "\r\n\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	_, statusCode, _ := lowhttp.GetHTTPPacketFirstLine(rsp.RawPacket)
	if statusCode != "200" {
		t.Fatalf("want 200 got %s", statusCode)
	}

	config.AuthInfos = []*ypb.AuthInfo{{
		AuthType:     "any",
		AuthUsername: "test",
		AuthPassword: "test",
		Host:         target,
		Forbidden:    true,
	}, {
		AuthType:     "negotiate",
		AuthUsername: "test",
		AuthPassword: "test",
		Host:         target,
		Forbidden:    false,
	}, {
		AuthType:     "ntlm",
		AuthUsername: "test",
		AuthPassword: "testfasdf",
		Host:         target,
		Forbidden:    false,
	}}
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	if err != nil {
		panic(err)
	}

	rsp, err = lowhttp.HTTPWithoutRedirect(lowhttp.WithPacketBytes([]byte("GET / HTTP/1.1\r\nHost: " + target + "\r\n\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	_, statusCode, _ = lowhttp.GetHTTPPacketFirstLine(rsp.RawPacket)
	if statusCode != "401" {
		t.Fatalf("want 401 got %s", statusCode)
	}

	config.AuthInfos = []*ypb.AuthInfo{{
		AuthType:     "any",
		AuthUsername: "test",
		AuthPassword: "test123",
		Host:         target,
		Forbidden:    false,
	}, {
		AuthType:     "basic",
		AuthUsername: "test",
		AuthPassword: "test",
		Host:         target,
		Forbidden:    false,
	}, {
		AuthType:     "ntlm",
		AuthUsername: "test",
		AuthPassword: "testfasdf",
		Host:         target,
		Forbidden:    false,
	}}
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	if err != nil {
		panic(err)
	}

	rsp, err = lowhttp.HTTPWithoutRedirect(lowhttp.WithPacketBytes([]byte("GET / HTTP/1.1\r\nHost: " + target + "\r\n\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	_, statusCode, _ = lowhttp.GetHTTPPacketFirstLine(rsp.RawPacket)
	if statusCode != "200" {
		t.Fatalf("want 200 got %s", statusCode)
	}
}

func TestPluginScanLists(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient()
	require.Nil(t, err, "new local client error")

	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	host, port := utils.DebugMockHTTP([]byte("Hello"))
	recoverList := yakit.SetGlobalPluginScanLists([]string{}, []string{host})
	defer recoverList()

	manager, err := yak.NewMixPluginCaller()
	require.Nil(t, err, "new mix plugin caller error")

	token := utils.RandStringBytes(100)
	tmpName, clearFunc, err := yakit.CreateAndClearTemporaryYakScript("mitm", fmt.Sprintf(`
mirrorHTTPFlow = func(isHttps /*bool*/, url /*string*/, req /*[]byte*/, rsp /*[]byte*/, body /*[]byte*/) {
	risk.NewRisk(%#v, risk.description("test"), risk.solution("test solution"))
}
`, token))
	require.Nil(t, err, "create temporary yak script error")
	defer clearFunc()
	manager.LoadPlugin(tmpName)
	t.Logf("GlobalPluginScanFilter lists: %#v", yakit.GlobalPluginScanFilter)
	manager.MirrorHTTPFlow(false, fmt.Sprintf("http://%s:%d", host, port), nil, nil, nil)
	_, ret, err := yakit.QueryRisks(consts.GetGormProjectDatabase(), &ypb.QueryRisksRequest{Search: token})
	require.Nil(t, err, "query risks error")
	require.Len(t, ret, 0, "global network config plugin scan blacklist error")
}

//func TestHTTPAuth(t *testing.T) {
//	client, err := NewLocalClient()
//
//	_, _ = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
//	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
//	if err != nil {
//		panic(err)
//	}

//		config.AuthInfos = []*ypb.AuthInfo{{
//			AuthType:     "any",
//			AuthUsername: "test",
//			AuthPassword: "test123",
//			Host:         "47.120.44.219:8087",
//		}, {
//			AuthType:     "negotiate",
//			AuthUsername: "test",
//			AuthPassword: "test",
//			Host:         "47.120.44.219:8087",
//		}, {
//			AuthType:     "ntlm",
//			AuthUsername: "test",
//			AuthPassword: "testfasdf",
//			Host:         "47.120.44.219:8087",
//		},
//		}
//		_, err = client.SetGlobalNetworkConfig(context.Background(), config)
//		if err != nil {
//			panic(err)
//		}
//
//		rsp, err := lowhttp.HTTPWithoutRedirect(lowhttp.WithPacketBytes([]byte("GET / HTTP/1.1\r\nHost: 47.120.44.219:8087\r\n\r\n")))
//		if err != nil {
//			t.Fatal(err)
//		}
//		spew.Dump(rsp)
//	}
func TestGetThirdPartyAppConfigTemplate(t *testing.T) {
	client, err := NewLocalClient()
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.GetThirdPartyAppConfigTemplate(context.Background(), &ypb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	var openAITmp *ypb.GetThirdPartyAppConfigTemplate
	for _, template := range res.GetTemplates() {
		if template.GetName() == "openai" {
			openAITmp = template
			break
		}
	}
	require.NotNil(t, openAITmp)
	assert.Equal(t, openAITmp.Name, "openai") // openai
	assert.Equal(t, "api_key", openAITmp.Items[0].Name)
	assert.Equal(t, true, openAITmp.Items[0].Required)
	assert.Equal(t, "model", openAITmp.Items[1].Name)
	assert.Equal(t, "模型名称", openAITmp.Items[1].Verbose)
	assert.Equal(t, "base_url", openAITmp.Items[2].Name)
	assert.Equal(t, "BaseURL", openAITmp.Items[2].Verbose)
	assert.Equal(t, "endpoint", openAITmp.Items[3].Name)
	assert.Equal(t, "Endpoint", openAITmp.Items[3].Verbose)
	assert.Equal(t, "enable_endpoint", openAITmp.Items[4].Name)
	assert.Equal(t, "启用Endpoint", openAITmp.Items[4].Verbose)
	assert.Equal(t, "proxy", openAITmp.Items[5].Name)
	assert.Equal(t, "代理地址", openAITmp.Items[5].Verbose)
	assert.Equal(t, "api_type", openAITmp.Items[6].Name)
	assert.Equal(t, "API类型", openAITmp.Items[6].Verbose)

	var comateTmp *ypb.GetThirdPartyAppConfigTemplate
	for _, t := range res.GetTemplates() {
		if t.GetName() == "comate" {
			comateTmp = t
			break
		}
	}
	assert.NotNil(t, comateTmp)
	assert.Equal(t, comateTmp.Items[0].GetRequired(), false)
}

func TestGetAIThirdPartyAppConfigTemplateIsSubset(t *testing.T) {
	client, err := NewLocalClient()
	require.NoError(t, err)

	allRes, err := client.GetThirdPartyAppConfigTemplate(context.Background(), &ypb.Empty{})
	require.NoError(t, err)

	aiRes, err := client.GetAIThirdPartyAppConfigTemplate(context.Background(), &ypb.Empty{})
	require.NoError(t, err)
	require.NotEmpty(t, aiRes.GetTemplates())

	allByName := make(map[string]*ypb.GetThirdPartyAppConfigTemplate)
	allAI := make([]string, 0)
	for _, template := range allRes.GetTemplates() {
		allByName[template.GetName()] = template
		if template.GetType() == thirdPartyTemplateTypeAI {
			allAI = append(allAI, template.GetName())
		}
	}

	aiNames := make([]string, 0, len(aiRes.GetTemplates()))
	for _, template := range aiRes.GetTemplates() {
		assert.Equal(t, thirdPartyTemplateTypeAI, template.GetType())
		aiNames = append(aiNames, template.GetName())

		allTemplate, ok := allByName[template.GetName()]
		require.True(t, ok, "ai template should exist in third-party template list: %s", template.GetName())
		assert.Equal(t, allTemplate.GetType(), template.GetType())
		assert.Equal(t, allTemplate.GetVerbose(), template.GetVerbose())
		assert.Equal(t, len(allTemplate.GetItems()), len(template.GetItems()))
	}

	assert.ElementsMatch(t, allAI, aiNames)
}

func TestGenThirdPartyConfigOption(t *testing.T) {
	client, err := NewLocalClient()
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.GetThirdPartyAppConfigTemplate(context.Background(), &ypb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(b bool) {
		if !b {
			t.Fatal("check failed")
		}
	}
	pass := make([]bool, 2)
	for _, tmp := range res.GetTemplates() {
		if tmp.Name == "openai" {
			pass[0] = true
			check(tmp.Items[0].Name == "api_key")
			check(tmp.Items[0].Verbose == "ApiKey")
			check(tmp.Items[1].Name == "model")
			check(tmp.Items[2].Name == "base_url")
			check(tmp.Items[3].Name == "endpoint")
			check(tmp.Items[4].Name == "enable_endpoint")
			check(tmp.Items[5].Name == "proxy")
			check(tmp.Items[6].Name == "api_type")
		}
		if tmp.Name == "fofa" {
			pass[1] = true
			check(tmp.Items[0].Name == "api_key")
			check(tmp.Items[1].Name == "user_identifier")
		}
	}
	if !funk.All(pass) {
		t.Fatal("check failed")
	}
}

func TestLoadThirdPartyConfig(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	config := yakit.GetNetworkConfig()
	bak := config.AppConfigs
	defer func() {
		config.AppConfigs = bak
		yakit.ConfigureNetWork(config)
	}()
	config.AppConfigs = nil
	yakit.ConfigureNetWork(config)

	config.AppConfigs = []*ypb.ThirdPartyApplicationConfig{
		{
			Type:           "openai",
			APIKey:         "APIKey",
			UserIdentifier: "UserIdentifier",
			UserSecret:     "UserSecret",
			Namespace:      "Namespace",
			Domain:         "Domain",
			WebhookURL:     "WebhookURL",
			ExtraParams: []*ypb.KVPair{
				{
					Key:   "no_https",
					Value: "true",
				},
				{
					Key:   "model",
					Value: "Model",
				},
				{
					Key:   "proxy",
					Value: "Proxy",
				},
			},
		},
	}
	yakit.ConfigureNetWork(config)
	aiConfig := &aispec.AIConfig{}
	err := consts.GetThirdPartyApplicationConfig("openai", aiConfig)
	if err != nil {
		t.Fatal(err)
	}
	spaceEngineConfig := &base.BaseSpaceEngineConfig{}
	err = consts.GetThirdPartyApplicationConfig("openai", spaceEngineConfig)
	if err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, "APIKey", aiConfig.APIKey)
	assert.Equal(t, "", aiConfig.Domain)
	assert.Equal(t, false, aiConfig.NoHttps)
	assert.Equal(t, "", aiConfig.BaseURL)
	assert.Equal(t, "Model", aiConfig.Model)
	assert.Equal(t, "Proxy", aiConfig.Proxy)

	assert.Equal(t, "APIKey", spaceEngineConfig.APIKey)
	assert.Equal(t, "Domain", spaceEngineConfig.Domain)
	assert.Equal(t, "UserIdentifier", spaceEngineConfig.UserIdentifier)
}

func TestCallPluginTimeout(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient(true)
	require.NoError(t, err)
	original, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := client.SetGlobalNetworkConfig(context.Background(), original)
		assert.NoError(t, err)
	})
	host, port := utils.DebugMockHTTP([]byte("Hello"))
	for _, tc := range []struct {
		name       string
		timeout    float32
		wantOutput bool
	}{
		{"completes before deadline", 1, true},
		{"interrupted at deadline", 0.05, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			config := proto.Clone(original).(*ypb.GlobalNetworkConfig)
			config.CallPluginTimeout = tc.timeout
			_, err := client.SetGlobalNetworkConfig(ctx, config)
			require.NoError(t, err)
			token := utils.RandStringBytes(20)
			stream, err := client.DebugPlugin(ctx, &ypb.DebugPluginRequest{
				Code: fmt.Sprintf(`mirrorHTTPFlow = func(isHttps, url, req, rsp, body) {
                    time.sleep(0.2)
                    yakit.StatusCard("%s", "%s")
                }`, token, token),
				PluginType: "mitm", Input: utils.HostPort(host, port),
			})
			require.NoError(t, err)
			gotOutput := false
			for {
				result, err := stream.Recv()
				if err == io.EOF {
					break
				}
				require.NoError(t, err)
				if result.IsMessage && strings.Contains(string(result.Message), token) {
					gotOutput = true
				}
			}
			require.Equal(t, tc.wantOutput, gotOutput)
		})
	}
}

func TestDisableHTTPFlowSlowQueryNotification(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClientWithTempDatabase(t)
	require.NoError(t, err, "new local client error")

	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	require.NoError(t, err)
	require.False(t, config.GetDisableHTTPFlowSlowQueryNotification())
	require.False(t, consts.GLOBAL_HTTPFLOW_SLOW_QUERY_NOTIFICATION_DISABLED.IsSet())

	config.DisableHTTPFlowSlowQueryNotification = true
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	require.NoError(t, err)
	require.True(t, consts.GLOBAL_HTTPFLOW_SLOW_QUERY_NOTIFICATION_DISABLED.IsSet())

	config, err = client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	require.NoError(t, err)
	require.True(t, config.GetDisableHTTPFlowSlowQueryNotification())

	_, err = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	require.NoError(t, err)
	require.False(t, consts.GLOBAL_HTTPFLOW_SLOW_QUERY_NOTIFICATION_DISABLED.IsSet())
}

func TestSecvecAutoTagGlobalNetworkConfig(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClientWithTempDatabase(t)
	require.NoError(t, err, "new local client error")

	localClient, ok := client.(*Client)
	require.True(t, ok)
	db := localClient.server.GetProjectDatabase()
	require.NoError(t, db.AutoMigrate(&schema.HTTPFlow{}).Error)

	// 1) Default state: disabled with balanced/T2_Review and no colour tag.
	config, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	require.NoError(t, err)
	secvecCfg := config.GetSecvecAutoTagConfig()
	require.NotNil(t, secvecCfg)
	require.False(t, secvecCfg.GetEnabled())
	require.Equal(t, "balanced", secvecCfg.GetMode())
	require.Equal(t, "T2_Review", secvecCfg.GetMinAttackTier())
	require.False(t, secvecCfg.GetIncludeColorTags())
	require.False(t, yakit.HTTPFlowSecvecAutoTagEnabled())

	// 2) Enable and configure through SetGlobalNetworkConfig.
	config.SecvecAutoTagConfig = &ypb.SecvecAutoTagConfig{
		Enabled:          true,
		Mode:             "fast",
		MinAttackTier:    "T3_High",
		IncludeColorTags: true,
	}
	_, err = client.SetGlobalNetworkConfig(context.Background(), config)
	require.NoError(t, err)
	require.True(t, yakit.HTTPFlowSecvecAutoTagEnabled())
	tagger, ok := yakit.CurrentSecvecTagger()
	require.True(t, ok)
	require.NotNil(t, tagger)
	require.Equal(t, secvectag.ModeFast, tagger.Config().Mode)
	require.Equal(t, "T3_High", tagger.Config().MinAttackTier)
	require.True(t, tagger.Config().IncludeColorTags)

	persisted, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	require.NoError(t, err)
	require.Equal(t, &ypb.SecvecAutoTagConfig{
		Enabled:          true,
		Mode:             "fast",
		MinAttackTier:    "T3_High",
		IncludeColorTags: true,
	}, persisted.GetSecvecAutoTagConfig())

	flow := &schema.HTTPFlow{
		Url:         "http://secvec.example/api/user?id=1%20union%20select%20username,password%20from%20users--",
		Path:        "/api/user",
		Method:      "GET",
		SourceType:  schema.HTTPFlow_SourceType_MITM,
		HiddenIndex: "secvec-global-network-config-flow",
		RemoteAddr:  "10.0.0.5:54321",
	}
	flow.SetRequest("GET /api/user?id=1%20union%20select%20username,password%20from%20users-- HTTP/1.1\r\nHost: secvec.example\r\n\r\n")
	flow.SetResponse("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n[]")
	require.NoError(t, yakit.InsertHTTPFlow(db, flow))
	require.NotZero(t, flow.ID)
	require.Contains(t, flow.Tags, "secvec:sqli")
	require.NotContains(t, flow.Tags, "secvec:CWE-89")
	require.NotContains(t, flow.Tags, "secvec:T4")
	require.Contains(t, flow.Tags, "YAKIT_COLOR_RED")

	// 3) Invalid mode / tier must be rejected without changing runtime or persistence.
	validConfig := proto.Clone(persisted).(*ypb.GlobalNetworkConfig)
	activeTagger, ok := yakit.CurrentSecvecTagger()
	require.True(t, ok)

	for _, tc := range []struct {
		name string
		cfg  *ypb.SecvecAutoTagConfig
		want string
	}{
		{"invalid mode", &ypb.SecvecAutoTagConfig{Enabled: true, Mode: "nope"}, "invalid mode"},
		{"invalid min attack tier", &ypb.SecvecAutoTagConfig{Enabled: true, MinAttackTier: "T5_Critical"}, "invalid min attack tier"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badConfig := proto.Clone(validConfig).(*ypb.GlobalNetworkConfig)
			badConfig.SecvecAutoTagConfig = tc.cfg
			_, err := client.SetGlobalNetworkConfig(context.Background(), badConfig)
			require.ErrorContains(t, err, tc.want)

			afterInvalid, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
			require.NoError(t, err)
			require.Equal(t, validConfig.GetSecvecAutoTagConfig(), afterInvalid.GetSecvecAutoTagConfig())
			require.True(t, yakit.HTTPFlowSecvecAutoTagEnabled())
			stillActive, ok := yakit.CurrentSecvecTagger()
			require.True(t, ok)
			require.Same(t, activeTagger, stillActive)
		})
	}

	// 4) Reset closes auto tagging and restores the disabled defaults.
	_, err = client.ResetGlobalNetworkConfig(context.Background(), &ypb.ResetGlobalNetworkConfigRequest{})
	require.NoError(t, err)
	require.False(t, yakit.HTTPFlowSecvecAutoTagEnabled())
	resetConfig, err := client.GetGlobalNetworkConfig(context.Background(), &ypb.GetGlobalNetworkConfigRequest{})
	require.NoError(t, err)
	require.Equal(t, yakit.DefaultSecvecAutoTagProtoConfig(), resetConfig.GetSecvecAutoTagConfig())
}

func TestInitNetworkConfig(t *testing.T) {
	emptyConfig := &ypb.GlobalNetworkConfig{}
	yakit.InitNetworkConfig(emptyConfig)
	defaultConfig := yakit.GetDefaultNetworkConfig()

	var notNeedCheckValue = []string{"ClientCertificates", "CustomDNSServers", "CustomDoHServers", "AuthInfos", "AiApiPriority",
		"EnableTieredAIModelConfig", "TieredAIModelConfig", "IntelligentAIModelConfig", "LightweightAIModelConfig", "VisionAIModelConfig"}

	defaultReflect := reflect.ValueOf(defaultConfig).Elem()
	emptyReflect := reflect.ValueOf(emptyConfig).Elem()
	for i := 0; i < defaultReflect.Type().NumField(); i++ {
		//get field name
		if defaultReflect.Type().Field(i).IsExported() {
			fieldName := defaultReflect.Type().Field(i).Name
			if !utils.StringArrayContains(notNeedCheckValue, fieldName) {
				require.Equal(t, defaultReflect.Field(i).Interface(), emptyReflect.Field(i).Interface(), fmt.Sprintf("init network config failed: fieldName[%s]", fieldName))
			}
		}

	}
}

func TestAAcc(t *testing.T) {
	templates, err := buildAIGatewayTemplates()
	require.NoError(t, err)
	for _, template := range templates {
		fmt.Println(template)
	}
}

func TestAppConfigDescriptorAdapter(t *testing.T) {
	type config struct {
		Token string `app:"id:1,name:token,desc:credential,required:true,type:string,default:old,verbose:Token,extra:secret"`
	}
	got, err := parseAppTagToOptions(&config{}, map[string]string{"token": "default:overridden"})
	require.NoError(t, err)
	require.Equal(t, []*ypb.ThirdPartyAppConfigItemTemplate{{Name: "token", Desc: "credential", Required: true, Type: "string", DefaultValue: "overridden", Verbose: "Token", Extra: "secret"}}, got)
	_, err = parseAppTagToOptions(nil)
	require.Error(t, err)
}
