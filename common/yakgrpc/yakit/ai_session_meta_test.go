package yakit

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestAISessionMetaCRUD(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	created, err := CreateOrUpdateAISessionMeta(db, "sess-1", "first title")
	require.NoError(t, err)
	require.Equal(t, "sess-1", created.SessionID)
	require.Equal(t, "first title", created.Title)

	updated, err := CreateOrUpdateAISessionMeta(db, "sess-1", "updated title")
	require.NoError(t, err)
	require.Equal(t, created.ID, updated.ID)
	require.Equal(t, "updated title", updated.Title)

	got, err := GetAISessionMetaBySessionID(db, "sess-1")
	require.NoError(t, err)
	require.Equal(t, "updated title", got.Title)
	require.Equal(t, emptyRelatedRuntimeIDsJSON, got.RelatedRuntimeIDS)

	list, err := QueryAISessionMeta(db, "updated", 10, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)

	affected, err := UpdateAISessionMetaTitle(db, "sess-1", "final title")
	require.NoError(t, err)
	require.Equal(t, int64(1), affected)

	got, err = GetAISessionMetaBySessionID(db, "sess-1")
	require.NoError(t, err)
	require.Equal(t, "final title", got.Title)

	affected, err = DeleteAISessionMetaBySessionID(db, "sess-1")
	require.NoError(t, err)
	require.Equal(t, int64(1), affected)
}

func TestEnsureAISessionMetaDefaultTitle(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	created, err := EnsureAISessionMeta(db, "sess-default-title")
	require.NoError(t, err)
	require.Equal(t, "sess-default-title", created.SessionID)

	got, err := GetAISessionMetaBySessionID(db, "sess-default-title")
	require.NoError(t, err)
	require.Empty(t, got.Title)
	require.False(t, got.TitleInitialized)
	require.Equal(t, emptyRelatedRuntimeIDsJSON, got.RelatedRuntimeIDS)
}

func TestEnsureAISessionMetaNotOverrideExistingTitle(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	_, err = CreateOrUpdateAISessionMeta(db, "sess-keep-title", "自定义标题")
	require.NoError(t, err)

	_, err = EnsureAISessionMeta(db, "sess-keep-title")
	require.NoError(t, err)

	got, err := GetAISessionMetaBySessionID(db, "sess-keep-title")
	require.NoError(t, err)
	require.Equal(t, "自定义标题", got.Title)
	require.True(t, got.TitleInitialized)
	require.Equal(t, emptyRelatedRuntimeIDsJSON, got.RelatedRuntimeIDS)
}

func TestAppendAISessionMetaRelatedRuntimeID(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "sess-runtime-ids"
	runtimeID1 := "runtime-a"
	runtimeID2 := "runtime-b"
	_, err = CreateOrUpdateAISessionMeta(db, sessionID, "title")
	require.NoError(t, err)

	err = AppendAISessionMetaRelatedRuntimeID(db, sessionID, runtimeID1)
	require.NoError(t, err)
	err = AppendAISessionMetaRelatedRuntimeID(db, sessionID, " "+runtimeID1+" ")
	require.NoError(t, err)
	err = AppendAISessionMetaRelatedRuntimeID(db, sessionID, runtimeID2)
	require.NoError(t, err)

	got, err := GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, `["`+runtimeID1+`","`+runtimeID2+`"]`, got.RelatedRuntimeIDS)
}

func TestAppendAISessionMetaRelatedRuntimeID_NotFoundIgnored(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	err = AppendAISessionMetaRelatedRuntimeID(db, "missing-session", uuid.NewString())
	require.NoError(t, err)
}

func TestAppendAISessionMetaRelatedRuntimeID_InvalidStoredJSON(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "sess-invalid-runtime-json"
	_, err = CreateOrUpdateAISessionMeta(db, sessionID, "title")
	require.NoError(t, err)
	require.NoError(t, db.Model(&schema.AISession{}).
		Where("session_id = ?", sessionID).
		UpdateColumn("related_runtime_ids", `{invalid-json}`).Error)

	err = AppendAISessionMetaRelatedRuntimeID(db, sessionID, uuid.NewString())
	require.Error(t, err)
}

func TestAppendAISessionMetaRelatedRuntimeID_PlainString(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "sess-plain-runtime-id"
	_, err = CreateOrUpdateAISessionMeta(db, sessionID, "title")
	require.NoError(t, err)

	err = AppendAISessionMetaRelatedRuntimeID(db, sessionID, "not-a-uuid")
	require.NoError(t, err)

	got, err := GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, `["not-a-uuid"]`, got.RelatedRuntimeIDS)
}

