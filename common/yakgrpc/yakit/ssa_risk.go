package yakit

import (
	"context"
	"strings"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func DeleteSSARiskBySFResult(DB *gorm.DB, resultIDs []int64) error {
	db := DB.Model(&schema.SSARisk{})
	db = bizhelper.ExactQueryInt64ArrayOr(db, "result_id", resultIDs)
	if db := db.Unscoped().Delete(&schema.SSARisk{}); db.Error != nil {
		return db.Error
	}
	return nil
}

func CreateSSARisk(DB *gorm.DB, r *schema.SSARisk) error {
	if r == nil {
		return utils.Errorf("save error: ssa-risk is nil")
	}
	if r.TitleVerbose == "" {
		r.TitleVerbose = r.Title
	}
	if db := DB.Create(r); db.Error != nil {
		return db.Error
	}
	return nil
}

func GetSSARiskByID(db *gorm.DB, id int64) (*schema.SSARisk, error) {
	var r schema.SSARisk
	if db := db.Model(&schema.SSARisk{}).Where("id = ?", id).First(&r); db.Error != nil {
		return nil, utils.Errorf("get Risk failed: %s", db.Error)
	}
	return &r, nil
}

func GetSSARiskByHash(db *gorm.DB, hash string) (*schema.SSARisk, error) {
	var r schema.SSARisk
	db = FilterSSARisk(db, &ypb.SSARisksFilter{
		Hash: []string{hash},
	})
	if db := db.First(&r); db.Error != nil {
		return nil, utils.Errorf("get Risk failed: %s", db.Error)
	}
	return &r, nil
}

type SSARiskFilterOption func(*ypb.SSARisksFilter)

func WithSSARiskFilterProgramName(programName string) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		if programName == "" {
			return
		}
		sf.ProgramName = append(sf.ProgramName, programName)
	}
}

func WithSSARiskFilterRuleName(ruleName string) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		if ruleName == "" {
			return
		}
		sf.FromRule = append(sf.FromRule, ruleName)
	}
}

func WithSSARiskFilterSourceUrl(sourceUrl string) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		if sourceUrl == "" {
			return
		}
		sf.CodeSourceUrl = append(sf.CodeSourceUrl, sourceUrl)
	}
}

func WithSSARiskFilterFunction(functionName string) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		if functionName == "" {
			return
		}
		sf.FunctionName = append(sf.FunctionName, functionName)
	}
}

func WithSSARiskFilterSearch(search string) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		sf.Search = search
	}
}

func WithSSARiskFilterCompare(taskID1, taskID2 string) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		if taskID1 == "" || taskID2 == "" {
			return
		}
		sf.SSARiskDiffRequest = &ypb.SSARiskDiffRequest{
			BaseLine: &ypb.SSARiskDiffItem{RiskRuntimeId: taskID1},
			Compare:  &ypb.SSARiskDiffItem{RiskRuntimeId: taskID2},
		}
	}
}

func WithSSARiskIncremental() SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		sf.Incremental = true
	}
}

func WithSSARiskFilterTaskID(taskID string) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		if taskID == "" {
			return
		}
		sf.RuntimeID = append(sf.RuntimeID, taskID)
	}
}

func WithSSARiskResultID(resultID uint64) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		if resultID == 0 {
			return
		}
		sf.ResultID = append(sf.ResultID, resultID)
	}
}

// WithSSARiskResultUUID adds the stable identity without changing numeric ID filters.
func WithSSARiskResultUUID(resultUUID string) SSARiskFilterOption {
	return func(sf *ypb.SSARisksFilter) {
		if resultUUID = strings.TrimSpace(resultUUID); resultUUID != "" {
			sf.ResultUUID = append(sf.ResultUUID, resultUUID)
		}
	}
}

func NewSSARiskFilter(opts ...SSARiskFilterOption) *ypb.SSARisksFilter {
	filter := &ypb.SSARisksFilter{}
	for _, opt := range opts {
		opt(filter)
	}
	return filter
}

