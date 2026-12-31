package aireact

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiskillloader"
	"github.com/yaklang/yaklang/common/ai/aid/aimem"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/mutate"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// allBuiltinSkills lists every built-in skill that ships with the binary.
// Update this slice when adding or removing embedded skills.
var allBuiltinSkills = []struct {
	name     string
	fsPath   string // path inside the embedded FS
	keywords []string
}{
	{"security-engineering", "skills/security-engineering/SKILL.md", []string{"授权边界", "证据优先", "可复现", "蓝队", "code-review", "pentest-task-design"}},
	{"code-review", "skills/code-review/SKILL.md", []string{"grep", "CWE-89", "CWE-77", "CWE-79"}},
	{"recon-planning", "skills/recon-planning/SKILL.md", []string{"Recon", "攻击面", "眼前的先测完", "子 Agent", "活站"}},
	{"pentest-task-design", "skills/pentest-task-design/SKILL.md", []string{"scan_port", "do_http_request", "Phase", "cybersecurity-risk"}},
	{"how-to-use-browser", "skills/how-to-use-browser/SKILL.md", []string{"snapshot", "click", "fill", "screenshot", "CDP"}},
	{"authorization-bypass", "skills/authorization-bypass/SKILL.md", []string{"IDOR", "WSTG-ATHZ-02", "Horizontal", "Vertical", "do_http_request"}},
	{"java-audit", "skills/java-audit/SKILL.md", []string{"java_project_probe", "java_audit", "RuoYi", "spring_boot", "scope-modules"}},
	{"http-packet-history", "skills/http-packet-history/SKILL.md", []string{"yaklang-system", "load_skill_resources"}},
	{"ai-history-memory", "skills/ai-history-memory/SKILL.md", []string{"yaklang-system", "load_skill_resources"}},
	{"yaklang-system", "skills/yaklang-system/SKILL.md", []string{"Yaklang", "Yakit", "Memfit", "grep_timeline_history", "amend_memory", "fetch_http_packet_by_id"}},
	{"pcap-analysis", "skills/pcap-analysis/SKILL.md", []string{"load_pcapfile", "query_pcapdb", "manage_pcapdb", "directly_call_tool_params_group", "tls_keylog_file", "dataset_id", "has_more", "ReferencesComplete"}},
	{"binary-reverse-reify", "skills/binary-reverse-reify/SKILL.md", []string{"reify_inspect", "reify_analyze", "reify_search", "reify_project", "directly_call_tool_params_group", "detail=summary", "error.code", "confidence", "truncated", "coverage"}},
	{"fuzztag", "skills/fuzztag/SKILL.md", []string{"fuzz.Strings", "笛卡尔积", "同步配对"}},
	{"fuzztag-reference", "skills/fuzztag-reference/SKILL.md", []string{"exec_fuzztag", "codecflow", "params", "别名"}},
	{"syntaxflow-rule", "skills/syntaxflow-rule/SKILL.md", []string{"UNSAFE", "#->", "check-syntaxflow-syntax", "matched=true"}},
	{"sf-rule-completion", "skills/sf-rule-completion/SKILL.md", []string{"syntaxflow_rule_completion", "rule_id", "risk 预设值", "check-syntaxflow-syntax"}},
	{"yaklang-codegen", "skills/yaklang-codegen/SKILL.md", []string{"YAK_MAIN", "poc.HTTPEx", "cli.check", "check_yaklang_syntax"}},
	{"risk-review", "skills/risk-review/SKILL.md", []string{"query_cybersecurity_risk", "get_cybersecurity_risk_evidence", "do_http_request", "triage_cybersecurity_risks", "false_positive", "duplicate", "inconclusive"}},
}

