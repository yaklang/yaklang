package aicommon

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newAIWorkSpaceTestSnapshot(id int64, name string, directories ...string) *AIWorkSpaceSnapshot {
	return NormalizeAIWorkSpaceSnapshot(&AIWorkSpaceSnapshot{
		ID:          id,
		Name:        name,
		Directories: directories,
	})
}

func countActiveAIWorkSpaceItems(tl *Timeline) int {
	tl.mu.RLock()
	defer tl.mu.RUnlock()
	count := 0
	for _, id := range tl.idToTimelineItem.Keys() {
		item, ok := tl.idToTimelineItem.Get(id)
		if !ok || item == nil || item.deleted {
			continue
		}
		if op, ok := item.value.(*PromotableTimelineItem); ok && op.Kind == TimelinePromotedKindAIWorkSpace {
			count++
		}
	}
	return count
}

func TestAIWorkSpaceTimelineInitialDeltaAndFreezeCompaction(t *testing.T) {
	tl := NewTimeline(nil, nil)
	tl.SetTimelineBucketByteSize(-1)

	initial := newAIWorkSpaceTestSnapshot(7, "workspace-a", "/a", "/b")
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, initial))
	require.False(t, tl.ApplyAIWorkSpaceSnapshot(2, initial), "same snapshot must be a no-op")

	blocks := RenderTimelineFrozenOpen(tl)
	require.Contains(t, blocks.Open, "workspace_initial")
	require.Contains(t, blocks.Open, "workspace-a")
	require.Contains(t, blocks.Open, "primary directory: /a")
	require.Contains(t, blocks.Open, "/a")
	require.Empty(t, blocks.AIWorkSpaceContext, "clean state is only materialized at freeze")

	changed := newAIWorkSpaceTestSnapshot(7, "workspace-a", "/b", "/c")
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(3, changed))
	blocks = RenderTimelineFrozenOpen(tl)
	require.Contains(t, blocks.Open, "workspace_delta")
	require.Contains(t, blocks.Open, "added directories")
	require.Contains(t, blocks.Open, "/c")
	require.Contains(t, blocks.Open, "removed directories")
	require.Contains(t, blocks.Open, "/a")
	require.Contains(t, blocks.Open, "directories:\n- /b\n- /c", "each delta must convey the complete current order")

	require.Equal(t, []string{"/b", "/c"}, tl.CurrentAIWorkSpaceSnapshot().Directories)

	tl.FreezeAll()
	blocks = RenderTimelineFrozenOpen(tl)
	require.Empty(t, blocks.Open, "freeze seals all pending workspace deltas")
	require.Contains(t, blocks.AIWorkSpaceContext, "Frozen AI Workspace State")
	require.Contains(t, blocks.AIWorkSpaceContext, "primary directory: /b")
	require.Contains(t, blocks.AIWorkSpaceContext, "/b")
	require.Contains(t, blocks.AIWorkSpaceContext, "/c")
	require.NotContains(t, blocks.AIWorkSpaceContext, "/a")
	require.NotContains(t, blocks.AIWorkSpaceContext, "[workspace_delta]")
	require.Equal(t, 1, countActiveAIWorkSpaceItems(tl), "freeze keeps only the newest self-contained state")

	raw, err := MarshalTimeline(tl)
	require.NoError(t, err)
	restored, err := UnmarshalTimeline(raw)
	require.NoError(t, err)
	require.Equal(t, blocks.AIWorkSpaceContext, RenderTimelineFrozenOpen(restored).AIWorkSpaceContext)
	require.Equal(t, []string{"/b", "/c"}, restored.CurrentAIWorkSpaceSnapshot().Directories)
}

func TestAIWorkSpaceTimelinePreservesPrimaryDirectory(t *testing.T) {
	tl := NewTimeline(nil, nil)
	initial := newAIWorkSpaceTestSnapshot(7, "workspace", " /z-primary ", "/a-other", "/z-primary", " ")
	require.Equal(t, []string{"/z-primary", "/a-other"}, initial.Directories)
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, initial))
	require.Contains(t, RenderTimelineFrozenOpen(tl).Open, "primary directory: /z-primary")
	tl.FreezeAll()
	require.Contains(t, RenderTimelineFrozenOpen(tl).AIWorkSpaceContext, "primary directory: /z-primary")

	// Changing only the order must still change the primary directory.
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(2, newAIWorkSpaceTestSnapshot(7, "workspace", "/a-other", "/z-primary")))
	require.Contains(t, RenderTimelineFrozenOpen(tl).Open, "primary directory: /a-other")
	tl.FreezeAll()
	raw, err := MarshalTimeline(tl)
	require.NoError(t, err)
	restored, err := UnmarshalTimeline(raw)
	require.NoError(t, err)
	require.Equal(t, []string{"/a-other", "/z-primary"}, restored.CurrentAIWorkSpaceSnapshot().Directories)
	require.Contains(t, RenderTimelineFrozenOpen(restored).AIWorkSpaceContext, "primary directory: /a-other")
}

