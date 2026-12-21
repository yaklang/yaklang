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
	a := c.normalized()
	b := other.normalized()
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
	modelEffortCacheMu.Lock()
	defer modelEffortCacheMu.Unlock()
	modelEffortCache = make(map[effortMemCacheBucketKey]map[string]ModelEffortCapability)
}

// ModelEffortConnectionKey hashes the connection attributes that determine
// which upstream backend and API protocol serve a model. It intentionally
// excludes desired reasoning/sampling parameters (ReasoningEffort, Temperature,
// MaxTokens, etc.) so changing a user's chosen effort level reuses the same
// capability bucket.
func ModelEffortConnectionKey(provider *ypb.ThirdPartyApplicationConfig) string {
	if provider == nil {
		return ""
	}
	headers := aispec.ExtraHeadersToMap(provider.GetHeaders())
	if len(headers) == 0 {
		headers = nil
	}
	connection, _ := json.Marshal(struct {
		Type, APIKey, APIType, Domain, BaseURL, Endpoint, Proxy, Script string
		EnableEndpoint, NoHTTPS                                         bool
		Headers                                                         map[string]string
	}{
		Type:           strings.TrimSpace(provider.GetType()),
		APIKey:         provider.GetAPIKey(),
		APIType:        strings.TrimSpace(provider.GetAPIType()),
		Domain:         strings.TrimSpace(provider.GetDomain()),
		BaseURL:        strings.TrimSpace(provider.GetBaseURL()),
		Endpoint:       strings.TrimSpace(provider.GetEndpoint()),
		Proxy:          strings.TrimSpace(provider.GetProxy()),
		Script:         provider.GetScript(),
		EnableEndpoint: provider.GetEnableEndpoint(),
		NoHTTPS:        provider.GetNoHttps(),
		Headers:        headers,
	})
	return fmt.Sprintf("ai-model-efforts:%x", sha256.Sum256(connection))
}

func setEffortMemCacheBucket(db *gorm.DB, key string, bucket map[string]ModelEffortCapability) {
	if key == "" {
		return
	}
	cloned := make(map[string]ModelEffortCapability, len(bucket))
	for name, capVal := range bucket {
		if capVal.Probed {
			cloned[name] = capVal.normalized()
		}
	}
	modelEffortCacheMu.Lock()
	modelEffortCache[effortMemCacheBucketKey{db: db, connectionKey: key}] = cloned
	modelEffortCacheMu.Unlock()
}

func setEffortMemCacheEntry(db *gorm.DB, key, modelName string, capVal ModelEffortCapability) {
	if key == "" || modelName == "" || !capVal.Probed {
		return
	}
	bk := effortMemCacheBucketKey{db: db, connectionKey: key}
	norm := capVal.normalized()
	modelEffortCacheMu.Lock()
	bucket := modelEffortCache[bk]
	if bucket == nil {
		bucket = make(map[string]ModelEffortCapability)
		modelEffortCache[bk] = bucket
	}
	bucket[modelName] = norm
	modelEffortCacheMu.Unlock()
}

func getEffortMemCacheEntry(db *gorm.DB, key, modelName string) (ModelEffortCapability, bool) {
	if key == "" || modelName == "" {
		return ModelEffortCapability{}, false
	}
	bk := effortMemCacheBucketKey{db: db, connectionKey: key}
	modelEffortCacheMu.RLock()
	bucket, bucketLoaded := modelEffortCache[bk]
	if !bucketLoaded {
		modelEffortCacheMu.RUnlock()
		return ModelEffortCapability{}, false
	}
	capVal, ok := bucket[modelName]
	modelEffortCacheMu.RUnlock()
	if !ok || !capVal.Probed {
		return ModelEffortCapability{}, false
	}
	return capVal.normalized(), true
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
	capabilities := make(map[string]ModelEffortCapability)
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

// GetModelEffortCapability looks up the persisted or cached full reasoning
// effort capability for (provider connection, modelName).
func GetModelEffortCapability(db *gorm.DB, provider *ypb.ThirdPartyApplicationConfig, modelName string) (*ModelEffortCapability, bool) {
	modelName = strings.TrimSpace(modelName)
	key := ModelEffortConnectionKey(provider)
	if key == "" || modelName == "" {
		return nil, false
	}

	if cached, ok := getEffortMemCacheEntry(db, key, modelName); ok {
		return &cached, true
	}

	if db == nil {
		return nil, false
	}

	capabilities, err := readModelEfforts(db, key)
	if err != nil {
		return nil, false
	}
	setEffortMemCacheBucket(db, key, capabilities)
	capVal, ok := capabilities[modelName]
	if !ok || !capVal.Probed {
		return nil, false
	}
	norm := capVal.normalized()
	return &norm, true
}

// SaveModelEffortCapability persists a probed reasoning effort capability for
// (provider connection, modelName) into the DB connection bucket
// (ai-model-efforts:<sha256>) and the in-memory mirror cache.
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
		setEffortMemCacheEntry(nil, key, modelName, capVal)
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
	setEffortMemCacheBucket(db, key, capabilities)
	return nil
}