// Keep the reference skill complete as the engine's tag registry evolves.
func TestBuiltinFuzztagReferenceCoversRegistry(t *testing.T) {
	for _, name := range []string{"fuzztag", "fuzztag-reference"} {
		content, err := GetBuiltinSkillsFS().ReadFile("skills/" + name + "/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(content), "AITAG") || strings.Contains(string(content), "TOOL_PARAM_") {
			t.Errorf("%s exposes tool transport details that belong in tool USAGE", name)
		}
	}
	content, err := GetBuiltinSkillsFS().ReadFile("skills/fuzztag-reference/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	document := string(content)
	tags := append([]*mutate.FuzzTagDescription{}, mutate.GetAllFuzztags()...)
	tags = append(tags, mutate.FileTag()...)
	tags = append(tags, mutate.CodecTag()...)
	tags = append(tags, mutate.HotPatchFuzztag(nil), mutate.HotPatchDynFuzztag(nil))
	for _, tag := range tags {
		if !strings.Contains(document, "**"+tag.TagName+"**") {
			t.Errorf("reference is missing tag %q", tag.TagName)
		}
		for _, alias := range tag.Alias {
			if !strings.Contains(document, "`"+alias+"`") {
				t.Errorf("reference is missing alias %q for %q", alias, tag.TagName)
			}
		}
	}
}

func useTempBuiltinSkillReleaseDB(t *testing.T) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "profile.db")
	db, err := consts.CreateProfileDatabase(dbPath)
	if err != nil {
		t.Fatalf("failed to create temp profile db: %v", err)
	}

	originalResolver := builtinSkillReleaseDB
	builtinSkillReleaseDB = func() *gorm.DB {
		return db
	}

	t.Cleanup(func() {
		builtinSkillReleaseDB = originalResolver
		_ = db.Close()
	})
}

func useTempYakitHome(t *testing.T) string {
	t.Helper()
	// Config initializes process-wide database handles lazily. Resolve them
	// before switching HOME so a global handle cannot pin a test's temp directory.
	_ = consts.GetGormProfileDatabase()
	_ = consts.GetGormProjectDatabase()

	tempDir := t.TempDir()
	originalYakitHome := os.Getenv("YAKIT_HOME")
	if err := os.Setenv("YAKIT_HOME", tempDir); err != nil {
		t.Fatalf("failed to set YAKIT_HOME: %v", err)
	}
	consts.ResetYakitHomeOnce()

	t.Cleanup(func() {
		if err := os.Setenv("YAKIT_HOME", originalYakitHome); err != nil {
			t.Fatalf("failed to restore YAKIT_HOME: %v", err)
		}
		consts.ResetYakitHomeOnce()
	})

	return tempDir
}

// TestBuiltinSkillsFS_ContainsAllSkills verifies that the embedded filesystem
// contains all expected built-in SKILL.md files.
func TestBuiltinSkillsFS_ContainsAllSkills(t *testing.T) {
	fs := GetBuiltinSkillsFS()
	if fs == nil {
		t.Fatal("GetBuiltinSkillsFS() returned nil")
	}

	for _, skill := range allBuiltinSkills {
		content, err := fs.ReadFile(skill.fsPath)
		if err != nil {
			t.Errorf("failed to read %s from embedded FS: %v", skill.fsPath, err)
			continue
		}
		if len(content) == 0 {
			t.Errorf("%s is empty", skill.fsPath)
		}
		t.Logf("embedded %s size: %d bytes", skill.name, len(content))
	}
}

// TestBuiltinSkillsFS_AllMetaValid parses every built-in SKILL.md and validates
// the metadata fields and expected content keywords.
func TestBuiltinSkillsFS_AllMetaValid(t *testing.T) {
	fs := GetBuiltinSkillsFS()

	for _, skill := range allBuiltinSkills {
		t.Run(skill.name, func(t *testing.T) {
			content, err := fs.ReadFile(skill.fsPath)
			if err != nil {
				t.Fatalf("failed to read SKILL.md: %v", err)
			}

			meta, err := aiskillloader.ParseSkillMeta(string(content))
			if err != nil {
				t.Fatalf("ParseSkillMeta failed: %v", err)
			}

			if meta.Name != skill.name {
				t.Errorf("expected name %q, got %q", skill.name, meta.Name)
			}
			if meta.Description == "" {
				t.Error("description must not be empty")
			}
			if meta.GetDisplayName(aiskillloader.SkillLocaleZhCN) == "" {
				t.Errorf("metadata.%s must not be empty", aiskillloader.SkillMetadataDisplayNameZhCN)
			}
			if meta.Body == "" {
				t.Error("body must not be empty")
			}

			for _, kw := range skill.keywords {
				if !strings.Contains(meta.Body, kw) {
					t.Errorf("body missing expected keyword: %q", kw)
				}
			}

			t.Logf("parsed skill: name=%s, body_length=%d", meta.Name, len(meta.Body))
		})
	}
}

