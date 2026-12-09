package yakit

import (
	"strconv"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
)

const aiWorkSpaceDefaultMigrationKey = "yakit.ai_workspace.retired_default_id.v1"

var aiWorkSpaceMigrationMu sync.Mutex

// MigrateAIWorkSpaceDefaults retires the old implicit workspace in place.
// Its ID is recorded transactionally before removal, so each project database
// can detach its sessions even if it is opened much later. No sessions, history
// or disk files are deleted. A workspace named "default" created after this
// migration is an ordinary workspace and must never be retired by name again.
func MigrateAIWorkSpaceDefaults(profileDB, projectDB *gorm.DB) error {
	// Minimal embedded/test databases may not contain the profile KV schema.
	if profileDB == nil || !profileDB.HasTable(&schema.GeneralStorage{}) || !profileDB.HasTable(&schema.AIWorkSpace{}) {
		return nil
	}
	aiWorkSpaceMigrationMu.Lock()
	defer aiWorkSpaceMigrationMu.Unlock()
	var retiredID int64
	var retired bool
	err := profileDB.Transaction(func(tx *gorm.DB) error {
		marker, err := GetKeyModel(tx, aiWorkSpaceDefaultMigrationKey)
		if err == nil {
			value, err := strconv.Unquote(marker.Value)
			if err != nil {
				return err
			}
			retiredID, err = strconv.ParseInt(value, 10, 64)
			return err
		}
		if !gorm.IsRecordNotFoundError(err) {
			return err
		}
		var legacy schema.AIWorkSpace
		if err := tx.Where("name = ?", "default").First(&legacy).Error; err != nil && !gorm.IsRecordNotFoundError(err) {
			return err
		}
		retiredID = int64(legacy.ID)
		if err := SetKey(tx, aiWorkSpaceDefaultMigrationKey, strconv.FormatInt(retiredID, 10)); err != nil {
			return err
		}
		if retiredID > 0 {
			result := tx.Unscoped().Delete(&legacy)
			retired = result.Error == nil && result.RowsAffected > 0
			return result.Error
		}
		return nil
	})
	if err == nil && retired {
		schema.NotifyAIWorkSpaceChanged()
	}
	if err != nil || retiredID <= 0 || projectDB == nil || !projectDB.HasTable(&schema.AISession{}) {
		return err
	}
	// Retried after partial failure, and independently for every project DB.
	result := projectDB.Model(&schema.AISession{}).Where("work_space_id = ?", retiredID).UpdateColumn("work_space_id", 0)
	if result.Error == nil && result.RowsAffected > 0 {
		schema.NotifyAIWorkSpaceBindingChanged()
	}
	return result.Error
}

func init() {
	schema.RegisterDatabasePatch(schema.KEY_SCHEMA_PROFILE_DATABASE, func(db *gorm.DB) {
		if err := MigrateAIWorkSpaceDefaults(db, nil); err != nil {
			log.Warnf("retire implicit AI workspace failed: %v", err)
		}
	})
	RegisterPostInitDatabaseFunction(func() error {
		return MigrateAIWorkSpaceDefaults(consts.GetGormProfileDatabase(), consts.GetGormProjectDatabase())
	}, "retire-implicit-ai-workspace")
}
