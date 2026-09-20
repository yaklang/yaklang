package ssaapi

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/utils/dbcache"
	"github.com/yaklang/yaklang/common/utils/yakunquote"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

const (
	MAXTime         = time.Millisecond * 500
	MaxPathElements = 10
)

// sanitizeAuditNodeString makes source-derived text safe for UTF-8 databases.
// Some repositories contain truncated multibyte sequences or non-UTF-8 bytes;
// PostgreSQL rejects those values and dbcache stops persisting later batches.
func sanitizeAuditNodeString(value string) string {
	return strings.ToValidUTF8(value, "�")
}

type Dtype int

const (
	DT_None Dtype = iota
	DT_DependOn
	DT_EffectOn
)

type saveValueCtx struct {
	database *auditDatabase
	ssadb.AuditNodeStatus

	ctx        context.Context
	entryValue *Value

	visitedNode map[*Value]*ssadb.AuditNode

	isMemoryCompile     bool
	diagnosticsRecorder *diagnostics.Recorder
}

func newSaveValueCtx(opts ...SaveValueOption) *saveValueCtx {
	saveValueConfig := &saveValueCtx{
		visitedNode: make(map[*Value]*ssadb.AuditNode),
		ctx:         context.Background(),
	}
	for _, o := range opts {
		o(saveValueConfig)
	}
	return saveValueConfig
}

type SaveValueOption func(c *saveValueCtx)

func OptionSaveValue_Database(db *auditDatabase) SaveValueOption {
	return func(c *saveValueCtx) {
		c.database = db
	}
}

func OptionSaveValue_TaskID(taskID string) SaveValueOption {
	return func(c *saveValueCtx) {
		c.TaskId = taskID
	}
}

func OptionSaveValue_Context(ctx context.Context) SaveValueOption {
	return func(c *saveValueCtx) {
		c.ctx = ctx
	}
}

func OptionSaveValue_ResultID(resultID uint) SaveValueOption {
	return func(c *saveValueCtx) {
		c.ResultId = resultID
	}
}

func OptionSaveValue_IsMemoryCompile(bool2 bool) SaveValueOption {
	return func(c *saveValueCtx) {
		c.isMemoryCompile = bool2
	}
}

func OptionSaveValue_ResultVariable(variable string) SaveValueOption {
	return func(c *saveValueCtx) {
		c.ResultVariable = variable
	}
}

func OptionSaveValue_ResultIndex(index uint) SaveValueOption {
	return func(c *saveValueCtx) {
		c.ResultIndex = index
	}
}

func OptionSaveValue_ResultRiskHash(hash string) SaveValueOption {
	return func(c *saveValueCtx) {
		c.RiskHash = hash
	}
}

func OptionSaveValue_RuleName(i string) SaveValueOption {
	return func(c *saveValueCtx) {
		c.RuleName = i
	}
}

func OptionSaveValue_RuleTitle(name string) SaveValueOption {
	return func(c *saveValueCtx) {
		c.RuleTitle = name
	}
}

func OptionSaveValue_ProgramName(name string) SaveValueOption {
	return func(c *saveValueCtx) {
		c.ProgramName = name
	}
}

var defaultSize = 100

func SaveValue(value *Value, opts ...SaveValueOption) error {
	saveValueConfig := newSaveValueCtx(opts...)
	saveValueConfig.entryValue = value

	if saveValueConfig.database == nil {
		db := ssadb.GetDB()
		if db == nil {
			return utils.Error("db is nil")
		}
		database := newAuditDatabase(saveValueConfig.ctx, db, defaultSize)
		saveValueConfig.database = database
		defer func() {
			if err := database.Close(); err != nil {
				log.Errorf("audit database close failed: %v", err)
			}
		}()
	}

	if saveValueConfig.ProgramName == "" {
		return utils.Error("program info is empty")
	}
	graph := NewDBGraph(saveValueConfig)
	graph.getOrCreateNode(value, true)
	err := value.GenerateGraph(graph, saveValueConfig.ctx)
	return err
}

type DBGraph struct {
	*saveValueCtx
}

var _ Graph = (*DBGraph)(nil)

func NewDBGraph(ctx *saveValueCtx) *DBGraph {
	return &DBGraph{
		saveValueCtx: ctx,
	}
}

func (g *DBGraph) GetGraphKind() GraphKind {
	return GraphKindDump
}

