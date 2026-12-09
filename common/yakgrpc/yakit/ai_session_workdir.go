package yakit

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// EnsureAISessionImplicitWorkDir allocates a working directory separately from
// aispace artifacts. A persistent session stores its path once; racing starts
// converge on the stored winner before any directory is created. No Workspace
// record or source reference is created. An empty session ID is transient.
func EnsureAISessionImplicitWorkDir(db *gorm.DB, sessionID string) (string, error) {
	sessionID = strings.TrimSpace(sessionID)
	var path string
	var session *schema.AISession
	if sessionID != "" {
		if db == nil {
			return "", utils.Error("session database is unavailable")
		}
		var err error
		session, err = EnsureAISessionMeta(db, sessionID)
		if err != nil {
			// Another initializer may have created the unique session row.
			session, err = GetAISessionMetaBySessionID(db, sessionID)
			if err != nil {
				return "", err
			}
		}
		path = session.ImplicitWorkDir
	}
	if path == "" {
		var err error
		path, err = filepath.Abs(filepath.Join(consts.GetDefaultYakitBaseDir(), "memfit-work-space",
			time.Now().Format("2006-01-02"), "session_"+uuid.NewString()))
		if err != nil {
			return "", err
		}
		if session != nil {
			result := db.Model(&schema.AISession{}).Where("id = ?", session.ID).
				Where("implicit_work_dir IS NULL OR implicit_work_dir = ''").
				UpdateColumn("implicit_work_dir", path)
			if result.Error != nil {
				return "", result.Error
			}
			if result.RowsAffected == 0 {
				stored, err := GetAISessionMetaBySessionID(db, sessionID)
				if err != nil {
					return "", err
				}
				path = stored.ImplicitWorkDir
				if path == "" {
					return "", utils.Error("session working directory was not persisted")
				}
			}
		}
	}
	// Keep the persisted path on failure so retry/reconnect never silently
	// changes where the session works. Never fall back to the artifacts folder.
	if err := os.MkdirAll(path, 0o755); err != nil {
		return "", utils.Errorf("create session working directory %q: %w", path, err)
	}
	return path, nil
}
