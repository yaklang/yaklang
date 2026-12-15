package yakit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"sync"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const (
	WebFuzzerIdentityKey = "web-fuzzer-workspace/project"
	WebFuzzerSnapshotKey = "web-fuzzer-workspace/snapshot"
	webFuzzerRevisionKey = "web-fuzzer-workspace/revision"
	WebFuzzerSequenceKey = "fuzzer_sequence_cache"
	// A local RPC may reach the engine after the workspace snapshot's project changed.
	WebFuzzerProjectHeader = "x-yak-web-fuzzer-project"
)

// The database lock only covers storage. Never wait for the renderer while holding it.
var workspaceStorage struct {
	sync.Mutex
	owner              *WorkspaceHandoff
	interactiveServers int
}

var ErrWorkspaceEditorUnavailable = errors.New("workspace editor unavailable")

// An engine can host multiple MCP endpoints. A second endpoint cannot bypass
// an interactive session's handoff while its editor reconnects.
func RequireWebFuzzerEditor() func() {
	workspaceStorage.Lock()
	workspaceStorage.interactiveServers++
	workspaceStorage.Unlock()
	return func() {
		workspaceStorage.Lock()
		workspaceStorage.interactiveServers--
		workspaceStorage.Unlock()
	}
}

// Serialize older standalone UI saves with acquisition of the write lease.
func BeginWebFuzzerManualSave(db *gorm.DB) (func(), error) {
	workspaceStorage.Lock()
	if owner := workspaceStorage.owner; owner != nil && owner.frame.ProjectID == WebFuzzerProjectID(db) {
		workspaceStorage.Unlock()
		return nil, fmt.Errorf("Web Fuzzer workspace is being updated")
	}
	return workspaceStorage.Unlock, nil
}

type WebFuzzerSnapshot struct {
	ProjectID string `json:"projectId"`
	Revision  string `json:"workspaceRevision"`
	ChangedBy string `json:"changedBy"`
	Cache     string `json:"cache"`
	Sequence  string `json:"sequence"`
}

type workspaceVersion struct {
	Number uint64
	Source string
}

type WebFuzzerConflict struct{ Current WebFuzzerSnapshot }

func (e *WebFuzzerConflict) Error() string {
	return "WORKSPACE_CHANGED: read the workspace again before editing"
}

var workspaceEngineID = uuid.NewString()

// A reopened project must invalidate both outstanding UI frames and MCP tokens.
func WebFuzzerProjectID(db *gorm.DB) string {
	binding := consts.CaptureProjectDatabaseBinding()
	binding.Database = db
	return WebFuzzerBindingID(binding)
}

func WebFuzzerBindingID(binding consts.ProjectDatabaseBinding) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s/%p/%d", workspaceEngineID, binding.Database.DB(), binding.Generation)))
	return fmt.Sprintf("%x", digest[:10])
}

func workspaceValue(tx *gorm.DB, key string) (string, error) {
	row, err := GetProjectKeyModel(tx, key)
	if gorm.IsRecordNotFoundError(err) {
		return "", nil
	}
	if err != nil || row.Value == "" {
		return "", err
	}
	return strconv.Unquote(row.Value)
}

func workspaceState(tx *gorm.DB, projectID string) (WebFuzzerSnapshot, workspaceVersion, error) {
	var version workspaceVersion
	state := WebFuzzerSnapshot{ProjectID: projectID}
	raw, err := workspaceValue(tx, webFuzzerRevisionKey)
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &version)
	}
	if err != nil {
		return state, version, err
	}
	state.Revision = projectID + "/" + strconv.FormatUint(version.Number, 10)
	state.ChangedBy = version.Source
	state.Cache, err = workspaceValue(tx, WebFuzzerCacheProjectKey)
	return state, version, err
}

func ReadWebFuzzerSnapshot(db *gorm.DB, includeSequence bool) (WebFuzzerSnapshot, error) {
	if db == nil {
		return WebFuzzerSnapshot{}, fmt.Errorf("project database unavailable")
	}
	project := WebFuzzerProjectID(db)
	tx := db.Begin()
	if tx.Error != nil {
		return WebFuzzerSnapshot{}, tx.Error
	}
	defer tx.Rollback()
	state, _, err := workspaceState(tx, project)
	if err == nil && includeSequence {
		state.Sequence, err = workspaceValue(tx, WebFuzzerSequenceKey)
	}
	return state, err
}