func TestSecurityEngineeringSkillIsMergedAndCompact(t *testing.T) {
	fs := GetBuiltinSkillsFS()
	if _, err := fs.ReadFile("skills/security-engineering/SKILL2.md"); err == nil {
		t.Fatal("SKILL2.md should be merged into SKILL.md and must not ship separately")
	}

	content, err := fs.ReadFile("skills/security-engineering/SKILL.md")
	if err != nil {
		t.Fatalf("read SKILL.md: %v", err)
	}
	body := string(content)
	if strings.Contains(body, "SKILL2") {
		t.Error("SKILL.md must not point at SKILL2.md after the merge")
	}
	for _, expected := range []string{
		"攻击面与信息收集",
		"红队 / 黑盒",
		"业务逻辑",
		"白盒",
		"Git 探索",
		"源码探索",
		"蓝队",
		"验收闸门",
		"禁止破坏",
		"可复现",
		"关键证据",
		"被动与主动并行",
		"把图画全",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("merged SKILL.md missing guidance %q", expected)
		}
	}
	if n := len([]rune(body)); n > 5600 {
		t.Errorf("merged SKILL.md should stay compact, got %d runes", n)
	}
}

// TestExtractBuiltinSkills_WritesToBuiltinSubdir verifies that
// ExtractBuiltinSkillsToDir places files under a "builtin/" subdirectory.
func TestExtractBuiltinSkills_WritesToBuiltinSubdir(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	tmpDir := t.TempDir()

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("ExtractBuiltinSkillsToDir failed: %v", err)
	}

	for _, skill := range allBuiltinSkills {
		relPath := strings.TrimPrefix(skill.fsPath, "skills/")
		expectedPath := filepath.Join(tmpDir, "builtin", relPath)

		info, err := os.Stat(expectedPath)
		if err != nil {
			t.Errorf("expected file at %s but got error: %v", expectedPath, err)
			continue
		}
		if info.Size() == 0 {
			t.Errorf("extracted file %s is empty", expectedPath)
		}
		if releasedAt, ok := getBuiltinSkillReleaseTime(relPath); !ok || releasedAt.IsZero() {
			t.Errorf("expected release time to be recorded for %s", relPath)
		}
		t.Logf("verified extracted: %s (%d bytes)", expectedPath, info.Size())
	}

	// Verify that files are NOT at the old (non-builtin) path
	oldPath := filepath.Join(tmpDir, "code-review", "SKILL.md")
	if _, err := os.Stat(oldPath); err == nil {
		t.Errorf("file should NOT exist at old path %s (should be under builtin/)", oldPath)
	}
}

func TestExtractBuiltinSkills_MigratesUnknownExistingFile(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	tmpDir := t.TempDir()
	relPath := strings.TrimPrefix(allBuiltinSkills[0].fsPath, "skills/")
	targetPath := filepath.Join(tmpDir, "builtin", relPath)
	customContent := []byte("user customized skill content\n")

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		t.Fatalf("failed to create target dir: %v", err)
	}
	if err := os.WriteFile(targetPath, customContent, 0o644); err != nil {
		t.Fatalf("failed to write custom skill file: %v", err)
	}

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("ExtractBuiltinSkillsToDir failed: %v", err)
	}

	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("failed to read preserved skill file: %v", err)
	}
	if string(got) == string(customContent) {
		t.Fatal("canonical skill must be upgraded to the embedded version")
	}
	legacyPath := filepath.Join(filepath.Dir(targetPath)+"-legacy", "SKILL.original.md")
	if preserved, err := os.ReadFile(legacyPath); err != nil || string(preserved) != string(customContent) {
		t.Fatalf("unknown local content must be preserved byte-for-byte, got %q, err=%v", preserved, err)
	}
	if raw := yakit.GetKey(builtinSkillReleaseDB(), builtinSkillReleaseKey(relPath)); raw == "" {
		t.Fatal("expected a release record after migration")
	}
}

