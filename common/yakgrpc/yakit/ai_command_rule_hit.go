package yakit

import (
	"strings"

	"github.com/yaklang/gorm"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func filterAICommandRuleHits(db *gorm.DB, filter *ypb.QueryAICommandRuleHitRequest) *gorm.DB {
	db = db.Model(&schema.AICommandRuleHit{})
	if filter == nil {
		return db
	}
	if sessionID := strings.TrimSpace(filter.GetSessionID()); sessionID != "" {
		db = db.Where("session_id = ?", sessionID)
	}
	db = bizhelper.ExactQueryStringArrayOr(db, "action", filter.GetAction())
	db = bizhelper.ExactQueryStringArrayOr(db, "source", filter.GetSource())
	if keyword := strings.TrimSpace(filter.GetKeyword()); keyword != "" {
		like := "%" + keyword + "%"
		// Command text is not persisted or searchable; only rule metadata is.
		db = db.Where("rule_name LIKE ? OR rule_title LIKE ?", like, like)
	}
	return db
}

func QueryAICommandRuleHitPaging(db *gorm.DB, filter *ypb.QueryAICommandRuleHitRequest, paging *ypb.Paging) (*bizhelper.Paginator, []*schema.AICommandRuleHit, error) {
	if db == nil {
		return nil, nil, utils.Errorf("database is nil")
	}
	if paging == nil {
		paging = &ypb.Paging{Page: 1, Limit: 30, OrderBy: "created_at", Order: "desc"}
	}
	db = filterAICommandRuleHits(db, filter)
	db = bizhelper.OrderByPaging(db, paging)
	records := make([]*schema.AICommandRuleHit, 0)
	pag, db := bizhelper.YakitPagingQuery(db, paging, &records)
	if db.Error != nil {
		return nil, nil, utils.Errorf("paging command rule hits failed: %s", db.Error)
	}
	for _, record := range records {
		// Audit rows must never expose raw command text. Clearing here also
		// scrubs legacy rows written before raw persistence was removed.
		record.Command = ""
	}
	return pag, records, nil
}