type WebFuzzerChange struct {
	Base    *WebFuzzerSnapshot
	Cache   string
	Changed []*ypb.FuzzerConfig
	Deleted []string
	NewIDs  []string
}

// The editor expands omitted defaults and serializes a flat cache in display
// order. Compare effective values without rewriting either side's stored JSON.
func workspaceContent(raw string) ([]map[string]any, error) {
	var nodes []map[string]any
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
			return nil, err
		}
	}
	for _, node := range nodes {
		delete(node, "expand")
		id, _ := node["id"].(string)
		if WebFuzzerConfigTypeForID(id) == WebFuzzerConfigTypePageGroup {
			// Groups have no editor. Yakit may serialize a placeholder request.
			delete(node, "pageParams")
			continue
		}
		params, _ := node["pageParams"].(map[string]any)
		for _, key := range []string{"requestHeadersHidden", "responseHeadersHidden", "previewRequestHeadersHidden", "previewResponseHeadersHidden", "lastSelectedHistory", "groupId"} {
			delete(params, key)
		}
		// Match defaultAdvancedConfigValue and getFuzzerProcessedCacheData in Yakit.
		for _, key := range []string{"proxy", "matchers", "extractors"} {
			if items, ok := params[key].([]any); ok && len(items) == 0 {
				delete(params, key)
			}
		}
		for _, key := range []string{"repeatTimes", "minDelaySeconds", "maxDelaySeconds"} {
			if params[key] == float64(0) {
				delete(params, key)
			}
		}
		for _, key := range []string{"actualHost", "hotPatchCode"} {
			if params[key] == "" {
				delete(params, key)
			}
		}
		if params["concurrent"] == float64(20) {
			delete(params, "concurrent")
		}
	}
	// Preserve relative order for ties. A real drag changes groupId or sortFieId.
	sort.SliceStable(nodes, func(i, j int) bool {
		left, _ := nodes[i]["groupId"].(string)
		right, _ := nodes[j]["groupId"].(string)
		if left != right {
			return left < right
		}
		x, _ := nodes[i]["sortFieId"].(float64)
		y, _ := nodes[j]["sortFieId"].(float64)
		return x < y
	})
	return nodes, nil
}

func sameWorkspaceContent(a, b string) bool {
	if a == b {
		return true
	}
	left, err := workspaceContent(a)
	if err != nil {
		return false
	}
	right, err := workspaceContent(b)
	return err == nil && reflect.DeepEqual(left, right)
}

func SaveWebFuzzerLiveCache(db *gorm.DB, raw string) error {
	_, err := CommitWebFuzzerWorkspace(context.Background(), db, WebFuzzerChange{Cache: raw})
	return err
}

// Commit the saved configs, live cache, sequence pruning and version in one transaction.
// A non-nil Base denotes an MCP mutation built from a previously read snapshot.
func CommitWebFuzzerWorkspace(ctx context.Context, db *gorm.DB, edit WebFuzzerChange) (string, error) {
	return commitWorkspaceEdit(ctx, db, edit.Base, edit.applyTabs)
}

func (edit WebFuzzerChange) applyTabs(tx *gorm.DB, current WebFuzzerSnapshot) (bool, error) {
	var err error
	if len(edit.NewIDs) > 0 {
		var existing schema.WebFuzzerConfig
		err = tx.Where("page_id IN (?)", edit.NewIDs).First(&existing).Error
		if err == nil {
			return false, fmt.Errorf("web fuzzer id %q already exists in saved configurations; create with a new ID", existing.PageId)
		}
		if !gorm.IsRecordNotFoundError(err) {
			return false, err
		}
	}
	for _, cfg := range edit.Changed {
		_, err = CreateOrUpdateWebFuzzerConfig(tx, &schema.WebFuzzerConfig{PageId: cfg.PageId, Type: cfg.Type, Config: cfg.Config})
		if err != nil {
			return false, err
		}
	}
	if len(edit.Deleted) > 0 {
		if _, err = DeleteWebFuzzerConfig(tx, edit.Deleted, false); err != nil {
			return false, err
		}
	}
	if err = saveWebFuzzerLiveCache(tx, edit.Cache, current.Cache); err != nil {
		return false, fmt.Errorf("failed to save web fuzzer cache: %w", err)
	}
	saved, err := workspaceValue(tx, WebFuzzerCacheProjectKey)
	if err != nil {
		return false, err
	}
	return !sameWorkspaceContent(saved, current.Cache), nil
}

