package yakit

import (
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func normalizeAISessionFilterStrings(vals []string) []string {
	seen := make(map[string]struct{}, len(vals))
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// applyAISessionSourceFilter matches source values. Empty string in the filter
// also matches legacy rows where source was never set (NULL in DB).
func applyAISessionSourceFilter(db *gorm.DB, sources []string) *gorm.DB {
	sources = normalizeAISessionFilterStrings(sources)
	if len(sources) == 0 {
		return db
	}

	includeEmpty := false
	nonEmpty := make([]string, 0, len(sources))
	for _, s := range sources {
		if s == "" {
			includeEmpty = true
			continue
		}
		nonEmpty = append(nonEmpty, s)
	}

	switch {
	case includeEmpty && len(nonEmpty) == 0:
		return db.Where("source IS NULL OR source = ?", "")
	case includeEmpty:
		return db.Where("(source IS NULL OR source = ?) OR source IN (?)", "", nonEmpty)
	default:
		return bizhelper.ExactQueryStringArrayOr(db, "source", sources)
	}
}

// applyAISessionPlatformFilter matches IM platform values stored inside the
// ai_sessions_v1.im_source JSON column. The JSON is written by protojson
// (camelCase field names), so the platform is stored as `"platform":"feishu"`.
// We use LIKE to stay compatible with both SQLite (no JSON1 guarantee) and
// MySQL. Platform values come from notify.Platform constants (feishu /
// dingtalk) but are normalized here to lower case to be safe.
func applyAISessionPlatformFilter(db *gorm.DB, platforms []string) *gorm.DB {
	platforms = normalizeAISessionFilterStrings(platforms)
	if len(platforms) == 0 {
		return db
	}

	seen := make(map[string]struct{}, len(platforms))
	wheres := make([]string, 0, len(platforms))
	args := make([]any, 0, len(platforms))
	for _, p := range platforms {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		wheres = append(wheres, "im_source LIKE ?")
		args = append(args, fmt.Sprintf(`%%"platform":"%s"%%`, p))
	}
	if len(wheres) == 0 {
		return db
	}
	return db.Where(strings.Join(wheres, " OR "), args...)
}

// normalizeAISessionWorkSpaceIDs drops non-positive ids and de-duplicates the
// remainder so an all-invalid filter cannot pass the "at least one filter
// condition is required" guard as a non-empty but ineffective condition.
func normalizeAISessionWorkSpaceIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// applyAISessionWorkSpaceFilter matches the AI workspace bound when a session
// started. The binding lives in ai_sessions_v1.start_params as protojson, and
// protojson stores int64 as a quoted string, i.e. `"workSpaceId":"<id>"`. We
// use LIKE for the same reason the im_source platform filter uses it (no schema
// migration, portable across SQLite and MySQL). The quoted match keeps id 3
// from matching 13 / 30 / 31. Legacy/unbound sessions never match because their
// start_params does not carry the field.
func applyAISessionWorkSpaceFilter(db *gorm.DB, workSpaceIDs []int64) *gorm.DB {
	workSpaceIDs = normalizeAISessionWorkSpaceIDs(workSpaceIDs)
	if len(workSpaceIDs) == 0 {
		return db
	}

	wheres := make([]string, 0, len(workSpaceIDs))
	args := make([]any, 0, len(workSpaceIDs))
	for _, id := range workSpaceIDs {
		wheres = append(wheres, "start_params LIKE ?")
		args = append(args, fmt.Sprintf(`%%"workSpaceId":"%d"%%`, id))
	}
	return db.Where(strings.Join(wheres, " OR "), args...)
}

func FilterAISessionMeta(db *gorm.DB, filter *ypb.AISessionFilter) *gorm.DB {
	db = db.Model(&schema.AISession{})
	if filter == nil {
		return db
	}

	db = bizhelper.ExactQueryStringArrayOr(db, "session_id", filter.GetSessionID())
	if filter.GetKeyword() != "" {
		db = bizhelper.FuzzSearchWithStringArrayOrEx(db, []string{"session_id", "title"}, []string{filter.GetKeyword()}, false)
	}
	if len(filter.GetSource()) > 0 {
		db = applyAISessionSourceFilter(db, filter.GetSource())
	}
	if len(filter.GetPlatform()) > 0 {
		db = applyAISessionPlatformFilter(db, filter.GetPlatform())
	}
	return db
}

func QueryAISessionMetaPaging(db *gorm.DB, filter *ypb.AISessionFilter, paging *ypb.Paging) (*bizhelper.Paginator, []*schema.AISession, error) {
	if db == nil {
		return nil, nil, utils.Errorf("database is nil")
	}
	if paging == nil {
		paging = &ypb.Paging{
			Page:    1,
			Limit:   30,
			OrderBy: "updated_at",
			Order:   "desc",
		}
	}

	db = FilterAISessionMeta(db, filter)
	db = bizhelper.OrderByPaging(db, paging)

	records := make([]*schema.AISession, 0)
	pag, db := bizhelper.YakitPagingQuery(db, paging, &records)
	if db.Error != nil {
		return nil, nil, utils.Errorf("paging failed: %s", db.Error)
	}
	return pag, records, nil
}

func QueryAllAISessionMetaOrderByUpdated(db *gorm.DB) ([]*schema.AISession, error) {
	if db == nil {
		return nil, utils.Errorf("database is nil")
	}

	records := make([]*schema.AISession, 0)
	if err := db.Model(&schema.AISession{}).Order("updated_at desc").Find(&records).Error; err != nil {
		return nil, err
	}
	return records, nil
}

func QueryAISessionIDsForDelete(db *gorm.DB, filter *ypb.DeleteAISessionFilter, deleteAll bool) ([]string, error) {
	if db == nil {
		return nil, utils.Errorf("database is nil")
	}

	query := db.Model(&schema.AISession{})
	if !deleteAll {
		if filter == nil {
			return nil, utils.Errorf("filter is required unless delete_all is true")
		}

		sessionIDs := make([]string, 0, len(filter.GetSessionID()))
		seen := make(map[string]struct{}, len(filter.GetSessionID()))
		for _, sid := range filter.GetSessionID() {
			sid = strings.TrimSpace(sid)
			if sid == "" {
				continue
			}
			if _, ok := seen[sid]; ok {
				continue
			}
			seen[sid] = struct{}{}
			sessionIDs = append(sessionIDs, sid)
		}
		query = bizhelper.ExactQueryStringArrayOr(query, "session_id", sessionIDs)
		if filter.GetAfterTimestamp() > 0 {
			query = query.Where("updated_at > ?", time.Unix(filter.GetAfterTimestamp(), 0))
		}
		if filter.GetBeforeTimestamp() > 0 {
			query = query.Where("updated_at < ?", time.Unix(filter.GetBeforeTimestamp(), 0))
		}
		sources := normalizeAISessionFilterStrings(filter.GetSource())
		if len(filter.GetSource()) > 0 {
			query = applyAISessionSourceFilter(query, filter.GetSource())
		}
		platforms := normalizeAISessionFilterStrings(filter.GetPlatform())
		if len(filter.GetPlatform()) > 0 {
			query = applyAISessionPlatformFilter(query, filter.GetPlatform())
		}
		workSpaceIDs := normalizeAISessionWorkSpaceIDs(filter.GetWorkSpaceId())
		if len(workSpaceIDs) > 0 {
			query = applyAISessionWorkSpaceFilter(query, workSpaceIDs)
		}
		if len(sessionIDs) == 0 && filter.GetAfterTimestamp() <= 0 && filter.GetBeforeTimestamp() <= 0 && len(sources) == 0 && len(platforms) == 0 && len(workSpaceIDs) == 0 {
			return nil, utils.Errorf("at least one filter condition is required")
		}
	}

	var sessionIDs []string
	if err := query.Pluck("session_id", &sessionIDs).Error; err != nil {
		return nil, err
	}
	return sessionIDs, nil
}
