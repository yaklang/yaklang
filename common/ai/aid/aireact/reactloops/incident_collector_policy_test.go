package reactloops

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/utils/omap"
)

func newCollectorPolicyTestLoop(t *testing.T, query string, withCollector bool) (*ReActLoop, *buildinaitools.AiToolManager) {
	t.Helper()

	okCallback := func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
		return "ok", nil
	}

	var tools []*aitool.Tool
	if withCollector {
		collector, err := aitool.New(
			"incident_collector",
			aitool.WithDescription("terminal evidence collector"),
			aitool.WithSimpleCallback(okCallback),
		)
		require.NoError(t, err)
		tools = append(tools, collector)
	}
	httpTool, err := aitool.New(
		"do_http_request",
		aitool.WithSimpleCallback(okCallback),
	)
	require.NoError(t, err)
	tools = append(tools, httpTool)

	manager := buildinaitools.NewToolManagerByToolGetter(
		func() []*aitool.Tool { return tools },
		buildinaitools.WithExtendTools(tools, true),
	)
	loop := &ReActLoop{
		config:  &aicommon.Config{AiToolManager: manager},
		invoker: mock.NewMockInvoker(context.Background()),
		vars:    omap.NewEmptyOrderedMap[string, any](),
	}
	loop.Set("user_query", query)
	return loop, manager
}

func TestDetectCollectorIntent(t *testing.T) {
	require.True(t, DetectCollectorIntent("对 192.168.22.151:8765 采集器做只读取证与溯源"))
	require.True(t, DetectCollectorIntent("use the incident collector to collect endpoint evidence"))
	require.True(t, DetectCollectorIntent("主机取证分析"))
	require.False(t, DetectCollectorIntent("帮我写一个 python 脚本"))
	require.False(t, DetectCollectorIntent(""))
}

func TestIsCollectorEndpointURL(t *testing.T) {
	require.True(t, IsCollectorEndpointURL("http://192.168.22.151:8765/"))
	require.True(t, IsCollectorEndpointURL("http://127.0.0.1:8765/v1/health"))
	require.True(t, IsCollectorEndpointURL("http://10.0.0.8:9000/v1/jobs/abc"))
	require.False(t, IsCollectorEndpointURL("http://192.168.22.151:9000/api/list"))
	require.False(t, IsCollectorEndpointURL(""))
}

func TestGuardCollectorToolCallBlocksRawHTTPToCollector(t *testing.T) {
	loop, manager := newCollectorPolicyTestLoop(t, "对 192.168.22.151:8765 采集器做只读取证", true)

	err := GuardCollectorToolCall(loop, "do_http_request", aitool.InvokeParams{
		"url":    "http://192.168.22.151:8765/v1/health",
		"method": "GET",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "incident_collector")
	require.Contains(t, err.Error(), "已拒绝用通用 HTTP 工具")
	// 被拦时要把 Schema 预热，模型下一轮可直接调用。
	require.True(t, manager.IsRecentlyUsedTool("incident_collector"))
	require.False(t, HasInvokedIncidentCollector(loop))
}

func TestGuardCollectorToolCallAllowsNonCollectorTarget(t *testing.T) {
	loop, _ := newCollectorPolicyTestLoop(t, "对 192.168.22.151:8765 采集器做只读取证", true)

	// 同一台主机上的其他端口不是采集器，不能被误拦。
	err := GuardCollectorToolCall(loop, "do_http_request", aitool.InvokeParams{
		"url": "http://192.168.22.151:9000/api/list",
	})
	require.NoError(t, err)
}

func TestGuardCollectorToolCallAllowsAfterCollectorInvoked(t *testing.T) {
	loop, _ := newCollectorPolicyTestLoop(t, "对 192.168.22.151:8765 采集器做只读取证", true)

	require.NoError(t, GuardCollectorToolCall(loop, "incident_collector", aitool.InvokeParams{
		"operation": "check_connection",
		"base_url":  "http://192.168.22.151:8765",
	}))
	require.True(t, HasInvokedIncidentCollector(loop))

	require.NoError(t, GuardCollectorToolCall(loop, "do_http_request", aitool.InvokeParams{
		"url": "http://192.168.22.151:8765/v1/health",
	}))
}

func TestGuardCollectorToolCallAllowsPortScanOn8765(t *testing.T) {
	// 端口扫描不是采集器取证任务：只看端口不能拦截，否则扫描 8765 会被误伤。
	loop, _ := newCollectorPolicyTestLoop(t, "扫描 192.168.22.151 的 8765 端口", true)

	require.NoError(t, GuardCollectorToolCall(loop, "do_http_request", aitool.InvokeParams{
		"url": "http://192.168.22.151:8765/",
	}))
}

func TestGuardCollectorToolCallSkipsWhenToolUnavailable(t *testing.T) {
	loop, _ := newCollectorPolicyTestLoop(t, "对 192.168.22.151:8765 采集器做只读取证", false)

	err := GuardCollectorToolCall(loop, "do_http_request", aitool.InvokeParams{
		"url": "http://192.168.22.151:8765/v1/health",
	})
	require.NoError(t, err)
}

func TestApplyIncidentCollectorPolicyPrefersCollector(t *testing.T) {
	loop, _ := newCollectorPolicyTestLoop(t, "对 192.168.22.151:8765 采集器做只读取证", true)

	adjusted := ApplyIncidentCollectorPolicy(loop, []string{"do_http_request", "read_file"})
	require.Equal(t, []string{"incident_collector", "do_http_request", "read_file"}, adjusted)
	require.Equal(t, "true", loop.Get(LoopStateRequireIncidentCollector))

	filtered := FilterCollectorRawHTTPCapability(loop, adjusted)
	require.NotContains(t, filtered, "do_http_request")
	require.Contains(t, filtered, "incident_collector")
}

func TestApplyIncidentCollectorPolicyIgnoresNonCollectorTask(t *testing.T) {
	loop, _ := newCollectorPolicyTestLoop(t, "帮我写一个 python 脚本", true)

	adjusted := ApplyIncidentCollectorPolicy(loop, []string{"do_http_request", "read_file"})
	require.Equal(t, []string{"do_http_request", "read_file"}, adjusted)
	require.Equal(t, "", loop.Get(LoopStateRequireIncidentCollector))
}