func TestAIWorkSpaceTimelineEmptyDirectoriesRemainBound(t *testing.T) {
	tl := NewTimeline(nil, nil)
	empty := newAIWorkSpaceTestSnapshot(7, "empty-workspace")
	require.NotNil(t, empty)
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, empty))
	require.NotContains(t, RenderTimelineFrozenOpen(tl).Open, "[INVALID]")
	require.Contains(t, RenderTimelineFrozenOpen(tl).Open, "Use the AI Artifacts dir from Environment")
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(2, newAIWorkSpaceTestSnapshot(7, "empty-workspace", "/retired-root")))
	tl.FreezeAll()
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(3, empty))
	require.NotNil(t, tl.CurrentAIWorkSpaceSnapshot(), "empty directories must not unbind the session")
	require.Empty(t, tl.CurrentAIWorkSpaceSnapshot().Directories)
	require.Contains(t, RenderTimelineFrozenOpen(tl).Open, "primary directory: none")
	tl.FreezeAll()
	raw, err := MarshalTimeline(tl)
	require.NoError(t, err)
	restored, err := UnmarshalTimeline(raw)
	require.NoError(t, err)
	require.Equal(t, empty, restored.CurrentAIWorkSpaceSnapshot())
	context := RenderTimelineFrozenOpen(restored).AIWorkSpaceContext
	require.Contains(t, context, "empty-workspace")
	require.Contains(t, context, "directories: []")
	require.Contains(t, context, "Use the AI Artifacts dir from Environment")
	require.NotContains(t, context, "/retired-root")
	snapshot, err := restored.captureCompressionSnapshot()
	require.NoError(t, err)
	require.Contains(t, snapshot.ExactText, "directories: []")
	require.NotContains(t, snapshot.ExactText, "/retired-root")
	require.True(t, restored.ApplyAIWorkSpaceSnapshot(4, newAIWorkSpaceTestSnapshot(7, "empty-workspace", "/new-root")))
	require.Equal(t, []string{"/new-root"}, restored.CurrentAIWorkSpaceSnapshot().Directories)
}

func TestAIWorkSpaceTimelineRenameAndIdentityIsImmutable(t *testing.T) {
	tl := NewTimeline(nil, nil)
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, newAIWorkSpaceTestSnapshot(1, "old-name", "/a")))
	require.False(t, tl.ApplyAIWorkSpaceSnapshot(2, newAIWorkSpaceTestSnapshot(2, "other", "/b")),
		"a running session must not switch workspace identity")

	require.True(t, tl.ApplyAIWorkSpaceSnapshot(2, newAIWorkSpaceTestSnapshot(1, "new-name", "/a")))
	blocks := RenderTimelineFrozenOpen(tl)
	require.Contains(t, blocks.Open, "renamed_from: old-name")
	require.NotContains(t, blocks.Open, "added directories")
	require.NotContains(t, blocks.Open, "removed directories")

	tl.FreezeAll()
	blocks = RenderTimelineFrozenOpen(tl)
	require.Contains(t, blocks.AIWorkSpaceContext, "new-name")
	require.NotContains(t, blocks.AIWorkSpaceContext, "old-name")
}

func TestAIWorkSpaceTimelineDeleteKeepsRunningSessionUnbound(t *testing.T) {
	tl := NewTimeline(nil, nil)
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, newAIWorkSpaceTestSnapshot(9, "workspace", "/a")))
	require.True(t, tl.ClearAIWorkSpace(2, 9))
	require.False(t, tl.ClearAIWorkSpace(3, 9), "a tombstone is idempotent")
	require.Nil(t, tl.CurrentAIWorkSpaceSnapshot())

	blocks := RenderTimelineFrozenOpen(tl)
	require.Contains(t, blocks.Open, "TOMBSTONE")
	require.Contains(t, blocks.Open, "若无新快照则会话未绑定")

	tl.FreezeAll()
	require.Empty(t, RenderTimelineFrozenOpen(tl).AIWorkSpaceContext)
	require.Nil(t, tl.CurrentAIWorkSpaceSnapshot())
}

func TestAIWorkSpaceTimelineRestoresOpenDeltaBeforeFreeze(t *testing.T) {
	tl := NewTimeline(nil, nil)
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, newAIWorkSpaceTestSnapshot(3, "workspace", "/a")))
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(2, newAIWorkSpaceTestSnapshot(3, "workspace", "/a", "/b")))

	raw, err := MarshalTimeline(tl)
	require.NoError(t, err)
	restored, err := UnmarshalTimeline(raw)
	require.NoError(t, err)
	require.Equal(t, []string{"/a", "/b"}, restored.CurrentAIWorkSpaceSnapshot().Directories)
	require.False(t, restored.ApplyAIWorkSpaceSnapshot(3, newAIWorkSpaceTestSnapshot(3, "workspace", "/a", "/b")))
	restored.FreezeAll()
	rendered := RenderTimelineFrozenOpen(restored).AIWorkSpaceContext
	require.Contains(t, rendered, "/a")
	require.Contains(t, rendered, "/b")
	require.Equal(t, 1, countActiveAIWorkSpaceItems(restored))
}