func (g *DBGraph) getOrCreateNode(value *Value, isEntry ...bool) (*ssadb.AuditNode, error) {
	entry := false
	if len(isEntry) > 0 {
		entry = isEntry[0]
	}
	if node, ok := g.visitedNode[value]; ok {
		return node, nil
	}
	if value == nil {
		return nil, utils.Error("value is nil")
	}

	setTmpValue := func(an *ssadb.AuditNode, v *Value) {
		R := value.GetRange()
		an.TmpValue = sanitizeAuditNodeString(yakunquote.TryUnquote(value.String()))
		if R != nil {
			editor := R.GetEditor()
			if editor == nil {
				log.Errorf("%v: CreateOffset: rng or editor is nil", value.GetVerboseName())
				return
			}
			hash := editor.GetIrSourceHash()
			an.TmpValueFileHash = hash
			an.TmpStartOffset = R.GetStartOffset()
			an.TmpEndOffset = R.GetEndOffset()
		}
	}
	an := ssadb.NewAuditNode()
	an.AuditNodeStatus = g.AuditNodeStatus
	an.IsEntryNode = entry

	saveIrSource := func(v *Value) {
		inst := v.getInstruction()
		if inst == nil {
			return
		}
		r := inst.GetRange()
		editor := r.GetEditor()
		if editor == nil {
			log.Errorf("%v: saveIrSource: rng or editor is nil", v.GetVerboseName())
			return
		}
		irSource := ssadb.MarshalFile(editor)
		g.database.SaveIrSource(irSource)
	}

	switch {
	case g.isMemoryCompile:
		an.IRCodeID = -1
		setTmpValue(an, value)
		saveIrSource(value)
	default:
		an.IRCodeID = value.GetId()
		if value.GetId() == -1 {
			setTmpValue(an, value)
		}
	}
	g.database.SaveNode(an)
	g.visitedNode[value] = an
	return an, nil
}

func (g *DBGraph) CreateEdge(edge Edge) error {
	fromNode, err := g.getOrCreateNode(edge.From)
	if err != nil {
		return utils.Errorf("create from node failed: %v", err)
	}
	toNode, err := g.getOrCreateNode(edge.To)
	if err != nil {
		return utils.Errorf("create to node failed: %v", err)
	}

	saveEdge := func(edge *ssadb.AuditEdge) error {
		err := g.DiagnosticsTrack("dbgraph_create_edge", func() error {
			g.database.SaveEdge(edge)
			return nil
		})
		return err
	}
	msg := edge.Msg
	switch edge.Kind {
	case EdgeTypeDependOn:
		edge := fromNode.CreateDependsOnEdge(g.ProgramName, toNode)
		if err := saveEdge(edge); err != nil {
			log.Errorf("save AuditEdge failed: %v", err)
		}
	case EdgeTypeEffectOn:
		edge := fromNode.CreateEffectsOnEdge(g.ProgramName, toNode)
		if err := saveEdge(edge); err != nil {
			log.Errorf("save AuditEdge failed: %v", err)
		}
	case EdgeTypePredecessor:
		var (
			label string
			step  int64
		)
		if msg != nil {
			if l, ok := msg["label"].(string); ok {
				label = l
			}
			if s, ok := msg["step"].(int64); ok {
				step = s
			}
		}
		edge := fromNode.CreatePredecessorEdge(g.ProgramName, toNode, step, label)
		if err := saveEdge(edge); err != nil {
			log.Errorf("save AuditEdge failed: %v", err)
		}
	}
	return nil

}

type auditDatabase struct {
	nodeSave   *dbcache.Save[*ssadb.AuditNode]
	edgeSave   *dbcache.Save[*ssadb.AuditEdge]
	editorSave *dbcache.Save[*ssadb.IrSource]
}

// auditWriteBatchSize is the number of rows per multi-row INSERT issued by the
// audit writers. The previous implementation issued one INSERT per audit node
// and per edge; on a Hadoop-scale scan that is tens of millions of statements
// against a single-writer SQLite, and the 10s busy_timeout turned the contention
// into multi-minute stalls.
func auditWriteBatchSize() int {
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_AUDIT_WRITE_BATCH")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			if v > 2000 {
				return 2000
			}
			return v
		}
	}
	return 400
}

// auditSQLiteVariableLimit keeps a multi-row INSERT under SQLite's default
// SQLITE_MAX_VARIABLE_NUMBER (999) so the statement is accepted everywhere.
const auditSQLiteVariableLimit = 900

func batchSaveAuditNodes(db *gorm.DB, items []*ssadb.AuditNode) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	table := db.NewScope(&ssadb.AuditNode{}).TableName()
	cols := []string{
		"created_at", "updated_at",
		"task_id", "result_id", "result_variable", "result_index", "risk_hash",
		"rule_name", "rule_title", "program_name",
		"is_entry_node", "ir_code_id", "node_id",
		"tmp_value", "tmp_value_file_hash", "tmp_start_offset", "tmp_end_offset",
		"verbose_name",
	}
	const perRow = 18
	batchSize := auditWriteBatchSize()
	if maxBatch := auditSQLiteVariableLimit / perRow; batchSize > maxBatch {
		batchSize = maxBatch
	}
	now := time.Now()
	return utils.GormTransaction(db, func(tx *gorm.DB) error {
		for i := 0; i < len(items); i += batchSize {
			j := i + batchSize
			if j > len(items) {
				j = len(items)
			}
			batch := items[i:j]
			var sb strings.Builder
			sb.Grow(256 + len(batch)*24)
			sb.WriteString("INSERT INTO ")
			sb.WriteString(table)
			sb.WriteString(" (")
			sb.WriteString(strings.Join(cols, ","))
			sb.WriteString(") VALUES ")
			args := make([]any, 0, len(batch)*perRow)
			for idx, n := range batch {
				if idx > 0 {
					sb.WriteByte(',')
				}
				sb.WriteString("(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)")
				args = append(args,
					now, now,
					n.TaskId, n.ResultId, n.ResultVariable, n.ResultIndex, n.RiskHash,
					n.RuleName, n.RuleTitle, n.ProgramName,
					n.IsEntryNode, n.IRCodeID, n.NodeID,
					n.TmpValue, n.TmpValueFileHash, n.TmpStartOffset, n.TmpEndOffset,
					n.VerboseName,
				)
			}
			if err := tx.Exec(sb.String(), args...).Error; err != nil {
				return utils.Errorf("save AuditNode failed: %w", err)
			}
		}
		return nil
	})
}

