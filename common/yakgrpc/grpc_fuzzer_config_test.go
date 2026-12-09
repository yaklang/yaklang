package yakgrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"io"
	"strings"
	"testing"
	"time"
)

func TestGRPCMUSTPASS_FuzzerConfig(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	client, err := NewLocalClient()
	require.NoError(t, err)

	var pageIds []string
	saveFuzzerConfig := func(num int) {
		var Data []*ypb.FuzzerConfig
		for i := 0; i < num; i++ {
			pageId := uuid.New().String()
			pageIds = append(pageIds, pageId)
			Data = append(Data, &ypb.FuzzerConfig{
				PageId: pageId,
				Type:   "group",
				Config: "{\"isHTTPS\":true",
			})
			req := &ypb.SaveFuzzerConfigRequest{
				Data: Data,
			}
			_, err = client.SaveFuzzerConfig(context.Background(), req)
			require.NoError(t, err)
		}
	}
	queryAll := &ypb.QueryFuzzerConfigRequest{Pagination: &ypb.Paging{Limit: -1}}
	originResult, err := client.QueryFuzzerConfig(context.Background(), queryAll)
	require.NoError(t, err)
	saveFuzzerConfig(100)

	newResult, err := client.QueryFuzzerConfig(context.Background(), queryAll)
	require.NoError(t, err)
	require.Equal(t, len(originResult.GetData())+100, len(newResult.GetData()))

	res, err := client.QueryFuzzerConfig(context.Background(), &ypb.QueryFuzzerConfigRequest{Pagination: &ypb.Paging{Limit: 10}})
	require.NoError(t, err)
	require.Equal(t, len(res.Data), 10)

	res, err = client.QueryFuzzerConfig(context.Background(), &ypb.QueryFuzzerConfigRequest{PageId: pageIds[:10]})
	require.NoError(t, err)
	require.Equal(t, len(res.Data), 10)

	res, err = client.QueryFuzzerConfig(context.Background(), &ypb.QueryFuzzerConfigRequest{PageId: pageIds[:15]})
	require.NoError(t, err)
	require.Equal(t, len(res.Data), 10)

	res, err = client.QueryFuzzerConfig(context.Background(), &ypb.QueryFuzzerConfigRequest{PageId: pageIds[:10], Pagination: &ypb.Paging{Limit: 15}})
	require.NoError(t, err)
	require.Equal(t, len(res.Data), 10)

	_, err = client.DeleteFuzzerConfig(context.Background(), &ypb.DeleteFuzzerConfigRequest{PageId: pageIds})
	require.NoError(t, err)
	result, err := client.QueryFuzzerConfig(context.Background(), queryAll)
	require.Equal(t, len(originResult.GetData()), len(result.GetData()))
}
func TestGRPCMUSTPASS_MaxSize(t *testing.T) {
	consts.SetGlobalMaxContentLength(1024 * 1024)
	defer consts.SetGlobalMaxContentLength(1024 * 1024 * 10)
	t.Run("control by webfuzzer", func(t *testing.T) {
		client, err := NewLocalClient(true)
		require.NoError(t, err)
		data := bytes.Repeat([]byte("a"), 1024*1024*2)

		address, port := utils.DebugMockHTTP([]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %v\r\n\r\n%s", len(data), data)))
		require.NoError(t, err)
		fuzzer, err := client.HTTPFuzzer(context.Background(), &ypb.FuzzerRequest{
			RequestRaw:  []byte("GET / HTTP/1.1\r\nHost: " + utils.HostPort(address, port) + "\r\n\r\n"),
			MaxBodySize: 1024 * 1024 * 1,
		})
		require.NoError(t, err)
		for {
			recv, err := fuzzer.Recv()
			require.NoError(t, err)
			require.True(t, len(recv.ResponseRaw) < len(data))
			require.True(t, len(recv.ResponseRaw) > 1024*1024*1)
			fmt.Println(len(recv.ResponseRaw))
			break
		}
	})
	t.Run("control by global", func(t *testing.T) {
		client, err := NewLocalClient(true)
		require.NoError(t, err)
		data := bytes.Repeat([]byte("a"), 1024*1024*2)
		address, port := utils.DebugMockHTTP([]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %v\r\n\r\n%s", len(data), data)))
		require.NoError(t, err)
		fuzzer, err := client.HTTPFuzzer(context.Background(), &ypb.FuzzerRequest{
			RequestRaw: []byte("GET / HTTP/1.1\r\nHost: " + utils.HostPort(address, port) + "\r\n\r\n"),
		})
		require.NoError(t, err)
		for {
			recv, err := fuzzer.Recv()
			require.NoError(t, err)
			fmt.Println(len(recv.ResponseRaw))
			require.True(t, len(recv.ResponseRaw) < len(data))
			require.True(t, len(recv.ResponseRaw) > 1024*1024*1)
			break
		}
	})
	t.Run("webfuzzer cannot widen the global limit", func(t *testing.T) {
		client, err := NewLocalClient(true)
		require.NoError(t, err)
		data := bytes.Repeat([]byte("a"), 1024*1024*2)
		address, port := utils.DebugMockHTTP([]byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %v\r\n\r\n%s", len(data), data)))
		require.NoError(t, err)
		fuzzer, err := client.HTTPFuzzer(context.Background(), &ypb.FuzzerRequest{
			RequestRaw:  []byte("GET / HTTP/1.1\r\nHost: " + utils.HostPort(address, port) + "\r\n\r\n"),
			MaxBodySize: 1024 * 1024 * 2,
		})
		require.NoError(t, err)
		for {
			recv, err := fuzzer.Recv()
			require.NoError(t, err)
			// The page limit is larger than the 1MB global limit, so it must not
			// raise the cap: the body stays truncated and the oversize marker is kept.
			require.True(t, len(recv.ResponseRaw) < len(data))
			require.True(t, len(recv.ResponseRaw) > 1024*1024)
			require.True(t, recv.IsTooLargeResponse)
			break
		}
	})
}

func TestGRPCMUSTPASS_HTTPFuzzer_SNI(t *testing.T) {
	client, err := NewLocalClient(true)
	require.NoError(t, err)

	dataToken := utils.RandStringBytes(10)
	addr := utils.GetRandomLocalAddr()
	address, port := utils.DebugMockHTTPServerWithContextWithAddress(utils.TimeoutContext(30*time.Second), addr, true, false, false, false, false, true, func(bytes []byte) []byte {
		return []byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length:10\r\n\r\n%s", dataToken))
	})
	target := utils.HostPort(address, port)

	t.Run("sni overwriter empty", func(t *testing.T) {
		fuzzer, err := client.HTTPFuzzer(context.Background(), &ypb.FuzzerRequest{
			RequestRaw:    []byte("GET / HTTP/1.1\r\nHost: " + target + "\r\n\r\n"),
			SNI:           "",
			OverwriteSNI:  true,
			IsHTTPS:       true,
			NoSystemProxy: true,
		})
		require.NoError(t, err)
		handShankErrorCheck := false
		for {
			recv, err := fuzzer.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatal(err)
			}
			if strings.Contains(recv.Reason, "TLS连接失败") {
				handShankErrorCheck = true
			}
		}
		require.True(t, handShankErrorCheck)
	})

	t.Run("sni overwriter ", func(t *testing.T) {
		token := utils.RandStringBytes(10)
		fuzzer, err := client.HTTPFuzzer(context.Background(), &ypb.FuzzerRequest{
			RequestRaw:    []byte("GET / HTTP/1.1\r\nHost: " + target + "\r\n\r\n"),
			SNI:           token,
			OverwriteSNI:  true,
			IsHTTPS:       true,
			NoSystemProxy: true,
		})
		require.NoError(t, err)
		handShankErrorCheck := false
		for {
			recv, err := fuzzer.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatal(err)
			}
			if strings.Contains(recv.Reason, "TLS连接失败") || strings.Contains(recv.Reason, token) {
				handShankErrorCheck = true
			}
		}
		require.True(t, handShankErrorCheck)
	})

	t.Run("sni auto ", func(t *testing.T) {
		token := utils.RandStringBytes(10)
		fuzzer, err := client.HTTPFuzzer(context.Background(), &ypb.FuzzerRequest{
			RequestRaw:    []byte("GET / HTTP/1.1\r\nHost: " + target + "\r\n\r\n"),
			SNI:           token,
			IsHTTPS:       true,
			NoSystemProxy: true,
		})
		require.NoError(t, err)
		handShankOK := false
		for {
			recv, err := fuzzer.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatal(err)
			}
			if bytes.Contains(recv.ResponseRaw, []byte(dataToken)) {
				handShankOK = true
			}
		}
		require.True(t, handShankOK)
	})

}

