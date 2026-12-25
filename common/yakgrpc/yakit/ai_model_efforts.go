package yakit

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// ModelEffortCapability is local learned model metadata (analogous to
// AIModelContext), persisted per (provider connection, modelName) in
// GeneralStorage without polluting the AIModelConfig protobuf schema.
type ModelEffortCapability struct {
	Probed           bool     `json:"probed"`
	SupportedEfforts []string `json:"supported_efforts,omitempty"`
}

func (c ModelEffortCapability) normalized() ModelEffortCapability {
	return ModelEffortCapability{
		Probed:           c.Probed,
		SupportedEfforts: aispec.NormalizeSupportedEfforts(c.SupportedEfforts),
	}
}

func (c ModelEffortCapability) equal(other ModelEffortCapability) bool {
	a, b := c.normalized(), other.normalized()
	return a.Probed == b.Probed && slices.Equal(a.SupportedEfforts, b.SupportedEfforts)
}

type effortMemCacheBucketKey struct {
	db            *gorm.DB
	connectionKey string
}

var (
	modelEffortPersistMu sync.Mutex
	modelEffortCacheMu   sync.RWMutex
	modelEffortCache     = make(map[effortMemCacheBucketKey]map[string]ModelEffortCapability)
)

// ClearModelEffortCapabilityCache clears the in-memory effort capability mirror
// cache. Primarily used in tests.
func ClearModelEffortCapabilityCache() {
	modelEffortPersistMu.Lock()
	defer modelEffortPersistMu.Unlock()
	modelEffortCacheMu.Lock()
	modelEffortCache = make(map[effortMemCacheBucketKey]map[string]ModelEffortCapability)
	modelEffortCacheMu.Unlock()
}

// ModelEffortConnectionKey hashes the canonicalized upstream connection
// identity. Equivalent Domain-only and migrated BaseURL forms, empty vs
// "chat_completions" APIType, trailing slashes, and header-name casing all
// resolve to the same bucket, while desired reasoning/sampling parameters are
// excluded so changing effort levels reuses the stored capability record.
func ModelEffortConnectionKey(provider *ypb.ThirdPartyApplicationConfig) string {
	if provider == nil {
		return ""
	}
	typ := strings.ToLower(strings.TrimSpace(provider.GetType()))
	if typ == "" {
		return ""
	}
	if typ == "yak-script" {
		raw, _ := json.Marshal(struct{ Type, Script string }{typ, provider.GetScript()})
		return fmt.Sprintf("ai-model-efforts:%x", sha256.Sum256(raw))
	}

	apiType := strings.ToLower(strings.TrimSpace(provider.GetAPIType()))
	if apiType == "" {
		apiType = "chat_completions"
	}
	rootURL, defaultURI := aiProviderDefaultEndpoint(typ)
	resolvedTarget := strings.TrimRight(strings.TrimSpace(aispec.GetBaseURLFromConfig(&aispec.AIConfig{
		Type:           typ,
		BaseURL:        strings.TrimSpace(provider.GetBaseURL()),
		Endpoint:       strings.TrimSpace(provider.GetEndpoint()),
		EnableEndpoint: provider.GetEnableEndpoint(),
		Domain:         strings.TrimSpace(provider.GetDomain()),
		NoHttps:        provider.GetNoHttps(),
		APIType:        apiType,
	}, rootURL, defaultURI)), "/")

	var headers map[string]string
	for _, h := range provider.GetHeaders() {
		if k := strings.ToLower(strings.TrimSpace(h.GetKey())); k != "" {
			if headers == nil {
				headers = make(map[string]string, len(provider.GetHeaders()))
			}
			headers[k] = h.GetValue()
		}
	}

	connection, _ := json.Marshal(struct {
		Type, TargetURL, APIType, APIKey, Proxy string
		Headers                                 map[string]string
	}{
		Type:      typ,
		TargetURL: resolvedTarget,
		APIType:   apiType,
		APIKey:    provider.GetAPIKey(),
		Proxy:     strings.TrimSpace(provider.GetProxy()),
		Headers:   headers,
	})
	return fmt.Sprintf("ai-model-efforts:%x", sha256.Sum256(connection))
}

func storeEffortMemCache(db *gorm.DB, key string, bucket map[string]ModelEffortCapability, merge bool) {
	if key == "" {
		return
	}
	bk := effortMemCacheBucketKey{db: db, connectionKey: key}
	modelEffortCacheMu.Lock()
	dst := modelEffortCache[bk]
	if !merge || dst == nil {
		dst = make(map[string]ModelEffortCapability, len(bucket))
	}
	for name, capVal := range bucket {
		if capVal.Probed {
			dst[name] = capVal.normalized()
		}
	}
	modelEffortCache[bk] = dst
	modelEffortCacheMu.Unlock()
}