func TestEnsureAISessionMetaSetsSource(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	meta, err := EnsureAISessionMeta(db, "sess-src-new", "ide")
	require.NoError(t, err)
	require.Equal(t, "ide", meta.Source)

	got, err := GetAISessionMetaBySessionID(db, "sess-src-new")
	require.NoError(t, err)
	require.Equal(t, "ide", got.Source)

	// Second start with a different source must not overwrite an existing value.
	_, err = EnsureAISessionMeta(db, "sess-src-new", "cli")
	require.NoError(t, err)
	got, err = GetAISessionMetaBySessionID(db, "sess-src-new")
	require.NoError(t, err)
	require.Equal(t, "ide", got.Source)
}

func TestEnsureAISessionMetaBackfillSource(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	_, err = CreateOrUpdateAISessionMeta(db, "sess-backfill", "t")
	require.NoError(t, err)
	got, err := GetAISessionMetaBySessionID(db, "sess-backfill")
	require.NoError(t, err)
	require.Equal(t, "", got.Source)

	_, err = EnsureAISessionMeta(db, "sess-backfill", "yak")
	require.NoError(t, err)
	got, err = GetAISessionMetaBySessionID(db, "sess-backfill")
	require.NoError(t, err)
	require.Equal(t, "yak", got.Source)
}

func TestAISessionMetaStartParamsCRUD(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	params := &ypb.AIStartParams{
		ReviewPolicy:              "ai",
		AIService:                 "openai",
		AIModelName:               "gpt-test",
		EnablePlan:                true,
		TimelineSessionID:         "sess-start-params",
		PreferSessionCachedConfig: true,
	}

	gotMeta, err := CreateOrUpdateAISessionMetaStartParams(db, "sess-start-params", params)
	require.NoError(t, err)
	require.NotEmpty(t, gotMeta.StartParams)

	got, err := GetAISessionMetaStartParamsBySessionID(db, "sess-start-params")
	require.NoError(t, err)
	require.Equal(t, "ai", got.GetReviewPolicy())
	require.Equal(t, "openai", got.GetAIService())
	require.Equal(t, "gpt-test", got.GetAIModelName())
	require.True(t, got.GetEnablePlan())
	require.True(t, got.GetPreferSessionCachedConfig())
}

func TestAISessionMetaContextLimitDoesNotMigrateLegacyValues(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	const sessionID = "legacy-context-limit"
	stored, err := CreateOrUpdateAISessionMetaStartParams(db, sessionID, &ypb.AIStartParams{
		TimelineContentSizeLimit: 20 * 1024,
	})
	require.NoError(t, err)
	params, err := GetAISessionMetaStartParamsBySessionID(db, sessionID)
	require.NoError(t, err)
	require.EqualValues(t, 20*1024, params.GetTimelineContentSizeLimit())
	require.Zero(t, params.GetRuntimeContextSizeLimit(), "reading legacy DB parameters must not populate the new field")

	cached := MergeCachedAISessionStartParams(params, &ypb.AIStartParams{UserQuery: "continue"})
	require.Zero(t, cached.GetRuntimeContextSizeLimit(), "session restoration must not migrate the legacy limit")
	overlay := OverlayAISessionStartParams(params, &ypb.AIStartParams{TimelineContentSizeLimit: 64 * 1024})
	require.Zero(t, overlay.GetRuntimeContextSizeLimit(), "overlaying a legacy field must not populate the new field")
	explicit := OverlayAISessionStartParams(params, &ypb.AIStartParams{RuntimeContextSizeLimit: 128 * 1024})
	require.EqualValues(t, 128*1024, explicit.GetRuntimeContextSizeLimit(), "an explicitly supplied new value remains supported")

	after, err := GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, stored.StartParams, after.StartParams, "reads and in-memory overlays must not rewrite old DB parameters")
}

