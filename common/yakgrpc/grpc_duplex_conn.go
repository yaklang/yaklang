package yakgrpc

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/schema"

	uuid "github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// SlowSQLBroadcastPayload 慢 SQL 推送给前端的完整 payload（insert/query 共用）
type SlowSQLBroadcastPayload struct {
	AvgCost            string                      `json:"avg_cost"`
	AvgCostMs          int64                       `json:"avg_cost_ms"`
	Count              int                         `json:"count"`
	Items              []*yakit.LongSQLDescription `json:"items"`
	DatabasePathGroups []string                    `json:"database_path_groups"` // 本批慢 SQL 涉及到的 database 路径列表，便于前端按路径清理
}

// uniqueDatabasePaths 返回本批 items 涉及到的 database 路径列表（去重），空路径不纳入，便于前端按路径清理
func uniqueDatabasePaths(items []*yakit.LongSQLDescription) []string {
	seen := make(map[string]struct{})
	for _, item := range items {
		path := item.DatabasePath
		if path == "" {
			continue
		}
		seen[path] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for path := range seen {
		out = append(out, path)
	}
	return out
}

func logSlowSQLBroadcastDetails(kind string, items []*yakit.LongSQLDescription) {
	if len(items) == 0 {
		return
	}

	escapeLogValue := strings.NewReplacer("\n", "\\n", "\r", "\\r", "\t", "\\t")
	for index, item := range items {
		duration := item.DurationStr
		if duration == "" {
			switch {
			case item.Duration != 0:
				duration = item.Duration.String()
			case item.DurationMs != 0:
				duration = strconv.FormatInt(item.DurationMs, 10) + "ms"
			default:
				duration = "0s"
			}
		}

		log.Infof(
			"broadcast slow %s SQL item to frontend: index:%d, duration:%s, duration_ms:%d, func_name:%q, database_path:%q, last_sql:%q",
			kind,
			index+1,
			duration,
			item.DurationMs,
			item.FuncName,
			item.DatabasePath,
			escapeLogValue.Replace(item.LastSQL),
		)
	}
}

func buildSlowSQLBroadcastPayload(avgCost time.Duration, items []*yakit.LongSQLDescription) *SlowSQLBroadcastPayload {
	return &SlowSQLBroadcastPayload{
		AvgCost:            avgCost.String(),
		AvgCostMs:          avgCost.Milliseconds(),
		Count:              len(items),
		Items:              items,
		DatabasePathGroups: uniqueDatabasePaths(items),
	}
}

func broadcastHTTPFlowSlowQuerySQL(avgCost time.Duration, items []*yakit.LongSQLDescription) bool {
	if consts.GLOBAL_HTTPFLOW_SLOW_QUERY_NOTIFICATION_DISABLED.IsSet() {
		log.Infof("skip broadcast slow query SQL event to frontend: notification disabled, avg_cost:%v, count:%d", avgCost.String(), len(items))
		return false
	}

	log.Infof("broadcast slow query SQL event to frontend: avg_cost:%v, count:%d", avgCost.String(), len(items))
	logSlowSQLBroadcastDetails("query", items)
	yakit.BroadcastData(yakit.ServerPushType_SlowQuerySQL, buildSlowSQLBroadcastPayload(avgCost, items))
	return true
}

type databaseTableWatchCursor struct {
	current     int64
	initialized bool
}

func (cursor *databaseTableWatchCursor) advance(current int64) (previous int64, changed bool) {
	previous = cursor.current
	cursor.current = current
	if !cursor.initialized {
		cursor.initialized = true
		return previous, false
	}
	return previous, current != previous
}

func (s *Server) DuplexConnection(stream ypb.Yak_DuplexConnectionServer) error {
	id := uuid.New().String()
	yakit.RegisterServerPushCallback(id, stream)
	defer yakit.UnRegisterServerPushCallback(id)

	// Establish table baselines before advertising server push. Any insert that
	// races with the handshake is then observed as a cursor transition instead
	// of being swallowed by the watcher's initial snapshot.
	initialHTTPFlowsSeq, _ := WatchDatabaseTableMeta(nil, 0, stream.Context(), "http_flows")
	aiMemoryPrototype := &schema.AIMemoryEntity{}
	initialAIMemorySeq, _ := WatchDatabaseTableMeta(nil, 0, stream.Context(), aiMemoryPrototype.TableName())

	yakit.BroadcastData(yakit.ServerPushType_Global, map[string]any{
		"config": map[string]any{
			"enableServerPush": true,
		},
	})

	// http flow  server push
	{
		go func() {
			cursor := &databaseTableWatchCursor{current: initialHTTPFlowsSeq, initialized: true}
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				current, _ := WatchDatabaseTableMeta(nil, cursor.current, stream.Context(), "http_flows")
				previous, changed := cursor.advance(current)
				if changed {
					binding := consts.CaptureProjectDatabaseBinding()
					yakit.RecordHTTPFlowChangeDetected(
						yakit.HTTPFlowDatabaseIdentity(binding.Path),
						binding.Generation,
						uint64(previous),
						uint64(current),
						time.Now(),
					)
					yakit.BroadcastData(yakit.ServerPushType_HttpFlow, "create")
				}
				select {
				case <-stream.Context().Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}

	{
		go func() {
			cursor := &databaseTableWatchCursor{current: initialAIMemorySeq, initialized: true}
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				current, _ := WatchDatabaseTableMeta(nil, cursor.current, stream.Context(), aiMemoryPrototype.TableName())
				_, changed := cursor.advance(current)
				if changed {
					yakit.BroadcastData(yakit.ServerPushType_AIMemory, "create")
				}
				select {
				case <-stream.Context().Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}

	// rps cps server push
	{
		var lastRPS int64 //
		var rpsTicker = time.NewTicker(time.Second)
		go func() {
			for {
				select {
				case <-stream.Context().Done():
					return
				case <-rpsTicker.C:
					if currentRPS := lowhttp.GetLowhttpRPS(); currentRPS != lastRPS {
						if currentRPS > 30 {
							log.Infof("current lowhttp rps:%d", currentRPS)
						}
						yakit.BroadcastData(yakit.ServerPushType_RPS, currentRPS)
						lastRPS = currentRPS
					}
				}
			}
		}()

		var lastCPS int64
		var cpsTicker = time.NewTicker(time.Second)
		go func() {
			for {
				select {
				case <-stream.Context().Done():
					return
				case <-cpsTicker.C:
					if currentCPS := netx.GetDialxCPS(); currentCPS != lastCPS {
						if currentCPS > 20 {
							log.Infof("current dialx cps:%d", currentCPS)
						}
						yakit.BroadcastData(yakit.ServerPushType_CPS, currentCPS)
						lastCPS = currentCPS
					}
				}
			}
		}()
	}

	// HTTPFlow slow insert SQL monitoring（dbpath 在 items[].database_path，由各创建处按实际使用的 DB 设置）
	{
		yakit.RegisterHTTPFlowSlowInsertCallback(func(avgCost time.Duration, items []*yakit.LongSQLDescription) {
			log.Infof("broadcast slow insert SQL event to frontend: avg_cost:%v, count:%d", avgCost.String(), len(items))
			logSlowSQLBroadcastDetails("insert", items)
			yakit.BroadcastData(yakit.ServerPushType_SlowInsertSQL, buildSlowSQLBroadcastPayload(avgCost, items))
		})
	}

	// HTTPFlow slow query SQL monitoring（dbpath 在 items[].database_path，由各创建处按实际使用的 DB 设置）
	{
		yakit.RegisterHTTPFlowSlowQueryCallback(func(avgCost time.Duration, items []*yakit.LongSQLDescription) {
			broadcastHTTPFlowSlowQuerySQL(avgCost, items)
		})
	}

	// MITM slow rule hook monitoring
	{
		yakit.RegisterMITMSlowRuleHookCallback(func(avgCost time.Duration, items []*yakit.SlowRuleHookDescription) {
			// 广播慢规则 Hook 事件给前端
			log.Infof("broadcast slow rule hook event to frontend: avg_cost:%v, count:%d", avgCost.String(), len(items))
			yakit.BroadcastData(yakit.ServerPushType_SlowRuleHook, map[string]any{
				"avg_cost":    avgCost.String(),
				"avg_cost_ms": avgCost.Milliseconds(),
				"count":       len(items),
				"items":       items,
			})
		})
	}

	yakit.YakitDuplexConnectionServer.Server(stream.Context(), stream, func(_ context.Context, req *ypb.DuplexConnectionRequest) error {
		switch req.GetMessageType() {
		case yakit.WorkspaceSubscribe:
			yakit.SetServerPushSubscription(id, yakit.WorkspaceEvent, true)
		case yakit.WorkspaceAck:
			return yakit.AcknowledgeWorkspace(id, req.GetData())
		case yakit.ScreenshotSubscribe:
			yakit.SetServerPushSubscription(id, yakit.ScreenshotRequest, true)
		case yakit.ScreenshotResponse:
			return yakit.DeliverYakitScreenshot(id, req.GetData())
		case yakit.ServerPushType_HTTPFlowCommittedSubscribe:
			yakit.SetServerPushSubscription(id, yakit.ServerPushType_HTTPFlowCommitted, true)
		case yakit.ServerPushType_HTTPFlowCommittedUnsubscribe:
			yakit.SetServerPushSubscription(id, yakit.ServerPushType_HTTPFlowCommitted, false)
		}
		return nil
	})
	return stream.Context().Err()
}

func isDatabaseQueryable(db *gorm.DB) bool {
	if db == nil {
		return false
	}
	sqlDB := db.DB()
	if sqlDB == nil {
		return false
	}
	return sqlDB.Ping() == nil
}

func WatchDatabaseTableMeta(db *gorm.DB, last int64, streamCtx context.Context, tableName string) (_ int64, changed bool) {
	if db == nil {
		db = consts.GetGormProjectDatabase()
	}
	if !isDatabaseQueryable(db) {
		return last, false
	}

	current, err := bizhelper.GetTableCurrentId(db, tableName)
	if err != nil {
		return last, false
	}
	if current != last {
		return current, true
	}
	return current, false
}
