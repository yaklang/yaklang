package ssadb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
)

// TestPersistedAuditObjectsAreSanitized covers every SSA store object that
// carries source-derived text outside the IR tables. SQLite accepts NUL, so
// without the BeforeSave hooks these values would round-trip unchanged;
// PostgreSQL would reject the batch. The test asserts the shared sanitizer runs
// for all four models, and that it drops invalid UTF-8 as well as NUL. The
// string policy itself is pinned by TestSanitizePersistedString; this test owns
// the audit models and their write path.
func TestPersistedAuditObjectsAreSanitized(t *testing.T) {
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(
		&AuditNode{}, &AuditEdge{}, &AuditResult{}, &IrIndex{},
	).Error)

	nodeID, targetID := NewULID(), NewULID()
	node := &AuditNode{
		AuditNodeStatus: AuditNodeStatus{
			ProgramName:    "p\x00q",
			ResultVariable: "result\x00var",
			RuleName:       "rule\x00name",
			RuleTitle:      "rule\x00title",
			RiskHash:       "risk\x00hash",
		},
		NodeID: nodeID,
		// NUL and an invalid byte must both disappear; the valid text stays.
		TmpValue:    "tmp\x00value\xe2",
		VerboseName: "verbose\x00name",
	}
	require.NoError(t, db.Create(node).Error)
	var storedNode AuditNode
	require.NoError(t, db.Where("node_id = ?", nodeID).First(&storedNode).Error)
	require.Equal(t, "pq", storedNode.ProgramName)
	require.Equal(t, "resultvar", storedNode.ResultVariable)
	require.Equal(t, "rulename", storedNode.RuleName)
	require.Equal(t, "ruletitle", storedNode.RuleTitle)
	require.Equal(t, "riskhash", storedNode.RiskHash)
	require.Equal(t, "tmpvalue", storedNode.TmpValue)
	require.Equal(t, "verbosename", storedNode.VerboseName)

	edge := &AuditEdge{
		ProgramName:     "p\x00q",
		FromNode:        nodeID,
		ToNode:          targetID,
		RiskFeatureHash: "feature\x00hash",
		AnalysisLabel:   "call\x00label",
		EdgeType:        EdgeType_Predecessor,
	}
	require.NoError(t, db.Create(edge).Error)
	var storedEdge AuditEdge
	require.NoError(t, db.Where("from_node = ?", nodeID).First(&storedEdge).Error)
	require.Equal(t, "pq", storedEdge.ProgramName)
	require.Equal(t, "featurehash", storedEdge.RiskFeatureHash)
	require.Equal(t, "calllabel", storedEdge.AnalysisLabel)

	result := &AuditResult{
		ProgramName: "p\x00q",
		ResultUUID:  "uuid\x00value",
		RuleName:    "rule\x00name",
		RuleTitle:   "rule\x00title",
		RuleContent: "rule\x00content",
		Language:    "lang\x00uage",
	}
	require.NoError(t, db.Create(result).Error)
	var storedResult AuditResult
	require.NoError(t, db.Where("result_uuid = ?", "uuidvalue").First(&storedResult).Error)
	require.Equal(t, "pq", storedResult.ProgramName)
	require.Equal(t, "rulename", storedResult.RuleName)
	require.Equal(t, "ruletitle", storedResult.RuleTitle)
	require.Equal(t, "rulecontent", storedResult.RuleContent)
	require.Equal(t, "language", storedResult.Language)

	index := &IrIndex{
		ProgramName: "p\x00q",
		ValueID:     1,
		ScopeName:   "scope\x00name",
	}
	require.NoError(t, db.Create(index).Error)
	var storedIndex IrIndex
	require.NoError(t, db.First(&storedIndex, index.ID).Error)
	require.Equal(t, "pq", storedIndex.ProgramName)
	require.Equal(t, "scopename", storedIndex.ScopeName)
}