func TestExtractBuiltinSkills_DoesNotReExtractAfterUserDeletesFile(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	tmpDir := t.TempDir()
	relPath := strings.TrimPrefix(allBuiltinSkills[0].fsPath, "skills/")
	targetPath := filepath.Join(tmpDir, "builtin", relPath)

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("first ExtractBuiltinSkillsToDir failed: %v", err)
	}
	if _, err := os.Stat(targetPath); err != nil {
		t.Fatalf("expected extracted file: %v", err)
	}

	if err := os.Remove(targetPath); err != nil {
		t.Fatalf("failed to remove skill file: %v", err)
	}

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("second ExtractBuiltinSkillsToDir failed: %v", err)
	}
	if _, err := os.Stat(targetPath); !os.IsNotExist(err) {
		t.Fatalf("expected file to remain deleted, stat err=%v", err)
	}
	if !isBuiltinSkillSuppressed(relPath) {
		t.Fatal("expected suppression record after user deleted a previously extracted builtin skill")
	}

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("third ExtractBuiltinSkillsToDir failed: %v", err)
	}
	if _, err := os.Stat(targetPath); !os.IsNotExist(err) {
		t.Fatal("expected file to stay absent on subsequent extracts")
	}
}

func TestExtractBuiltinSkills_ReExtractsAfterSuppressionCleared(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	tmpDir := t.TempDir()
	relPath := strings.TrimPrefix(allBuiltinSkills[0].fsPath, "skills/")
	targetPath := filepath.Join(tmpDir, "builtin", relPath)

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("first ExtractBuiltinSkillsToDir failed: %v", err)
	}
	if err := os.Remove(targetPath); err != nil {
		t.Fatalf("failed to remove skill file: %v", err)
	}
	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("second ExtractBuiltinSkillsToDir failed: %v", err)
	}
	if !isBuiltinSkillSuppressed(relPath) {
		t.Fatal("expected suppression record")
	}

	yakit.DelKey(builtinSkillReleaseDB(), builtinSkillSuppressedKey(relPath))
	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("third ExtractBuiltinSkillsToDir failed: %v", err)
	}
	if _, err := os.Stat(targetPath); err != nil {
		t.Fatalf("expected builtin skill file to be re-extracted after clearing suppression: %v", err)
	}
}

func TestExtractBuiltinSkills_PreservesModifiedFileAfterRelease(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	tmpDir := t.TempDir()
	relPath := strings.TrimPrefix(allBuiltinSkills[0].fsPath, "skills/")
	targetPath := filepath.Join(tmpDir, "builtin", relPath)

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("first ExtractBuiltinSkillsToDir failed: %v", err)
	}

	originalRelease := yakit.GetKey(builtinSkillReleaseDB(), builtinSkillReleaseKey(relPath))
	if originalRelease == "" {
		t.Fatal("expected release record after initial extraction")
	}

	customContent := []byte("user modified after release\n")
	if err := os.WriteFile(targetPath, customContent, 0o644); err != nil {
		t.Fatalf("failed to modify skill file: %v", err)
	}

	releasedAt, ok := getBuiltinSkillReleaseTime(relPath)
	if !ok {
		t.Fatal("expected parsed release time after initial extraction")
	}
	modifiedAt := releasedAt.Add(2 * time.Second)
	if err := os.Chtimes(targetPath, modifiedAt, modifiedAt); err != nil {
		t.Fatalf("failed to update skill file mtime: %v", err)
	}

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("second ExtractBuiltinSkillsToDir failed: %v", err)
	}

	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("failed to read modified skill file: %v", err)
	}
	if string(got) != string(customContent) {
		t.Fatalf("modified skill file was overwritten, got %q", string(got))
	}
	if currentRelease := yakit.GetKey(builtinSkillReleaseDB(), builtinSkillReleaseKey(relPath)); currentRelease != originalRelease {
		t.Fatalf("expected release record to remain unchanged, got %q want %q", currentRelease, originalRelease)
	}
	if info, err := os.Stat(targetPath); err != nil {
		t.Fatalf("failed to stat modified skill file: %v", err)
	} else if !info.ModTime().After(releasedAt) {
		t.Fatalf("expected modified skill file mtime %v to be after release time %v", info.ModTime(), releasedAt)
	}
}