func TestHighStaticContainsAIWorkspaceReadWritePolicy(t *testing.T) {
	for _, protocol := range []PromptProtocol{PromptProtocolTextStream, PromptProtocolFunctionCall} {
		text := AgentPrompts(ypb.AgentModeSecurity).HighStatic(protocol)
		require.Contains(t, text, "工作区边界")
		require.Contains(t, text, "默认的读取和写入目的地")
		require.Contains(t, text, "primary directory")
		require.Contains(t, text, "AI Artifacts dir 保存工具输出")
		require.Contains(t, text, "workspace_delta")
		require.Contains(t, text, "不会自动切换工具进程的 cwd")
		require.Contains(t, text, "相对路径转换为绝对路径")
		require.Contains(t, text, "不删除磁盘文件或撤销访问权限")
		require.NotContains(t, text, strings.Repeat("x", 32), "high-static must not embed workspace-specific data")
	}
}

func TestAIWorkSpaceFlowsThroughSharedPromptMaterials(t *testing.T) {
	tl := NewTimeline(nil, nil)
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, newAIWorkSpaceTestSnapshot(5, "prompt-workspace", "/prompt/a", "/prompt/b")))
	tl.FreezeAll()

	blocks := RenderTimelineFrozenOpen(tl)
	require.Contains(t, blocks.AIWorkSpaceContext, "/prompt/a")
	materials := &PromptMaterials{}
	ApplyPromptFrozenOpenMaterials(materials, PromptFrozenOpenMaterials{
		AIWorkSpaceContext: blocks.AIWorkSpaceContext,
	})
	require.Equal(t, blocks.AIWorkSpaceContext, materials.SemiDynamicData()["AIWorkSpaceContext"])

	rendered, err := RenderPromptTemplate("test-ai-workspace-semi", SharedSemiDynamic1Template, materials.SemiDynamicData())
	require.NoError(t, err)
	require.Contains(t, rendered, "AI_WORKSPACE_CONTEXT")
	require.Contains(t, rendered, "/prompt/a")
	require.Contains(t, rendered, "/prompt/b")

	highStatic, err := RenderPromptTemplate("test-ai-workspace-high-static", AgentPrompts(ypb.AgentModeSecurity).HighStatic(PromptProtocolTextStream), nil)
	require.NoError(t, err)
	require.Contains(t, highStatic, "默认的读取和写入目的地")
	require.Contains(t, highStatic, "primary directory")
	require.Contains(t, highStatic, "AI Artifacts dir 保存工具输出")
	require.NotContains(t, highStatic, "prompt-workspace")
	require.NotContains(t, highStatic, "/prompt/a")
}

func TestAIWorkSpaceFreezeDoesNotChangeHighStaticBytes(t *testing.T) {
	before := AgentPrompts(ypb.AgentModeSecurity).HighStatic(PromptProtocolTextStream)
	tl := NewTimeline(nil, nil)
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, newAIWorkSpaceTestSnapshot(1, "workspace", "/a")))
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(2, newAIWorkSpaceTestSnapshot(1, "workspace", "/b")))
	tl.FreezeAll()
	require.Equal(t, before, AgentPrompts(ypb.AgentModeSecurity).HighStatic(PromptProtocolTextStream),
		"workspace mutations must only change Timeline Open / SemiDynamic1")
}

func TestAIWorkSpaceCompressionUsesCleanStateNotDeltaChain(t *testing.T) {
	tl := NewTimeline(nil, nil)
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(1, newAIWorkSpaceTestSnapshot(4, "workspace", "/a")))
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(2, newAIWorkSpaceTestSnapshot(4, "workspace", "/a", "/b")))
	require.True(t, tl.ApplyAIWorkSpaceSnapshot(3, newAIWorkSpaceTestSnapshot(4, "workspace", "/b")))

	snapshot, err := tl.captureCompressionSnapshot()
	require.NoError(t, err)
	require.Contains(t, snapshot.ExactText, "/b")
	require.Equal(t, 1, strings.Count(snapshot.ExactText, "Frozen AI Workspace State"),
		"compression sees the latest clean workspace state once")
	require.NotContains(t, snapshot.ExactText, "[workspace_delta]")
	require.Equal(t, 3, len(snapshot.ExactItemIDs), "all workspace items still join freeze membership")

	tl.FreezeAll()
	snapshot, err = tl.captureCompressionSnapshot()
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(snapshot.ExactText, "Frozen AI Workspace State"))
	require.Contains(t, snapshot.ExactText, "/b")
	require.NotContains(t, snapshot.ExactText, "/a")
}
