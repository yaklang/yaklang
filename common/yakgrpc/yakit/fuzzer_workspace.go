package yakit

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var ErrWebFuzzerWorkspaceConflict = errors.New("WEB_FUZZER_WORKSPACE_CONFLICT: reload the workspace before retrying")

var webFuzzerWorkspaceProcessID = uuid.NewString()

// Tokens are scoped to an open project DB, so a delayed save cannot write to
// another project with identical contents. They require no schema or KV changes.
func webFuzzerCacheToken(db *gorm.DB, stored string) string {
	return fmt.Sprintf("%x:%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%p", webFuzzerWorkspaceProcessID, db.DB()))), sha256.Sum256([]byte(stored)))
}

func readWebFuzzerCache(db *gorm.DB) (*schema.ProjectGeneralStorage, string, error) {
	row, err := GetProjectKeyModel(db, WebFuzzerCacheProjectKey)
	if gorm.IsRecordNotFoundError(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	value, err := strconv.Unquote(row.Value)
	if err != nil {
		value = row.Value
	}
	return row, value, nil
}

func ReadWebFuzzerWorkspace(db *gorm.DB, ifValueHash ...string) (value, token string, err error) {
	_, raw, err := readWebFuzzerCache(db)
	if err != nil {
		return "", "", err
	}
	token = webFuzzerCacheToken(db, raw)
	if len(ifValueHash) > 0 && ifValueHash[0] != "" && ifValueHash[0] == token {
		return "", token, nil
	}
	value, _, err = NormalizeWebFuzzerLiveCache(raw)
	if err == nil && strings.TrimSpace(value) != "" {
		value, _, err = removeEmptyWebFuzzerGroups(value)
	}
	return value, token, err
}

// CommitWebFuzzerWorkspace is the shared commit point for frontend snapshots
// and MCP mutations. The old cache, config and sequence formats are unchanged.
// The conditional SQL write is first in the transaction: a stale writer fails
// before it can alter saved configs or sequence membership.
func CommitWebFuzzerWorkspace(db *gorm.DB, expectedToken, raw string, changed []*ypb.FuzzerConfig, deleted []string) error {
	value, repaired, err := NormalizeWebFuzzerLiveCache(raw)
	if err != nil {
		return err
	}
	value, members, err := removeEmptyWebFuzzerGroups(value)
	if err != nil {
		return err
	}
	previous, oldValue, err := readWebFuzzerCache(db)
	if err != nil {
		return err
	}
	if expectedToken != "" && expectedToken != webFuzzerCacheToken(db, oldValue) {
		return ErrWebFuzzerWorkspaceConflict
	}
	tx := db.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback()
	if previous == nil {
		err = tx.Create(&schema.ProjectGeneralStorage{Key: strconv.Quote(WebFuzzerCacheProjectKey), Value: strconv.Quote(value)}).Error
		if err != nil {
			return fmt.Errorf("%w: %v", ErrWebFuzzerWorkspaceConflict, err)
		}
	} else {
		result := tx.Model(&schema.ProjectGeneralStorage{}).Where("id = ? AND value = ?", previous.ID, previous.Value).
			Updates(map[string]any{"value": strconv.Quote(value), "updated_at": time.Now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrWebFuzzerWorkspaceConflict
		}
	}
	// Keep the exact conflicting input recoverable without introducing a table.
	backups := []string{}
	if repaired {
		backups = append(backups, raw)
	}
	if _, oldRepaired, normalizeErr := NormalizeWebFuzzerLiveCache(oldValue); normalizeErr != nil || oldRepaired {
		backups = append(backups, oldValue)
	}
	for _, backup := range backups {
		backupKey := fmt.Sprintf("fuzzer-list-cache-recovery:%x", sha256.Sum256([]byte(backup)))
		if err = SetProjectKey(tx, backupKey, backup); err != nil {
			return err
		}
	}
	deletedSet := make(map[string]bool, len(deleted))
	for _, id := range deleted {
		deletedSet[id] = true
	}
	var oldNodes []struct{ ID string }
	_ = json.Unmarshal([]byte(oldValue), &oldNodes)
	oldIDs := make(map[string]bool, len(oldNodes))
	for _, node := range oldNodes {
		oldIDs[node.ID] = true
	}
	for _, config := range changed {
		if config == nil || deletedSet[config.PageId] {
			continue
		}
		if !oldIDs[config.PageId] {
			var existing schema.WebFuzzerConfig
			lookup := tx.Where("page_id = ?", config.PageId).First(&existing)
			if lookup.Error == nil {
				return fmt.Errorf("web fuzzer id %q already exists in saved configurations; create with a new ID", config.PageId)
			}
			if !gorm.IsRecordNotFoundError(lookup.Error) {
				return lookup.Error
			}
		}
		if _, err = CreateOrUpdateWebFuzzerConfig(tx, &schema.WebFuzzerConfig{PageId: config.PageId, Type: config.Type, Config: config.Config}); err != nil {
			return err
		}
	}
	if len(deleted) > 0 {
		if _, err = DeleteWebFuzzerConfig(tx, deleted, false); err != nil {
			return err
		}
	}
	if err = pruneWebFuzzerSequence(tx, members); err != nil {
		return err
	}
	return tx.Commit().Error
}

// The legacy wire format has no discriminator. Keep this inference at the
// storage boundary; consumers use FuzzerConfig.Type or an explicit kind.
func WebFuzzerConfigTypeForID(id string) string {
	if strings.HasSuffix(id, "group") {
		return WebFuzzerConfigTypePageGroup
	}
	return WebFuzzerConfigTypePage
}

func removeEmptyWebFuzzerGroups(raw string) (string, map[string]string, error) {
	var nodes []json.RawMessage
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
		raw = "[]"
	}
	if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
		return "", nil, err
	}
	members := make(map[string]string)
	counts := make(map[string]int)
	for _, node := range nodes {
		var identity struct{ ID, GroupID string }
		if err := json.Unmarshal(node, &identity); err != nil {
			return "", nil, err
		}
		if WebFuzzerConfigTypeForID(identity.ID) == WebFuzzerConfigTypePage {
			members[identity.ID] = identity.GroupID
			counts[identity.GroupID]++
		}
	}
	kept := make([]json.RawMessage, 0, len(nodes))
	for _, node := range nodes {
		var identity struct{ ID string }
		_ = json.Unmarshal(node, &identity)
		if WebFuzzerConfigTypeForID(identity.ID) == WebFuzzerConfigTypePageGroup && counts[identity.ID] == 0 {
			continue
		}
		kept = append(kept, node)
	}
	if len(kept) == len(nodes) {
		return raw, members, nil
	}
	encoded, err := json.Marshal(kept)
	return string(encoded), members, err
}

