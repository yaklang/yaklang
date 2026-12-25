package schema

import (
	"errors"
	"fmt"

	"github.com/samber/lo"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
)

var (
	projectDataBase    *gorm.DB
	profileDatabase    *gorm.DB
	defaultSSADataBase *gorm.DB
)

func init() {
	RegisterDatabaseSchema(KEY_SCHEMA_YAKIT_DATABASE, ProjectTables...)
	RegisterDatabaseSchema(KEY_SCHEMA_PROFILE_DATABASE, ProfileTables...)
}

const (
	KEY_SCHEMA_YAKIT_DATABASE uint8 = iota
	KEY_SCHEMA_PROFILE_DATABASE
	KEY_SCHEMA_CVE_DATABASE
	KEY_SCHEMA_CVE_DESCRIPTION_DATABASE
	KEY_SCHEMA_VULINBOX_DATABASE
	KEY_SCHEMA_SSA_DATABASE
)

func KeySchemaToName(i uint8) string {
	switch i {
	case KEY_SCHEMA_YAKIT_DATABASE:
		return "KEY_SCHEMA_YAKIT_DATABASE"
	case KEY_SCHEMA_PROFILE_DATABASE:
		return "KEY_SCHEMA_PROFILE_DATABASE"
	case KEY_SCHEMA_CVE_DATABASE:
		return "KEY_SCHEMA_CVE_DATABASE"
	case KEY_SCHEMA_CVE_DESCRIPTION_DATABASE:
		return "KEY_SCHEMA_CVE_DESCRIPTION_DATABASE"
	case KEY_SCHEMA_VULINBOX_DATABASE:
		return "KEY_SCHEMA_VULINBOX_DATABASE"
	case KEY_SCHEMA_SSA_DATABASE:
		return "KEY_SCHEMA_SSA_DATABASE"
	default:
		return "KEY_SCHEMA_Unknown"
	}
}

// ProfileTables 这些表是独立与项目之外的，每一个用户的数据都不一样
var ProfileTables = []interface{}{
	&AICodingSession{}, &AICodingWorktree{}, &AICodingReviewState{}, &AICodingReviewSubmission{},
	&YakScript{}, &Payload{}, &MenuItem{}, &ContextMenuBinding{},
	&GeneralStorage{}, &MarkdownDoc{},
	&Project{},
	&NavigationBar{}, &NaslScript{},
	&WebFuzzerLabel{},
	&PluginGroup{},
	&CodecFlow{},
	//general rule
	&GeneralRule{},
	&GeneralRuleGroup{},
	//syntaxFlow rule
	&SyntaxFlowRule{},
	&SyntaxFlowGroup{},
	&PluginEnv{},
	&HotPatchTemplate{},
	&AIForge{},
	// AI workspaces reference host directories; keep them profile-scoped so a
	// workspace remains available after switching projects.
	&AIWorkSpace{},

	// aibalance 服务端已迁移到独立仓库，不再登记到全局 ProfileTables，
	// 避免污染普通 yak 用户的 profile 数据库。
	// 关键词: aibalance server externalized, 不进 ProfileTables
	&AIThirdPartyConfig{},
	&AIYakTool{},
	&AISkill{}, // AI Skills for aiskillloader BM25 search

	// UserAIStats: per-entity 命中计数 + per-user/day 汇总, 用户级反馈统计.
	// 关键词: UserAIStats, ProfileTables 注册, 命中反馈
	&AIStatsEntityHit{},
	&AIUserDailyStats{},

	&Snippets{}, // Snippets
	// SSA Projects Config Info
	&SSAProject{},
	&ProxyEndpoint{},
	&ProxyRoute{},
	// 插件使用次数全局计数（与 yak_scripts 同库，供 QueryYakScript 按使用次数排序）
	&PluginUsageCount{},
}

var databaseSchemas = map[uint8][]any{
	KEY_SCHEMA_YAKIT_DATABASE:           nil,
	KEY_SCHEMA_PROFILE_DATABASE:         nil,
	KEY_SCHEMA_CVE_DATABASE:             nil,
	KEY_SCHEMA_CVE_DESCRIPTION_DATABASE: nil,
	KEY_SCHEMA_VULINBOX_DATABASE:        nil,
	KEY_SCHEMA_SSA_DATABASE:             nil,
}