func readModelEfforts(db *gorm.DB, key string) (map[string]ModelEffortCapability, error) {
	if db == nil || key == "" {
		return make(map[string]ModelEffortCapability), nil
	}
	stored, err := GetKeyModel(db, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return make(map[string]ModelEffortCapability), nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := strconv.Unquote(stored.Value)
	if err != nil {
		return nil, fmt.Errorf("decode model effort storage: %w", err)
	}
	var capabilities map[string]ModelEffortCapability
	if err := json.Unmarshal([]byte(raw), &capabilities); err != nil {
		return nil, fmt.Errorf("decode model effort capabilities: %w", err)
	}
	if capabilities == nil {
		return make(map[string]ModelEffortCapability), nil
	}
	for name, capVal := range capabilities {
		capabilities[name] = capVal.normalized()
	}
	return capabilities, nil
}

func lookupEffortMemCapability(db *gorm.DB, key, modelName string) (ModelEffortCapability, bool, bool) {
	bk := effortMemCacheBucketKey{db: db, connectionKey: key}
	modelEffortCacheMu.RLock()
	bucket, loaded := modelEffortCache[bk]
	capVal, ok := bucket[modelName]
	modelEffortCacheMu.RUnlock()
	if !loaded || !ok || !capVal.Probed {
		return ModelEffortCapability{}, loaded, false
	}
	return capVal.normalized(), true, true
}

// GetModelEffortCapability looks up the persisted or cached full reasoning
// effort capability for (provider connection, modelName).
func GetModelEffortCapability(db *gorm.DB, provider *ypb.ThirdPartyApplicationConfig, modelName string) (*ModelEffortCapability, bool) {
	modelName = strings.TrimSpace(modelName)
	key := ModelEffortConnectionKey(provider)
	if key == "" || modelName == "" {
		return nil, false
	}

	if capVal, loaded, ok := lookupEffortMemCapability(db, key, modelName); loaded {
		if !ok {
			return nil, false
		}
		return &capVal, true
	}
	if db == nil {
		return nil, false
	}

	// Serialize cold backfill with SaveModelEffortCapability and
	// SetAIGlobalConfig's commit+eviction critical sections. Without this lock a
	// stale DB snapshot read here could overwrite a newer committed bucket in
	// the memory cache.
	modelEffortPersistMu.Lock()
	defer modelEffortPersistMu.Unlock()
	if capVal, loaded, ok := lookupEffortMemCapability(db, key, modelName); loaded {
		if !ok {
			return nil, false
		}
		return &capVal, true
	}

	capabilities, err := readModelEfforts(db, key)
	if err != nil {
		return nil, false
	}
	storeEffortMemCache(db, key, capabilities, false)
	capVal, ok := capabilities[modelName]
	if !ok || !capVal.Probed {
		return nil, false
	}
	norm := capVal.normalized()
	return &norm, true
}

// SaveModelEffortCapability persists a probed reasoning effort capability for
// (provider connection, modelName) into GeneralStorage and the memory cache.
func SaveModelEffortCapability(db *gorm.DB, provider *ypb.ThirdPartyApplicationConfig, modelName string, supportedEfforts []string) error {
	modelName = strings.TrimSpace(modelName)
	key := ModelEffortConnectionKey(provider)
	if key == "" || modelName == "" {
		return nil
	}
	capVal := ModelEffortCapability{
		Probed:           true,
		SupportedEfforts: aispec.NormalizeSupportedEfforts(supportedEfforts),
	}
	if db == nil {
		storeEffortMemCache(nil, key, map[string]ModelEffortCapability{modelName: capVal}, true)
		return nil
	}

	modelEffortPersistMu.Lock()
	defer modelEffortPersistMu.Unlock()

	tx := db.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback()

	capabilities, err := readModelEfforts(tx, key)
	if err != nil {
		return err
	}
	if prev, exists := capabilities[modelName]; !exists || !prev.equal(capVal) {
		capabilities[modelName] = capVal
		raw, err := json.Marshal(capabilities)
		if err != nil {
			return err
		}
		if err := SetKey(tx, key, string(raw)); err != nil {
			return err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	storeEffortMemCache(db, key, capabilities, false)
	return nil
}

func effortConnectionKeys(cfg *ypb.AIGlobalConfig) map[string]struct{} {
	keys := make(map[string]struct{})
	for _, model := range configuredAIModels(cfg) {
		if key := ModelEffortConnectionKey(model.GetProvider()); key != "" {
			keys[key] = struct{}{}
		}
	}
	return keys
}

// deleteOrphanModelEfforts removes GeneralStorage buckets for connections that
// belonged to previous but are no longer referenced by cfg. Callers must hold
// modelEffortPersistMu and call evictEffortMemCache only after tx commits.
func deleteOrphanModelEfforts(tx *gorm.DB, previous, cfg *ypb.AIGlobalConfig) ([]string, error) {
	nextKeys := effortConnectionKeys(cfg)
	var removed []string
	for key := range effortConnectionKeys(previous) {
		if _, exists := nextKeys[key]; exists {
			continue
		}
		if err := tx.Where("key = ?", strconv.Quote(key)).Unscoped().Delete(&schema.GeneralStorage{}).Error; err != nil {
			return nil, err
		}
		removed = append(removed, key)
	}
	return removed, nil
}

func evictEffortMemCache(db *gorm.DB, keys []string) {
	if len(keys) == 0 {
		return
	}
	modelEffortCacheMu.Lock()
	for _, key := range keys {
		delete(modelEffortCache, effortMemCacheBucketKey{db: db, connectionKey: key})
	}
	modelEffortCacheMu.Unlock()
}