func TestGetAISessionMetaStartParams_DiscardUnknownFields(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "sess-unknown-start-field"
	_, err = CreateOrUpdateAISessionMeta(db, sessionID, "test")
	require.NoError(t, err)

	// Simulates start_params written by an older build that had UserPlanPrompt in AIStartParams.
	legacyJSON := `{"ReviewPolicy":"ai","AIService":"openai","UserPlanPrompt":"legacy plan hint"}`
	result := db.Model(&schema.AISession{}).
		Where("session_id = ?", sessionID).
		UpdateColumn("start_params", legacyJSON)
	require.NoError(t, result.Error)

	got, err := GetAISessionMetaStartParamsBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "ai", got.GetReviewPolicy())
	require.Equal(t, "openai", got.GetAIService())
}

func TestTouchAISessionMetaLastUsedAt(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	lastUsedAt := time.Unix(1716200000, 0)
	got, err := TouchAISessionMetaLastUsedAt(db, "sess-last-used", lastUsedAt)
	require.NoError(t, err)
	require.Equal(t, "sess-last-used", got.SessionID)
	require.Equal(t, lastUsedAt.Unix(), got.LastUsedAt.Unix())
	require.Equal(t, lastUsedAt.Unix(), got.UpdatedAt.Unix())

	got, err = GetAISessionMetaBySessionID(db, "sess-last-used")
	require.NoError(t, err)
	require.Equal(t, lastUsedAt.Unix(), got.LastUsedAt.Unix())
	require.Equal(t, lastUsedAt.Unix(), got.UpdatedAt.Unix())
}

func TestUpdateAISessionIMMetaTouchesLastUsedAt(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "sess-im-touch"
	_, err = CreateOrUpdateAISessionMeta(db, sessionID, "old")
	require.NoError(t, err)

	oldTime := time.Unix(1716200000, 0)
	require.NoError(t, db.Model(&schema.AISession{}).
		Where("session_id = ?", sessionID).
		UpdateColumns(map[string]any{
			"last_used_at": oldTime,
			"updated_at":   oldTime,
		}).Error)

	_, err = UpdateAISessionIMMeta(db, sessionID, &ypb.IMSourceMeta{
		Platform: "feishu",
		ChatType: "private",
	})
	require.NoError(t, err)

	got, err := GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Greater(t, got.LastUsedAt.Unix(), oldTime.Unix())
	require.Greater(t, got.UpdatedAt.Unix(), oldTime.Unix())
}

func TestCreateOrUpdateAISessionMetaOnStart(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	lastUsedAt := time.Unix(1716201234, 0)
	params := &ypb.AIStartParams{
		AIService:         "openai",
		AIModelName:       "gpt-test",
		TimelineSessionID: "sess-on-start",
	}

	got, err := CreateOrUpdateAISessionMetaOnStart(db, "sess-on-start", params, lastUsedAt)
	require.NoError(t, err)
	require.Equal(t, "sess-on-start", got.SessionID)
	require.Equal(t, lastUsedAt.Unix(), got.LastUsedAt.Unix())
	require.Equal(t, lastUsedAt.Unix(), got.UpdatedAt.Unix())
	require.NotEmpty(t, got.StartParams)

	savedParams, err := GetAISessionMetaStartParamsBySessionID(db, "sess-on-start")
	require.NoError(t, err)
	require.Equal(t, "openai", savedParams.GetAIService())
	require.Equal(t, "gpt-test", savedParams.GetAIModelName())
	require.Equal(t, "sess-on-start", savedParams.GetTimelineSessionID())
}

func TestAISessionMetaBindsWorkSpaceOnStart(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "ws-bind-" + uuid.NewString()
	started, err := CreateOrUpdateAISessionMetaOnStart(db, sessionID, &ypb.AIStartParams{WorkSpaceId: 7}, time.Now())
	require.NoError(t, err)
	require.EqualValues(t, 7, started.WorkSpaceID)

	// start_params is not a second source of truth for the binding.
	stored, err := GetAISessionMetaStartParamsBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Zero(t, stored.GetWorkSpaceId(), "workspace must live in its own column, not in start_params")

	// Reconnects and attach requests can never switch an existing binding.
	started, err = CreateOrUpdateAISessionMetaOnStart(db, sessionID, &ypb.AIStartParams{WorkSpaceId: 9}, time.Now())
	require.NoError(t, err)
	require.EqualValues(t, 7, started.WorkSpaceID)

	// A start request without a workspace leaves the resolution to the caller
	// (the runtime resolves the default before persisting the start).
	notBound := "ws-bind-not-bound-" + uuid.NewString()
	started, err = CreateOrUpdateAISessionMetaOnStart(db, notBound, &ypb.AIStartParams{AIModelName: "no-workspace"}, time.Now())
	require.NoError(t, err)
	require.Zero(t, started.WorkSpaceID)
}