func batchSaveAuditEdges(db *gorm.DB, items []*ssadb.AuditEdge) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	table := db.NewScope(&ssadb.AuditEdge{}).TableName()
	cols := []string{
		"created_at", "updated_at",
		"task_id", "result_id",
		"from_node", "to_node", "program_name",
		"edge_type", "analysis_step", "analysis_label",
	}
	const perRow = 10
	batchSize := auditWriteBatchSize()
	if maxBatch := auditSQLiteVariableLimit / perRow; batchSize > maxBatch {
		batchSize = maxBatch
	}
	now := time.Now()
	return utils.GormTransaction(db, func(tx *gorm.DB) error {
		for i := 0; i < len(items); i += batchSize {
			j := i + batchSize
			if j > len(items) {
				j = len(items)
			}
			batch := items[i:j]
			var sb strings.Builder
			sb.Grow(256 + len(batch)*16)
			sb.WriteString("INSERT INTO ")
			sb.WriteString(table)
			sb.WriteString(" (")
			sb.WriteString(strings.Join(cols, ","))
			sb.WriteString(") VALUES ")
			args := make([]any, 0, len(batch)*perRow)
			for idx, e := range batch {
				if idx > 0 {
					sb.WriteByte(',')
				}
				sb.WriteString("(?,?,?,?,?,?,?,?,?,?)")
				args = append(args,
					now, now,
					e.TaskId, e.ResultId,
					e.FromNode, e.ToNode, e.ProgramName,
					string(e.EdgeType), e.AnalysisStep, e.AnalysisLabel,
				)
			}
			if err := tx.Exec(sb.String(), args...).Error; err != nil {
				return utils.Errorf("save AuditEdge failed: %w", err)
			}
		}
		return nil
	})
}

func (a *auditDatabase) SaveNode(node *ssadb.AuditNode) {
	if node == nil {
		return
	}
	a.nodeSave.Save(node)
}

func (a *auditDatabase) SaveEdge(edge *ssadb.AuditEdge) {
	if edge == nil {
		return
	}
	a.edgeSave.Save(edge)
}

func (a *auditDatabase) SaveIrSource(editor *ssadb.IrSource) {
	if editor == nil {
		return
	}
	a.editorSave.Save(editor)
}

func (a *auditDatabase) Close() error {
	var errs []error
	if a.nodeSave != nil {
		if err := a.nodeSave.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if a.edgeSave != nil {
		if err := a.edgeSave.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if a.editorSave != nil {
		if err := a.editorSave.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return utils.JoinErrors(errs...)
}

func newAuditDatabase(ctx context.Context, db *gorm.DB, size int) *auditDatabase {
	ret := &auditDatabase{}

	saveSize := size * 2
	// Most result graphs are small. Avoid allocating three large queues for
	// every result; large graphs can grow the queues without changing batches.
	queueSize := dbcache.WithInitialBufferSize(64)

	ret.nodeSave = dbcache.NewSave[*ssadb.AuditNode](func(ae []*ssadb.AuditNode) error {
		if len(ae) == 0 {
			return nil
		}
		return batchSaveAuditNodes(db, ae)
	}, dbcache.WithContext(ctx), dbcache.WithSaveSize(saveSize), queueSize, dbcache.WithName("AuditNode"))

	ret.edgeSave = dbcache.NewSave[*ssadb.AuditEdge](func(ae []*ssadb.AuditEdge) error {
		if len(ae) == 0 {
			return nil
		}
		return batchSaveAuditEdges(db, ae)
	}, dbcache.WithContext(ctx), dbcache.WithSaveSize(saveSize), queueSize, dbcache.WithName("AuditEdge"))

	ret.editorSave = dbcache.NewSave[*ssadb.IrSource](func(ae []*ssadb.IrSource) error {
		if len(ae) == 0 {
			return nil
		}
		return utils.GormTransaction(db, func(tx *gorm.DB) error {
			for _, e := range ae {
				if err := tx.Save(e).Error; err != nil {
					return utils.Errorf("save IrSource failed: %w", err)
				}
			}
			return nil
		})
	}, dbcache.WithContext(ctx), dbcache.WithSaveSize(size), queueSize, dbcache.WithName("SourceFile"))

	return ret
}
