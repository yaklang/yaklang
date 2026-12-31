package aiforge

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiskillloader"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/yakscripttools"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"github.com/yaklang/yaklang/embed/testdata"
)

func newTestForgeDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	schema.AutoMigrate(db, schema.KEY_SCHEMA_PROFILE_DATABASE)
	return db
}

func assertForgeFields(t *testing.T, expected *schema.AIForge, actual *schema.AIForge) {
	require.Equal(t, expected.ForgeName, actual.ForgeName)
	require.Equal(t, expected.ForgeVerboseName, actual.ForgeVerboseName)
	require.Equal(t, expected.ForgeType, actual.ForgeType)
	require.Equal(t, expected.ForgeContent, actual.ForgeContent)
	require.Equal(t, expected.ParamsUIConfig, actual.ParamsUIConfig)
	require.Equal(t, expected.Params, actual.Params)
	require.Equal(t, expected.UserPersistentData, actual.UserPersistentData)
	require.Equal(t, expected.Description, actual.Description)
	require.Equal(t, expected.Tools, actual.Tools)
	require.Equal(t, expected.ToolKeywords, actual.ToolKeywords)
	require.Equal(t, expected.Actions, actual.Actions)
	require.Equal(t, expected.Tags, actual.Tags)
	require.Equal(t, expected.InitPrompt, actual.InitPrompt)
	require.Equal(t, expected.PersistentPrompt, actual.PersistentPrompt)
	require.Equal(t, expected.PlanPrompt, actual.PlanPrompt)
	require.Equal(t, expected.ResultPrompt, actual.ResultPrompt)
	require.Equal(t, expected.Author, actual.Author)
}

func assertToolFields(t *testing.T, expected *schema.AIYakTool, actual *schema.AIYakTool) {
	require.Equal(t, expected.Name, actual.Name)
	require.Equal(t, expected.VerboseName, actual.VerboseName)
	require.Equal(t, expected.Description, actual.Description)
	require.Equal(t, expected.Keywords, actual.Keywords)
	require.Equal(t, expected.Params, actual.Params)
	require.Equal(t, expected.Path, actual.Path)
	require.Equal(t, expected.Content, actual.Content)
	require.Equal(t, expected.EnableAIOutputLog, actual.EnableAIOutputLog)
}

func TestExportImportYakForge_AllFieldsAndProgress(t *testing.T) {
	db := newTestForgeDB(t)
	defer db.Close()

	forge := &schema.AIForge{
		ForgeName:          "yak-" + t.Name(),
		ForgeVerboseName:   "yak-forge",
		ForgeType:          schema.FORGE_TYPE_YAK,
		ForgeContent:       "println('hello')",
		ParamsUIConfig:     `{"ui":"yak"}`,
		Params:             "--flag",
		UserPersistentData: "user-data",
		Description:        "yak desc",
		Tools:              "tool1,tool2",
		ToolKeywords:       "kw1,kw2",
		Actions:            "act1",
		Tags:               "tag1,tag2",
		InitPrompt:         "yak init",
		PersistentPrompt:   "yak persist",
		PlanPrompt:         "yak plan",
		ResultPrompt:       "yak result",
		Author:             "yak-author",
	}
	require.NoError(t, yakit.CreateAIForge(db, forge))

	var progressMsg []string
	exportProgress := func(percent float64, msg string, messageType string) {
		progressMsg = append(progressMsg, fmt.Sprintf("%s:%s", messageType, msg))
	}

	target := filepath.Join(t.TempDir(), "yak.tar.gz")
	exported, err := ExportAIForgesToZip(context.Background(), db, &ypb.AIForgeFilter{
		ForgeNames: []string{forge.ForgeName},
	}, nil, target, WithExportProgress(exportProgress))
	require.NoError(t, err)
	require.Equal(t, target, exported)
	require.NotEmpty(t, progressMsg)

	db.Unscoped().Where("forge_name = ?", forge.ForgeName).Delete(&schema.AIForge{})

	progressMsg = nil
	importProgress := func(percent float64, msg string) {
		progressMsg = append(progressMsg, msg)
	}
	imported, err := ImportAIForgesFromZip(db, exported, WithImportProgress(importProgress))
	require.NoError(t, err)
	require.Len(t, imported, 1)
	require.NotEmpty(t, progressMsg)

	stored, err := yakit.GetAIForgeByName(db, forge.ForgeName)
	require.NoError(t, err)
	assertForgeFields(t, forge, stored)
	assertForgeFields(t, forge, imported[0])
}

