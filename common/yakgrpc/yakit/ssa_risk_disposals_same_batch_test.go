package yakit

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func openSSARiskInheritanceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "ssa-risk-inheritance.db"))
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&schema.SSARisk{},
		&schema.SSARiskDisposals{},
		&schema.SyntaxFlowScanTask{},
	).Error)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func createInheritanceTask(t *testing.T, db *gorm.DB, taskID, program string, batch uint64) *schema.SyntaxFlowScanTask {
	t.Helper()
	task := &schema.SyntaxFlowScanTask{
		TaskId:    taskID,
		Programs:  program,
		Kind:      schema.SFResultKindScan,
		ScanBatch: batch,
	}
	require.NoError(t, db.Create(task).Error)
	return task
}

func createInheritanceRisk(t *testing.T, db *gorm.DB, taskID, program, feature string, line int64) *schema.SSARisk {
	t.Helper()
	url := fmt.Sprintf("/%s/src/main.go", program)
	risk := &schema.SSARisk{
		RiskFeatureHash: feature,
		RuntimeId:       taskID,
		ProgramName:     program,
		CodeSourceUrl:   url,
		CodeRange: fmt.Sprintf(
			`{"url":%q,"start_line":%d,"start_column":5,"end_line":%d,"end_column":20}`,
			url, line, line,
		),
		Line:       line,
		FromRule:   "same-batch-rule",
		Title:      "same batch risk",
		RiskType:   "sqli",
		Severity:   schema.SFR_SEVERITY_HIGH,
		Language:   "golang",
		Variable:   "sink",
		Index:      line,
		ResultUUID: fmt.Sprintf("%s-%d", taskID, line),
	}
	risk.PrepareForSave()
	require.NoError(t, db.Create(risk).Error)
	return risk
}

func createInheritanceDisposal(t *testing.T, db *gorm.DB, taskID string, risk *schema.SSARisk, comment string) *schema.SSARiskDisposals {
	t.Helper()
	disposal := &schema.SSARiskDisposals{
		TaskId:          taskID,
		SSARiskID:       int64(risk.ID),
		RiskFeatureHash: risk.RiskFeatureHash,
		Status:          string(schema.SSARiskDisposalStatus_NotIssue),
		Comment:         comment,
	}
	require.NoError(t, db.Create(disposal).Error)
	return disposal
}

func disposalComments(disposals []schema.SSARiskDisposals) []string {
	comments := make([]string, 0, len(disposals))
	for _, disposal := range disposals {
		comments = append(comments, disposal.Comment)
	}
	return comments
}

// TestSSARiskDisposalInheritance_SameBatchStaysOnItsLocation proves a disposal
// created in the current batch only reaches the finding at the same source
// position. The feature hash can repeat inside one file and rule, so matching
// it without the position lets one false positive inherit another finding's
// review.
func TestSSARiskDisposalInheritance_SameBatchStaysOnItsLocation(t *testing.T) {
	db := openSSARiskInheritanceTestDB(t)
	const feature = "shared-feature"
	const taskA = "task-a"
	const programA = "prog-a"

	createInheritanceTask(t, db, taskA, programA, 1)
	disposed := createInheritanceRisk(t, db, taskA, programA, feature, 10)
	sibling := createInheritanceRisk(t, db, taskA, programA, feature, 20)
	createInheritanceDisposal(t, db, taskA, disposed, "reviewed at line 10")

	disposals, err := GetSSARiskDisposalsWithInheritance(db, int64(sibling.ID))
	require.NoError(t, err)
	require.Empty(t, disposals,
		"a same-batch disposal at another line must not reach this finding")

	own, err := GetSSARiskDisposalsWithInheritance(db, int64(disposed.ID))
	require.NoError(t, err)
	require.Len(t, own, 1)
	require.Equal(t, "reviewed at line 10", own[0].Comment)

	info, err := GetSSARiskDisposalsWithTaskInfo(db, &ypb.GetSSARiskDisposalRequest{RiskId: int64(sibling.ID)})
	require.NoError(t, err)
	require.Empty(t, info,
		"the audit detail view must apply the same same-batch rule")
}

// TestSSARiskDisposalInheritance_SameBatchMatchesExactLocation keeps the
// location path: another task of the same batch still carries its disposal to
// the identical position, even when the program name and row id differ.
func TestSSARiskDisposalInheritance_SameBatchMatchesExactLocation(t *testing.T) {
	db := openSSARiskInheritanceTestDB(t)
	const feature = "location-feature"

	createInheritanceTask(t, db, "task-a", "prog-a", 1)
	disposed := createInheritanceRisk(t, db, "task-a", "prog-a", feature, 10)
	createInheritanceDisposal(t, db, "task-a", disposed, "same location")

	createInheritanceTask(t, db, "task-b", "prog-b", 1)
	sameLocation := createInheritanceRisk(t, db, "task-b", "prog-b", feature, 10)

	disposals, err := GetSSARiskDisposalsWithInheritance(db, int64(sameLocation.ID))
	require.NoError(t, err)
	require.Len(t, disposals, 1)
	require.Equal(t, "same location", disposals[0].Comment)
	require.Equal(t, []string{"same location"}, disposalComments(disposals))
}