func TestExtractBuiltinSkills_MigrationDoesNotTrustReleaseTimestamp(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	tmpDir := t.TempDir()
	relPath := strings.TrimPrefix(allBuiltinSkills[0].fsPath, "skills/")
	targetPath := filepath.Join(tmpDir, "builtin", relPath)
	customContent := []byte("keep legacy customized content\n")

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		t.Fatalf("failed to create target dir: %v", err)
	}
	if err := os.WriteFile(targetPath, customContent, 0o644); err != nil {
		t.Fatalf("failed to seed custom skill file: %v", err)
	}

	legacyReleaseAt := time.Now().Add(2 * time.Hour)
	markBuiltinSkillReleased(relPath, legacyReleaseAt)
	olderMtime := legacyReleaseAt.Add(-1 * time.Hour)
	if err := os.Chtimes(targetPath, olderMtime, olderMtime); err != nil {
		t.Fatalf("failed to backdate skill file mtime: %v", err)
	}

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("ExtractBuiltinSkillsToDir failed: %v", err)
	}

	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("failed to read preserved legacy skill file: %v", err)
	}
	if string(got) == string(customContent) {
		t.Fatal("canonical skill must be upgraded even when the old mtime is misleading")
	}
	legacyPath := filepath.Join(filepath.Dir(targetPath)+"-legacy", "SKILL.original.md")
	if preserved, err := os.ReadFile(legacyPath); err != nil || string(preserved) != string(customContent) {
		t.Fatalf("old content must survive migration, got %q, err=%v", preserved, err)
	}
	currentRelease, ok := getBuiltinSkillReleaseTime(relPath)
	if !ok {
		t.Fatal("expected existing release record to remain readable")
	}
	if info, err := os.Stat(targetPath); err != nil {
		t.Fatalf("failed to stat legacy skill file: %v", err)
	} else if info.ModTime().UnixMilli() != currentRelease.UnixMilli() {
		t.Fatalf("expected release record to match the new file, got %v want %v", currentRelease, info.ModTime())
	}
}

func TestExtractBuiltinSkills_ReleaseRecordMatchesWrittenFileTime(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	tmpDir := t.TempDir()
	relPath := strings.TrimPrefix(allBuiltinSkills[0].fsPath, "skills/")
	targetPath := filepath.Join(tmpDir, "builtin", relPath)

	if err := ExtractBuiltinSkillsToDir(tmpDir); err != nil {
		t.Fatalf("ExtractBuiltinSkillsToDir failed: %v", err)
	}

	info, err := os.Stat(targetPath)
	if err != nil {
		t.Fatalf("failed to stat extracted skill file: %v", err)
	}
	releasedAt, ok := getBuiltinSkillReleaseTime(relPath)
	if !ok {
		t.Fatal("expected release record after extraction")
	}
	if releasedAt.UnixMilli() != info.ModTime().UnixMilli() {
		t.Fatalf("expected release record %v to match file mod time %v", releasedAt, info.ModTime())
	}
}

// TestBuiltinSkills_LoadedByReAct creates a ReAct instance WITHOUT disabling
// auto-skills and verifies that all built-in skills are loaded.
func TestBuiltinSkills_LoadedByReAct(t *testing.T) {
	react, err := NewReAct(
		aicommon.WithMemoryTriage(aimem.NewMockMemoryTriage()),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithDisableSessionTitleGeneration(true),
		aicommon.WithDisableIntentRecognition(true),
		// NOTE: NOT setting WithDisableAutoSkills(true) — built-in skills should load
	)
	if err != nil {
		t.Fatalf("NewReAct failed: %v", err)
	}

	loader := react.config.GetSkillLoader()
	if loader == nil {
		t.Fatal("skill loader should not be nil when auto-skills are enabled")
	}

	if !loader.HasSkills() {
		t.Fatal("expected at least one skill to be loaded")
	}

	metas := loader.AllSkillMetas()
	loadedNames := make(map[string]bool, len(metas))
	for _, m := range metas {
		loadedNames[m.Name] = true
	}

	for _, skill := range allBuiltinSkills {
		if !loadedNames[skill.name] {
			names := make([]string, 0, len(loadedNames))
			for n := range loadedNames {
				names = append(names, n)
			}
			t.Errorf("built-in skill %q not found; available: %v", skill.name, names)
		} else {
			t.Logf("found built-in skill: %s", skill.name)
		}
	}
}