func filterSSARiskByIncremental(db *gorm.DB, runtimeId ...string) *gorm.DB {
	riskTable := schema.TableSSARisks
	disposalTable := schema.TableSSARiskDisposals
	taskTable := schema.TableSyntaxFlowScanTask
	if len(runtimeId) == 0 {
		// 查询所有未处置的漏洞
		var disposedFeatureHashes []string
		err := db.New().Model(&schema.SSARiskDisposals{}).
			Pluck("DISTINCT risk_feature_hash", &disposedFeatureHashes).Error
		if err != nil {
			log.Errorf("Failed to query disposed feature hashes: %v", err)
			return db
		}
		db = db.Where("risk_feature_hash NOT IN (?)", disposedFeatureHashes)
		return db
	} else if len(runtimeId) == 1 {
		var baseTask schema.SyntaxFlowScanTask
		if err := db.New().Where("task_id = ?", runtimeId).First(&baseTask).Error; err != nil {
			return db
		}
		var validFeatureHashes []string
		// 继承只来自更早的批次。同批次里同一 feature hash 可能对应同一规则的
		// 多处检出，按 hash 继承会把一条误报传到其它行；同批次改由
		// sameBatchDisposedRiskIDs 按精确位置处理。没有批次号的历史任务
		// 保持原有的宽松语义。
		batchOp := "<"
		if baseTask.ScanBatch == 0 {
			batchOp = "<="
		}
		subWhere := `
		NOT EXISTS (
			SELECT 1
			FROM ` + disposalTable + `
			JOIN ` + taskTable + ` base_task ON ` + disposalTable + `.task_id = base_task.task_id
			WHERE ` + disposalTable + `.risk_feature_hash = ` + riskTable + `.risk_feature_hash
			  AND base_task.scan_batch ` + batchOp + ` ?
		)
	`
		err := db.New().
			Model(&schema.SSARisk{}).
			Where(riskTable+".runtime_id = ? AND "+riskTable+".risk_feature_hash != ''", runtimeId).
			Where(subWhere, baseTask.ScanBatch).
			Pluck("DISTINCT "+riskTable+".risk_feature_hash", &validFeatureHashes).Error
		if err != nil {
			log.Errorf("Failed to query valid feature hashes: %v", err)
			return db
		}
		db = db.Where("risk_feature_hash IN (?)", validFeatureHashes)
		if baseTask.ScanBatch == 0 {
			return db
		}

		sameBatchDisposed, err := sameBatchDisposedRiskIDs(db, runtimeId[0], baseTask.ScanBatch)
		if err != nil {
			log.Errorf("Failed to query same-batch disposals: %v", err)
			return db
		}
		if len(sameBatchDisposed) > 0 {
			db = db.Where("id NOT IN (?)", sameBatchDisposed)
		}
		return db
	}
	return db
}

// sameBatchDisposedRiskIDs 返回当前 runtime 中会被同批次处置命中的风险 ID。
// 同批次处置只命中被直接处置的风险，或与其 feature hash、源码位置都相同的风险。
func sameBatchDisposedRiskIDs(db *gorm.DB, runtimeID string, batch uint64) ([]int64, error) {
	disposalTable := schema.TableSSARiskDisposals
	taskTable := schema.TableSyntaxFlowScanTask

	type disposalRow struct {
		SSARiskID       int64
		RiskFeatureHash string
	}
	var rows []disposalRow
	if err := db.New().Table(disposalTable).
		Select(disposalTable+".ssa_risk_id, "+disposalTable+".risk_feature_hash").
		Joins("JOIN "+taskTable+" ON "+disposalTable+".task_id = "+taskTable+".task_id").
		Where(taskTable+".scan_batch = ?", batch).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	riskIds := make([]int64, 0, len(rows))
	features := make([]string, 0, len(rows))
	seenRisk := make(map[int64]struct{}, len(rows))
	seenFeature := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row.SSARiskID != 0 {
			if _, ok := seenRisk[row.SSARiskID]; !ok {
				seenRisk[row.SSARiskID] = struct{}{}
				riskIds = append(riskIds, row.SSARiskID)
			}
		}
		if _, ok := seenFeature[row.RiskFeatureHash]; !ok {
			seenFeature[row.RiskFeatureHash] = struct{}{}
			features = append(features, row.RiskFeatureHash)
		}
	}

	locations := make(map[int64]string, len(riskIds))
	if len(riskIds) > 0 {
		var risks []schema.SSARisk
		if err := db.New().Model(&schema.SSARisk{}).
			Select("id, code_source_url, code_range, program_name, line").
			Where("id IN (?)", riskIds).
			Find(&risks).Error; err != nil {
			return nil, err
		}
		for i := range risks {
			locations[int64(risks[i].ID)] = risks[i].SourceLocation()
		}
	}

	// feature hash -> 已被同批次处置的源码位置集合
	disposedLocations := make(map[string]map[string]struct{}, len(features))
	for _, row := range rows {
		if row.RiskFeatureHash == "" {
			continue
		}
		location := locations[row.SSARiskID]
		if location == "" {
			continue
		}
		if disposedLocations[row.RiskFeatureHash] == nil {
			disposedLocations[row.RiskFeatureHash] = make(map[string]struct{})
		}
		disposedLocations[row.RiskFeatureHash][location] = struct{}{}
	}

	var targets []schema.SSARisk
	if err := db.New().Model(&schema.SSARisk{}).
		Select("id, code_source_url, code_range, program_name, line, risk_feature_hash").
		Where("runtime_id = ? AND risk_feature_hash IN (?)", runtimeID, features).
		Find(&targets).Error; err != nil {
		return nil, err
	}

	excluded := make([]int64, 0, len(targets))
	for i := range targets {
		target := &targets[i]
		if _, ok := seenRisk[int64(target.ID)]; ok {
			excluded = append(excluded, int64(target.ID))
			continue
		}
		location := target.SourceLocation()
		if location == "" {
			continue
		}
		if _, ok := disposedLocations[target.RiskFeatureHash][location]; ok {
			excluded = append(excluded, int64(target.ID))
		}
	}
	return excluded, nil
}