// TestSSARiskDisposalInheritance_EarlierBatchStillCarriesByFeature keeps the
// cross-batch behavior: a later scan inherits the review after the code moves.
func TestSSARiskDisposalInheritance_EarlierBatchStillCarriesByFeature(t *testing.T) {
	db := openSSARiskInheritanceTestDB(t)
	const feature = "moved-feature"

	createInheritanceTask(t, db, "task-old", "prog-old", 1)
	disposed := createInheritanceRisk(t, db, "task-old", "prog-old", feature, 10)
	createInheritanceDisposal(t, db, "task-old", disposed, "reviewed before the move")

	createInheritanceTask(t, db, "task-new", "prog-new", 2)
	moved := createInheritanceRisk(t, db, "task-new", "prog-new", feature, 40)

	disposals, err := GetSSARiskDisposalsWithInheritance(db, int64(moved.ID))
	require.NoError(t, err)
	require.Len(t, disposals, 1)
	require.Equal(t, "reviewed before the move", disposals[0].Comment)
}

func incrementalRisks(t *testing.T, db *gorm.DB, runtimeID string) []*schema.SSARisk {
	t.Helper()
	filtered := FilterSSARisk(db.Model(&schema.SSARisk{}), &ypb.SSARisksFilter{
		Incremental: true,
		RuntimeID:   []string{runtimeID},
	})
	var risks []*schema.SSARisk
	require.NoError(t, filtered.Find(&risks).Error)
	return risks
}

// TestSSARiskIncremental_SameBatchStaysOnItsLocation proves the batch summary
// projection applies the same rule as the disposal detail: a same-batch review
// removes its own finding, not every finding that shares the feature hash.
func TestSSARiskIncremental_SameBatchStaysOnItsLocation(t *testing.T) {
	db := openSSARiskInheritanceTestDB(t)
	const feature = "incremental-feature"
	const taskA = "task-a"
	const programA = "prog-a"

	createInheritanceTask(t, db, taskA, programA, 1)
	disposed := createInheritanceRisk(t, db, taskA, programA, feature, 10)
	sibling := createInheritanceRisk(t, db, taskA, programA, feature, 20)
	createInheritanceDisposal(t, db, taskA, disposed, "reviewed at line 10")

	risks := incrementalRisks(t, db, taskA)
	require.Len(t, risks, 1,
		"the sibling finding at another line must stay visible in the batch summary")
	require.Equal(t, sibling.ID, risks[0].ID)
}

// TestSSARiskIncremental_SameBatchMatchesExactLocation keeps the location path:
// the same finding recompiled under another program in the same batch is still
// disposed.
func TestSSARiskIncremental_SameBatchMatchesExactLocation(t *testing.T) {
	db := openSSARiskInheritanceTestDB(t)
	const feature = "incremental-location-feature"

	createInheritanceTask(t, db, "task-a", "prog-a", 1)
	disposed := createInheritanceRisk(t, db, "task-a", "prog-a", feature, 10)
	createInheritanceDisposal(t, db, "task-a", disposed, "same location")

	createInheritanceTask(t, db, "task-b", "prog-b", 1)
	createInheritanceRisk(t, db, "task-b", "prog-b", feature, 10)

	require.Empty(t, incrementalRisks(t, db, "task-b"),
		"a same-batch disposal at the exact source location still covers the finding")
}

// TestSSARiskIncremental_EarlierBatchStillCarriesByFeature keeps the cross-batch
// behavior in the projection: a moved finding is still covered by an earlier review.
func TestSSARiskIncremental_EarlierBatchStillCarriesByFeature(t *testing.T) {
	db := openSSARiskInheritanceTestDB(t)
	const feature = "incremental-moved-feature"

	createInheritanceTask(t, db, "task-old", "prog-old", 1)
	disposed := createInheritanceRisk(t, db, "task-old", "prog-old", feature, 10)
	createInheritanceDisposal(t, db, "task-old", disposed, "reviewed before the move")

	createInheritanceTask(t, db, "task-new", "prog-new", 2)
	createInheritanceRisk(t, db, "task-new", "prog-new", feature, 40)

	require.Empty(t, incrementalRisks(t, db, "task-new"),
		"an earlier batch still carries its review to the moved finding")
}