// TestBuiltinSkills_DisabledWhenRequested creates a ReAct instance WITH
// DisableAutoSkills and verifies that no built-in skills are loaded.
func TestBuiltinSkills_DisabledWhenRequested(t *testing.T) {
	react, err := NewTestReAct() // NewTestReAct sets WithDisableAutoSkills(true)
	if err != nil {
		t.Fatalf("NewTestReAct failed: %v", err)
	}

	loader := react.config.GetSkillLoader()
	if loader != nil && loader.HasSkills() {
		metas := loader.AllSkillMetas()
		names := make([]string, len(metas))
		for i, m := range metas {
			names[i] = m.Name
		}
		t.Fatalf("expected no skills when auto-skills disabled, but found: %v", names)
	}

	t.Log("confirmed: no built-in skills loaded when DisableAutoSkills is set")
}

func TestBuiltinSkills_DisabledDoesNotExtractBuiltinFiles(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	tempYakitHome := useTempYakitHome(t)

	_, err := NewReAct(
		aicommon.WithMemoryTriage(aimem.NewMockMemoryTriage()),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithDisableSessionTitleGeneration(true),
		aicommon.WithDisableIntentRecognition(true),
		aicommon.WithDisableAutoSkills(true),
	)
	if err != nil {
		t.Fatalf("NewReAct failed: %v", err)
	}

	relPath := strings.TrimPrefix(allBuiltinSkills[0].fsPath, "skills/")
	extractedPath := filepath.Join(tempYakitHome, "ai-skills", "builtin", relPath)
	if _, err := os.Stat(extractedPath); err == nil {
		t.Fatalf("builtin skill should not be extracted when auto-skills are disabled: %s", extractedPath)
	} else if !os.IsNotExist(err) {
		t.Fatalf("failed to stat builtin skill path %s: %v", extractedPath, err)
	}
	if raw := yakit.GetKey(builtinSkillReleaseDB(), builtinSkillReleaseKey(relPath)); raw != "" {
		t.Fatalf("expected no release record when auto-skills are disabled, got %q", raw)
	}
}