var databasePatches = map[uint8][]func(db *gorm.DB) error{
	KEY_SCHEMA_YAKIT_DATABASE:           nil,
	KEY_SCHEMA_PROFILE_DATABASE:         nil,
	KEY_SCHEMA_CVE_DATABASE:             nil,
	KEY_SCHEMA_CVE_DESCRIPTION_DATABASE: nil,
	KEY_SCHEMA_VULINBOX_DATABASE:        nil,
	KEY_SCHEMA_SSA_DATABASE:             nil,
}

// ProjectTables 这些表是和项目关联的，导出项目可以直接复制给用户
var ProjectTables = []interface{}{
	&WebsocketFlow{},
	&HTTPFlow{}, &ExecHistory{}, &AnalyzedHTTPFlow{},
	&ExtractedData{},
	&Port{},
	&Domain{}, &Host{},
	&MarkdownDoc{}, &ExecResult{},
	&Risk{}, &WebFuzzerTask{}, &WebFuzzerResponse{},
	&ReportRecord{}, &ScreenRecorder{},
	&ProjectGeneralStorage{},
	// rss
	&Briefing{}, &RssFeed{}, &WebShell{},
	// &assets.SubscriptionSource{},
	&AliveHost{},

	// traffic
	&TrafficSession{}, &TrafficPacket{}, &TrafficTCPReassembledFrame{},

	// HybridScan
	&HybridScanTask{},

	// Progress
	&Progress{},
	// WebFuzzer Config
	&WebFuzzerConfig{},

	// Note
	&Note{},

	// AI
	&AISession{},
	&AICommandRuleHit{},
	&AISessionTaskInput{},
	&AIReActSchedule{},
	&AISessionPlanAndExec{},
	&AIAgentRuntime{},
	&AITimelineHistory{},
	&AITrajectory{},
	&AiCheckpoint{},
	&AiOutputEvent{},
	&AiProcess{},
	&AiProcessAndAiEvent{},
	&AIMemoryEntity{},
	&AIMemoryCollection{},

	// project level vector collection
	&VectorStoreCollection{},
	&VectorStoreDocument{},
	&VectorStoreGraphDelta{},
}

func RegisterDatabaseSchema(key uint8, schema ...any) {
	if _, ok := databaseSchemas[key]; !ok {
		panic("Database schema key invalid")
	}

	databaseSchemas[key] = lo.Uniq(append(databaseSchemas[key], schema...))
}

func AutoMigrate(db *gorm.DB, key uint8) {
	if schemas, ok := databaseSchemas[key]; ok {
		if len(schemas) == 0 {
			log.Errorf("Database schema [%v] is empty", KeySchemaToName(key))
			return
		}
		db.AutoMigrate(schemas...)
	} else {
		log.Errorf("Database schema key: %v is %v", key, KeySchemaToName(key))
	}
}

// AutoMigrateChecked is used by stores whose initialization must reject partial
// schema creation. Existing callers retain their historical migration behavior.
func AutoMigrateChecked(db *gorm.DB, key uint8) error {
	models, ok := databaseSchemas[key]
	if !ok || len(models) == 0 {
		return fmt.Errorf("database schema %d is unavailable", key)
	}
	return db.AutoMigrate(models...).Error
}

// ErrRequiredSchemaPatch marks a patch failure that leaves a store unable to
// serve writes. CreateSSAProjectDatabase refuses to hand out such a store
// instead of reporting success and failing later inside an unrelated write.
var ErrRequiredSchemaPatch = errors.New("required schema patch failed")

// ErrSchemaVersionTooNew marks a store written by a newer build. Opening it
// with an older build would either downgrade its recorded version or replay
// old migrations against a schema this build does not know, so the version
// gate refuses it before any AutoMigrate or patch runs.
var ErrSchemaVersionTooNew = errors.New("database schema version is newer than this build supports")

