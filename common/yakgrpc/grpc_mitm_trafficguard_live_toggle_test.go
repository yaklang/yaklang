package yakgrpc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/crep/trafficguard"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const liveTrafficGuardSecret = "AKIAIOSFODNN7EXAMPLE"

func newLiveTrafficGuardMockServer() int {
	_, port := utils.DebugMockHTTPEx(func([]byte) []byte {
		rsp, _, _ := lowhttp.FixHTTPResponse([]byte(
			"HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\nleak " + liveTrafficGuardSecret + " end",
		))
		return rsp
	})
	return port
}

func liveTrafficGuardFilterData() *ypb.MITMFilterData {
	return &ypb.MITMFilterData{
		ExcludeSuffix: []*ypb.FilterDataItem{
			{MatcherType: "suffix", Group: []string{".js"}},
		},
	}
}

func sendLiveTrafficGuardProbe(t *testing.T, proxy, mockHostPort, token string) {
	t.Helper()
	packet := []byte("GET /static/" + token + ".js HTTP/1.1\r\nHost: " + mockHostPort + "\r\nConnection: close\r\n\r\n")
	packet = lowhttp.ReplaceHTTPPacketHeader(packet, "X-TOKEN", token)
	_, err := lowhttp.HTTPWithoutRedirect(
		lowhttp.WithPacketBytes(packet),
		lowhttp.WithProxy(proxy),
		lowhttp.WithTimeout(10*time.Second),
	)
	require.NoError(t, err)
}

func newLiveTrafficGuardTokens() [3]string {
	return [3]string{
		utils.RandStringBytes(12),
		utils.RandStringBytes(12),
		utils.RandStringBytes(12),
	}
}

// TestGRPCMUSTPASS_MITM_TrafficGuard_LiveUpdate verifies that MITM V1 reads
// DisableTrafficGuard at startup (disabled here), and that stream messages
// carrying UpdateDisableTrafficGuard=true toggle scanning immediately in both
// directions without restarting the session.
func TestGRPCMUSTPASS_MITM_TrafficGuard_LiveUpdate(t *testing.T) {
	mockPort := newLiveTrafficGuardMockServer()
	client, err := NewLocalClient()
	require.NoError(t, err)

	mitmPort := utils.GetRandomAvailableTCPPort()
	proxy := "http://" + utils.HostPort("127.0.0.1", mitmPort)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	tokens := newLiveTrafficGuardTokens()

	RunMITMTestServer(client, ctx, &ypb.MITMRequest{
		Host:                "127.0.0.1",
		Port:                uint32(mitmPort),
		DisableTrafficGuard: true,
	}, func(stream ypb.Yak_MITMClient) {
		defer cancel()
		defer GetMITMFilterManager(consts.GetGormProjectDatabase(), consts.GetGormProfileDatabase()).Recover()

		sendMITMTestControl(t, stream, &ypb.MITMRequest{
			UpdateFilter: true,
			FilterData:   liveTrafficGuardFilterData(),
		})
		mockHostPort := utils.HostPort("127.0.0.1", mockPort)

		// Startup value disabled scanning: the excluded .js flow is dropped.
		sendLiveTrafficGuardProbe(t, proxy, mockHostPort, tokens[0])
		waitMITMFlowWrites(t)
		require.Equal(t, 0, countFlowByTokenAndPlugin(tokens[0], trafficguard.PluginName))

		// Hot-enable scanning: the excluded flow is now preserved as a TrafficGuard plugin flow.
		require.NoError(t, stream.Send(&ypb.MITMRequest{
			UpdateDisableTrafficGuard: true,
			DisableTrafficGuard:       false,
		}))
		sendMITMTestControl(t, stream, &ypb.MITMRequest{GetCurrentHook: true})
		sendLiveTrafficGuardProbe(t, proxy, mockHostPort, tokens[1])
		require.Eventually(t, func() bool {
			return countFlowByTokenAndPlugin(tokens[1], trafficguard.PluginName) >= 1
		}, 5*time.Second, 100*time.Millisecond)

		// Hot-disable scanning again: new excluded traffic is no longer scanned/saved.
		require.NoError(t, stream.Send(&ypb.MITMRequest{
			UpdateDisableTrafficGuard: true,
			DisableTrafficGuard:       true,
		}))
		sendMITMTestControl(t, stream, &ypb.MITMRequest{GetCurrentHook: true})
		sendLiveTrafficGuardProbe(t, proxy, mockHostPort, tokens[2])
		waitMITMFlowWrites(t)
		require.Equal(t, 0, countFlowByTokenAndPlugin(tokens[2], trafficguard.PluginName))
	})
}

// TestGRPCMUSTPASS_MITMV2_TrafficGuard_LiveUpdate mirrors the V1 contract on
// the MITMV2 stream.
func TestGRPCMUSTPASS_MITMV2_TrafficGuard_LiveUpdate(t *testing.T) {
	mockPort := newLiveTrafficGuardMockServer()
	client, err := NewLocalClient()
	require.NoError(t, err)

	mitmPort := utils.GetRandomAvailableTCPPort()
	proxy := "http://" + utils.HostPort("127.0.0.1", mitmPort)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	tokens := newLiveTrafficGuardTokens()

	RunMITMV2TestServer(client, ctx, &ypb.MITMV2Request{
		Host:                "127.0.0.1",
		Port:                uint32(mitmPort),
		DisableTrafficGuard: true,
		DisableSystemProxy:  true,
	}, func(stream ypb.Yak_MITMV2Client) {
		defer cancel()
		defer GetMITMFilterManager(consts.GetGormProjectDatabase(), consts.GetGormProfileDatabase()).Recover()

		sendMITMV2TestControl(t, stream, &ypb.MITMV2Request{
			UpdateFilter: true,
			FilterData:   liveTrafficGuardFilterData(),
		})
		mockHostPort := utils.HostPort("127.0.0.1", mockPort)

		sendLiveTrafficGuardProbe(t, proxy, mockHostPort, tokens[0])
		waitMITMFlowWrites(t)
		require.Equal(t, 0, countFlowByTokenAndPlugin(tokens[0], trafficguard.PluginName))

		require.NoError(t, stream.Send(&ypb.MITMV2Request{
			UpdateDisableTrafficGuard: true,
			DisableTrafficGuard:       false,
		}))
		sendMITMV2TestControl(t, stream, &ypb.MITMV2Request{GetCurrentHook: true})
		sendLiveTrafficGuardProbe(t, proxy, mockHostPort, tokens[1])
		require.Eventually(t, func() bool {
			return countFlowByTokenAndPlugin(tokens[1], trafficguard.PluginName) >= 1
		}, 5*time.Second, 100*time.Millisecond)

		require.NoError(t, stream.Send(&ypb.MITMV2Request{
			UpdateDisableTrafficGuard: true,
			DisableTrafficGuard:       true,
		}))
		sendMITMV2TestControl(t, stream, &ypb.MITMV2Request{GetCurrentHook: true})
		sendLiveTrafficGuardProbe(t, proxy, mockHostPort, tokens[2])
		waitMITMFlowWrites(t)
		require.Equal(t, 0, countFlowByTokenAndPlugin(tokens[2], trafficguard.PluginName))
	})
}
