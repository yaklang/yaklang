package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestSanitizeAuditNodeString(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"valid ascii", "hello", "hello"},
		{"valid utf8", "\u4e2d\u6587\u503c", "\u4e2d\u6587\u503c"},
		{"truncated multibyte lead", "abc\xe2", "abc\ufffd"},
		{"truncated multibyte continuation", "abc\x80", "abc\ufffd"},
		{"invalid latin1", "caf\xe9", "caf\ufffd"},
		// NUL is valid UTF-8 but PostgreSQL rejects it; it must be dropped.
		{"single NUL", "a\x00b", "ab"},
		{"multiple NUL", "a\x00b\x00c", "abc"},
		{"only NUL", "\x00\x00", ""},
		{"NUL with invalid utf8", "a\x00b\xe2", "ab\ufffd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, sanitizeAuditNodeString(tc.input))
		})
	}
}

// TestPersistedAuditObjectsStripNUL covers every SSA store object that carries
// source-derived text outside the IR tables. SQLite accepts NUL, so without
// the BeforeSave hooks these values would round-trip unchanged; PostgreSQL
// would reject the batch. The test asserts the shared sanitizer runs for all
// four models.
func TestPersistedAuditObjectsStripNUL(t *testing.T) {
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(
		&ssadb.AuditNode{}, &ssadb.AuditEdge{}, &ssadb.AuditResult{}, &ssadb.IrIndex{},
	).Error)

	nodeID, targetID := ssadb.NewULID(), ssadb.NewULID()
	node := &ssadb.AuditNode{
		AuditNodeStatus: ssadb.AuditNodeStatus{
			ProgramName:    "p\x00q",
			ResultVariable: "result\x00var",
			RuleName:       "rule\x00name",
			RuleTitle:      "rule\x00title",
			RiskHash:       "risk\x00hash",
		},
		NodeID:      nodeID,
		TmpValue:    "tmp\x00value",
		VerboseName: "verbose\x00name",
	}
	require.NoError(t, db.Create(node).Error)
	var storedNode ssadb.AuditNode
	require.NoError(t, db.Where("node_id = ?", nodeID).First(&storedNode).Error)
	require.Equal(t, "pq", storedNode.ProgramName)
	require.Equal(t, "resultvar", storedNode.ResultVariable)
	require.Equal(t, "rulename", storedNode.RuleName)
	require.Equal(t, "ruletitle", storedNode.RuleTitle)
	require.Equal(t, "riskhash", storedNode.RiskHash)
	require.Equal(t, "tmpvalue", storedNode.TmpValue)
	require.Equal(t, "verbosename", storedNode.VerboseName)

	edge := &ssadb.AuditEdge{
		ProgramName:     "p\x00q",
		FromNode:        nodeID,
		ToNode:          targetID,
		RiskFeatureHash: "feature\x00hash",
		AnalysisLabel:   "call\x00label",
		EdgeType:        ssadb.EdgeType_Predecessor,
	}
	require.NoError(t, db.Create(edge).Error)
	var storedEdge ssadb.AuditEdge
	require.NoError(t, db.Where("from_node = ?", nodeID).First(&storedEdge).Error)
	require.Equal(t, "pq", storedEdge.ProgramName)
	require.Equal(t, "featurehash", storedEdge.RiskFeatureHash)
	require.Equal(t, "calllabel", storedEdge.AnalysisLabel)

	result := &ssadb.AuditResult{
		ProgramName: "p\x00q",
		ResultUUID:  "uuid\x00value",
		RuleName:    "rule\x00name",
		RuleTitle:   "rule\x00title",
		RuleContent: "rule\x00content",
		Language:    "lang\x00uage",
	}
	require.NoError(t, db.Create(result).Error)
	var storedResult ssadb.AuditResult
	require.NoError(t, db.Where("result_uuid = ?", "uuidvalue").First(&storedResult).Error)
	require.Equal(t, "pq", storedResult.ProgramName)
	require.Equal(t, "rulename", storedResult.RuleName)
	require.Equal(t, "ruletitle", storedResult.RuleTitle)
	require.Equal(t, "rulecontent", storedResult.RuleContent)
	require.Equal(t, "language", storedResult.Language)

	index := &ssadb.IrIndex{
		ProgramName: "p\x00q",
		ValueID:     1,
		ScopeName:   "scope\x00name",
	}
	require.NoError(t, db.Create(index).Error)
	var storedIndex ssadb.IrIndex
	require.NoError(t, db.First(&storedIndex, index.ID).Error)
	require.Equal(t, "pq", storedIndex.ProgramName)
	require.Equal(t, "scopename", storedIndex.ScopeName)
}