func pruneWebFuzzerSequence(db *gorm.DB, members map[string]string) error {
	const key = "fuzzer_sequence_cache"
	row, err := GetProjectKeyModel(db, key)
	if gorm.IsRecordNotFoundError(err) {
		return nil
	}
	if err != nil {
		return err
	}
	raw, err := strconv.Unquote(row.Value)
	if err != nil || strings.TrimSpace(raw) == "" {
		return err
	}
	var groups []map[string]json.RawMessage
	if err = json.Unmarshal([]byte(raw), &groups); err != nil {
		return fmt.Errorf("invalid Web Fuzzer sequence cache: %w", err)
	}
	liveGroups := make(map[string]bool)
	for _, groupID := range members {
		liveGroups[groupID] = true
	}
	kept := make([]map[string]json.RawMessage, 0, len(groups))
	dirty := false
	for _, group := range groups {
		var groupID string
		if err = json.Unmarshal(group["groupId"], &groupID); err != nil {
			return err
		}
		if !liveGroups[groupID] {
			dirty = true
			continue
		}
		var steps []json.RawMessage
		if err = json.Unmarshal(group["cacheData"], &steps); err != nil {
			return err
		}
		valid := make([]json.RawMessage, 0, len(steps))
		for _, step := range steps {
			var ref struct{ PageID string }
			if err = json.Unmarshal(step, &ref); err != nil {
				return err
			}
			if ref.PageID == "" || members[ref.PageID] == groupID {
				valid = append(valid, step)
			} else {
				dirty = true
			}
		}
		group["cacheData"], _ = json.Marshal(valid)
		kept = append(kept, group)
	}
	if !dirty {
		return nil
	}
	encoded, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return SetProjectKey(db, key, string(encoded))
}

// A delayed frontend sequence save must not reintroduce references removed by
// a workspace mutation. Acquire the SQLite writer before reading membership.
func SaveWebFuzzerSequence(db *gorm.DB, raw string) error {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
		raw = "[]"
	}
	tx := db.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback()
	if err := tx.Exec("UPDATE project_general_storages SET updated_at = updated_at WHERE key = ?", strconv.Quote(WebFuzzerCacheProjectKey)).Error; err != nil {
		return err
	}
	_, value, err := readWebFuzzerCache(tx)
	if err != nil {
		return err
	}
	_, members, err := removeEmptyWebFuzzerGroups(value)
	if err != nil {
		return err
	}
	if err := SetProjectKey(tx, "fuzzer_sequence_cache", raw); err != nil {
		return err
	}
	if err := pruneWebFuzzerSequence(tx, members); err != nil {
		return err
	}
	return tx.Commit().Error
}
