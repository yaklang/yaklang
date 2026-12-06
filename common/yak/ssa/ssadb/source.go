package ssadb

import (
	"path"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

// irSourceCache is a bounded LRU cache for source editors.
// Capacity 2000 entries (~214MB for RuneOffsetMap) prevents all 11K+
// source editors from being resident simultaneously on large projects.
type editorCacheKey struct {
	catalog gorm.SQLCommon
	epoch   uint64
	hash    string
}

var sourceDirectoryEpoch atomic.Uint64
var irSourceCache = utils.NewLRUCacheWithKey[editorCacheKey, *memedit.MemEditor](2000)

type IrSource struct {
	ProgramName    string `json:"program_name" gorm:"index"`
	SourceCodeHash string `json:"source_code_hash" gorm:"index"` // default md5

	// file path
	FolderPath string `json:"folder_path"`
	FileName   string `json:"file_name"`

	// file content
	QuotedCode string `json:"quoted_code" gorm:"type:text"`
	IsBigFile  bool   `json:"is_big_file"` // if set this flag, the source code is too big, QuotedCode contain this file path

}

func (*IrSource) TableName() string {
	return TableIrSources
}

func GetIrSourceByPath(path string) ([]*IrSource, error) {
	db := programIRDB(GetDB(), progNameFromPath(path))
	var sources []*IrSource
	if !strings.HasSuffix(path, "/") {
		path = path + "/"
	}
	err := db.Where("folder_path = ?", path).Find(&sources).Error
	if err == nil {
		return sources, nil
	}
	return nil, utils.Wrapf(err, "query source via path: %v failed", path)
}

func GetIrSourceByPathAndName(path, name string) (*IrSource, error) {
	db := programIRDB(GetDB(), progNameFromPath(path))
	var source IrSource
	if !strings.HasSuffix(path, "/") {
		path = path + "/"
	}
	err := db.Where("folder_path = ? AND file_name = ?", path, name).First(&source).Error
	if err == nil {
		return &source, nil
	}
	if gorm.IsRecordNotFoundError(err) {
		shard, findErr := shardForSource(GetDB(), "", path+name)
		if findErr == nil {
			if err = shard.Where("folder_path = ? AND file_name = ?", path, name).First(&source).Error; err == nil {
				return &source, nil
			}
		}
	}
	return nil, utils.Wrapf(err, "query source via path: %v failed", path)
}

// IrSourceTreeEntry is a directory listing row without QuotedCode.
// Folder rows use empty quoted_code in DB; IsDir is computed in SQL so tree
// refreshes do not pull source blobs.
type IrSourceTreeEntry struct {
	FolderPath string
	FileName   string
	IsDir      bool
}

// GetIrSourceTreeByProgram lists every tree entry for a program without QuotedCode.
func GetIrSourceTreeByProgram(programName string) ([]IrSourceTreeEntry, error) {
	if programName == "" {
		return nil, utils.Error("empty program name")
	}
	db := programIRDB(GetDB(), programName)
	var entries []IrSourceTreeEntry
	err := db.Model(&IrSource{}).
		Select("folder_path, file_name, CASE WHEN quoted_code IS NULL OR quoted_code = '' THEN 1 ELSE 0 END AS is_dir").
		Where("program_name = ?", programName).
		Scan(&entries).Error
	if err != nil {
		return nil, utils.Wrapf(err, "query source tree via program: %v failed", programName)
	}
	return entries, nil
}

func GetEditorByFileName(fileName string) (*memedit.MemEditor, error) {
	dir, name := pathSplit(fileName)
	if !strings.HasSuffix(dir, "/") {
		dir = dir + "/"
	}
	source, err := GetIrSourceByPathAndName(dir, name)
	if err == nil {
		return irSource2Editor(source), nil
	}
	return nil, utils.Wrapf(err, "get editor by file name: %s failed", fileName)
}

func irSource2Editor(source *IrSource) *memedit.MemEditor {
	code := source.QuotedCode
	if s, err := strconv.Unquote(code); err == nil {
		code = s
	}
	ret := memedit.NewMemEditor(code)
	ret.SetProgramName(source.ProgramName)
	// 数据库中的 FolderPath 以 / 开头，SetFolderPath 会自动规范化
	ret.SetFolderPath(source.FolderPath)
	ret.SetFileName(source.FileName)

	// 验证 hash 是否匹配
	if ret.GetIrSourceHash() != source.SourceCodeHash {
		log.Errorf(
			`ir source hash not match: [%s] != [%s]`,
			ret.GetIrSourceHash(),
			source.SourceCodeHash,
		)
	}
	return ret
}

func GetEditorByHash(hash string) (*memedit.MemEditor, error) {
	return GetEditorByHashInDB(GetDB(), hash)
}

// GetEditorByHashInDB can read source from a shard before it is published in the catalog.
func GetEditorByHashInDB(db *gorm.DB, hash string) (*memedit.MemEditor, error) {
	if hash == "" {
		return nil, utils.Error("source code hash is empty")
	}
	if db == nil {
		return nil, utils.Error("source database is unavailable")
	}
	key := editorCacheKey{db.CommonDB(), sourceDirectoryEpoch.Load(), hash}
	result, ok := irSourceCache.Get(key)
	if ok {
		return result, nil
	}

	source, err := findSourceByHash(db, "", hash)
	if err != nil {
		return nil, err
	}
	log.Debugf("GetEditorByHash: loaded from database, hash=%s, program=%s, path=%s", hash, source.ProgramName, source.FolderPath+source.FileName)
	editor := irSource2Editor(source)
	if source.hasContent() {
		irSourceCache.Set(key, editor)
	}
	return editor, nil
}

// HasSourceContent reports whether a content-bearing source already exists in
// the supplied catalog or one of its shards. The catalog can be a transaction.
func HasSourceContent(db *gorm.DB, program, hash string) (bool, error) {
	source, err := findSourceByHash(db, program, hash)
	if gorm.IsRecordNotFoundError(err) {
		return false, nil
	}
	return err == nil && source.hasContent(), err
}

func (s *IrSource) hasContent() bool { return s.QuotedCode != "" && s.QuotedCode != `""` }

func findSourceByHash(db *gorm.DB, program, hash string) (*IrSource, error) {
	lookup := func(db *gorm.DB) (*IrSource, error) {
		var source IrSource
		err := db.Where("source_code_hash = ?", hash).First(&source).Error
		return &source, err
	}
	source, catalogErr := lookup(db)
	if _, scoped := db.Get(shardGenerationKey); scoped || catalogErr == nil && source.hasContent() {
		return source, catalogErr
	}
	if catalogErr != nil && !gorm.IsRecordNotFoundError(catalogErr) {
		return nil, catalogErr
	}

	if program == "" {
		program = source.ProgramName
	}
	if program != "" {
		ref, err := programShardReference(db, program)
		if err != nil {
			return nil, err
		}
		if ref != "" {
			shardSource, err := lookup(shardForRow(db, ref, program))
			if !gorm.IsRecordNotFoundError(err) {
				return shardSource, err
			}
		}
	}

	shard, err := shardForSource(db, hash, "")
	if gorm.IsRecordNotFoundError(err) {
		return source, catalogErr
	}
	if err != nil {
		return nil, err
	}
	return lookup(shard)
}

func GetEditorCountByProgramName(programName string) (int, error) {
	db := programIRDB(GetDB(), programName)
	var count int
	if err := db.Model(&IrSource{}).Where("program_name = ?", programName).Count(&count).Error; err != nil {
		return 0, utils.Wrapf(err, "query source via program name: %v failed", programName)
	}
	return count, nil
}

func GetEditorByProgramName(programName string) ([]*memedit.MemEditor, error) {
	db := programIRDB(GetDB(), programName)
	var sources []*IrSource
	if err := db.Where("program_name = ?", programName).Find(&sources).Error; err != nil {
		return nil, utils.Wrapf(err, "query source via program name: %v failed", programName)
	}
	editors := make([]*memedit.MemEditor, 0, len(sources))
	for _, source := range sources {
		editors = append(editors, irSource2Editor(source))
	}
	return editors, nil
}

func MarshalFile(editor *memedit.MemEditor, irSourceHash ...string) *IrSource {
	hash := editor.GetIrSourceHash()
	if len(irSourceHash) != 0 && irSourceHash[0] != "" {
		hash = irSourceHash[0]
	}
	// editor 内部已经维护好了规范化的数据，直接使用即可
	irSource := &IrSource{
		ProgramName:    editor.GetProgramName(),
		SourceCodeHash: hash,
		QuotedCode:     strconv.Quote(editor.GetSourceCodeUnsafe()),
		FileName:       editor.GetFilename(),
		FolderPath:     editor.GetGlobalFolderPath(), // 已经是规范化的
		IsBigFile:      false,
	}
	return irSource
}

func MarshalFolder(folderPaths []string) *IrSource {
	if len(folderPaths) < 1 {
		return nil
	}
	folderName := folderPaths[len(folderPaths)-1]
	folderPath := path.Join(folderPaths[:len(folderPaths)-1]...)
	if !strings.HasSuffix(folderPath, "/") {
		folderPath = folderPath + "/"
	}
	programName := folderPaths[0]
	if programName == "/" && len(folderPaths) == 2 {
		programName = folderName
	}
	irSource := &IrSource{
		ProgramName:    programName,
		SourceCodeHash: codec.Md5(folderPaths),
		QuotedCode:     "",
		FileName:       folderName,
		FolderPath:     folderPath,
		IsBigFile:      false,
	}
	return irSource
}

func (irSource *IrSource) Save(db *gorm.DB) error {
	// log.Infof("save source: %v", irSource.SourceCodeHash)
	// check existed
	err := db.Save(irSource).Error
	if err != nil {
		log.Errorf("save ir source failed: %v", err)
		return utils.Wrapf(err, "save ir source failed")
	}
	return nil
}

func (irSource *IrSource) BeforeSave(tx *gorm.DB) error {
	// 数据库中存储的 FolderPath 格式：以 / 开头，不包含 programName
	// 确保 FolderPath 以 / 开头
	if len(irSource.FolderPath) > 0 && irSource.FolderPath[0] != '/' {
		irSource.FolderPath = "/" + irSource.FolderPath
	}
	// 空路径也添加 /
	if irSource.FolderPath == "" {
		irSource.FolderPath = "/"
	}
	// Strip NUL bytes from string fields (PostgreSQL rejects them at protocol level)
	sanitizeStructStringsForPG(irSource)
	return nil
}
