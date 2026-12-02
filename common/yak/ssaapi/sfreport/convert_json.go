package sfreport

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"

	"io"
)

var _ IReport = (*Report)(nil)

func (r *Report) SetWriter(writer io.Writer) error {
	if writer == nil {
		return utils.Errorf("writer is nil")
	}
	r.writer = writer
	return nil
}

func (r *Report) Save() error {
	if r == nil {
		return utils.Errorf("report is nil")
	}
	switch r.ReportType {
	case IRifyReportType, IRifyFullReportType:
		if r.writer == nil {
			return nil
		}
		// A pending background snapshot would race this final document.
		if flusher := r.currentFlusher(); flusher != nil {
			flusher.stopAndWait()
		}
		// Every save replaces the previous document instead of appending to it,
		// and a file destination is replaced atomically. The document is
		// streamed, so it never exists in memory as a whole.
		return writeReportSnapshot(r.writer, r.writeJSONSnapshot)
	case IRifyReactReportType:
		return r.SaveForIRify()
	}
	return utils.Errorf("unsupported report format: %s", r.ReportType)
}

func (r *Report) SaveForIRify() error {
	ssaReport := r.ToSSAProjectReport()
	// 创建yakit报告实例
	reportInstance := yakit.NewReport()
	reportInstance.From("ssa-scan")
	reportInstance.Title(fmt.Sprintf("%s-%s", ssaReport.ProgramName, uuid.NewString()))

	// 生成报告内容
	err := GenerateYakitReportContent(reportInstance, ssaReport)
	if err != nil {
		log.Errorf("generate yakit report content failed: %v", err)
		return utils.Wrapf(err, "generate yakit report content failed")
	}

	// 保存报告
	reportID := reportInstance.SaveForIRify()
	if reportID == 0 {
		return utils.Errorf("save report failed")
	}
	return nil
}

func (r *Report) PrettyWrite(w io.Writer) error {
	return r.writeJSONSnapshot(w)
}

func (r *Report) AddSyntaxFlowResult(result *ssaapi.SyntaxFlowResult) bool {
	if r.ProgramName == "" {
		r.SetProgramName(result.GetProgramName())
		r.SetProgramLang(result.GetProgramLang())
	}
	if count := result.GetFileCount(); count > 0 {
		r.SetFileCount(count)
		r.fileCountDerived = false
	}
	if count := result.GetLineCount(); count > 0 {
		r.SetCodeLineCount(count)
		r.lineCountDerived = false
	}

	for risk := range result.YieldRisk() {
		r.ConvertSSARiskToReport(risk, result)
	}
	return true
}

func (r *Report) AddSyntaxFlowRisks(risks ...*schema.SSARisk) {
	for _, risk := range risks {
		r.ConvertSSARiskToReport(risk)
	}
}

func (r *Report) ConvertSSARiskToReport(ssarisk *schema.SSARisk, results ...*ssaapi.SyntaxFlowResult) {
	if r == nil || ssarisk == nil || r.GetRisk(ssarisk.Hash) != nil {
		return
	}
	var result *ssaapi.SyntaxFlowResult
	if len(results) > 0 && results[0] != nil && (ssarisk.ResultUUID == "" || results[0].GetResultUUID() == ssarisk.ResultUUID) {
		result = results[0]
	} else {
		result, _ = ResultForRisk(ssarisk)
	}

	// A memory result may have been evicted. The finding still owns its
	// source location and snippet even when the value graph is gone.
	var rule *schema.SyntaxFlowRule
	var value *ssaapi.Value
	if result != nil {
		rule = result.GetRule()
		value, _ = result.GetValue(ssarisk.Variable, int(ssarisk.Index))
	}
	var risk *Risk
	var editor *memedit.MemEditor
	var hashes []string
	if value != nil {
		risk, hashes = NewRisk(ssarisk, r, value)
		editor = value.GetRange().GetEditor()
	} else {
		risk = newRiskFromMetadata(ssarisk)
	}
	r.mu.Lock()
	if r.Risks[ssarisk.Hash] != nil {
		r.mu.Unlock()
		return
	}
	r.recordSchemaRiskLocked(ssarisk, risk, rule, editor, hashes)
	r.finishRiskUpdateLocked()
}

func (r *Report) firstOrCreateFileByPath(path string) *File {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	for _, f := range r.File {
		if f != nil && f.Path == path {
			return f
		}
	}
	file := &File{Path: path, Hash: map[string]string{}}
	r.File = append(r.File, file)
	return file
}