func TestExportImportConfigForge_WithRenameAndOverwrite(t *testing.T) {
	db := newTestForgeDB(t)
	defer db.Close()

	forge := &schema.AIForge{
		ForgeName:          "config-" + t.Name(),
		ForgeVerboseName:   "config-forge",
		ForgeType:          schema.FORGE_TYPE_Config,
		ForgeContent:       "println('config')",
		InitPrompt:         "init prompt",
		PersistentPrompt:   "persistent prompt",
		PlanPrompt:         "plan prompt",
		ResultPrompt:       "result prompt",
		Params:             "--rule",
		ParamsUIConfig:     `{"ui":"config"}`,
		UserPersistentData: "userdata",
		Description:        "desc",
		Tools:              "tool1,tool2",
		ToolKeywords:       "kw1,kw2",
		Actions:            "act",
		Tags:               "t1,t2",
		Author:             "old-author",
	}
	require.NoError(t, yakit.CreateAIForge(db, forge))

	target := filepath.Join(t.TempDir(), "config.tar.gz")
	exported, err := ExportAIForgesToZip(context.Background(), db, &ypb.AIForgeFilter{
		ForgeNames: []string{forge.ForgeName},
	}, nil, target)
	require.NoError(t, err)

	db.Unscoped().Where("forge_name = ?", forge.ForgeName).Delete(&schema.AIForge{})

	newName := forge.ForgeName + "-new"
	imported, err := ImportAIForgesFromZip(db, exported,
		WithImportNewName(newName),
		WithImportOverwrite(true),
	)
	require.NoError(t, err)
	require.Len(t, imported, 1)

	_, err = yakit.GetAIForgeByName(db, forge.ForgeName)
	require.Error(t, err, "old name should not exist after rename")

	stored, err := yakit.GetAIForgeByName(db, newName)
	require.NoError(t, err)
	forgeRenamed := *forge
	forgeRenamed.ForgeName = newName
	assertForgeFields(t, &forgeRenamed, stored)
	assertForgeFields(t, &forgeRenamed, imported[0])
}

func TestExportImportMultipleForges_WithDBValidation(t *testing.T) {
	db := newTestForgeDB(t)
	defer db.Close()

	yakForge := &schema.AIForge{
		ForgeName:        "yak-" + t.Name(),
		ForgeType:        schema.FORGE_TYPE_YAK,
		ForgeContent:     "println('yak')",
		ForgeVerboseName: "yak-multi",
		Author:           "yak-multi-author",
	}
	cfgForge := &schema.AIForge{
		ForgeName:        "cfg-" + t.Name(),
		ForgeType:        schema.FORGE_TYPE_Config,
		ForgeContent:     "println('cfg')",
		InitPrompt:       "init",
		PersistentPrompt: "persist",
		ForgeVerboseName: "cfg-multi",
		Author:           "cfg-multi-author",
	}
	require.NoError(t, yakit.CreateAIForge(db, yakForge))
	require.NoError(t, yakit.CreateAIForge(db, cfgForge))

	target := filepath.Join(t.TempDir(), "multi.tar.gz")
	exported, err := ExportAIForgesToZip(context.Background(), db, &ypb.AIForgeFilter{ForgeNames: []string{yakForge.ForgeName, cfgForge.ForgeName}}, nil, target)
	require.NoError(t, err)
	require.Equal(t, target, exported)

	db.Unscoped().Where("forge_name IN (?)", []string{yakForge.ForgeName, cfgForge.ForgeName}).Delete(&schema.AIForge{})

	imported, err := ImportAIForgesFromZip(db, exported, WithImportOverwrite(true))
	require.NoError(t, err)
	require.Len(t, imported, 2)

	storedYak, err := yakit.GetAIForgeByName(db, yakForge.ForgeName)
	require.NoError(t, err)
	assertForgeFields(t, yakForge, storedYak)

	storedCfg, err := yakit.GetAIForgeByName(db, cfgForge.ForgeName)
	require.NoError(t, err)
	assertForgeFields(t, cfgForge, storedCfg)
}

