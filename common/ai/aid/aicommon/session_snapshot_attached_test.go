package aicommon

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBuildSessionSnapshotAttachedResources_Categories(t *testing.T) {
	resources := []AttachedResourceData{
		// Browser records feed the runtime attachment state, so they are not
		// counted again from the parsed resource list.
		&AttachedBrowserResourceData{DeviceID: "device-a", Name: "Chrome", Reference: "br_1"},
		&AttachedFileResourceData{Path: "/tmp/b.txt", Kind: AttachedFileKindText, Size: 12},
		&AttachedFileResourceData{Path: "/tmp/a.txt", Kind: AttachedFileKindImage},
		&AttachedKnowledgeBaseResourceData{Key: CONTEXT_PROVIDER_KEY_NAME, Value: "kb-a"},
		&AttachedKnowledgeBaseResourceData{Key: CONTEXT_PROVIDER_KEY_SYSTEM_FLAG, Value: CONTEXT_PROVIDER_VALUE_ALL_KNOWLEDGE_BASE},
		&AttachedKnowledgeBaseResourceData{
			Key:   CONTEXT_PROVIDER_KEY_SYSTEM_FLAG,
			Value: CONTEXT_PROVIDER_VALUE_AUTO_SELECT_KNOWLEDGE_BASE + ": only the audit bases",
		},
		// Not a filesystem reference, so it must not appear as an attached file.
		&AttachedFileContentResourceData{Key: CONTEXT_PROVIDER_KEY_FILE_CONTENT, content: "literal"},
	}
	// The browser category comes only from the runtime attachment state.
	browsers := []AttachedBrowserBinding{
		{DeviceID: "device-a", Name: "Chrome", Reference: "br_1"},
		{DeviceID: "device-a", Name: "Chrome duplicate", Reference: "br_1"},
		{DeviceID: "device-b", Name: "Edge", Reference: "br_2"},
	}

	attached := BuildSessionSnapshotAttachedResources(resources, browsers)
	require.NotNil(t, attached)
	require.Equal(t, []SessionSnapshotAttachedBrowser{
		{DeviceID: "device-a", Name: "Chrome", Reference: "br_1"},
		{DeviceID: "device-b", Name: "Edge", Reference: "br_2"},
	}, attached.Browsers)
	require.Equal(t, []SessionSnapshotAttachedFile{
		{Path: "/tmp/a.txt", Kind: AttachedFileKindImage},
		{Path: "/tmp/b.txt", Kind: AttachedFileKindText, Size: 12},
	}, attached.Files)
	require.Equal(t, []SessionSnapshotAttachedKnowledgeBase{
		{Selection: SessionSnapshotKnowledgeBaseSelectionAll},
		{Selection: SessionSnapshotKnowledgeBaseSelectionAuto, Note: "only the audit bases"},
		{Name: "kb-a", Selection: SessionSnapshotKnowledgeBaseSelectionName},
	}, attached.KnowledgeBases)
}

func TestNormalizeSessionSnapshotAttachedResources_EmptyPayload(t *testing.T) {
	normalized := NormalizeSessionSnapshotAttachedResources(nil)
	require.NotNil(t, normalized)
	require.NotNil(t, normalized.Browsers)
	require.NotNil(t, normalized.Files)
	require.NotNil(t, normalized.KnowledgeBases)
	require.Empty(t, normalized.Browsers)
	require.Empty(t, normalized.Files)
	require.Empty(t, normalized.KnowledgeBases)

	raw, err := json.Marshal(normalized)
	require.NoError(t, err)
	require.JSONEq(t, `{"browsers":[],"files":[],"knowledge_bases":[]}`, string(raw))
}

func TestMergeSessionSnapshotAttachedResources_UnionsWithoutDuplicates(t *testing.T) {
	base := BuildSessionSnapshotAttachedResources([]AttachedResourceData{
		&AttachedFileResourceData{Path: "/tmp/a.txt", Kind: AttachedFileKindText},
	}, []AttachedBrowserBinding{{DeviceID: "device-a", Reference: "br_1"}})
	next := BuildSessionSnapshotAttachedResources([]AttachedResourceData{
		&AttachedFileResourceData{Path: "/tmp/a.txt", Kind: AttachedFileKindText},
		&AttachedFileResourceData{Path: "/tmp/b.txt", Kind: AttachedFileKindDirectory},
		&AttachedKnowledgeBaseResourceData{Key: CONTEXT_PROVIDER_KEY_NAME, Value: "kb-a"},
	}, []AttachedBrowserBinding{{DeviceID: "device-a", Reference: "br_1"}})

	merged := MergeSessionSnapshotAttachedResources(base, next)
	require.Len(t, merged.Browsers, 1)
	require.Len(t, merged.Files, 2)
	require.Len(t, merged.KnowledgeBases, 1)
}

func TestMaterializeSessionSnapshot_MergesAttachedResourcesAcrossTasks(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true))
	task1 := NewStatefulTaskBase("attached-task-1", "first", context.Background(), nil, true)
	task2 := NewStatefulTaskBase("attached-task-2", "second", context.Background(), nil, true)
	startedAt := time.Unix(1_700_000_000, 0)

	first := cfg.MaterializeSessionSnapshot(task1, &SessionSnapshot{
		Revision:  1,
		UpdatedAt: startedAt.Unix(),
		Execution: &SessionSnapshotExecution{Status: "completed", StartedAt: startedAt.Unix(), EndedAt: startedAt.Unix()},
		AttachedResources: BuildSessionSnapshotAttachedResources([]AttachedResourceData{
			&AttachedFileResourceData{Path: "/tmp/a.txt", Kind: AttachedFileKindText},
		}, []AttachedBrowserBinding{{DeviceID: "device-a", Reference: "br_1"}}),
	})
	require.Len(t, first.AttachedResources.Files, 1)
	require.Len(t, first.AttachedResources.Browsers, 1)

	second := cfg.MaterializeSessionSnapshot(task2, &SessionSnapshot{
		Revision:  2,
		UpdatedAt: startedAt.Add(time.Minute).Unix(),
		Execution: &SessionSnapshotExecution{Status: "processing", StartedAt: startedAt.Add(time.Minute).Unix()},
		AttachedResources: BuildSessionSnapshotAttachedResources([]AttachedResourceData{
			&AttachedKnowledgeBaseResourceData{Key: CONTEXT_PROVIDER_KEY_NAME, Value: "kb-a"},
		}, nil),
	})
	require.Equal(t, []SessionSnapshotAttachedFile{
		{Path: "/tmp/a.txt", Kind: AttachedFileKindText},
	}, second.AttachedResources.Files, "a file pinned in an earlier round stays attached")
	require.Len(t, second.AttachedResources.Browsers, 1)
	require.Equal(t, []SessionSnapshotAttachedKnowledgeBase{
		{Name: "kb-a", Selection: SessionSnapshotKnowledgeBaseSelectionName},
	}, second.AttachedResources.KnowledgeBases)

	taskSnapshot := cfg.GetSessionTaskSnapshot(task2.GetId())
	require.NotNil(t, taskSnapshot)
	require.NotNil(t, taskSnapshot.Snapshot)
	require.Empty(t, taskSnapshot.Snapshot.AttachedResources.Files,
		"the task projection keeps only the attachments of its own task")
	require.Len(t, taskSnapshot.Snapshot.AttachedResources.KnowledgeBases, 1)
}