func filterSSARiskByCompare(db *gorm.DB, baselineTaskID, compareTaskID string) *gorm.DB {
	if baselineTaskID == "" || compareTaskID == "" {
		return db
	}
	var compareHash []string
	db.New().Model(&schema.SSARisk{}).
		Where("runtime_id = ?", compareTaskID).
		Where("risk_feature_hash != ''").
		Pluck("risk_feature_hash", &compareHash)
	if len(compareHash) > 0 {
		db = db.Where("risk_feature_hash NOT IN (?)", compareHash)
	}
	return db
}
func FilterSSARisk(db *gorm.DB, filter *ypb.SSARisksFilter) *gorm.DB {
	if filter == nil {
		return db
	}

	db = bizhelper.ExactQueryInt64ArrayOr(db, "id", filter.GetID())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "program_name", filter.GetProgramName())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "function_name", filter.GetFunctionName())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "code_source_url", filter.GetCodeSourceUrl())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "risk_type", filter.GetRiskType())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "severity", filter.GetSeverity())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "from_rule", filter.GetFromRule())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "runtime_id", filter.GetRuntimeID())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "hash", filter.GetHash())
	db = bizhelper.ExactQueryUint64ArrayOr(db, "result_id", filter.GetResultID())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "result_uuid", filter.GetResultUUID())
	db = bizhelper.FuzzSearchWithStringArrayOrEx(db, []string{"tags"}, filter.GetTags(), false)
	db = bizhelper.FuzzSearchEx(db, []string{"title", "title_verbose"}, filter.GetTitle(), false)
	db = bizhelper.FuzzSearchEx(db, []string{
		"id", "hash", // for exact query
		"program_name", "code_source_url", "function_name",
		"risk_type", "severity", "from_rule", "tags",
		"title", "title_verbose",
	}, filter.GetSearch(), false)
	if filter.GetIsRead() != 0 {
		db = bizhelper.QueryByBool(db, "is_read", filter.GetIsRead() > 0)
	}
	if filter.GetAfterCreatedAt() > 0 {
		db = bizhelper.QueryByTimeRangeWithTimestamp(db, "created_at", filter.GetAfterCreatedAt(), time.Now().Add(10*time.Minute).Unix())
	}

	if filter.GetBeforeCreatedAt() > 0 {
		db = bizhelper.QueryByTimeRangeWithTimestamp(db, "created_at", 0, filter.GetBeforeCreatedAt())
	}

	if disposalStatuses := filter.GetLatestDisposalStatus(); len(disposalStatuses) > 0 {
		db = bizhelper.ExactOrQueryStringArrayOr(db, "latest_disposal_status", disposalStatuses)
	}

	if dr := filter.GetSSARiskDiffRequest(); dr != nil {
		baselineTaskID := dr.GetBaseLine().GetRiskRuntimeId()
		compareTaskID := dr.GetCompare().GetRiskRuntimeId()
		db = filterSSARiskByCompare(db, baselineTaskID, compareTaskID)
	}

	if filter.GetIncremental() {
		runtimeIDs := filter.GetRuntimeID()
		db = filterSSARiskByIncremental(db, runtimeIDs...)
	}

	return db
}

