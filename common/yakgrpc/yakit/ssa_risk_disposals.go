package yakit

import (
	"github.com/samber/lo"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func FilterSSARiskDisposals(db *gorm.DB, filter *ypb.SSARiskDisposalsFilter) *gorm.DB {
	db = db.Model(&schema.SSARiskDisposals{})
	if filter == nil {
		return db
	}
	if len(filter.GetID()) > 0 {
		db = bizhelper.ExactQueryInt64ArrayOr(db, "id", filter.GetID())
	}
	if len(filter.GetRiskId()) > 0 {
		db = bizhelper.ExactQueryInt64ArrayOr(db, "ssa_risk_id", filter.GetRiskId())
	}
	if len(filter.GetStatus()) > 0 {
		db = bizhelper.ExactQueryStringArrayOr(db, "status", filter.GetStatus())
	}
	if filter.GetSearch() != "" {
		db = bizhelper.FuzzSearchEx(db, []string{"comment", "status"}, filter.GetSearch(), false)
	}
	return db
}

func CreateSSARiskDisposals(db *gorm.DB, req *ypb.CreateSSARiskDisposalsRequest) ([]schema.SSARiskDisposals, error) {
	if req == nil {
		return nil, utils.Error("CreateSSARiskDisposals failed: CreateSSARiskDisposalsRequest is nil")
	}
	riskIds := req.GetRiskIds()
	if len(riskIds) == 0 {
		return nil, utils.Error("CreateSSARiskDisposals failed: riskIds is empty")
	}

	var result []schema.SSARiskDisposals
	err := utils.GormTransaction(db, func(tx *gorm.DB) error {
		// 获取所有相关的 Risk 记录
		var risks []schema.SSARisk
		err := tx.Where("id IN (?)", riskIds).Find(&risks).Error
		if err != nil {
			return utils.Errorf("CreateSSARiskDisposals failed to query risks: %v", err)
		}

		// 为每个 Risk 创建处置记录（保留原有的针对单个 Risk 的处置）
		for _, risk := range risks {
			disposal := schema.SSARiskDisposals{
				SSARiskID:       int64(uint64(risk.ID)),
				RiskFeatureHash: risk.RiskFeatureHash, // 设置 RiskFeatureHash 用于继承
				Status:          req.GetStatus(),
				Comment:         req.GetComment(),
				TaskId:          risk.RuntimeId,
			}
			if err := tx.Create(&disposal).Error; err != nil {
				return utils.Errorf("CreateSSARiskDisposals failed during create: %v", err)
			}
			result = append(result, disposal)
		}
		return nil
	})
	if err != nil {
		return nil, utils.Errorf("CreateSSARiskDisposals failed: %v", err)
	}
	return result, nil
}

func QuerySSARiskDisposals(db *gorm.DB, req *ypb.QuerySSARiskDisposalsRequest) (*bizhelper.Paginator, []schema.SSARiskDisposals, error) {
	if req == nil {
		return nil, nil, utils.Error("QuerySSARiskDisposals failed: QuerySSARiskDisposalsRequest is nil")
	}
	paging := req.GetPagination()
	if paging == nil {
		paging = &ypb.Paging{
			Page:    1,
			Limit:   30,
			OrderBy: "created_at",
			Order:   "desc",
		}
	}
	db = bizhelper.OrderByPaging(db, paging)
	db = FilterSSARiskDisposals(db, req.GetFilter())
	var ret []schema.SSARiskDisposals
	pag, db := bizhelper.Paging(db, int(paging.Page), int(paging.Limit), &ret)
	if db.Error != nil {
		return nil, nil, utils.Errorf("QuerySSARiskDisposals failed: %v", db.Error)
	}
	return pag, ret, nil
}

func GetSSARiskDisposals(db *gorm.DB, riskId int64) ([]schema.SSARiskDisposals, error) {
	return GetSSARiskDisposalsWithInheritance(db, riskId)
}

// GetSSARiskDisposalsOnly 只获取特定 Risk 的直接处置信息（不包括继承）
func GetSSARiskDisposalsOnly(db *gorm.DB, riskId int64) ([]schema.SSARiskDisposals, error) {
	db = db.Model(&schema.SSARiskDisposals{})
	var disposals []schema.SSARiskDisposals
	if err := db.Where("ssa_risk_id = ?", riskId).
		Order("updated_at DESC").
		Find(&disposals).Error; err != nil {
		return nil, utils.Errorf("GetSSARiskDisposalsOnly failed: %v", err)
	}
	return disposals, nil
}

// GetSSARiskDisposalsWithInheritance 获取特定 Risk 的处置信息。
//
// 继承规则分两类：
//   - 更早批次：按 RiskFeatureHash 继承。代码位置变化后仍应保留处置。
//   - 同批次：只继承同一 Risk，或与当前 Risk 精确同位置的处置。
//     同一批次、同一 feature hash 可在同一规则的多处检出间重复，
//     按 feature 继承会把一条误报传到其它行。
func GetSSARiskDisposalsWithInheritance(db *gorm.DB, riskId int64) ([]schema.SSARiskDisposals, error) {
	var risk schema.SSARisk
	if err := db.Where("id = ?", riskId).First(&risk).Error; err != nil {
		return nil, utils.Errorf("GetSSARiskDisposalsWithInheritance failed to query risk: %v", err)
	}

	// 如果没有 RiskFeatureHash，则只返回该 Risk 的直接处置信息
	if risk.RiskFeatureHash == "" {
		return GetSSARiskDisposalsOnly(db, riskId)
	}

	// 通过 TaskId 获取当前风险的扫描任务信息
	var currentTask schema.SyntaxFlowScanTask
	if err := db.Where("task_id = ?", risk.RuntimeId).First(&currentTask).Error; err != nil {
		// 如果找不到扫描任务，则只返回直接处置信息
		return GetSSARiskDisposalsOnly(db, riskId)
	}

	return getInheritedSSARiskDisposals(db, &risk, currentTask.ScanBatch)
}

// ssaRiskDisposalWithBatch carries the scan batch of one disposal so a single
// query can separate same-batch rows from historical ones.
type ssaRiskDisposalWithBatch struct {
	schema.SSARiskDisposals
	ScanBatch uint64
}

// querySSARiskDisposalsUpToBatch 查询指定 feature hash 在 currentBatch 及更早批次的处置。
func querySSARiskDisposalsUpToBatch(db *gorm.DB, featureHash string, currentBatch uint64) ([]ssaRiskDisposalWithBatch, error) {
	disposalTable := schema.TableSSARiskDisposals
	taskTable := schema.TableSyntaxFlowScanTask

	var rows []ssaRiskDisposalWithBatch
	if err := db.Table(disposalTable).
		Select(disposalTable+".*, "+taskTable+".scan_batch AS scan_batch").
		Joins("JOIN "+taskTable+" ON "+disposalTable+".task_id = "+taskTable+".task_id").
		Where(disposalTable+".risk_feature_hash = ? AND "+disposalTable+".deleted_at IS NULL AND "+taskTable+".scan_batch <= ?",
			featureHash, currentBatch).
		Order(taskTable + ".scan_batch DESC, " + disposalTable + ".updated_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// getInheritedSSARiskDisposals 按批次语义返回当前 Risk 可见的处置。
// 同批次只保留直接处置和精确同位置处置；更早批次按 feature hash 继承。
func getInheritedSSARiskDisposals(db *gorm.DB, risk *schema.SSARisk, currentBatch uint64) ([]schema.SSARiskDisposals, error) {
	rows, err := querySSARiskDisposalsUpToBatch(db, risk.RiskFeatureHash, currentBatch)
	if err != nil {
		return nil, utils.Errorf("GetSSARiskDisposalsWithInheritance failed: %v", err)
	}

	sameBatch := make([]schema.SSARiskDisposals, 0, len(rows))
	historical := make([]schema.SSARiskDisposals, 0, len(rows))
	for _, row := range rows {
		if currentBatch > 0 && row.ScanBatch == currentBatch {
			sameBatch = append(sameBatch, row.SSARiskDisposals)
		} else {
			historical = append(historical, row.SSARiskDisposals)
		}
	}
	if len(sameBatch) == 0 {
		// 没有批次号的历史任务（currentBatch == 0）也走这里，保持宽松继承。
		return historical, nil
	}

	riskIds := make([]int64, 0, len(sameBatch))
	seen := make(map[int64]struct{}, len(sameBatch))
	for _, disposal := range sameBatch {
		if disposal.SSARiskID == 0 {
			continue
		}
		if _, ok := seen[disposal.SSARiskID]; ok {
			continue
		}
		seen[disposal.SSARiskID] = struct{}{}
		riskIds = append(riskIds, disposal.SSARiskID)
	}

	locationById := make(map[int64]string, len(riskIds))
	if len(riskIds) > 0 {
		var risks []schema.SSARisk
		if err := db.New().Model(&schema.SSARisk{}).
			Select("id, code_source_url, code_range, program_name, line").
			Where("id IN (?)", riskIds).
			Find(&risks).Error; err != nil {
			return nil, utils.Errorf("GetSSARiskDisposalsWithInheritance failed to query disposal risks: %v", err)
		}
		for i := range risks {
			locationById[int64(risks[i].ID)] = risks[i].SourceLocation()
		}
	}

	targetLocation := risk.SourceLocation()
	result := make([]schema.SSARiskDisposals, 0, len(sameBatch)+len(historical))
	for _, disposal := range sameBatch {
		if disposal.SSARiskID == int64(risk.ID) {
			result = append(result, disposal)
			continue
		}
		// 没有行号的 Risk 没有位置身份，不能靠位置继承。
		if targetLocation == "" {
			continue
		}
		if locationById[disposal.SSARiskID] == targetLocation {
			result = append(result, disposal)
		}
	}
	return append(result, historical...), nil
}

func DeleteSSARiskDisposals(db *gorm.DB, req *ypb.DeleteSSARiskDisposalsRequest) (int64, error) {
	var toDelete []schema.SSARiskDisposals
	filteredDB := FilterSSARiskDisposals(db, req.GetFilter())
	if err := filteredDB.Find(&toDelete).Error; err != nil {
		return 0, utils.Errorf("DeleteSSARiskDisposals failed to query records: %v", err)
	}

	// 逐个删除记录，确保 AfterDelete 回调被触发
	var deletedCount int64
	for _, disposal := range toDelete {
		if err := db.Unscoped().Delete(&disposal).Error; err != nil {
			return deletedCount, utils.Errorf("DeleteSSARiskDisposals failed to delete record %d: %v", disposal.ID, err)
		}
		deletedCount++
	}

	return deletedCount, nil
}

// GetSSARiskDisposalsWithTaskInfo 获取包含扫描任务信息的处置数据，携带审计信息。
// 继承规则与 GetSSARiskDisposalsWithInheritance 相同。
func GetSSARiskDisposalsWithTaskInfo(db *gorm.DB, request *ypb.GetSSARiskDisposalRequest) ([]*ypb.SSARiskDisposalData, error) {
	if request == nil {
		return nil, utils.Error("GetSSARiskDisposalsWithTaskInfo failed: GetSSARiskDisposalRequest is nil")
	}

	riskId := request.GetRiskId()
	riskHash := request.GetRiskHash()

	var risk schema.SSARisk
	if riskHash != "" {
		if err := db.Where("hash= ?", riskHash).First(&risk).Error; err != nil {
			return nil, utils.Errorf("GetSSARiskDisposalsWithTaskInfo failed to query risk by  hash: %v", err)
		}
	} else if riskId != 0 {
		if err := db.Where(" id= ?", riskId).First(&risk).Error; err != nil {
			return nil, utils.Errorf("GetSSARiskDisposalsWithTaskInfo failed to query risk by id: %v", err)
		}
	} else {
		return nil, utils.Error("GetSSARiskDisposalsWithTaskInfo failed: both RiskId and RiskHash are empty")
	}

	queryRiskId := risk.ID
	if risk.RiskFeatureHash == "" {
		return getDirectDisposalsWithTaskInfo(db, queryRiskId)
	}

	var currentTask schema.SyntaxFlowScanTask
	if err := db.Where("task_id = ?", risk.RuntimeId).First(&currentTask).Error; err != nil {
		return getDirectDisposalsWithTaskInfo(db, queryRiskId)
	}

	disposals, err := getInheritedSSARiskDisposals(db, &risk, currentTask.ScanBatch)
	if err != nil {
		return nil, utils.Errorf("GetSSARiskDisposalsWithTaskInfo failed: %v", err)
	}
	return convertDisposalsToGRPCModel(db, disposals)
}

// getDirectDisposalsWithTaskInfo 获取直接处置信息，不使用审计携带
func getDirectDisposalsWithTaskInfo(db *gorm.DB, riskId uint) ([]*ypb.SSARiskDisposalData, error) {
	var disposals []schema.SSARiskDisposals
	if err := db.Where("ssa_risk_id = ?", riskId).
		Order("updated_at DESC").
		Find(&disposals).Error; err != nil {
		return nil, utils.Errorf("getDirectDisposalsWithTaskInfo failed: %v", err)
	}

	return convertDisposalsToGRPCModel(db, disposals)
}

func UpdateSSARiskDisposals(db *gorm.DB, req *ypb.UpdateSSARiskDisposalsRequest) ([]schema.SSARiskDisposals, error) {
	var toUpdate []schema.SSARiskDisposals
	err := utils.GormTransaction(db, func(tx *gorm.DB) error {
		filteredDB := FilterSSARiskDisposals(tx, req.GetFilter())
		var existResult []schema.SSARiskDisposals
		if err := filteredDB.Find(&existResult).Error; err != nil {
			return utils.Errorf("UpdateSSARiskDisposals failed: %v", err)
		}
		toUpdate = lo.Map(existResult, func(item schema.SSARiskDisposals, index int) schema.SSARiskDisposals {
			item.Status = req.GetStatus()
			item.Comment = req.GetComment()
			return item
		})
		tx = tx.Model(&schema.SSARiskDisposals{})
		for _, disposal := range toUpdate {
			if err := tx.Save(&disposal).Error; err != nil {
				return utils.Errorf("UpdateSSARiskDisposals failed during save: %v", err)
			}
		}
		return nil
	})
	return toUpdate, err
}

func convertDisposalsToGRPCModel(db *gorm.DB, disposals []schema.SSARiskDisposals) ([]*ypb.SSARiskDisposalData, error) {
	var result []*ypb.SSARiskDisposalData
	for _, disposal := range disposals {
		taskName := GetFormattedTaskName(db, disposal.TaskId)
		result = append(result, &ypb.SSARiskDisposalData{
			Id:        int64(disposal.ID),
			CreatedAt: disposal.CreatedAt.Unix(),
			UpdatedAt: disposal.UpdatedAt.Unix(),
			RiskId:    disposal.SSARiskID,
			Status:    disposal.Status,
			Comment:   disposal.Comment,
			TaskName:  taskName,
		})
	}
	return result, nil
}
