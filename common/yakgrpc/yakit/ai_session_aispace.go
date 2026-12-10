package yakit

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httptrace"
)

func queryAISpaceWorkDirs(db *gorm.DB, sessionIDs []string) ([]string, error) {
	if db == nil {
		return nil, utils.Errorf("database is nil")
	}

	query := db.Model(&schema.AIAgentRuntime{}).
		Where("work_dir IS NOT NULL AND work_dir != ''")
	if len(sessionIDs) > 0 {
		query = query.Where("persistent_session IN (?)", sessionIDs)
	}

	var workDirs []string
	if err := query.Pluck("work_dir", &workDirs).Error; err != nil {
		if isMissingTableErr(err) {
			return nil, nil
		}
		return nil, err
	}
	return lo.Uniq(workDirs), nil
}

func isDeletableAISpaceWorkDir(path string) bool {
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) {
		return false
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == ".." {
			return false
		}
	}
	path = filepath.Clean(path)
	// Never use GetDefaultAISpaceDir's fallback to the general temp directory
	// as a deletion root when aispace cannot be created.
	base, err := filepath.Abs(filepath.Join(consts.GetDefaultYakitBaseDir(), "aispace"))
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return false
	}
	diagnosticRoot := filepath.Clean(httptrace.DefaultDirectory())
	if path == diagnosticRoot || strings.HasPrefix(path, diagnosticRoot+string(filepath.Separator)) {
		return false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) == 1 {
		if _, err := time.Parse("2006-01-02", parts[0]); err == nil {
			return false // date buckets are shared by multiple sessions
		}
	}
	// A lexical prefix alone does not protect against a symlink in a parent
	// component. Refuse symlinks, regular files and unreadable/missing paths.
	current := base
	for i := 0; ; i++ {
		info, err := os.Lstat(current)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if i == len(parts) {
			return true
		}
		current = filepath.Join(current, parts[i])
	}
}

// RemoveAISpaceWorkDirs deletes session artifact directories under the default aispace root.
// Unsafe paths are skipped. Returns the number of directories removed.
func RemoveAISpaceWorkDirs(workDirs []string) int {
	removed := 0
	seen := make(map[string]struct{}, len(workDirs))
	for _, workDir := range workDirs {
		workDir = strings.TrimSpace(workDir)
		if workDir == "" {
			continue
		}
		if !isDeletableAISpaceWorkDir(workDir) {
			log.Warnf("skip deleting unsafe ai space work dir: %s", workDir)
			continue
		}
		workDir = filepath.Clean(workDir)
		if _, ok := seen[workDir]; ok {
			continue
		}
		seen[workDir] = struct{}{}

		if err := os.RemoveAll(workDir); err != nil {
			log.Warnf("delete ai space work dir failed: %s: %v", workDir, err)
			continue
		}
		removed++
		log.Infof("deleted ai space work dir: %s", workDir)
	}
	return removed
}

// CleanupAISpaceWorkDirsForSessions removes aispace directories referenced by the given sessions.
// Query work dirs before deleting runtime rows from the database.
func CleanupAISpaceWorkDirsForSessions(db *gorm.DB, sessionIDs []string) (int, error) {
	sessionIDs = lo.FilterMap(sessionIDs, func(id string, _ int) (string, bool) {
		id = strings.TrimSpace(id)
		return id, id != ""
	})
	if len(sessionIDs) == 0 {
		return 0, nil
	}
	workDirs, err := queryAISpaceWorkDirs(db, sessionIDs)
	if err != nil {
		return 0, err
	}
	if len(workDirs) == 0 {
		return 0, nil
	}
	// Parent/child runtimes can share a workdir. Deleting one session must not
	// remove a directory still referenced by a surviving runtime.
	var otherWorkDirs []string
	if err := db.Model(&schema.AIAgentRuntime{}).
		Where("COALESCE(persistent_session, '') NOT IN (?)", sessionIDs).
		Where("work_dir IS NOT NULL AND work_dir != ''").
		Pluck("work_dir", &otherWorkDirs).Error; err != nil {
		return 0, err
	}
	hasReference := aiSpaceWorkDirReferenceChecker(otherWorkDirs)
	deletable := make([]string, 0, len(workDirs))
	for _, dir := range workDirs {
		if !hasReference(dir) {
			deletable = append(deletable, dir)
		}
	}
	return RemoveAISpaceWorkDirs(deletable), nil
}