func TestExportImportForgeWithTools(t *testing.T) {
	db := newTestForgeDB(t)
	defer db.Close()

	forge := &schema.AIForge{
		ForgeName:    "forge-with-tool-" + t.Name(),
		ForgeType:    schema.FORGE_TYPE_YAK,
		ForgeContent: "println('forge with tool')",
	}
	tool := &schema.AIYakTool{
		Name:              "tool-" + t.Name(),
		VerboseName:       "test-tool",
		Description:       "tool desc",
		Keywords:          "kw1,kw2",
		Content:           "println('tool')",
		Params:            `{"type":"object"}`,
		Path:              "custom/path",
		EnableAIOutputLog: 1,
	}

	require.NoError(t, yakit.CreateAIForge(db, forge))
	_, err := yakit.CreateAIYakTool(db, tool)
	require.NoError(t, err)

	target := filepath.Join(t.TempDir(), "forge-with-tools.tar.gz")
	exported, err := ExportAIForgesToZip(context.Background(), db, &ypb.AIForgeFilter{
		ForgeNames: []string{forge.ForgeName},
	}, []string{tool.Name}, target)
	require.NoError(t, err)
	require.Equal(t, target, exported)

	db.Unscoped().Where("forge_name = ?", forge.ForgeName).Delete(&schema.AIForge{})
	db.Unscoped().Where("name = ?", tool.Name).Delete(&schema.AIYakTool{})

	imported, err := ImportAIForgesFromZip(db, exported, WithImportOverwrite(true))
	require.NoError(t, err)
	require.Len(t, imported, 1)

	storedForge, err := yakit.GetAIForgeByName(db, forge.ForgeName)
	require.NoError(t, err)
	assertForgeFields(t, forge, storedForge)

	storedTool, err := yakit.GetAIYakTool(db, tool.Name)
	require.NoError(t, err)
	assertToolFields(t, tool, storedTool)
}

func TestExportMultipleForgesIncludesDeclaredTools(t *testing.T) {
	db := newTestForgeDB(t)
	defer db.Close()

	first := &schema.AIForge{ForgeName: "first", ForgeType: schema.FORGE_TYPE_Config, ForgeContent: "println('first')", Tools: "shared, first_tool, missing"}
	second := &schema.AIForge{ForgeName: "second", ForgeType: schema.FORGE_TYPE_Config, ForgeContent: "println('second')", Tools: "shared, second_tool, now"}
	require.NoError(t, yakit.CreateAIForge(db, first))
	require.NoError(t, yakit.CreateAIForge(db, second))
	for _, name := range []string{"shared", "first_tool", "second_tool", "explicit"} {
		_, err := yakit.CreateAIYakTool(db, &schema.AIYakTool{Name: name, Content: "println('ok')", Params: `{"type":"object"}`})
		require.NoError(t, err)
	}

	var lastPercent float64
	var lastMessage, lastType string
	target := filepath.Join(t.TempDir(), "multi.zip")
	_, err := ExportAIForgesToZip(context.Background(), db,
		&ypb.AIForgeFilter{ForgeNames: []string{"first", "second"}},
		[]string{"shared", "explicit", "shared"}, target,
		WithExportProgress(func(percent float64, message, messageType string) {
			require.LessOrEqual(t, percent, float64(100))
			lastPercent, lastMessage, lastType = percent, message, messageType
		}))
	require.NoError(t, err)
	require.Equal(t, float64(100), lastPercent)
	require.Equal(t, "error", lastType)
	require.Contains(t, lastMessage, "missing")
	require.NotContains(t, lastMessage, "now")

	archive, err := LoadAIForgesFromZip(target)
	require.NoError(t, err)
	require.Len(t, archive.AIForges, 2)
	var names []string
	for _, tool := range archive.AIYakTools {
		names = append(names, tool.Name)
	}
	require.ElementsMatch(t, []string{"shared", "first_tool", "second_tool", "explicit"}, names)

	importDB := newTestForgeDB(t)
	defer importDB.Close()
	imported, err := ImportAIForgesFromZip(importDB, target)
	require.NoError(t, err)
	require.Len(t, imported, 2)
	for _, name := range names {
		_, err := yakit.GetAIYakTool(importDB, name)
		require.NoError(t, err)
	}
}

