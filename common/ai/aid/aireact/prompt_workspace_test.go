package aireact

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/ytoken"
)

// The environment block must stay a small, stable coordinate block. It is
// independent of workspace sources: their live configuration comes from Timeline,
// while this block separates the session fallback path from artifacts.
func TestPromptEnvironmentStableAcrossDynamicChanges(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	artifacts := filepath.Join(t.TempDir(), "not-created-artifacts")
	r, err := NewTestReAct(aicommon.WithContext(ctx), aicommon.WithWorkdir(artifacts))
	require.NoError(t, err)
	wd := t.TempDir()
	r.promptManager.workdir = wd
	input := &reactloops.LoopPromptAssemblyInput{
		Nonce: "artifacts-test", UserQuery: "inspect the project", Schema: `{"type":"object"}`,
		ExtraCapabilities: "recommended skill alpha; recommended tool alpha", InjectedMemory: "memory alpha",
	}
	r.AddToTimeline("test", "first observation")
	first, err := r.AssembleLoopPrompt(nil, input)
	require.NoError(t, err)
	firstSections := first.Sections
	var environmentBlock string
	for _, section := range firstSections {
		for _, child := range section.Children {
			if child.Key == "section.semi_dynamic_1.environment" {
				environmentBlock = child.Content
			}
		}
	}
	require.Contains(t, environmentBlock, "OS/Arch:")
	require.Contains(t, environmentBlock, "AI Artifacts dir: "+artifacts)
	require.Contains(t, environmentBlock, "Session working dir: "+r.config.GetImplicitWorkDir())
	require.Contains(t, environmentBlock, "产物目录")
	require.NotContains(t, environmentBlock, wd)
	require.NotContains(t, environmentBlock, "# Workspace Context")
	require.NotContains(t, environmentBlock, "\nworking dir:")
	require.Less(t, ytoken.CalcTokenCount(environmentBlock), 300, "environment block must remain small")
	t.Logf("environment: %d bytes, %d local tokens", len(environmentBlock), ytoken.CalcTokenCount(environmentBlock))
	require.NoDirExists(t, artifacts, "prompt rendering must not create artifacts")
	gitDir := filepath.Join(wd, ".git", "objects")
	require.NoError(t, os.MkdirAll(gitDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(gitDir, "workspace-scan-sentinel"), []byte(strings.Repeat("data", 1000)), 0600))
	input.ExtraCapabilities = "recommended skill beta; recommended tool beta"
	input.InjectedMemory = "memory beta"
	r.AddToTimeline("test", "second observation")
	second, err := r.AssembleLoopPrompt(nil, input)
	require.NoError(t, err)
	require.NotContains(t, second.Prompt, "workspace-scan-sentinel")
	require.NotContains(t, second.Prompt, "working dir glance:")
	require.Equal(t, 1, strings.Count(second.Prompt, "# Environment"))
	require.Equal(t, 0, strings.Count(second.Prompt, "# Workspace Context"))
	require.Equal(t, 0, strings.Count(second.Prompt, "# Runtime"))
	require.Equal(t, 0, strings.Count(second.Prompt, "# AI Artifacts"))
	require.Contains(t, second.Prompt, "OS/Arch:")
	require.Contains(t, second.Prompt, "AI Artifacts dir: "+artifacts)
	require.Contains(t, second.Prompt, "Session working dir: "+r.config.GetImplicitWorkDir())
	require.NotContains(t, second.Prompt, "\nworking dir:")
	require.Equal(t, 1, strings.Count(second.Prompt, "# Current Time"))
	require.NoDirExists(t, artifacts)
	openAt := strings.Index(first.Prompt, "# Timeline Memory (Open Tail)")
	require.Positive(t, openAt)
	require.Equal(t, first.Prompt[:openAt], second.Prompt[:strings.Index(second.Prompt, "# Timeline Memory (Open Tail)")])
	sections := second.Sections
	for _, section := range sections {
		for _, child := range section.Children {
			switch child.Key {
			case "section.semi_dynamic_1.environment":
				require.Equal(t, environmentBlock, child.Content)
			case "section.dynamic.extra_capabilities":
				require.Contains(t, child.Content, "recommended skill beta")
			case "section.dynamic.current_time":
				require.NotEmpty(t, child.Content)
			}
		}
	}
	restore := aiprojection.SetMinCachableUserSegmentBytesForTest(0)
	defer restore()
	wire1 := aiprojection.ProjectAndObserve("test-model", first.Prompt)
	wire2 := aiprojection.ProjectAndObserve("test-model", second.Prompt)
	require.True(t, wire1.IsHijacked)
	require.True(t, wire2.IsHijacked)
	artifactsMessage := -1
	for i, message := range wire1.Messages {
		encoded, err := json.Marshal(message)
		require.NoError(t, err)
		if strings.Contains(string(encoded), "# Environment") {
			artifactsMessage = i
			require.NotContains(t, string(encoded), "first observation")
			require.NotContains(t, string(encoded), "# Current Time")
		}
	}
	require.GreaterOrEqual(t, artifactsMessage, 0)
	require.Greater(t, len(wire2.Messages), artifactsMessage)
	require.Equal(t, wire1.Messages[:artifactsMessage+1], wire2.Messages[:artifactsMessage+1])
}

func TestPromptEnvironmentConfiguredPathIsReadOnly(t *testing.T) {
	cfg := &aicommon.Config{}
	require.Empty(t, cfg.GetConfiguredWorkDir())
	require.False(t, cfg.IsWorkDirReady())
	dir := filepath.Join(t.TempDir(), "artifacts")
	cfg.Workdir = dir
	require.Equal(t, dir, cfg.GetConfiguredWorkDir())
	require.False(t, cfg.IsWorkDirReady(), "reading a configured path must not initialize the directory")
	cfg.SetWorkDir(dir)
	cfg.SetWorkDir("replacement-is-ignored")
	require.Equal(t, dir, cfg.GetConfiguredWorkDir())
	require.NoDirExists(t, dir)
	for _, path := range []string{`D:\AI Artifacts\session`, "/srv/artifacts/session"} {
		m := &aicommon.PromptMaterials{OSArch: "darwin/arm64", AIArtifactsDir: path}
		text := m.EnvironmentContext()
		require.Contains(t, text, "# Environment")
		require.Contains(t, text, "OS/Arch: darwin/arm64")
		require.Contains(t, text, "AI Artifacts dir: "+path)
		require.Contains(t, text, "产物目录")
		require.Contains(t, text, "工具进程的 cwd 不会自动切换")
		require.NotContains(t, text, "working dir")
		require.NotContains(t, text, "# Workspace Context")
		require.NotContains(t, text, "# Runtime")
	}
	require.Empty(t, (&aicommon.PromptMaterials{}).EnvironmentContext())
	implicit := filepath.Join(t.TempDir(), "not-created-working-directory")
	text := (&aicommon.PromptMaterials{SessionWorkDir: implicit}).EnvironmentContext()
	require.Contains(t, text, "Session working dir: "+implicit)
	require.NotContains(t, text, "AI Artifacts dir:")
	require.NoDirExists(t, implicit, "rendering the coordinate block must not create directories")
}