// CleanupAISpaceWorkDirsForAllSessions removes all aispace directories referenced by runtimes.
func CleanupAISpaceWorkDirsForAllSessions(db *gorm.DB) (int, error) {
	workDirs, err := queryAISpaceWorkDirs(db, nil)
	if err != nil {
		return 0, err
	}
	return RemoveAISpaceWorkDirs(workDirs), nil
}

// CleanupOrphanAISpaceWorkDirs removes aispace directories that are not referenced by any runtime work_dir.
// Disk reconciliation only runs against the live project database to avoid touching real files in tests.
func CleanupOrphanAISpaceWorkDirs(db *gorm.DB) (int, error) {
	if db == nil || db != consts.GetGormProjectDatabase() {
		return 0, nil
	}
	if !db.HasTable(&schema.AIAgentRuntime{}) {
		return 0, nil // an absent runtime table is not proof that disk paths are orphaned
	}
	referencedDirs, err := queryAISpaceWorkDirs(db, nil)
	if err != nil {
		return 0, err
	}
	orphanDirs, err := collectOrphanAISpaceWorkDirs(consts.GetDefaultAISpaceDir(), referencedDirs)
	if err != nil {
		return 0, err
	}
	return RemoveAISpaceWorkDirs(orphanDirs), nil
}

func aiSpaceWorkDirReferenceChecker(referencedDirs []string) func(string) bool {
	referenced := make(map[string]struct{}, len(referencedDirs))
	for _, dir := range referencedDirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		referenced[filepath.Clean(strings.TrimSpace(dir))] = struct{}{}
		if resolved, err := filepath.EvalSymlinks(strings.TrimSpace(dir)); err == nil {
			referenced[resolved] = struct{}{}
		}
	}
	return func(path string) bool {
		path = filepath.Clean(strings.TrimSpace(path))
		paths := []string{path}
		if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != path {
			paths = append(paths, resolved)
		}
		for _, candidate := range paths {
			candidatePrefix := strings.TrimSuffix(candidate, string(filepath.Separator)) + string(filepath.Separator)
			for ref := range referenced {
				refPrefix := strings.TrimSuffix(ref, string(filepath.Separator)) + string(filepath.Separator)
				if ref == candidate || strings.HasPrefix(ref, candidatePrefix) || strings.HasPrefix(candidate, refPrefix) {
					return true
				}
			}
		}
		return false
	}
}

// Collect session directories, not date buckets. A reference to a child (for
// example a sub-forge workdir) also protects its enclosing session directory.
func collectOrphanAISpaceWorkDirs(baseDir string, referencedDirs []string) ([]string, error) {
	hasReference := aiSpaceWorkDirReferenceChecker(referencedDirs)
	baseDir = filepath.Clean(baseDir)
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	orphanDirs := make([]string, 0)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dirPath := filepath.Join(baseDir, entry.Name())
		if _, err := time.Parse("2006-01-02", entry.Name()); err == nil {
			children, err := os.ReadDir(dirPath)
			if err != nil {
				return nil, err
			}
			for _, child := range children {
				childPath := filepath.Join(dirPath, child.Name())
				if child.IsDir() && !hasReference(childPath) {
					orphanDirs = append(orphanDirs, childPath)
				}
			}
		} else if !hasReference(dirPath) {
			orphanDirs = append(orphanDirs, dirPath)
		}
	}
	return orphanDirs, nil
}