// hydrateFile replaces a path-only placeholder with the real file. An
// incremental report receives a risk, not the result value, so the source is
// read back from the IR source table. A source-mode scan has no IR row; its
// file then comes from the live result that produced the risk.
func (r *Report) hydrateFile(file *File, ssarisk *schema.SSARisk) {
	if file == nil || ssarisk == nil || file.Length != 0 || file.IrSourceHash != "" {
		return
	}
	// A source-mode risk has no IR row. Ask the live result first so a source
	// scan does not query the database once per file.
	var editor *memedit.MemEditor
	if ssarisk.ScanMode == string(schema.SFR_MODE_SOURCE) {
		editor = r.liveEditorForRisk(ssarisk)
	}
	if editor == nil {
		if e, err := ssadb.GetEditorByFileName(ssarisk.CodeSourceUrl); err == nil {
			editor = e
		}
	}
	if editor == nil {
		editor = r.liveEditorForRisk(ssarisk)
	}
	if editor == nil {
		return
	}
	fullCode := r.ReportType == IRifyFullReportType || r.config.showFileContent
	source := editor2File(editor, fullCode)
	if source == nil {
		return
	}
	source.Risks = file.Risks
	*file = *source
	if source.IrSourceHash == "" {
		return
	}
	if r.fileByHash == nil {
		r.fileByHash = make(map[string]*File)
	}
	if _, ok := r.fileByHash[source.IrSourceHash]; !ok {
		r.fileByHash[source.IrSourceHash] = file
	}
	if r.IrSourceHashes == nil {
		r.IrSourceHashes = make(map[string]struct{})
	}
	r.IrSourceHashes[source.IrSourceHash] = struct{}{}
}

// liveEditorForRisk resolves the editor behind a risk that is being delivered.
// The scan pins the result while it calls risk handlers, so a source-mode
// scan, which has no IR database, can still describe its files.
func (r *Report) liveEditorForRisk(ssarisk *schema.SSARisk) *memedit.MemEditor {
	if ssarisk == nil || ssarisk.Variable == "" {
		return nil
	}
	result, err := ResultForRisk(ssarisk)
	if err != nil || result == nil {
		return nil
	}
	value, err := result.GetValue(ssarisk.Variable, int(ssarisk.Index))
	if err != nil || value == nil {
		return nil
	}
	rng := value.GetRange()
	if rng == nil {
		return nil
	}
	return rng.GetEditor()
}

// refreshFileStatsLocked mirrors the accumulated file list into the report
// counters. A scan result supplies exact numbers; without one the listed
// files are the only evidence of what was analyzed.
func (r *Report) refreshFileStatsLocked() {
	if r.fileCountDerived || r.FileCount == 0 {
		r.FileCount = len(r.File)
		r.fileCountDerived = true
	}
	if r.lineCountDerived || r.CodeLineCount == 0 {
		total := 0
		for _, f := range r.File {
			if f != nil {
				total += f.LineCount
			}
		}
		r.CodeLineCount = total
		r.lineCountDerived = true
	}
}

func (r *Report) FirstOrCreateRule(rule *schema.SyntaxFlowRule) *Rule {
	name := ruleReportName(rule)
	if ret := r.GetRule(name); ret != nil {
		return ret
	}
	ret := NewRule(rule)
	r.Rules = append(r.Rules, ret)
	return ret
}

func (r *Report) FirstOrCreateFile(editor *memedit.MemEditor) (*File, bool) {
	irsourceHash := strings.TrimSpace(editor.GetIrSourceHash())
	if irsourceHash == "" {
		return nil, false
	}
	if r.fileByHash != nil {
		if existing := r.fileByHash[irsourceHash]; existing != nil {
			return existing, false
		}
	}
	if r.IrSourceHashes == nil {
		r.IrSourceHashes = make(map[string]struct{})
	}
	r.IrSourceHashes[irsourceHash] = struct{}{}
	ret := NewFile(editor, r)
	r.File = append(r.File, ret)
	if r.fileByHash == nil {
		r.fileByHash = make(map[string]*File)
	}
	r.fileByHash[irsourceHash] = ret
	return ret, true
}

