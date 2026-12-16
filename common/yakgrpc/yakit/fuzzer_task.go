package yakit

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/consts"

	"github.com/samber/lo"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// Deprecated
func QueryFirst50WebFuzzerTask(db *gorm.DB) []*ypb.HistoryHTTPFuzzerTask {
	var task []*schema.WebFuzzerTask
	if db := db.Model(&schema.WebFuzzerTask{}).Where("id = retry_root_id or retry_root_id is null or retry_root_id = 0").Order("created_at desc").Find(&task); db.Error != nil {
		log.Errorf("query web fuzzer task failed: %s", db.Error)
		return nil
	} else {
		return funk.Map(task, func(i *schema.WebFuzzerTask) *ypb.HistoryHTTPFuzzerTask {
			return i.ToGRPCModel()
		}).([]*ypb.HistoryHTTPFuzzerTask)
	}
}

func QueryFuzzerHistoryTasks(db *gorm.DB, req *ypb.QueryHistoryHTTPFuzzerTaskExParams) (*bizhelper.Paginator, []*schema.WebFuzzerTask, error) {
	if req == nil {
		req = &ypb.QueryHistoryHTTPFuzzerTaskExParams{}
	}
	if req.Pagination == nil {
		req.Pagination = &ypb.Paging{Page: 1, Limit: 10}
	}

	db = db.Model(&schema.WebFuzzerTask{})
	oldDB := db

	var keywords []string
	if req.GetKeyword() != "" {
		keywords = append(keywords, req.GetKeyword())
		keywords = append(keywords, strings.Trim(strconv.Quote(req.GetKeyword()), `" \r\n`))
		db = bizhelper.FuzzSearchWithStringArrayOrEx(db, []string{
			"id", "raw_fuzz_task_request", "host",
		}, keywords, false)
	}

	if req.GetFuzzerTabIndex() != "" {
		db = db.Where("fuzzer_tab_index = ?", req.GetFuzzerTabIndex())
	}
	pagination := req.GetPagination()
	order, orderby := pagination.Order, pagination.OrderBy
	if order == "" {
		order = "asc"
	}
	if orderby == "" {
		orderby = "id"
	}

	// 返回的任务跳过重试的任务
	db = db.Where("id = retry_root_id or retry_root_id is null or retry_root_id = 0")

	var returnTasks, tasks []*schema.WebFuzzerTask

	db = bizhelper.QueryOrder(db, orderby, order)
	paging, db := bizhelper.Paging(db, int(pagination.GetPage()), int(pagination.GetLimit()), &returnTasks)
	if db.Error != nil {
		return nil, nil, utils.Errorf("pagination failed: %s", db.Error)
	}

	// 对重试任务进行处理

	// 先获取所有task的id
	ids := lo.Map(returnTasks, func(i *schema.WebFuzzerTask, _ int) int64 {
		return int64(i.ID)
	})
	db = oldDB.Model(&schema.WebFuzzerTask{}).Select([]string{"id", "retry_root_id", "http_flow_total", "http_flow_success_count"})
	db = bizhelper.ExactQueryInt64ArrayOr(db, "retry_root_id", ids)
	// 找到重试任务，计算总共成功的数量
	if db.Find(&tasks); db.Error != nil {
		return nil, nil, utils.Errorf("search by retry_root_id failed: %s", db.Error)
	}
	successCountMap := make(map[uint]int)
	for _, task := range tasks {
		if _, ok := successCountMap[task.RetryRootID]; !ok {
			successCountMap[task.RetryRootID] = 0
		}
		successCountMap[task.RetryRootID] += task.HTTPFlowSuccessCount
	}
	// 更新返回的任务
	for _, task := range returnTasks {
		if successCount, ok := successCountMap[uint(task.ID)]; ok {
			task.HTTPFlowSuccessCount = successCount
			task.HTTPFlowFailedCount = task.HTTPFlowTotal - successCount
		}
	}

	return paging, returnTasks, nil
}