func TestExportTrafficForgeIncludesPCAPTools(t *testing.T) {
	InitEmbedFS()
	forge, err := getBuildInForgeFromFS("流量包分析")
	require.NoError(t, err)
	require.Equal(t, "load_pcapfile,query_pcapdb,manage_pcapdb,ip_info,read_file", forge.Tools)
	for _, removed := range []string{"analyze_pcap", "decrypt_pcap"} {
		require.NotContains(t, forge.Tools, removed)
		require.NotContains(t, forge.InitPrompt, removed)
		require.NotContains(t, forge.PlanPrompt, removed)
	}
	var plan map[string]any
	require.NoError(t, json.Unmarshal([]byte(forge.PlanPrompt), &plan))

	db := newTestForgeDB(t)
	defer db.Close()
	require.NoError(t, yakit.CreateAIForge(db, forge))
	require.NoError(t, yakit.CreateAIForge(db, &schema.AIForge{
		ForgeName: "second", ForgeType: schema.FORGE_TYPE_Config, ForgeContent: "println('second')",
	}))
	toolPaths := map[string]string{
		"load_pcapfile": "pcap/load_pcapfile.yak", "query_pcapdb": "pcap/query_pcapdb.yak",
		"manage_pcapdb": "pcap/manage_pcapdb.yak", "ip_info": "recon/ip_info.yak", "read_file": "fs/read_file.yak",
	}
	for name, path := range toolPaths {
		content, err := yakscripttools.GetEmbedFS().ReadFile("yakscriptforai/" + path)
		require.NoError(t, err)
		_, err = yakit.CreateAIYakTool(db, &schema.AIYakTool{Name: name, Content: string(content)})
		require.NoError(t, err)
	}
	var lastType string
	target := filepath.Join(t.TempDir(), "traffic.zip")
	_, err = ExportAIForgesToZip(context.Background(), db,
		&ypb.AIForgeFilter{ForgeNames: []string{"流量包分析", "second"}}, nil, target,
		WithExportProgress(func(_ float64, _ string, messageType string) { lastType = messageType }))
	require.NoError(t, err)
	require.Equal(t, "success", lastType)
	archive, err := LoadAIForgesFromZip(target)
	require.NoError(t, err)
	require.Len(t, archive.AIForges, 2)
	var names []string
	for _, tool := range archive.AIYakTools {
		names = append(names, tool.Name)
	}
	require.ElementsMatch(t, []string{"load_pcapfile", "query_pcapdb", "manage_pcapdb", "ip_info", "read_file"}, names)
}