func (r *Report) FirstOrCreateFileByHash(irSourceHash string) (*File, bool) {
	irSourceHash = strings.TrimSpace(irSourceHash)
	if irSourceHash == "" {
		return nil, false
	}
	if r.fileByHash != nil {
		if existing := r.fileByHash[irSourceHash]; existing != nil {
			return existing, false
		}
	}
	if r.IrSourceHashes == nil {
		r.IrSourceHashes = make(map[string]struct{})
	}
	r.IrSourceHashes[irSourceHash] = struct{}{}
	editor, err := ssadb.GetEditorByHash(irSourceHash)
	if err != nil {
		log.Errorf("get editor by hash %s error: %v", irSourceHash, err)
		return nil, false
	}
	ret := NewFile(editor, r)
	r.File = append(r.File, ret)
	if r.fileByHash == nil {
		r.fileByHash = make(map[string]*File)
	}
	r.fileByHash[irSourceHash] = ret
	return ret, true
}

type ImportSSARiskOption func(*ImportSSARiskManager)

type ImportSSARiskManager struct {
	programName  string
	db           *gorm.DB
	ctx          context.Context
	callback     func(string, float64)
	saveDataFlow bool
	saveFile     bool

	saveRiskToCustomDb func(db *gorm.DB, risk *Risk, programName string) (riskHash string, err error)
}

func WithSaveDataFlow(saveDataFlow bool) ImportSSARiskOption {
	return func(importManager *ImportSSARiskManager) {
		importManager.saveDataFlow = saveDataFlow
	}
}

func WithSaveFile(saveFile bool) ImportSSARiskOption {
	return func(importManager *ImportSSARiskManager) {
		importManager.saveFile = saveFile
	}
}

func WithSaveRiskToCustomDb(saveRiskToCustomDb func(
	db *gorm.DB,
	risk *Risk,
	programName string,
) (riskHash string, err error)) ImportSSARiskOption {
	return func(importManager *ImportSSARiskManager) {
		importManager.saveRiskToCustomDb = saveRiskToCustomDb
	}
}

func WithDB(db *gorm.DB) ImportSSARiskOption {
	return func(m *ImportSSARiskManager) {
		m.db = db
	}
}

func WithContext(ctx context.Context) ImportSSARiskOption {
	return func(m *ImportSSARiskManager) {
		m.ctx = ctx
	}
}

func WithProgramName(programName string) ImportSSARiskOption {
	return func(m *ImportSSARiskManager) {
		m.programName = programName
	}
}

func WithCallback(callback func(string, float64)) ImportSSARiskOption {
	return func(m *ImportSSARiskManager) {
		m.callback = callback
	}
}

func (m *ImportSSARiskManager) subProgressCallback(start, end float64) func(string, float64) {
	return func(msg string, subProgress float64) {
		if m.callback == nil {
			return
		}
		if subProgress < 0 {
			subProgress = 0
		} else if subProgress > 1 {
			subProgress = 1
		}
		global := start + (end-start)*subProgress
		m.callback(msg, global)
	}
}

func NewImportSSARiskManager(opts ...ImportSSARiskOption) *ImportSSARiskManager {
	m := &ImportSSARiskManager{}
	for _, opt := range opts {
		opt(m)
	}
	if m.db == nil {
		m.db = ssadb.GetDB()
	}
	return m
}

// ImportSSARiskFromJSON 从 JSON 报告数据中导入 SSA 风险记录到数据库
// 导出名为 sfreport.ImportSSARiskFromJSON
// 参数:
//   - ctx: 上下文，用于控制取消
//   - db: 目标数据库连接
//   - jsonData: 报告 JSON 数据（字节）
//   - callBacks: 可选的进度回调，参数为 (message, progress)
//
// 返回值:
//   - 错误信息
//
// Example:
// ```
// // 导入此前导出的 SSA 风险报告（示意性示例）
// ctx = context.Background()
// jsonData = file.ReadFile("ssa_report.json")~
// err = sfreport.ImportSSARiskFromJSON(ctx, db.GetGormProjectDatabase(), jsonData)
// if err != nil { die(err) }
// ```
func ImportSSARiskFromJSON(
	ctx context.Context,
	db *gorm.DB,
	jsonData []byte,
	callBacks ...func(string, float64),
) error {
	opts := []ImportSSARiskOption{
		WithDB(db),
		WithContext(ctx),
		WithSaveFile(true),
		WithSaveDataFlow(true),
	}
	if len(callBacks) > 0 {
		opts = append(opts, WithCallback(callBacks[0]))
	}
	manager := NewImportSSARiskManager(opts...)
	return manager.SaveToDB(jsonData)
	return nil
}

func (m *ImportSSARiskManager) SaveToDB(jsonData []byte) error {
	var report *Report
	if err := json.Unmarshal(jsonData, &report); err != nil {
		return utils.Wrapf(err, "failed to parse JSON data")
	}
	return m.SaveReportToDB(report)
}