func QuerySSARisk(db *gorm.DB, filter *ypb.SSARisksFilter, paging *ypb.Paging) (*bizhelper.Paginator, []*schema.SSARisk, error) {
	if filter == nil {
		return nil, nil, utils.Errorf("empty filter")
	}
	if paging == nil {
		paging = &ypb.Paging{
			Page:    1,
			Limit:   30,
			OrderBy: "updated_at",
			Order:   "desc",
		}
	}
	var risks []*schema.SSARisk

	db = db.Model(&schema.SSARisk{})
	db = FilterSSARisk(db, filter)
	queryPaging, queryDb := bizhelper.YakitPagingQuery(db, paging, &risks)
	if queryDb.Error != nil {
		return nil, nil, utils.Errorf("paging failed: %s", db.Error)
	}
	return queryPaging, risks, nil
}

func DeleteSSARisks(DB *gorm.DB, filter *ypb.SSARisksFilter) error {
	db := DB.Model(&schema.SSARisk{})
	db = FilterSSARisk(db, filter)
	if db := db.Unscoped().Delete(&schema.SSARisk{}); db.Error != nil {
		return db.Error
	}
	return nil
}

func DeleteSSARisksByProjectID(db *gorm.DB, projectID uint) error {
	if projectID == 0 {
		return nil
	}
	result := db.Model(&schema.SSARisk{}).
		Where("ssa_project_id = ?", projectID).
		Unscoped().
		Delete(&schema.SSARisk{})
	return result.Error
}

func UpdateSSARiskTags(DB *gorm.DB, id int64, tags []string) error {
	db := DB.Model(&schema.SSARisk{})
	if db := db.Where("id = ?", id).Update("tags", strings.Join(tags, "|")); db.Error != nil {
		return db.Error
	}
	return nil
}

func SSARiskColumnGroupCount(db *gorm.DB, column string) []*ypb.FieldGroup {
	return bizhelper.GroupCount(db, schema.TableSSARisks, column)
}

func NewSSARiskReadRequest(db *gorm.DB, filter *ypb.SSARisksFilter) error {
	db = db.Model(&schema.SSARisk{})
	if filter != nil {
		db = FilterSSARisk(db, filter)
	}
	db = db.UpdateColumn("is_read", true)
	if db.Error != nil {
		return utils.Errorf("NewSSARiskReadRequest failed %s", db.Error)
	}
	return nil
}

func QuerySSARiskCount(DB *gorm.DB, filter *ypb.SSARisksFilter) (int, error) {
	db := DB.Model(&schema.SSARisk{})
	db = FilterSSARisk(db, filter)
	var count int
	db = db.Count(&count)
	return count, db.Error
}

func QuerySSARiskByRiskHash(db *gorm.DB, riskHash string) (*schema.SSARisk, error) {
	var r schema.SSARisk
	if db := db.Model(&schema.SSARisk{}).Where("hash = ?", riskHash).First(&r); db.Error != nil {
		return nil, utils.Errorf("get Risk failed: %s", db.Error)
	}
	return &r, nil
}

func YieldSSARisk(db *gorm.DB, ctx context.Context) chan *schema.SSARisk {
	return bizhelper.YieldModel[*schema.SSARisk](ctx, db, bizhelper.WithYieldModel_PageSize(100))
}

type SSARiskLevelCount struct {
	Count    int64  `json:"count"`
	Severity string `json:"severity"`
}

func GetSSARiskLevelCount(DB *gorm.DB, filter *ypb.SSARisksFilter) ([]*SSARiskLevelCount, error) {
	if DB == nil {
		return nil, utils.Error("get ssa risk level count: database is nil")
	}
	db := DB.Model(&schema.SSARisk{})
	// db = db.Debug()

	db = FilterSSARisk(db, filter)
	db = db.Select("severity as severity, COUNT(*) as count").Group("severity")

	var v []*SSARiskLevelCount
	if err := db.Scan(&v).Error; err != nil {
		return nil, utils.Errorf("scan failed: %v", err)
	}
	return v, nil
}

func QuerySSARiskNumberByProjectID(DB *gorm.DB, projectID uint) int64 {
	db := DB.Model(&schema.SSARisk{})
	var count int64
	db = db.Where("ssa_project_id = ?", projectID).Count(&count)
	return count
}