func TestResolveAISessionWorkSpaceID(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "ws-resolve-" + uuid.NewString()
	_, err = CreateOrUpdateAISessionMetaOnStart(db, sessionID, &ypb.AIStartParams{WorkSpaceId: 11}, time.Now())
	require.NoError(t, err)

	// The durable binding always wins over a requested id.
	require.EqualValues(t, 11, ResolveAISessionWorkSpaceID(db, sessionID, 22))

	// A brand-new session (no row yet) may use the requested id.
	fresh := "ws-resolve-fresh-" + uuid.NewString()
	require.EqualValues(t, 22, ResolveAISessionWorkSpaceID(db, fresh, 22))
}

func TestResolveAISessionWorkSpaceIDKeepsExistingSessionsUnbound(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	// Start params cannot promote an existing session; explicit management must.
	existing := "ws-resolve-existing-" + uuid.NewString()
	_, err = CreateOrUpdateAISessionMetaOnStart(db, existing, &ypb.AIStartParams{}, time.Now())
	require.NoError(t, err)
	require.Zero(t, ResolveAISessionWorkSpaceID(db, existing, 22))
	require.Zero(t, ResolveAISessionWorkSpaceID(db, "new-unbound", 0))

	// A requested id still wins for a session that does not exist yet.
	fresh := "ws-resolve-existing-fresh-" + uuid.NewString()
	require.EqualValues(t, 22, ResolveAISessionWorkSpaceID(db, fresh, 22))
}

func TestOverlayAISessionStartParams(t *testing.T) {
	base := &ypb.AIStartParams{
		ReviewPolicy:         "manual",
		AIService:            "deepseek",
		AIModelName:          "model-a",
		EnablePlan:           true,
		Strategy:             &ypb.AIExecutionStrategy{EnableMultiAgent: true},
		UserInteractLimit:    9,
		TimelineSessionID:    "sess-1",
		DisableToolUse:       true,
		DisableAISearchForge: true,
		UserPresetPrompt:     "cached",
	}
	patch := &ypb.AIStartParams{
		AIService:         "openai",
		AIModelName:       "model-b",
		ReviewPolicy:      "ai",
		UserInteractLimit: 3,
		Strategy: &ypb.AIExecutionStrategy{
			EnableGoalMode:         true,
			GoalMinIterations:      8,
			MaxSubAgents:           4,
			GoalDurationSeconds:    1800,
			GoalAcceptanceCriteria: "must include evidence",
		},
	}

	next := OverlayAISessionStartParams(base, patch)
	require.Equal(t, "openai", next.GetAIService())
	require.Equal(t, "model-b", next.GetAIModelName())
	require.Equal(t, "ai", next.GetReviewPolicy())
	require.Equal(t, int64(3), next.GetUserInteractLimit())
	require.True(t, next.GetEnablePlan())
	strategy := next.GetStrategy()
	require.False(t, strategy.GetEnableMultiAgent(), "explicit Strategy replaces cached false/zero fields too")
	require.True(t, strategy.GetEnableGoalMode())
	require.Equal(t, int64(8), strategy.GetGoalMinIterations())
	require.Equal(t, int64(4), strategy.GetMaxSubAgents())
	require.Equal(t, int64(1800), strategy.GetGoalDurationSeconds())
	require.Equal(t, "must include evidence", strategy.GetGoalAcceptanceCriteria())
	require.True(t, next.GetDisableToolUse())
	require.True(t, next.GetDisableAISearchForge())
	require.Equal(t, "cached", next.GetUserPresetPrompt())
	require.Equal(t, "sess-1", next.GetTimelineSessionID())
}

func TestOverlayAISessionStartParamsStrategyClearsInactiveGoalModes(t *testing.T) {
	base := &ypb.AIStartParams{Strategy: &ypb.AIExecutionStrategy{
		EnableGoalMode: true, EnableMultiAgent: true, GoalMinIterations: 12,
		GoalDurationSeconds: 10800, GoalAcceptanceCriteria: "old criteria",
	}}
	for _, strategy := range []*ypb.AIExecutionStrategy{
		nil,
		{},
		{EnableGoalMode: true, GoalDurationSeconds: 60},
		{EnableGoalMode: true, GoalAcceptanceCriteria: "new criteria"},
		{EnableGoalMode: true, GoalMinIterations: 5},
	} {
		next := OverlayAISessionStartParams(base, &ypb.AIStartParams{Strategy: strategy})
		want := strategy
		if want == nil {
			want = base.Strategy
		}
		require.Equal(t, want, next.Strategy)
		require.NotSame(t, want, next.Strategy)
	}
	require.EqualValues(t, 10800, base.Strategy.GoalDurationSeconds, "overlay must not mutate saved input")
}