func TestGRPCMUSTPASS_FuzzerLiveCacheDedup(t *testing.T) {
	client, server, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)

	ctx := context.Background()
	cacheKey := yakit.WebFuzzerCacheProjectKey
	assertDeduped := func(raw string) {
		t.Helper()
		var items []map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &items))
		require.Len(t, items, 2)
		require.Equal(t, "cache-group", items[0]["id"])
		require.Equal(t, "old", items[0]["verbose"])
		require.Equal(t, "cache-page", items[1]["id"])
	}

	older := `{"id":"cache-group","groupId":"0","verbose":"old"}`
	page := `{"id":"cache-page","groupId":"cache-group","verbose":"page"}`
	newer := `{"id":"cache-group","groupId":"0","verbose":"new"}`
	rawWithDuplicates := "[" + older + "," + page + "," + newer + "]"

	// Writes through the RPC boundary must be idempotent.
	_, err = client.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: cacheKey, Value: rawWithDuplicates})
	require.NoError(t, err)
	assertDeduped(yakit.GetProjectKey(server.GetProjectDatabase(), cacheKey))

	// Reads must return a normalized value for a legacy dirty cache written
	// directly to the DB, without racing a concurrent frontend write.
	require.NoError(t, yakit.SetProjectKey(server.GetProjectDatabase(), cacheKey, rawWithDuplicates))
	result, err := client.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: cacheKey})
	require.NoError(t, err)
	assertDeduped(result.GetValue())

	// Project-switch/startup repair persists the cleaned cache.
	require.NoError(t, yakit.RepairWebFuzzerLiveCache(server.GetProjectDatabase()))
	assertDeduped(yakit.GetProjectKey(server.GetProjectDatabase(), cacheKey))
}