// Sequence-only edits participate in the workspace revision and handoff without
// rewriting tab configurations. A nil base denotes an editor save.
func SaveWebFuzzerSequence(ctx context.Context, db *gorm.DB, base *WebFuzzerSnapshot, value string, ttl int) (string, error) {
	return commitWorkspaceEdit(ctx, db, base, func(tx *gorm.DB, current WebFuzzerSnapshot) (bool, error) {
		old, err := workspaceValue(tx, WebFuzzerSequenceKey)
		if err != nil {
			return false, err
		}
		if base != nil && old != base.Sequence {
			return false, &WebFuzzerConflict{Current: current}
		}
		if ttl > 0 {
			err = SetProjectKeyWithTTL(tx, WebFuzzerSequenceKey, value, ttl)
		} else {
			err = SetProjectKey(tx, WebFuzzerSequenceKey, value)
		}
		return !sameSequenceContent(old, value), err
	})
}

// An editor can resave an empty list or change JSON field order on reload.
func sameSequenceContent(a, b string) bool {
	if a == b {
		return true
	}
	decode := func(raw string) ([]any, error) {
		items := []any{}
		if raw == "" {
			return items, nil
		}
		err := json.Unmarshal([]byte(raw), &items)
		return items, err
	}
	left, err := decode(a)
	if err != nil {
		return false
	}
	right, err := decode(b)
	return err == nil && reflect.DeepEqual(left, right)
}

func commitWorkspaceEdit(ctx context.Context, db *gorm.DB, base *WebFuzzerSnapshot, apply func(*gorm.DB, WebFuzzerSnapshot) (bool, error)) (string, error) {
	if db == nil {
		return "", fmt.Errorf("project database unavailable")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if base == nil {
		release, err := BeginWebFuzzerManualSave(db)
		if err != nil {
			return "", err
		}
		defer release()
	} else {
		workspaceStorage.Lock()
		defer workspaceStorage.Unlock()
		if op := workspaceStorage.owner; op != nil {
			select {
			case <-op.peer.done:
				return "", ErrWorkspaceEditorUnavailable
			default:
			}
		} else if workspaceStorage.interactiveServers > 0 || WebFuzzerEditorConnected() {
			// The editor may have attached after Prepare observed no subscribers.
			return "", ErrWorkspaceEditorUnavailable
		}
	}
	project := WebFuzzerProjectID(db)
	tx := db.Begin()
	if tx.Error != nil {
		return "", tx.Error
	}
	defer tx.Rollback()
	current, version, err := workspaceState(tx, project)
	if err != nil {
		return "", err
	}
	if base != nil && (base.Revision != current.Revision || base.Cache != current.Cache) {
		return "", &WebFuzzerConflict{Current: current}
	}
	changed, err := apply(tx, current)
	if err != nil {
		return "", err
	}
	if changed {
		version.Number++
		version.Source = "user"
		if base != nil {
			version.Source = "mcp"
		}
		encoded, err := json.Marshal(version)
		if err != nil {
			return "", err
		}
		if err = SetProjectKey(tx, webFuzzerRevisionKey, string(encoded)); err != nil {
			return "", err
		}
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if project != WebFuzzerProjectID(db) {
		return "", fmt.Errorf("project changed during workspace update")
	}
	if err = tx.Commit().Error; err != nil {
		return "", err
	}
	return project + "/" + strconv.FormatUint(version.Number, 10), nil
}