// RegisterDatabasePatch registers a patch that cannot fail. Failures are
// reported with RegisterDatabasePatchChecked instead.
func RegisterDatabasePatch(key uint8, patch func(db *gorm.DB)) {
	if patch == nil {
		return
	}
	RegisterDatabasePatchChecked(key, func(db *gorm.DB) error {
		patch(db)
		return nil
	})
}

// RegisterDatabasePatchChecked registers a patch whose failure can be reported
// instead of only logged. ApplyPatchesChecked returns the joined errors.
func RegisterDatabasePatchChecked(key uint8, patch func(db *gorm.DB) error) {
	if _, ok := databasePatches[key]; !ok {
		panic("Database schema key invalid")
	}

	databasePatches[key] = append(databasePatches[key], patch)
}

// ApplyPatches runs every registered patch and ignores errors, preserving the
// historical behavior for callers that cannot act on a migration failure.
// New callers that must distinguish a completed migration use
// ApplyPatchesChecked.
func ApplyPatches(db *gorm.DB, key uint8) {
	_ = ApplyPatchesChecked(db, key)
}

// ApplyPatchesChecked runs every registered patch in registration order and
// returns all failures. Lagging patches still run, because each one maintains a
// different index or column.
func ApplyPatchesChecked(db *gorm.DB, key uint8) error {
	patches, ok := databasePatches[key]
	if !ok {
		return fmt.Errorf("database schema key %d is unavailable", key)
	}
	var errs []error
	for _, patch := range patches {
		if patch == nil {
			continue
		}
		if err := patch(db); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// DatabaseSchemaVersion gates a schema's migration on a stored integer. A store
// whose version already equals Current needs no AutoMigrate and no patch: the
// tables, indexes and column types are exactly what this build writes. Any
// change to a registered model or patch therefore has to bump Current, or an
// existing store never receives it.
type DatabaseSchemaVersion struct {
	Current int
	// Read returns the stored version. A store with no version yet returns 0.
	Read func(db *gorm.DB) (int, error)
	// Write stores version after a clean migration.
	Write func(db *gorm.DB, version int) error
}

var databaseSchemaVersions = map[uint8]*DatabaseSchemaVersion{}

// RegisterDatabaseSchemaVersion installs the version gate for one schema key.
// Without a gate every open migrates, which is the historical behavior.
func RegisterDatabaseSchemaVersion(key uint8, version DatabaseSchemaVersion) {
	if _, ok := databaseSchemas[key]; !ok {
		panic("Database schema key invalid")
	}
	if version.Read == nil || version.Write == nil {
		return
	}
	copy := version
	databaseSchemaVersions[key] = &copy
}

// SchemaVersionSatisfied reports whether the store already holds the current
// schema version. A key without a gate is never satisfied, so its store keeps
// migrating on every open. A store from a newer build is an error rather than
// an outdated schema: migrating it would downgrade the recorded version.
func SchemaVersionSatisfied(db *gorm.DB, key uint8) (bool, error) {
	version, ok := databaseSchemaVersions[key]
	if !ok || db == nil {
		return false, nil
	}
	stored, err := version.Read(db)
	if err != nil {
		return false, err
	}
	if stored > version.Current {
		return false, fmt.Errorf("%w: store version %d, build version %d",
			ErrSchemaVersionTooNew, stored, version.Current)
	}
	return stored == version.Current, nil
}

// MarkSchemaVersion records a completed migration for the schema key.
func MarkSchemaVersion(db *gorm.DB, key uint8) error {
	version, ok := databaseSchemaVersions[key]
	if !ok || db == nil {
		return nil
	}
	return version.Write(db, version.Current)
}

// set from consts package
func SetGormProjectDatabase(d *gorm.DB) {
	projectDataBase = d
}

// set from consts package
func SetGormProfileDatabase(d *gorm.DB) {
	profileDatabase = d
}

func SetDefaultSSADatabase(d *gorm.DB) {
	defaultSSADataBase = d
}

func GetGormProfileDatabase() *gorm.DB {
	return profileDatabase
}

func GetGormProjectDatabase() *gorm.DB {
	return projectDataBase
}

func GetDefaultSSADatabase() *gorm.DB {
	return defaultSSADataBase
}