func (m *ImportSSARiskManager) SaveReportToDB(report *Report) error {
	if report == nil {
		return nil
	}
	if m.programName == "" {
		m.programName = report.ProgramName
	}
	if err := m.importRisksFromReport(report, m.subProgressCallback(0, 0.5)); err != nil {
		return err
	}
	if err := m.importFilesFromReport(report, m.subProgressCallback(0.5, 1)); err != nil {
		return err
	}
	return nil
}

func (m *ImportSSARiskManager) importRisksFromReport(report *Report, cb func(string, float64)) error {
	if len(report.Risks) == 0 {
		if cb != nil {
			cb("No risks to import", 1)
		}
		return nil
	}
	total := len(report.Risks)
	count := 0
	for _, risk := range report.Risks {
		select {
		case <-m.ctx.Done():
			return utils.Error("Import SSARisk from JSON failed: context done")
		default:
		}
		count++
		progress := float64(count) / float64(total)

		var (
			riskHash string
			err      error
		)

		if m.saveRiskToCustomDb != nil {
			riskHash, err = m.saveRiskToCustomDb(m.db, risk, m.programName)
		} else {
			riskHash, err = risk.SaveToDB(m.db)
		}

		if err != nil {
			log.Errorf("Import SSARisk from JSON failed: %v", err)
			if cb != nil {
				cb(fmt.Sprintf("Import SSARisk from JSON failed: risk ID :%d ", risk.ID), progress)
			}
			continue
		}
		// save dataflow
		if m.saveDataFlow {
			saver := NewSaveDataFlowCtx(m.db, riskHash)
			for _, dataFlowPath := range risk.DataFlowPaths {
				saver.SaveDataFlow(dataFlowPath)
			}
		}
		if cb != nil {
			cb(fmt.Sprintf("Importing risk %d/%d", count, total), progress)
		}
	}
	return nil
}

func (m *ImportSSARiskManager) importFilesFromReport(report *Report, cb func(string, float64)) error {
	if len(report.File) == 0 || !m.saveFile {
		if cb != nil {
			cb("No files to import", 1)
		}
		return nil
	}
	total := len(report.File)
	for i, file := range report.File {
		select {
		case <-m.ctx.Done():
			return utils.Error("Import Files from JSON failed: context done")
		default:
		}
		if err := file.SaveToDB(m.db, m.programName); err != nil {
			log.Errorf("Import Files from JSON failed: %v", err)
		}
		if cb != nil {
			progress := float64(i+1) / float64(total)
			cb(fmt.Sprintf("Importing file %d/%d", i+1, total), progress)
		}
	}
	return nil
}

// GenerateSSAReportMarkdownForTask 根据扫描任务 ID 在进程内生成 SSA 的 Markdown 报告
// 导出名为 sfreport.GenerateSSAReportMarkdownForTask，行为对齐 gRPC 的 Yak.GenerateSSAReport
// 参数:
//   - taskID: SSA 扫描任务 ID
//   - reportName: 生成的报告名称
//
// 返回值:
//   - 报告记录的数据库 ID
//   - 生成的 Markdown 报告内容
//   - 错误信息
//
// Example:
// ```
// // 根据已完成的扫描任务生成报告（示意性示例）
// id, markdown, err = sfreport.GenerateSSAReportMarkdownForTask("task-uuid", "my-report")
// if err != nil { die(err) }
// println(markdown)
// ```
func GenerateSSAReportMarkdownForTask(taskID, reportName string) (int, string, error) {
	ctx := context.Background()
	db := consts.GetGormSSAProjectDataBase()
	if db == nil {
		return 0, "", utils.Errorf("ssa project database is nil")
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return 0, "", utils.Errorf("task id is empty")
	}
	task, err := schema.GetSyntaxFlowScanTaskById(db, taskID)
	if err != nil {
		return 0, "", utils.Wrapf(err, "get syntax flow scan task failed")
	}
	ssaReport, err := GenerateSSAProjectReportFromTask(ctx, task)
	if err != nil {
		return 0, "", utils.Wrapf(err, "generate ssa project report failed")
	}
	reportInstance := yakit.NewReport()
	reportInstance.From("ssa-scan")
	reportInstance.Title(strings.TrimSpace(reportName))
	if err := GenerateYakitReportContent(reportInstance, ssaReport); err != nil {
		return 0, "", utils.Wrapf(err, "generate yakit report content failed")
	}
	rid := reportInstance.SaveForIRify()
	if rid == 0 {
		return 0, "", utils.Errorf("save report failed")
	}
	return rid, schema.JoinReportItemsMarkdown(reportInstance.Items), nil
}