func TestMigrateAISessionMetaFromEvents(t *testing.T) {
	profileDB, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	projectDB, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)

	require.NoError(t, profileDB.AutoMigrate(&schema.GeneralStorage{}).Error)
	require.NoError(t, projectDB.AutoMigrate(&schema.AISession{}, &schema.AiOutputEvent{}).Error)

	// sess-1: should prefer first input event title over other event content.
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{
		SessionId: "sess-1",
		Type:      schema.EVENT_TYPE_STRUCTURED,
		Content:   []byte(`{"prompt":"this should NOT be selected for sess-1"}`),
	}).Error)
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{
		SessionId: "sess-1",
		Type:      schema.EVENT_TYPE_INPUT,
		Content:   []byte(`{"free_input":"   first input title should be truncated at twenty chars   "}`),
	}).Error)

	// sess-2: no input event, fallback to parse prompt/content in first 100 events.
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{
		SessionId: "sess-2",
		Type:      schema.EVENT_TYPE_STRUCTURED,
		Content:   []byte(`{"prompt":"second session prompt title with extra spaces   "}`),
	}).Error)

	err = MigrateAISessionMetaFromEvents(profileDB, projectDB)
	require.NoError(t, err)
	require.Equal(t, "done", GetKey(profileDB, aiSessionMetaMigrationKey))

	s1, err := GetAISessionMetaBySessionID(projectDB, "sess-1")
	require.NoError(t, err)
	require.Equal(t, truncateTitle("first input title should be truncated at twenty chars", 20), s1.Title)

	s2, err := GetAISessionMetaBySessionID(projectDB, "sess-2")
	require.NoError(t, err)
	require.Equal(t, truncateTitle("second session prompt title with extra spaces", 20), s2.Title)

	// idempotent check: migration key already set, new session from events should not be migrated.
	require.NoError(t, projectDB.Create(&schema.AiOutputEvent{
		SessionId: "sess-3",
		Type:      schema.EVENT_TYPE_INPUT,
		Content:   []byte(`{"free_input":"third session should be skipped because migration already done"}`),
	}).Error)

	err = MigrateAISessionMetaFromEvents(profileDB, projectDB)
	require.NoError(t, err)

	var s3 schema.AISession
	err = projectDB.Where("session_id = ?", "sess-3").First(&s3).Error
	require.True(t, gorm.IsRecordNotFoundError(err))
}

func TestExtractTitleFromEventContent_PrefersQuestionField(t *testing.T) {
	title := extractTitleFromEventContent([]byte(`{"focus_mode":"","question":"  你好，你是什么模型  "}`))
	require.Equal(t, "你好，你是什么模型", title)
}

func TestExtractTitleFromEventContent_DoesNotUseRawStructuredJSON(t *testing.T) {
	title := extractTitleFromEventContent([]byte(`{"focus_mode":"","unknown":"not a display title"}`))
	require.Empty(t, title)
}

func TestAISessionStartParamsDoNotOwnWorkSpaceBinding(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	sessionID := "workspace-session-" + uuid.NewString()
	_, err = CreateOrUpdateAISessionMetaOnStart(db, sessionID, &ypb.AIStartParams{
		TimelineSessionID: sessionID,
		WorkSpaceId:       11,
	}, time.Now())
	require.NoError(t, err)

	stored, err := GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.EqualValues(t, 11, stored.WorkSpaceID)

	require.NotContains(t, stored.StartParams, "WorkSpaceId", "the serialized start params must not duplicate the binding")
	params, err := UnmarshalAISessionStartParams(stored.StartParams)
	require.NoError(t, err)
	require.Zero(t, params.GetWorkSpaceId())

	// Config overlays and cached-config merges leave the workspace alone; the
	// column is authoritative for query/delete/runtime.
	merged := MergeCachedAISessionStartParams(params, &ypb.AIStartParams{WorkSpaceId: 22})
	require.EqualValues(t, 22, merged.GetWorkSpaceId(), "merge must not resurrect a stale cached binding")
	overlaid := OverlayAISessionStartParams(params, &ypb.AIStartParams{WorkSpaceId: 22})
	require.Zero(t, overlaid.GetWorkSpaceId())

	stored, err = CreateOrUpdateAISessionMetaOnStart(db, sessionID, &ypb.AIStartParams{WorkSpaceId: 22}, time.Now())
	require.NoError(t, err)
	require.EqualValues(t, 11, stored.WorkSpaceID, "attach/start persistence must preserve the existing binding")
}