func TestBuiltinSystemSkillsDefaultContext(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	targetDir := t.TempDir()
	currentFS := GetBuiltinSkillsFS()
	oldFS := filesys.NewVirtualFs()

	// 1. Seed a tracked installation with the two former auto-loaded skills.
	// Use the real extractor and DB sync so upgrading is not a fresh-install-only check.
	for _, name := range []string{"ai-history-memory", "http-packet-history"} {
		path := "skills/" + name + "/SKILL.md"
		raw, err := currentFS.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		old := strings.Replace(string(raw), `auto_load: "false"`, `auto_load: "true"`, 1)
		old = strings.Replace(old, "disable-model-invocation: true\n", "", 1)
		oldFS.AddFile(path, old)
	}
	builtinSkillsFS = oldFS
	t.Cleanup(func() { builtinSkillsFS = currentFS })
	if err := ExtractBuiltinSkillsToDir(targetDir); err != nil {
		t.Fatal(err)
	}
	builtinSkillsFS = currentFS
	if err := ExtractBuiltinSkillsToDir(targetDir); err != nil {
		t.Fatal(err)
	}

	// 2. The upgraded disk and DB expose one system guide plus unchanged FuzzTag.
	// Old names remain explicit compatibility entries, without duplicate defaults.
	loader, err := aiskillloader.NewAutoSkillLoader(aiskillloader.WithAutoLoad_LocalDir(targetDir))
	if err != nil {
		t.Fatal(err)
	}
	manager := aiskillloader.NewSkillsContextManager(loader)
	// 绑定真实 Timeline: 默认加载的技能正文先进入 Open, 冻结事务提交后才提升进
	// SemiDynamic1 的单一技能块。这里模拟既有冻结提交, 验证两处内容都可读。
	builtinTestCfg := aicommon.NewConfig(context.Background(), aicommon.WithDisableAutoSkills(true))
	if sink := aicommon.NewSkillContentTimelineAdapter(builtinTestCfg.GetTimeline(), builtinTestCfg.AcquireId); sink != nil {
		manager.BindTimelineSink(sink)
	}
	manager.LoadDefaultSkills()
	builtinTestCfg.GetTimeline().FreezeAll()
	if len(loader.AllSkillMetas()) != len(allBuiltinSkills) {
		t.Fatal("upgrade left unexpected skill copies")
	}
	for _, meta := range loader.AllSkillMetas() {
		expected := meta.Name == "yaklang-system" || meta.Name == "fuzztag"
		if manager.IsSkillLoaded(meta.Name) != expected || manager.IsAutoSkillLoadedAndUnfolded(meta.Name) != expected {
			t.Errorf("unexpected default loading state for %s", meta.Name)
		}
		forge, err := yakit.GetAIForgeByName(builtinSkillReleaseDB(), meta.Name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(forge.Tags, "auto_load:true") != expected {
			t.Errorf("DB default loading metadata differs for %s", meta.Name)
		}
	}
	// 默认加载的正文已经冻结, 统一渲染为一个技能块, 每条 item 携带自动加载来源。
	rendered := manager.RenderStable()
	if strings.Contains(rendered, "[source: user-forced]") {
		t.Fatal("default skills must not carry user-forced source markers")
	}
	for _, text := range []string{"FuzzTag 文本生成", "grep_timeline_history", "read_memory", "amend_memory", "list_yak_projects", "query_http_packet_history", "fetch_http_packet_by_id", "manage_knowledge_base", "query_knowledge_base", "token_limit", "all=true", "per_entry_token_limit", "@yaklang-system/reference.md"} {
		if !strings.Contains(rendered, text) {
			t.Errorf("default prompt missing %q", text)
		}
	}
	if strings.Contains(rendered, "items, err = aihistory.Query") {
		t.Fatal("detailed examples must remain on demand")
	}

	// 3. Load the merged resource by its advertised path; both original API
	// examples and HTTPFlow compatibility guidance must still be available.
	result, err := manager.LoadSkillResource("yaklang-system", "reference.md")
	if err != nil {
		t.Fatal(err)
	}
	if result.FuzzyMatched || result.IsTruncated || result.ContentSize == 0 {
		t.Fatalf("reference must load fully by its exact path: %+v", result)
	}
	builtinTestCfg.GetTimeline().FreezeAll()
	for _, text := range []string{"items, err = aihistory.Query", "items, err = aimemory.Search", "projects, err = db.ListYakProjects", "files, err = item.ExportPackets", "db.QueryHTTPFlowByID", "db.SaveHTTPFlowInstance"} {
		if !strings.Contains(manager.RenderStable(), text) {
			t.Errorf("merged reference missing %q", text)
		}
	}
}

func TestBuiltinFuzztagDefaultReActLoop(t *testing.T) {
	useTempBuiltinSkillReleaseDB(t)
	useTempYakitHome(t)
	react, err := NewReAct(
		aicommon.WithMemoryTriage(aimem.NewMockMemoryTriage()),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithDisableSessionTitleGeneration(true),
		aicommon.WithDisableIntentRecognition(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	loop, err := reactloops.CreateLoopByName("default", react)
	if err != nil {
		t.Fatal(err)
	}
	manager := loop.GetSkillsContextManager()
	if manager == nil || !manager.IsAutoSkillLoadedAndUnfolded("fuzztag") {
		t.Fatal("fresh ReAct loop must include fuzztag")
	}
	if manager.IsSkillLoaded("fuzztag-reference") {
		t.Fatal("fresh ReAct loop must not include reference body")
	}
	forge, err := yakit.GetAIForgeByName(builtinSkillReleaseDB(), "fuzztag")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(forge.Tags, "auto_load:true") {
		t.Fatal("default-load metadata must survive skill-to-forge synchronization")
	}
}