func SaveWebFuzzerTask(db *gorm.DB, req *ypb.FuzzerRequest, total int, ok bool, reason string) (*schema.WebFuzzerTask, error) {
	if req.Verbose == "" {
		if req.Request == "" && req.RequestRaw != nil {
			req.Verbose = utils.EscapeInvalidUTF8Byte(req.RequestRaw)
		}
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, utils.Errorf("marshal fuzzer request failed: %s", err)
	}

	t := &schema.WebFuzzerTask{
		RawFuzzTaskRequest: string(raw),
		HTTPFlowTotal:      total,
		Ok:                 ok,
		Reason:             reason,
	}
	if db := db.Save(t); db.Error != nil {
		return nil, db.Error
	}
	return t, nil
}

func DeleteWebFuzzerTaskAll(db *gorm.DB) error {
	return utils.GormTransaction(db, func(tx *gorm.DB) error {
		if db := tx.Unscoped().Delete(&schema.WebFuzzerTask{}); db.Error != nil {
			return utils.Errorf("delete all web fuzzer tasks error: %v", db.Error)
		}
		if db := tx.Unscoped().Delete(&schema.WebFuzzerResponse{}); db.Error != nil {
			return utils.Errorf("delete all web fuzzer history error: %v", db.Error)
		}
		return nil
	})
}

func DeleteWebFuzzerTask(db *gorm.DB, id int64) error {
	return utils.GormTransaction(db, func(tx *gorm.DB) error {
		if db := tx.Unscoped().Delete(&schema.WebFuzzerTask{}, "id = ?", id); db.Error != nil {
			return utils.Errorf("delete web fuzzer task by id error: %v", db.Error)
		}
		if db := tx.Unscoped().Delete(&schema.WebFuzzerResponse{}, "web_fuzzer_task_id = ?", id); db.Error != nil {
			return utils.Errorf("delete web fuzzer history by id error: %v", db.Error)
		}
		return nil
	})
}

func DeleteWebFuzzerTaskByWebFuzzerIndex(db *gorm.DB, index string) error {
	return utils.GormTransaction(db, func(tx *gorm.DB) error {
		var taskIDs []int64
		if db := tx.Model(&schema.WebFuzzerTask{}).Where("fuzzer_tab_index = ?", index).Pluck("id", &taskIDs); db.Error != nil {
			return utils.Errorf("select web fuzzer by fuzzer_tab_index error: %v", db.Error)
		}
		if db := tx.Unscoped().Delete(&schema.WebFuzzerTask{}, "fuzzer_tab_index = ?", index); db.Error != nil {
			return utils.Errorf("delete web fuzzer by fuzzer_tab_index error: %v", db.Error)
		}
		if len(taskIDs) == 0 {
			return nil
		}
		if db := bizhelper.ExactQueryInt64ArrayOr(tx, "web_fuzzer_task_id", taskIDs).Unscoped().Delete(&schema.WebFuzzerResponse{}); db.Error != nil {
			return utils.Errorf("delete web fuzzer history error: %v", db.Error)
		}

		return nil
	})
}