func TestLoadSkillForgeFromEmbeddedZip(t *testing.T) {
	buf, err := testdata.Asset("data/aiforge/skill-only.zip")
	require.NoError(t, err)

	zipPath := filepath.Join(t.TempDir(), "skill-only.zip")
	require.NoError(t, os.WriteFile(zipPath, buf, 0o644))

	archive, err := LoadAIForgesFromZip(zipPath)
	require.NoError(t, err)
	require.Len(t, archive.AIForges, 1)

	forge := archive.AIForges[0]
	require.Equal(t, schema.FORGE_TYPE_SkillMD, forge.ForgeType)
	require.Equal(t, "embedded-skill", forge.ForgeName)
	require.Equal(t, "Embedded skill for aiforge import/export tests.", forge.Description)
	require.Equal(t, "Hello from embedded skill.", forge.InitPrompt)
	require.Equal(t, "owner:test", forge.Tags)
	require.NotEmpty(t, forge.FSBytes)

	loaded, err := aiskillloader.AIForgeToLoadedSkill(forge)
	require.NoError(t, err)
	content, err := loaded.FileSystem.ReadFile("scripts/helper.py")
	require.NoError(t, err)
	require.Equal(t, "print('hello')\n", string(content))

	renamed, err := LoadAIForgesFromZip(zipPath, WithImportNewName("renamed-skill"))
	require.NoError(t, err)
	require.Len(t, renamed.AIForges, 1)
	require.Equal(t, "renamed-skill", renamed.AIForges[0].ForgeName)

	db := newTestForgeDB(t)
	defer db.Close()

	imported, err := ImportAIForgesFromZip(db, zipPath, WithImportOverwrite(true))
	require.NoError(t, err)
	require.Len(t, imported, 1)

	stored, err := yakit.GetAIForgeByName(db, "embedded-skill")
	require.NoError(t, err)
	require.Equal(t, schema.FORGE_TYPE_SkillMD, stored.ForgeType)
	require.NotEmpty(t, stored.FSBytes)
}

func TestLoadAIForgesFromDirectory(t *testing.T) {
	root := t.TempDir()

	yakForge := &schema.AIForge{
		ForgeName:    "yak-dir-" + t.Name(),
		ForgeType:    schema.FORGE_TYPE_YAK,
		ForgeContent: "println('dir')",
	}
	require.NoError(t, dumpForgeToDir(yakForge, filepath.Join(root, yakForge.ForgeName), yakForge.ForgeName))

	skillDir := filepath.Join(root, "skill-dir")
	require.NoError(t, os.MkdirAll(filepath.Join(skillDir, "scripts"), 0o755))
	skillMD := `---
name: dir-skill
description: Directory skill for import test.
metadata:
  owner: test
---
Skill body from directory.
`
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillMD), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "scripts", "helper.py"), []byte("print('dir')\n"), 0o644))

	archive, err := LoadAIForgesFromZip(root)
	require.NoError(t, err)
	require.Len(t, archive.AIForges, 2)

	var loadedYak *schema.AIForge
	var loadedSkill *schema.AIForge
	for _, forge := range archive.AIForges {
		switch forge.ForgeName {
		case yakForge.ForgeName:
			loadedYak = forge
		case "dir-skill":
			loadedSkill = forge
		}
	}
	require.NotNil(t, loadedYak)
	require.Equal(t, schema.FORGE_TYPE_YAK, loadedYak.ForgeType)
	require.Equal(t, "println('dir')", loadedYak.ForgeContent)

	require.NotNil(t, loadedSkill)
	require.Equal(t, schema.FORGE_TYPE_SkillMD, loadedSkill.ForgeType)
	require.Equal(t, "Directory skill for import test.", loadedSkill.Description)
	require.Equal(t, "Skill body from directory.", loadedSkill.InitPrompt)
	require.Equal(t, "owner:test", loadedSkill.Tags)
	require.NotEmpty(t, loadedSkill.FSBytes)

	loadedSkillFS, err := aiskillloader.AIForgeToLoadedSkill(loadedSkill)
	require.NoError(t, err)
	helper, err := loadedSkillFS.FileSystem.ReadFile("scripts/helper.py")
	require.NoError(t, err)
	require.Equal(t, "print('dir')\n", string(helper))

	db := newTestForgeDB(t)
	defer db.Close()

	imported, err := ImportAIForgesFromZip(db, root, WithImportOverwrite(true))
	require.NoError(t, err)
	require.Len(t, imported, 2)

	_, err = yakit.GetAIForgeByName(db, yakForge.ForgeName)
	require.NoError(t, err)
	storedSkill, err := yakit.GetAIForgeByName(db, "dir-skill")
	require.NoError(t, err)
	require.Equal(t, schema.FORGE_TYPE_SkillMD, storedSkill.ForgeType)
}

