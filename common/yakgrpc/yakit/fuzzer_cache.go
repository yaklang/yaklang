package yakit

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/gorm"
)

// SaveWebFuzzerLiveCache saves one snapshot and removes obsolete sequence
// references. Manual editing and MCP automation are separate workflows; this
// function does not detect or merge concurrent edits.
func SaveWebFuzzerLiveCache(db *gorm.DB, raw string) error {
	value, repaired, err := NormalizeWebFuzzerLiveCache(raw)
	if err != nil {
		return err
	}
	value, members, err := removeEmptyWebFuzzerGroups(value)
	if err != nil {
		return err
	}
	tx := db.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback()
	oldValue := GetProjectKey(tx, WebFuzzerCacheProjectKey)
	backups := []string{}
	if repaired {
		backups = append(backups, raw)
	}
	if _, oldRepaired, normalizeErr := NormalizeWebFuzzerLiveCache(oldValue); normalizeErr != nil || oldRepaired {
		backups = append(backups, oldValue)
	}
	for _, backup := range backups {
		key := fmt.Sprintf("fuzzer-list-cache-recovery:%x", sha256.Sum256([]byte(backup)))
		if err := SetProjectKey(tx, key, backup); err != nil {
			return err
		}
	}
	if err := SetProjectKey(tx, WebFuzzerCacheProjectKey, value); err != nil {
		return err
	}
	if err := pruneWebFuzzerSequence(tx, members); err != nil {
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