func GetWebFuzzerTaskById(db *gorm.DB, id int) (*schema.WebFuzzerTask, error) {
	var t schema.WebFuzzerTask
	if err := db.Model(&schema.WebFuzzerTask{}).Where("id = ?", id).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// GetLatestWebFuzzerTaskByFuzzerIndex returns the most recent WebFuzzerTask
// matching the given fuzzerIndex (executionID) and fuzzerTabIndex (pageID).
// It returns gorm.ErrRecordNotFound when no matching task exists yet.
func GetLatestWebFuzzerTaskByFuzzerIndex(db *gorm.DB, fuzzerIndex, fuzzerTabIndex string) (*schema.WebFuzzerTask, error) {
	var t schema.WebFuzzerTask
	if err := db.Where("fuzzer_index = ? AND fuzzer_tab_index = ?", fuzzerIndex, fuzzerTabIndex).
		Order("id DESC").First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// GetWebFuzzerTaskSummary reads the task counters without the raw request configuration.
func GetWebFuzzerTaskSummary(db *gorm.DB, id int) (*schema.WebFuzzerTask, error) {
	return GetWebFuzzerTaskById(db.Select("id, ok, reason, http_flow_total, http_flow_success_count, http_flow_failed_count"), id)
}

// WebFuzzerResponseSummary deliberately excludes requests, responses and payloads.
type WebFuzzerResponseSummary struct {
	ID          uint   `json:"responseId"`
	OK          bool   `json:"ok"`
	StatusCode  int    `json:"statusCode"`
	DurationMs  int    `json:"durationMs"`
	Url         string `json:"url"`
	StoredBytes int64  `json:"storedBytes"`
}

// QueryWebFuzzerResponseSummaries counts bytes in SQLite without loading packet
// contents into the server. An extra row distinguishes a full page from EOF.
func QueryWebFuzzerResponseSummaries(db *gorm.DB, taskID uint, afterID int64, limit int) ([]WebFuzzerResponseSummary, bool, error) {
	if limit < 1 || limit > 100 || afterID < 0 {
		return nil, false, utils.Error("invalid response page")
	}
	rows := make([]WebFuzzerResponseSummary, 0, limit+1)
	err := db.Model(&schema.WebFuzzerResponse{}).
		Select("id, ok, status_code, duration_ms, url, length(CAST(content AS BLOB)) AS stored_bytes").
		Where("web_fuzzer_task_id = ? AND id > ?", taskID, afterID).
		Order("id ASC").Limit(limit + 1).Scan(&rows).Error
	if err != nil {
		return nil, false, err
	}
	if len(rows) > limit {
		return rows[:limit], true, nil
	}
	return rows, false, nil
}

// QueryWebFuzzerResponsesByTaskId returns up to limit WebFuzzerResponse records
// for the given task, ordered by id ascending. Unlike QueryWebFuzzerResponse,
// this does not require pagination params and is suitable for lightweight
// metadata-only lookups.
func QueryWebFuzzerResponsesByTaskId(db *gorm.DB, taskId int64, limit int) ([]*schema.WebFuzzerResponse, error) {
	var ret []*schema.WebFuzzerResponse
	if err := db.Where("web_fuzzer_task_id = ?", taskId).
		Order("id ASC").Limit(limit).Find(&ret).Error; err != nil {
		return nil, err
	}
	return ret, nil
}

func GetWebFuzzerRetryRootID(db *gorm.DB, id uint) (uint, error) {
	var t schema.WebFuzzerTask
	if db := db.Model(&schema.WebFuzzerTask{}).Select("retry_root_id").Where("id = ?", id).First(&t); db.Error != nil {
		return 0, utils.Errorf("get web fuzzer task retry_root_id failed: %s", db.Error)
	}
	return t.RetryRootID, nil
}

func GetWebFuzzerTasksIDByRetryRootID(db *gorm.DB, root_id uint) ([]uint, error) {
	var ids []uint
	if db := db.Model(&schema.WebFuzzerTask{}).Where("retry_root_id = ?", root_id).Pluck("id", &ids); db.Error != nil {
		return nil, utils.Errorf("get web fuzzer task id by retry_root_id failed: %s", db.Error)
	}
	return ids, nil
}

func DeleteWebFuzzerResponseByTaskID(db *gorm.DB, id int64) error {
	if db := db.Model(&schema.WebFuzzerResponse{}).Where(
		"web_fuzzer_task_id = ?", id,
	).Unscoped().Delete(&schema.WebFuzzerResponse{}); db.Error != nil {
		return db.Error
	}
	return nil
}

func QueryWebFuzzerResponse(db *gorm.DB, params *ypb.QueryHTTPFuzzerResponseByTaskIdRequest) (*bizhelper.Paginator, []*schema.WebFuzzerResponse, error) {
	db = db.Model(&schema.WebFuzzerResponse{})

	db = db.Where("web_fuzzer_task_id = ?", params.GetTaskId())

	p := params.GetPagination()
	db = bizhelper.QueryOrder(db, "created_at", "desc")

	var ret []*schema.WebFuzzerResponse
	paging, db := bizhelper.Paging(db, int(p.GetPage()), int(p.GetLimit()), &ret)
	if db.Error != nil {
		return nil, nil, utils.Errorf("paging failed: %s", db.Error)
	}

	return paging, ret, nil
}

func YieldWebFuzzerResponseByTaskIDs(db *gorm.DB, ctx context.Context, taskIDs []uint, oks ...bool) chan *schema.WebFuzzerResponse {
	int64TaskIDs := lo.Map(taskIDs, func(i uint, _ int) int64 { return int64(i) })

	db = db.Model(&schema.WebFuzzerResponse{})
	db = bizhelper.ExactQueryInt64ArrayOr(db, "web_fuzzer_task_id", int64TaskIDs)
	if len(oks) > 0 {
		db = db.Where("ok = ?", oks[0])
	}
	return yieldWebFuzzerResponsesToChan(db, ctx)
}

func SaveWebFuzzerResponse(db *gorm.DB, taskId int, hiddenIndex string, rsp *ypb.FuzzerResponse) {
	raw, err := json.Marshal(rsp)
	if err != nil {
		log.Errorf("marshal FuzzerResponse failed: %s", err)
		return
	}
	r := &schema.WebFuzzerResponse{
		WebFuzzerTaskId: taskId,
		OK:              rsp.Ok,
		MatchFail:       rsp.MatcherMarkFail,
		Request:         string(rsp.RequestRaw),
		Content:         string(raw),
		Payload:         strings.Join(rsp.Payloads, ","),
		Url:             rsp.Url,
		StatusCode:      int(rsp.StatusCode),
		DurationMs:      int(rsp.DurationMs),
		Timestamp:       rsp.GetTimestamp(),
		HiddenIndex:     hiddenIndex,
	}
	if db := db.Save(r); db.Error != nil {
		log.Errorf("save web fuzzer response to database failed: %s", db.Error)
		return
	}
}

func SaveWebFuzzerResponseEx(taskId int, hiddenIndex string, rsp *ypb.FuzzerResponse) {
	SaveWebFuzzerResponseTo(consts.GetGormProjectDatabase(), taskId, hiddenIndex, rsp)
}

// Bind the write to the task's original project, including when it is queued.
func SaveWebFuzzerResponseTo(db *gorm.DB, taskId int, hiddenIndex string, rsp *ypb.FuzzerResponse) {
	if consts.GLOBAL_DB_SAVE_SYNC.IsSet() {
		SaveWebFuzzerResponse(db, taskId, hiddenIndex, rsp)
	} else {
		if err := enqueueDBSaveTo(db, func(db *gorm.DB) error {
			SaveWebFuzzerResponse(db, taskId, hiddenIndex, rsp)
			return nil
		}); err != nil {
			log.Errorf("enqueue web fuzzer response save failed: %s", err)
		}
	}
}

func CountWebFuzzerResponses(db *gorm.DB, id int) (int, error) {
	var count int
	if db := db.Model(&schema.WebFuzzerResponse{}).Where("web_fuzzer_task_id = ?", id).Count(&count); db.Error != nil {
		return 0, utils.Errorf("count webfuzzer response error %s", db.Error)
	}
	return count, nil
}

func YieldWebFuzzerResponses(db *gorm.DB, ctx context.Context, id int) chan *schema.WebFuzzerResponse {
	db = db.Model(&schema.WebFuzzerResponse{}).Where("web_fuzzer_task_id = ?", id)
	return yieldWebFuzzerResponsesToChan(db, ctx)
}

func yieldWebFuzzerResponsesToChan(db *gorm.DB, ctx context.Context) chan *schema.WebFuzzerResponse {
	return bizhelper.YieldModel[*schema.WebFuzzerResponse](ctx, db)
}
