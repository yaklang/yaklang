package aireact

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/rag"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestRestoreInitializedSessionTitleIgnoresPlaceholder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var emittedTitles []string
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithEventHandler(func(event *schema.AiOutputEvent) {
			if event != nil && event.NodeId == "session_title" {
				emittedTitles = append(emittedTitles, string(event.Content))
			}
		}),
	)
	react := &ReAct{config: cfg, Emitter: cfg.Emitter}

	restored := react.restoreInitializedSessionTitle(&schema.AISession{
		Title:            "<未命名>",
		TitleInitialized: false,
	})

	require.False(t, restored)
	require.Empty(t, cfg.GetConfigString("session_title", ""))
	require.False(t, cfg.GetConfigBool(sessionTitleGeneratedKey))
	require.Empty(t, emittedTitles)
}

func TestRestoreInitializedSessionTitlePublishesDurableTitle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var emittedTitles []string
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithEventHandler(func(event *schema.AiOutputEvent) {
			if event != nil && event.NodeId == "session_title" {
				emittedTitles = append(emittedTitles, string(event.Content))
			}
		}),
	)
	react := &ReAct{config: cfg, Emitter: cfg.Emitter}

	restored := react.restoreInitializedSessionTitle(&schema.AISession{
		Title:            "  已生成的会话标题  ",
		TitleInitialized: true,
	})

	require.True(t, restored)
	require.Equal(t, "已生成的会话标题", cfg.GetConfigString("session_title", ""))
	require.Equal(t, "已生成的会话标题", cfg.GetSessionTitle())
	require.True(t, cfg.GetConfigBool(sessionTitleGeneratedKey))
	require.Len(t, emittedTitles, 1)
}

// This is the production combination that regressed when work-directory
// naming became opt-in: persistent sessions already have an uninitialized
// "<未命名>" row, while display-title naming runs asynchronously.
func TestPersistentSessionPlaceholderDoesNotBlockAsyncTitleGeneration(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}, &schema.AiCheckpoint{}).Error)

	const sessionID = "persistent-placeholder-title"
	meta, err := yakit.EnsureAISessionMeta(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "<未命名>", meta.Title)
	require.False(t, meta.TitleInitialized)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	titleEmitted := make(chan struct{}, 1)
	react, err := NewTestReAct(
		aicommon.WithContext(ctx),
		aicommon.WithDisableSessionTitleGeneration(false),
		aicommon.WithSpeedPriorityAICallback(rag.MockAIService(func(string) string {
			return `{"@action":"session-title-generator","session_title":"持久化会话标题"}`
		})),
	)
	require.NoError(t, err)
	defer func() {
		cancel()
		react.Wait()
	}()

	// NewTestReAct is deliberately created without a persistent ID so the test
	// can inject its isolated DB without rebinding process-global test state.
	react.config.PersistentSessionId = sessionID
	react.config.BaseCheckpointableStorage = aicommon.NewCheckpointableStorageWithDB(react.config.GetRuntimeId(), db)
	testEmitter := aicommon.NewEmitter("persistent-title-test", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		if event != nil && event.NodeId == "session_title" {
			select {
			case titleEmitted <- struct{}{}:
			default:
			}
		}
		return event, nil
	})
	react.Emitter = testEmitter
	react.config.Emitter = testEmitter

	require.False(t, react.restoreInitializedSessionTitle(meta))
	require.False(t, react.config.GetConfigBool(sessionTitleGeneratedKey))
	react.ensureSessionTitle("检查 Web 应用中的 SQL 注入")

	select {
	case <-titleEmitted:
	case <-ctx.Done():
		t.Fatal("asynchronous persistent-session title generation did not finish")
	}
	saved, err := yakit.GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "持久化会话标题", saved.Title)
	require.True(t, saved.TitleInitialized)
}

func decodeEmittedSessionTitle(t *testing.T, event *schema.AiOutputEvent) string {
	t.Helper()
	var payload struct {
		Title string `json:"title"`
	}
	require.NoError(t, json.Unmarshal(event.Content, &payload))
	return payload.Title
}