func TestLoadAIForgesFromTarArchives(t *testing.T) {
	root := t.TempDir()

	yakForge := &schema.AIForge{
		ForgeName:    "yak-tar-" + t.Name(),
		ForgeType:    schema.FORGE_TYPE_YAK,
		ForgeContent: "println('tar archive')",
	}
	require.NoError(t, dumpForgeToDir(yakForge, filepath.Join(root, yakForge.ForgeName), yakForge.ForgeName))

	skillDir := filepath.Join(root, "skill-tar")
	require.NoError(t, os.MkdirAll(filepath.Join(skillDir, "scripts"), 0o755))
	skillMD := `---
name: tar-skill
description: Tar skill for import test.
metadata:
  owner: archive
---
Skill body from tar archive.
`
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillMD), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(skillDir, "scripts", "helper.py"), []byte("print('tar')\n"), 0o644))

	testCases := []struct {
		name    string
		pack    func(string, string) error
		archive string
	}{
		{name: "tar", pack: tarDir, archive: "bundle.tar"},
		{name: "tar.gz", pack: tarGzDir, archive: "bundle.tar.gz"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), tc.archive)
			require.NoError(t, tc.pack(root, archivePath))

			archive, err := LoadAIForgesFromZip(archivePath)
			require.NoError(t, err)
			require.Len(t, archive.AIForges, 2)

			var loadedYak *schema.AIForge
			var loadedSkill *schema.AIForge
			for _, forge := range archive.AIForges {
				switch forge.ForgeName {
				case yakForge.ForgeName:
					loadedYak = forge
				case "tar-skill":
					loadedSkill = forge
				}
			}
			require.NotNil(t, loadedYak)
			require.Equal(t, schema.FORGE_TYPE_YAK, loadedYak.ForgeType)
			require.Equal(t, yakForge.ForgeContent, loadedYak.ForgeContent)

			require.NotNil(t, loadedSkill)
			require.Equal(t, schema.FORGE_TYPE_SkillMD, loadedSkill.ForgeType)
			require.Equal(t, "Tar skill for import test.", loadedSkill.Description)
			require.Equal(t, "Skill body from tar archive.", loadedSkill.InitPrompt)

			db := newTestForgeDB(t)
			defer db.Close()

			imported, err := ImportAIForgesFromZip(db, archivePath, WithImportOverwrite(true))
			require.NoError(t, err)
			require.Len(t, imported, 2)

			storedSkill, err := yakit.GetAIForgeByName(db, "tar-skill")
			require.NoError(t, err)
			require.Equal(t, schema.FORGE_TYPE_SkillMD, storedSkill.ForgeType)
		})
	}
}

func tarDir(srcDir, tarPath string) error {
	file, err := os.Create(tarPath)
	if err != nil {
		return err
	}
	defer file.Close()

	tw := tar.NewWriter(file)
	defer tw.Close()

	return filepath.Walk(srcDir, func(current string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if current == srcDir {
			return nil
		}
		rel, err := filepath.Rel(srcDir, current)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = rel
		if info.IsDir() {
			header.Name += "/"
			return tw.WriteHeader(header)
		}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		f, err := os.Open(current)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
}

func tarGzDir(srcDir, tarGzPath string) error {
	file, err := os.Create(tarGzPath)
	if err != nil {
		return err
	}
	defer file.Close()

	gw := gzip.NewWriter(file)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	return filepath.Walk(srcDir, func(current string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if current == srcDir {
			return nil
		}
		rel, err := filepath.Rel(srcDir, current)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = rel
		if info.IsDir() {
			header.Name += "/"
			return tw.WriteHeader(header)
		}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		f, err := os.Open(current)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
}