func TestInitAISessionFallbackTitleLifecycle(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	const sessionID = "sess-fallback-lifecycle"
	meta, err := EnsureAISessionMeta(db, sessionID)
	require.NoError(t, err)
	require.Empty(t, meta.Title)
	require.False(t, meta.TitleInitialized)

	// 1. First user input sets provisional fallback title while keeping title_initialized=false.
	title, updated, err := InitAISessionFallbackTitleIfNeeded(db, sessionID, "  帮我检查一下\n  SQL 注入漏洞  ")
	require.NoError(t, err)
	require.True(t, updated)
	require.Equal(t, "帮我检查一下 SQL 注入漏洞", title)

	got, err := GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "帮我检查一下 SQL 注入漏洞", got.Title)
	require.False(t, got.TitleInitialized)

	// 2. Second user input must NOT overwrite the first user input fallback.
	_, updated, err = InitAISessionFallbackTitleIfNeeded(db, sessionID, "再顺便看看 XSS 漏洞")
	require.NoError(t, err)
	require.False(t, updated)

	got, err = GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "帮我检查一下 SQL 注入漏洞", got.Title)
	require.False(t, got.TitleInitialized)

	// 3. Later AI title summarization upgrades the provisional fallback and marks initialized=true.
	aiUpdated, err := InitAISessionTitleIfNeeded(db, sessionID, "SQL 注入漏洞排查")
	require.NoError(t, err)
	require.True(t, aiUpdated)

	got, err = GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "SQL 注入漏洞排查", got.Title)
	require.True(t, got.TitleInitialized)

	// 4. Once initialized, neither fallback nor another AI init can overwrite it.
	_, updated, err = InitAISessionFallbackTitleIfNeeded(db, sessionID, "新的输入")
	require.NoError(t, err)
	require.False(t, updated)
	aiUpdated, err = InitAISessionTitleIfNeeded(db, sessionID, "另一个标题")
	require.NoError(t, err)
	require.False(t, aiUpdated)

	got, err = GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "SQL 注入漏洞排查", got.Title)

	// 5. Legacy rows that still store "<未命名>" (title_initialized=false) also upgrade cleanly.
	const legacySessionID = "sess-legacy-placeholder"
	require.NoError(t, db.Create(&schema.AISession{
		SessionID:         legacySessionID,
		Title:             legacyPlaceholderAISessionTitle,
		TitleInitialized:  false,
		RelatedRuntimeIDS: emptyRelatedRuntimeIDsJSON,
	}).Error)
	legacyTitle, updated, err := InitAISessionFallbackTitleIfNeeded(db, legacySessionID, "兼容历史未命名会话")
	require.NoError(t, err)
	require.True(t, updated)
	require.Equal(t, "兼容历史未命名会话", legacyTitle)
	legacyGot, err := GetAISessionMetaBySessionID(db, legacySessionID)
	require.NoError(t, err)
	require.Equal(t, "兼容历史未命名会话", legacyGot.Title)
	require.False(t, legacyGot.TitleInitialized)
}

func TestRegisterAIAgentSessionLeavesTitleUninitialized(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)

	const sessionID = "sess-register-uninit"
	require.NoError(t, RegisterAIAgentSession(db, sessionID, "yak"))

	got, err := GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Empty(t, got.Title)
	require.False(t, got.TitleInitialized)
	require.Equal(t, "yak", got.Source)

	_, updated, err := InitAISessionFallbackTitleIfNeeded(db, sessionID, "第一个用户输入")
	require.NoError(t, err)
	require.True(t, updated)

	// Re-registering must not overwrite an existing title.
	require.NoError(t, RegisterAIAgentSession(db, sessionID, "yak"))
	got, err = GetAISessionMetaBySessionID(db, sessionID)
	require.NoError(t, err)
	require.Equal(t, "第一个用户输入", got.Title)
	require.False(t, got.TitleInitialized)
}