func TestGRPCMUSTPASS_FuzzerWorkspaceConditionalCommit(t *testing.T) {
	client, _, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)
	ctx := context.Background()
	initial, err := client.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	require.NotEmpty(t, initial.ValueHash)
	config, err := yakit.BuildWebFuzzerConfig(&ypb.FuzzerRequest{Request: "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n"})
	require.NoError(t, err)
	_, err = client.SaveFuzzerConfig(ctx, &ypb.SaveFuzzerConfigRequest{
		Data: []*ypb.FuzzerConfig{config}, UpdateLiveCache: true,
		ExpectedCacheToken: initial.ValueHash, LiveCache: "[" + config.Config + "]",
	})
	require.NoError(t, err)
	_, err = client.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]", ExpectedValueHash: initial.ValueHash})
	require.ErrorContains(t, err, "WEB_FUZZER_WORKSPACE_CONFLICT")
	current, err := client.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	require.Contains(t, current.Value, config.PageId)
	require.NotEqual(t, initial.ValueHash, current.ValueHash)
	unchanged, err := client.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, IfValueHash: current.ValueHash})
	require.NoError(t, err)
	require.Empty(t, unchanged.Value)
	require.Equal(t, current.ValueHash, unchanged.ValueHash)
	_, err = client.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]", ExpectedValueHash: current.ValueHash})
	require.NoError(t, err)
	closed, err := client.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	_, err = client.SaveFuzzerConfig(ctx, &ypb.SaveFuzzerConfigRequest{
		Data: []*ypb.FuzzerConfig{config}, UpdateLiveCache: true,
		ExpectedCacheToken: closed.ValueHash, LiveCache: "[" + config.Config + "]",
	})
	require.ErrorContains(t, err, "already exists in saved configurations")
	current, err = client.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	require.Equal(t, "[]", current.Value)
}