func TestSingleModelModeUsesFirstUserInputAndUpgradesWhenMultiModelEnabled(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}, &schema.AiCheckpoint{}).Error)

	const sessionID = "single-model-then-multi-model-title"
	meta, err := yakit.EnsureAISessionMeta(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "<未命名>", meta.Title)
	require.False(t, meta.TitleInitialized)

	// Phase 1: Single-model mode. AI title generation must not be called;
	// the first user input becomes the provisional title (TitleInitialized=false).
	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	var singleModelAICalls atomic.Int32
	singleReact, err := NewTestReAct(
		aicommon.WithContext(ctx1),
		aicommon.WithSingleAIModelMode(true),
		aicommon.WithSpeedPriorityAICallback(func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			singleModelAICalls.Add(1)
			return nil, errors.New("should not call AI in single-model mode")
		}),
	)
	require.NoError(t, err)
	singleReact.config.PersistentSessionId = sessionID
	singleReact.config.BaseCheckpointableStorage = aicommon.NewCheckpointableStorageWithDB(singleReact.config.GetRuntimeId(), db)
	var singleEmitted []string
	singleEmitter := aicommon.NewEmitter("single-model-title-test", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		if event != nil && event.NodeId == "session_title" {
			singleEmitted = append(singleEmitted, decodeEmittedSessionTitle(t, event))
		}
		return event, nil
	})
	singleReact.Emitter = singleEmitter
	singleReact.config.Emitter = singleEmitter

	singleReact.ensureSessionTitle("  帮我扫描 192.168.1.1 的开放端口\n并检查漏洞  ")
	singleReact.ensureSessionTitle("第二轮用户输入不应该覆盖第一轮标题")
	cancel1()
	singleReact.Wait()

	require.Zero(t, singleModelAICalls.Load())
	require.Equal(t, []string{"帮我扫描 192.168.1.1 的开放端口 并检查漏洞"}, singleEmitted)

	saved, err := yakit.GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "帮我扫描 192.168.1.1 的开放端口 并检查漏洞", saved.Title)
	require.False(t, saved.TitleInitialized)

	// Phase 2: User switches to multi-model mode and resumes the same session.
	// The provisional fallback title must NOT block AI summarization.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	aiTitleEmitted := make(chan string, 2)
	multiReact, err := NewTestReAct(
		aicommon.WithContext(ctx2),
		aicommon.WithSingleAIModelMode(false),
		aicommon.WithDisableSessionTitleGeneration(false),
		aicommon.WithSpeedPriorityAICallback(rag.MockAIService(func(string) string {
			return `{"@action":"session-title-generator","session_title":"192.168.1.1 端口与漏洞扫描"}`
		})),
	)
	require.NoError(t, err)
	defer func() {
		cancel2()
		multiReact.Wait()
	}()
	multiReact.config.PersistentSessionId = sessionID
	multiReact.config.BaseCheckpointableStorage = aicommon.NewCheckpointableStorageWithDB(multiReact.config.GetRuntimeId(), db)
	multiEmitter := aicommon.NewEmitter("multi-model-title-test", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		if event != nil && event.NodeId == "session_title" {
			aiTitleEmitted <- decodeEmittedSessionTitle(t, event)
		}
		return event, nil
	})
	multiReact.Emitter = multiEmitter
	multiReact.config.Emitter = multiEmitter

	require.False(t, multiReact.restoreInitializedSessionTitle(saved))
	require.Equal(t, "帮我扫描 192.168.1.1 的开放端口 并检查漏洞", multiReact.config.GetSessionTitle())
	require.False(t, multiReact.config.GetConfigBool(sessionTitleGeneratedKey))

	multiReact.ensureSessionTitle("总结一下刚才发现的高危端口")

	select {
	case title := <-aiTitleEmitted:
		require.Equal(t, "192.168.1.1 端口与漏洞扫描", title)
	case <-ctx2.Done():
		t.Fatal("multi-model AI title upgrade did not finish")
	}

	upgraded, err := yakit.GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "192.168.1.1 端口与漏洞扫描", upgraded.Title)
	require.True(t, upgraded.TitleInitialized)
}

func TestMultiModelAIFailureFallsBackToFirstInputAndRetriesNextTurn(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}, &schema.AiCheckpoint{}).Error)

	const sessionID = "multi-model-ai-failure-fallback"
	_, err = yakit.EnsureAISessionMeta(db, sessionID)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	var failAI atomic.Bool
	failAI.Store(true)
	emitted := make(chan string, 4)
	react, err := NewTestReAct(
		aicommon.WithContext(ctx),
		aicommon.WithDisableSessionTitleGeneration(false),
		aicommon.WithAIAutoRetry(0),
		aicommon.WithAITransactionAutoRetry(0),
		aicommon.WithSpeedPriorityAICallback(func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			if failAI.Load() {
				return nil, errors.New("temporary provider error")
			}
			return rag.MockAIService(func(string) string {
				return `{"@action":"session-title-generator","session_title":"认证逻辑越权审计"}`
			})(c, req)
		}),
	)
	require.NoError(t, err)
	defer func() {
		cancel()
		react.Wait()
	}()
	react.config.PersistentSessionId = sessionID
	react.config.BaseCheckpointableStorage = aicommon.NewCheckpointableStorageWithDB(react.config.GetRuntimeId(), db)
	testEmitter := aicommon.NewEmitter("fallback-retry-test", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		if event != nil && event.NodeId == "session_title" {
			emitted <- decodeEmittedSessionTitle(t, event)
		}
		return event, nil
	})
	react.Emitter = testEmitter
	react.config.Emitter = testEmitter

	// Turn 1: AI fails -> falls back to first user input, TitleInitialized remains false.
	react.ensureSessionTitle("检查这个项目的认证逻辑有没有越权漏洞")
	select {
	case title := <-emitted:
		require.Equal(t, "检查这个项目的认证逻辑有没有越权漏洞", title)
	case <-ctx.Done():
		t.Fatal("fallback title was not emitted after AI failure")
	}

	afterFail, err := yakit.GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "检查这个项目的认证逻辑有没有越权漏洞", afterFail.Title)
	require.False(t, afterFail.TitleInitialized)

	// Wait briefly for in-flight flag to clear before turn 2.
	require.Eventually(t, func() bool {
		return !react.sessionTitleGenerating.Load()
	}, 2*time.Second, 10*time.Millisecond)

	// Turn 2: AI succeeds -> upgrades the fallback title and marks TitleInitialized=true.
	failAI.Store(false)
	react.ensureSessionTitle("再帮我看看登录接口的 JWT 校验")
	select {
	case title := <-emitted:
		require.Equal(t, "认证逻辑越权审计", title)
	case <-ctx.Done():
		t.Fatal("AI title retry did not succeed on turn 2")
	}

	afterRetry, err := yakit.GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "认证逻辑越权审计", afterRetry.Title)
	require.True(t, afterRetry.TitleInitialized)
}
