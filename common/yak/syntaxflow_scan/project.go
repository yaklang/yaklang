package syntaxflow_scan

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfpattern"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// CompileProject optionally overrides how a project scan compiles its source.
//
// ssa_compile registers the production compiler in its init. That compiler
// calls ParseProjectWithConfig, which auto-detects the project. syntaxflow_scan
// cannot import ssa_compile (the import cycle runs the other way), so the
// registration is the link. Tests may replace it. When it is nil, this package
// was built without ssa_compile and falls back to CompileProjectDefault.
var CompileProject func(ctx context.Context, cfg *ssaconfig.Config, extra ...ssaconfig.Option) (*ssaapi.Program, error)

// CollectCodeSourceDir clones or opens the project tree without compiling SSA.
// Tests may stub this to avoid a real git clone.
var CollectCodeSourceDir = ssaapi.CollectCodeSourceDir

// ScanProjectFromJSON is the script/platform entry: one ssaconfig JSON blob
// plus optional callbacks. CLI and gRPC parse their inputs into the same
// JSON/options and call ScanProject. It returns the same ProjectResult.
func ScanProjectFromJSON(ctx context.Context, raw string, extra ...ssaconfig.Option) (ProjectResult, error) {
	opts := append([]ssaconfig.Option{ssaconfig.WithJsonRawConfig([]byte(raw))}, extra...)
	return ScanProject(ctx, opts...)
}

// ScanProject is the product pipeline for CLI and yak scripts.
//
//	cli/script → syntaxflow-scan → (ssa-compile → yak 编译脚本 | syntaxflow)
//
// gRPC SyntaxFlowScan stays on Scan: the frontend compiles first, then scans.
//
// code-scan runs all three modes by default:
//   - source: live local FS (-t) or IrSource snapshot (-p)
//   - struct: compile-time unit scan (-t) or intra application/library scan (-p, no compile)
//   - ssa: always on a DB-loaded program (-t reloads after SaveToDatabase)
//
// Stages: 收集代码 → 代码检测 → 语义检测(编译中) → 深度分析.
// Mode is selected by WithMode (stacked). An empty mode list is compile-only:
// it persists IR, reports StageCompile, and skips every rule set so platforms
// can reuse the program later. Callers that want rule sets (code-scan, gRPC)
// pass the modes they need explicitly.
//
// It returns either the terminal ProjectResult (what ran, per-stage status,
// metrics, aggregate success) or an error. A run whose useful stages succeeded
// returns a result with Succeeded=true even when a sibling stage failed, so
// callers render the outcome instead of re-deriving success from job state.
func ScanProject(ctx context.Context, opts ...ssaconfig.Option) (result ProjectResult, err error) {
	cfg := &Config{ScanTaskCallback: &ScanTaskCallback{}}
	cfg.Config, err = ssaconfig.New(ssaconfig.ModeAll, opts...)
	if err != nil {
		return ProjectResult{}, err
	}
	defer cfg.Cleanup()
	ssaconfig.ApplyExtraOptions(cfg, cfg.Config)
	cfg.finalizeRulePreparation()
	if cfg.allLanguages != "" {
		// A jar/war code source implies Java: that is the archive format, not a
		// requested language, so it does not conflict with "compile every
		// language". Every other configured language still does.
		if language := cfg.GetLanguage(); language != "" && !impliedArchiveLanguage(cfg, language) {
			return ProjectResult{}, utils.Error("--all-language and --language/-l are mutually exclusive (including the config language)")
		}
		if !hasCodeSource(cfg) || len(cfg.Programs) > 0 {
			return ProjectResult{}, utils.Error("--all-language requires a source target, not an existing program")
		}
	}
	// A project scan defaults to keeping findings in memory: the callbacks
	// stream them and no database consumer is registered. A caller that
	// explicitly asks for database results gets the scan's database saver
	// instead, the same consumer the gRPC scan uses.
	persistResults := cfg.GetSyntaxFlowResultKind() == ssaconfig.SFResultSaveDatabase &&
		!cfg.GetSyntaxFlowMemory()
	if !persistResults {
		cfg.SetSyntaxFlowResultSaveMemory()
	}
	if cfg.SyntaxFlow != nil {
		cfg.SyntaxFlow.Memory = !persistResults
	}
	// In-process ScanProject compile (process callbacks force ExtraInfo) skips
	// the SSA compile plugin that stamps projectName(timestamp). Without a
	// program name, buildSSARisk drops every hit and the scan reports 0 risks.
	if strings.TrimSpace(cfg.GetProgramName()) == "" {
		base := strings.TrimSpace(cfg.GetProjectName())
		if base == "" {
			base = "scan-project"
		}
		cfg.SetProgramName(fmt.Sprintf("%s(%s)", base, time.Now().Format("2006-01-02 15:04:05")))
	}

	recorder := newStageOutcomeRecorder()
	report := func(stage ProductStage, err error) { recorder.record(stage, err) }
	// One runtime for the whole project scan. This call created it, or the
	// caller supplied it; either way the report is registered here, once.
	// Nested stage scans share the runtime and do not register again.
	rt := ensureScanRuntime(cfg)
	rt.RegisterRiskUpdateHandler(cfg.Reporter)
	if persistResults && !cfg.IsNoSaveRisk() {
		rt.RegisterRiskUpdateHandler(ssaapi.NewRiskDBSaver())
	}
	defer func() { err = utils.JoinErrors(err, rt.Close()) }()
	// programName is published through ProjectResult so compile-only runs can
	// hand the persisted IR name back to the platform.
	programName := strings.TrimSpace(cfg.GetProgramName())
	maxStage := ProductStage("")
	maxOverall := 0.0

	emit := func(stage ProductStage, progress float64, info *RuleProcessInfoList) {
		// Every product signal flows through here, so this is the one place
		// that keeps per-stage timing and counters current.
		if progress <= 0 {
			recorder.enter(stage)
		}
		recorder.observe(stage, info)
		if cfg.stageCallback == nil {
			return
		}
		if progress < 0 {
			progress = 0
		}
		if progress > 1 {
			progress = 1
		}
		if ProductStageRank(stage) < ProductStageRank(maxStage) {
			return
		}
		maxStage = stage
		overall := stage.OverallProgress(progress)
		if overall < maxOverall {
			overall = maxOverall
		} else {
			maxOverall = overall
		}
		cfg.stageCallback(stage, overall, progress, info)
	}

	mode := resolveProductModes(cfg)
	wantSource, wantReview, wantAnalyze := mode.source, mode.review, mode.analyze
	compileOnly := mode.compileOnly

	// Stage risk counts come from the result stream, attributed by the rule's
	// own mode. This keeps per-stage metrics authoritative without Legion
	// re-deriving them from job chains.
	userResultCallback := cfg.resultCallback
	// Stage accounting needs only rule names and risk counts. Only an external
	// callback needs the complete symbol table until compile returns.
	retainStructValues := userResultCallback != nil
	cfg.resultCallback = func(result *ScanResult) {
		if result != nil && result.Result != nil {
			stage := resultModeStage(result)
			if rule := result.Result.GetRule(); rule != nil {
				recorder.addRule(stage, rule.RuleName)
			}
			if count := int64(result.Result.RiskCount()); count > 0 {
				recorder.addRisk(stage, count)
			}
		}
		if userResultCallback != nil {
			userResultCallback(result)
		}
	}
	// The reporter is one object shared by every stage scan below: results
	// stream into it as each stage runs (see notifyResult), and it keeps its
	// document current so a stage can save a valid snapshot at any time.
	hasLoaded := len(cfg.Programs) > 0
	hasCode := hasCodeSource(cfg)
	localDir := localSourceDir(cfg)
	// Program names without a code source load an already-compiled IR.
	namedOnly := !hasLoaded && len(cfg.GetProgramNames()) > 0 && !hasCode
	if namedOnly {
		if err := loadNamedPrograms(cfg); err != nil {
			return finishScanProject(cfg, recorder, programName, err)
		}
		hasLoaded = len(cfg.Programs) > 0
	}
	hasProgram := hasLoaded
	needCompile := !hasLoaded && hasCode && (compileOnly || wantReview || wantAnalyze)

	// Resolve the requested frontends before collecting the code source:
	// collection may retarget the config at an extracted tree, and the binary
	// frontend must see the archive/executable itself. The default request is
	// source only, which keeps the historical run unchanged.
	frontends, err := resolveProjectFrontendRequest(ctx, cfg)
	if err != nil {
		return finishScanProject(cfg, recorder, programName, err)
	}

	// Collect is "the project tree is here". A local directory or loaded IR is
	// already collected; a remote URL is not collected until clone/extract
	// succeeds. Inspect/source analysis must not compile SSA IR: clone the tree
	// and scan files first. Compile is only for compile-only, review, or analyze,
	// and when inspect also ran it reuses the collected directory.
	sourceReady := hasProgram || localDir != ""
	emit(StageCollect, 0, nil)
	if !sourceReady && (wantSource || cfg.allLanguages != "") && hasCode && frontends.Source {
		dir, err := CollectCodeSourceDir(ctx, cfg.Config)
		if err != nil {
			report(StageCollect, err)
			return finishScanProject(cfg, recorder, programName, err)
		}
		localDir = dir
		sourceReady = true
		if err := retargetCodeSourceToCollectedDir(cfg, dir); err != nil {
			report(StageCollect, err)
			return finishScanProject(cfg, recorder, programName, err)
		}
	}
	if !sourceReady && hasCode && !frontends.Source {
		// The target is claimed entirely by the binary frontend (a file target):
		// there is no source tree to collect. Treat collect as done so the run
		// still reports the stage and the compile progress goes to the
		// compile/review stage.
		sourceReady = true
	}
	if sourceReady {
		emit(StageCollect, 1, nil)
		report(StageCollect, nil)
	}

	// Source stage: a live source path is scanned on its own. Without a path
	// the source rules have no stage and run with the program below.
	ranSourceStage := false
	if wantSource && localDir != "" && !hasProgram {
		if err := attachLiveSourceTarget(cfg, localDir); err != nil {
			return finishScanProject(cfg, recorder, programName, err)
		}
		emit(StageInspect, 0, nil)
		err := StartScan(ctx, inspectLiveSourceOptions(cfg, emit)...)
		recorder.ensureMinRuleCount(StageInspect, countSourceRules(cfg))
		report(StageInspect, err)
		if err != nil {
			return finishScanProject(cfg, recorder, programName, err)
		}
		emit(StageInspect, 1, nil)
		ranSourceStage = true
	}

	// Explicit rules in an all-language scan still get a program for each
	// frontend that can compile the tree.
	var compileJobs []projectCompileJob
	if needCompile {
		// Expand after collect retargeted the config at the real tree.
		compileJobs, err = projectCompileJobs(cfg, frontends)
		if err != nil {
			return finishScanProject(cfg, recorder, programName, err)
		}
	}
	if needCompile && !compileOnly && (cfg.allLanguages == "" || !cfg.hasExplicitRuleInputs()) {
		if err := ctx.Err(); err != nil {
			return finishScanProject(cfg, recorder, programName, err)
		}
		languages, err := projectCompileRuleLanguages(cfg, mode)
		if err != nil {
			return finishScanProject(cfg, recorder, programName, err)
		}
		_, general := languages[ssaconfig.General]
		_, unspecified := languages[""]
		selected := cfg.GetRuleFilterLanguageSet()
		applicable := compileJobs[:0]
		for _, compileJob := range compileJobs {
			// A binary job is one unit that may build programs for several
			// languages, and the operator asked for it explicitly. Pruning it by
			// rule language would silently drop an entire frontend kind.
			if compileJob.isBinary() || compileJob.Config == nil {
				applicable = append(applicable, compileJob)
				continue
			}
			language := ssaconfig.CanonicalLanguage(compileJob.Frontend.Language)
			matches := general || unspecified || language == "" || cfg.GetScanIgnoreLanguage()
			if !matches {
				for allowed := range ruleLanguageAllowlist(selected, language) {
					if _, matches = languages[allowed]; matches {
						break
					}
				}
			}
			if len(languages) > 0 && matches {
				applicable = append(applicable, compileJob)
			} else {
				log.Infof("[code-scan] language %s: no applicable struct or SSA rules, skipped compile", language)
			}
		}
		compileJobs = applicable
		needCompile = len(compileJobs) > 0
	}

	// Struct stage: the compile-time struct scan runs with the compile. When
	// nothing is compiled the struct rules have no stage and run with the
	// program below.
	ranStructStage := false
	var compileErrors error
	if needCompile {
		log.Infof("[code-scan] frontends: source=%v binary=%v target=%s", frontends.Source, frontends.Binary, frontends.Target)
		for _, job := range compileJobs {
			log.Infof("[code-scan] compile job %s", job.label())
		}
		// A compile serves whichever product stage asked for it. Compile-only
		// runs report StageCompile; review runs own it because struct rules run
		// during compile; analyze-only runs fold it into the analyze stage and
		// must NOT report review, which would claim 语义检测 ran.
		compileStage := ProductStage("")
		switch {
		case compileOnly:
			compileStage = StageCompile
		case wantReview:
			compileStage = StageReview
		case wantAnalyze:
			recorder.enter(StageAnalyze)
		}
		if compileOnly {
			emit(StageCompile, 0, nil)
		} else if wantReview && sourceReady {
			emit(StageReview, 0, nil)
		} else if !sourceReady {
			emit(StageCollect, 0.5, nil)
		}
		collectClosed := sourceReady
		// A single source frontend keeps the historical abort-on-error behaviour.
		// Several frontends (or the all-language fan-out) continue, so one failed
		// class cannot discard the programs another class produced.
		continueOnError := cfg.allLanguages != "" || (frontends.Source && frontends.Binary)
		for jobIndex, job := range compileJobs {
			if err := ctx.Err(); err != nil {
				return finishScanProject(cfg, recorder, programName, err)
			}
			var compileOpts []ssaconfig.Option
			if wantReview {
				compileOpts = structCompileOptions(cfg, retainStructValues)
			}
			jobIndex := jobIndex
			compileOpts = append(compileOpts, ssaapi.WithProcess(func(msg string, process float64) {
				process = (float64(jobIndex) + process) / float64(len(compileJobs))
				scaleInfo := parseCompileScale(msg)
				if scaleInfo != nil {
					recorder.observeScale(scaleInfo)
				}
				info := scaleInfo
				if !sourceReady && !collectClosed {
					if scaleInfo != nil {
						// Filesystem scan after clone/extract: the tree is here, so
						// collect ends and the remaining compile belongs to review.
						emit(StageCollect, 1, scaleInfo)
						report(StageCollect, nil)
						collectClosed = true
						if wantReview {
							emit(StageReview, 0, scaleInfo)
						} else if compileOnly {
							emit(StageCompile, process, scaleInfo)
						}
						return
					}
					emit(StageCollect, 0.5+process*0.5, info)
					return
				}
				if compileOnly {
					emit(StageCompile, process, info)
				} else if wantReview {
					emit(StageReview, process, info)
				}
			}))
			compileCtx := ctx
			if wantReview && cfg.IsTaskLocalRuleInput() {
				_, libraries, err := cfg.preparedRuleInputs()
				if err != nil {
					return finishScanProject(cfg, recorder, programName, err)
				}
				compileCtx = ssaapi.WithTaskLocalSyntaxFlowRuleLibraries(ctx, libraries)
			}

			var jobPrograms []*ssaapi.Program
			var jobCoverage []ssaconfig.InputCoverage
			var jobErr error
			if job.isBinary() {
				jobPrograms, jobCoverage, jobErr = job.Frontend.Compile(compileCtx, cfg.Config, job.Target, compileOpts...)
			} else {
				var prog *ssaapi.Program
				prog, jobErr = compileProductProject(compileCtx, job.Config, compileOpts...)
				if prog != nil {
					jobPrograms = []*ssaapi.Program{prog}
				}
				jobCoverage = coverageFromPrograms(jobCoverageInput(job), jobPrograms)
			}
			recorder.observeCoverage(jobCoverage)
			publishCoverage(cfg, recorder)
			for _, coverage := range jobCoverage {
				if !coverage.Partial {
					continue
				}
				// Scanned members stay in the result; this warns that the input
				// was only partially read and why.
				log.Warnf(
					"[code-scan] %s: partial input %s: scanned=%d excluded=%d failed=%d reasons=%v",
					job.label(), coverage.Input, coverage.Scanned, coverage.Excluded, coverage.Failed, coverage.Reasons,
				)
			}
			if !sourceReady {
				if isSourceCollectError(jobErr) {
					if !collectClosed {
						report(StageCollect, jobErr)
					}
					return finishScanProject(cfg, recorder, programName, jobErr)
				}
				if !collectClosed {
					report(StageCollect, nil)
					emit(StageCollect, 1, nil)
					collectClosed = true
				}
			}
			// A kind the tree does not contain is not a failure: no builder or
			// lifter matched a file, so there is nothing to scan for it.
			if errors.Is(jobErr, ssaapi.ErrNoFoundCompiledFile) {
				log.Infof("[code-scan] %s: no compilable input, skipped", job.label())
				continue
			}
			for _, prog := range jobPrograms {
				captureProgramEvidence(recorder, prog)
				if prog != nil && prog.Program != nil {
					diagnostic := prog.Program.CompileDiagnostics()
					recordCompileDiagnostics(recorder, compileStage, diagnostic)
					if wantAnalyze {
						recordCompileDiagnostics(recorder, StageAnalyze, diagnostic)
					}
				}
			}
			if wantReview && len(jobPrograms) > 0 {
				// Struct rules run inside the compile. A binary job may fail one
				// input and still build others; the built programs did run them, so
				// their results are emitted even when jobErr is non-nil.
				for _, prog := range jobPrograms {
					emitStructResults(cfg, prog, retainStructValues)
					recorder.observeStruct(prog)
				}
				emit(StageReview, float64(jobIndex+1)/float64(len(compileJobs)), mergeStageInfo(scaleInfoFromRecorder(recorder), structRuleProcessInfo(lastProgram(jobPrograms))))
				ranStructStage = true
			}
			if jobErr != nil {
				if !continueOnError {
					if compileStage != "" {
						report(compileStage, jobErr)
					}
					return finishScanProject(cfg, recorder, programName, jobErr)
				}
				wrapped := utils.Wrapf(jobErr, "compile %s", job.label())
				compileErrors = utils.JoinErrors(compileErrors, wrapped)
				log.Errorf("[code-scan] %v; continuing other frontends", wrapped)
				if len(jobPrograms) == 0 {
					continue
				}
			}
			if !job.isBinary() && cfg.allLanguages == "" && len(jobPrograms) == 1 {
				if name := strings.TrimSpace(jobPrograms[0].GetProgramName()); name != "" {
					programName = name
				}
			}
			// SaveToDatabase closes the compile cache. SSA must load a DBRead
			// program; scanning the closed DBWrite program skips every SSA rule.
			for _, prog := range jobPrograms {
				if prog == nil {
					continue
				}
				// A binary frontend program is returned scan-ready by its builder; a
				// source program is a closed DBWrite program and must be reloaded so
				// SSA rules read a DBRead program.
				if !job.isBinary() {
					loaded, err := reloadCompiledProgram(prog)
					if err != nil {
						if compileStage != "" {
							report(compileStage, err)
						}
						result, _ := finishScanProject(cfg, recorder, programName, err)
						return result, err
					}
					prog = loaded
				}
				cfg.Programs = append(cfg.Programs, prog)
			}
		}
		if compileStage != "" {
			report(compileStage, compileErrors)
		}
		if len(cfg.Programs) == 0 {
			return finishScanProject(cfg, recorder, programName, utils.JoinErrors(compileErrors, utils.Error("no frontend compiled successfully")))
		}
		if compileOnly {
			emit(StageCompile, 1, scaleInfoFromRecorder(recorder))
		}
		hasProgram = true
	}

	// The program stage runs every rule that still needs a target: the SSA
	// rules always, plus the source rules when no source path was scanned and
	// the struct rules when nothing was compiled. Program.Query dispatches a
	// rule by its own mode, so this one stage covers all three modes.
	programModes := make([]string, 0, 3)
	if wantAnalyze {
		programModes = append(programModes, string(schema.SFR_MODE_SSA))
	}
	if wantSource && !ranSourceStage {
		programModes = append(programModes, string(schema.SFR_MODE_SOURCE))
	}
	if wantReview && !ranStructStage {
		programModes = append(programModes, string(schema.SFR_MODE_STRUCT))
	}
	if hasProgram && len(programModes) > 0 {
		stage := StageAnalyze
		switch {
		case !wantAnalyze && wantSource && !ranSourceStage:
			stage = StageInspect
		case !wantAnalyze && wantReview && !ranStructStage:
			stage = StageReview
		}
		emit(stage, 0, nil)
		err := StartScan(ctx, programStageOptions(cfg, emit, stage, programModes)...)
		report(stage, err)
		if err != nil {
			return finishScanProject(cfg, recorder, programName, err)
		}
		emit(stage, 1, nil)
	}

	// No product stage selected and not a compile-only run: fall back to a
	// plain scan over whatever targets the caller configured.
	if !compileOnly && !wantSource && !wantReview && !wantAnalyze {
		err := StartScan(ctx, scanOptionsFromProjectConfig(cfg)...)
		if err != nil {
			return finishScanProject(cfg, recorder, programName, err)
		}
	}
	return finishScanProject(cfg, recorder, programName, compileErrors)
}

// finishScanProject decides the aggregate result and publishes the terminal
// ProjectResult. A project scan counts as successful when the source was
// collected and at least one detection stage succeeded; later stage failures
// stay visible through stage outcomes instead of turning an already-useful
// result into a failed job.
func finishScanProject(cfg *Config, recorder *stageOutcomeRecorder, programName string, err error) (ProjectResult, error) {
	// Each stage already saved a snapshot on its way out; this final save is the
	// authoritative one and also covers a run whose stages were skipped or
	// failed before saving anything.
	publishCoverage(cfg, recorder)
	saveProjectReport(cfg)

	result := ProjectResult{
		Stages:      recorder.Outcomes(),
		ProgramName: programName,
		Succeeded:   recorder.Succeeded(),
	}
	if recorder != nil {
		scale := recorder.Scale()
		result.TotalFiles = scale.TotalFiles
		result.HandlerFiles = scale.HandlerFiles
		result.PrehandlerFiles = scale.PrehandlerFiles
		result.TotalBytes = scale.TotalBytes
		result.TotalLines = scale.TotalLines
		result.SourceStatistics = recorder.SourceStatistics()
		result.Coverage = recorder.Coverage()
	}
	if cfg.allLanguages == ssaapi.LanguageKindSource || cfg.allLanguages == ssaapi.LanguageKindAll {
		result.LanguagePrograms = make(map[string]string)
		for _, prog := range cfg.Programs {
			if prog != nil {
				result.LanguagePrograms[string(prog.GetLanguage())] = prog.GetProgramName()
			}
		}
	}
	result.SkippedStages = skippedRequestedStages(resolveProductModes(cfg), result.Stages)
	result.IncompleteStages = len(result.SkippedStages) > 0
	if err != nil {
		result.Error = err.Error()
	}
	if cfg != nil && cfg.projectResultCallback != nil {
		cfg.projectResultCallback(result)
	}
	if err == nil {
		return result, nil
	}
	if result.Succeeded {
		return result, nil
	}
	return result, err
}

// productModeSelection is the resolved product intent for one ScanProject run.
// resultModeStage attributes one streamed result to its product stage by the
// rule's own mode, so per-stage risk counts stay traceable to that rule set.
func resultModeStage(result *ScanResult) ProductStage {
	if result == nil || result.Result == nil {
		return StageAnalyze
	}
	rule := result.Result.GetRule()
	if rule == nil {
		return StageAnalyze
	}
	switch rule.Mode {
	case schema.SFR_MODE_SOURCE:
		return StageInspect
	case schema.SFR_MODE_STRUCT:
		return StageReview
	default:
		return StageAnalyze
	}
}

type productModeSelection struct {
	source  bool
	review  bool
	analyze bool
	// compileOnly persists IR without running any rule set. It is selected by
	// passing no mode at all, so platforms can compile once and scan later.
	compileOnly bool
}

// resolveProductModes maps the stacked mode list onto product stages. An empty
// list means compile-only: collect source and persist IR, run no rules.
// If withMode was not applied, JSON rule_filter_mode is the product intent
// (Legion inspect-only sends ["source"] that way).
func resolveProductModes(cfg *Config) productModeSelection {
	if cfg == nil {
		return productModeSelection{compileOnly: true}
	}
	var modes []string
	if cfg.ScanTaskCallback != nil {
		modes = cfg.scanModes
	}
	if len(modes) == 0 {
		modes = cfg.GetRuleFilterMode()
	}
	if len(modes) == 0 {
		return productModeSelection{compileOnly: true}
	}
	var selection productModeSelection
	for _, m := range modes {
		switch strings.ToLower(strings.TrimSpace(m)) {
		case SourceMode:
			selection.source = true
		case StructMode:
			selection.review = true
		case SSAMode:
			selection.analyze = true
		}
	}
	if !selection.source && !selection.review && !selection.analyze {
		// Unrecognized values must not silently become compile-only.
		return productModeSelection{source: true, review: true, analyze: true}
	}
	return selection
}

// skippedRequestedStages lists detection stages the caller asked for that never
// started. A failed or canceled stage ran, so it is not skipped.
func skippedRequestedStages(mode productModeSelection, outcomes []StageOutcome) []string {
	if mode.compileOnly {
		return nil
	}
	present := map[ProductStage]struct{}{}
	for _, outcome := range outcomes {
		present[outcome.Stage] = struct{}{}
	}
	var skipped []string
	if mode.source {
		if _, ok := present[StageInspect]; !ok {
			skipped = append(skipped, string(StageInspect))
		}
	}
	if mode.review {
		if _, ok := present[StageReview]; !ok {
			skipped = append(skipped, string(StageReview))
		}
	}
	if mode.analyze {
		if _, ok := present[StageAnalyze]; !ok {
			skipped = append(skipped, string(StageAnalyze))
		}
	}
	return skipped
}

func compileRuleContent(raw string) (*schema.SyntaxFlowRule, error) {
	frame, err := sfvm.NewSyntaxFlowVirtualMachine().Compile(raw)
	if err != nil {
		return nil, err
	}
	rule := frame.GetRule()
	if rule == nil {
		return nil, utils.Error("compiled rule has no schema")
	}
	rule.Content = raw
	rule.NormalizeMode()
	return rule, nil
}

func (c *Config) customRules() []*schema.SyntaxFlowRule {
	if c == nil {
		return nil
	}
	rules, _, err := c.preparedRuleInputs()
	if err != nil {
		return nil
	}
	return rules
}

func hasCodeSource(cfg *Config) bool {
	if cfg == nil || cfg.Config == nil {
		return false
	}
	return strings.TrimSpace(cfg.GetCodeSourceLocalFileOrURL()) != ""
}

func localSourceDir(cfg *Config) string {
	if cfg == nil || cfg.Config == nil || cfg.GetCodeSource() == nil {
		return ""
	}
	if cfg.GetCodeSourceKind() != ssaconfig.CodeSourceLocal {
		return ""
	}
	dir := strings.TrimSpace(cfg.GetCodeSourceLocalFile())
	if dir == "" {
		return ""
	}
	// Live source inspection walks a real directory. Archives and remote
	// sources are collected separately without compiling SSA IR.
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ""
	}
	return dir
}

// retargetCodeSourceToCollectedDir points later compile at the tree inspect
// already cloned or extracted, so git/zip do not pay for a second fetch.
func retargetCodeSourceToCollectedDir(cfg *Config, dir string) error {
	if cfg == nil || cfg.Config == nil {
		return nil
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	if cfg.GetCodeSourceKind() == ssaconfig.CodeSourceLocal {
		return nil
	}
	return cfg.Update(
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(dir),
	)
}

func emitStructResults(cfg *Config, prog *ssaapi.Program, retained bool) {
	if cfg == nil || cfg.resultCallback == nil || prog == nil {
		return
	}
	for _, res := range prog.StructScanResults() {
		if res == nil {
			continue
		}
		cfg.resultCallback(&ScanResult{Status: "executing", Result: res})
		if retained {
			// Summary-only results were already detached inside their unit.
			res.DetachExecutionGraph()
		}
	}
}

func wrapStageProcess(cfg *Config, stage ProductStage, emit func(ProductStage, float64, *RuleProcessInfoList)) ProcessCallback {
	var user ProcessCallback
	if cfg != nil {
		user = cfg.ProcessCallback
	}
	return func(taskID, status string, progress float64, info *RuleProcessInfoList) {
		emit(stage, progress, info)
		if user != nil {
			user(taskID, status, stage.OverallProgress(progress), info)
		}
	}
}

// isSourceCollectError is a clone/extract failure that happened before the
// project tree existed. Those belong to collect, not to the detection stage
// that compile would have served after the tree was in place.
func isSourceCollectError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "SSA Git clone failed") ||
		strings.Contains(msg, "git clone:")
}

const compileScalePrefix = "ssa-compile-scale:"

func parseCompileScale(msg string) *RuleProcessInfoList {
	msg = strings.TrimSpace(msg)
	if !strings.HasPrefix(msg, compileScalePrefix) {
		return nil
	}
	var scale struct {
		TotalFiles      int64 `json:"total_files"`
		HandlerFiles    int64 `json:"handler_files"`
		PrehandlerFiles int64 `json:"prehandler_files"`
		TotalBytes      int64 `json:"total_bytes"`
	}
	raw := strings.TrimPrefix(msg, compileScalePrefix)
	if json.Unmarshal([]byte(raw), &scale) != nil {
		return nil
	}
	if scale.TotalFiles <= 0 && scale.HandlerFiles <= 0 && scale.TotalBytes <= 0 {
		return nil
	}
	return &RuleProcessInfoList{
		TotalFiles:      scale.TotalFiles,
		HandlerFiles:    scale.HandlerFiles,
		PrehandlerFiles: scale.PrehandlerFiles,
		TotalBytes:      scale.TotalBytes,
	}
}

func mergeStageInfo(scale, rules *RuleProcessInfoList) *RuleProcessInfoList {
	if scale == nil {
		return rules
	}
	if rules == nil {
		return scale
	}
	out := *scale
	out.Rules = rules.Rules
	if rules.TotalQuery > 0 {
		out.TotalQuery = rules.TotalQuery
		out.FinishedQuery = rules.FinishedQuery
		out.FailedQuery = rules.FailedQuery
		out.SuccessQuery = rules.SuccessQuery
		out.SkippedQuery = rules.SkippedQuery
	}
	if rules.RiskCount > 0 {
		out.RiskCount = rules.RiskCount
	}
	return &out
}

func structRuleProcessInfo(prog *ssaapi.Program) *RuleProcessInfoList {
	if prog == nil {
		return nil
	}
	stats := prog.StructScanRuleStats()
	if len(stats) == 0 {
		return nil
	}
	info := &RuleProcessInfoList{TotalQuery: int64(len(stats))}
	for _, stat := range stats {
		info.FinishedQuery++
		if stat.Failed {
			info.FailedQuery++
		} else {
			info.SuccessQuery++
		}
		if stat.RiskCount > 0 {
			info.RiskCount += stat.RiskCount
		}
		item := &RuleProcessInfo{
			RuleName:    stat.RuleName,
			ProgramName: stat.ProgramName,
			StartTime:   stat.StartTime,
			EndTime:     stat.EndTime,
			Progress:    1,
			Finished:    true,
			RiskCount:   stat.RiskCount,
		}
		if stat.Failed && stat.Error != "" {
			item.Error = fmt.Errorf("%s", stat.Error)
		}
		info.Rules = append(info.Rules, item)
	}
	return info
}

// jobCoverageInput names the source path a job covers. A binary job carries
// the original target; a source job reads the collected code source.
func jobCoverageInput(job projectCompileJob) string {
	if job.Target != "" {
		return job.Target
	}
	if job.Config != nil {
		if local := job.Config.GetCodeSourceLocalFileOrURL(); local != "" {
			return local
		}
	}
	return ""
}

// coverageFromPrograms reports how many files one source compile read and how
// many failed. The compile diagnostics carry the failure examples.
func coverageFromPrograms(input string, programs []*ssaapi.Program) []ssaconfig.InputCoverage {
	coverage := make([]ssaconfig.InputCoverage, 0, len(programs))
	for _, program := range programs {
		if program == nil || program.Program == nil {
			continue
		}
		diagnostic := program.Program.CompileDiagnostics()
		failed := diagnostic.ASTErrors + diagnostic.FileErrors +
			diagnostic.PreHandlerErrors + diagnostic.ConfigErrors
		reasons := make([]string, 0, len(diagnostic.Examples))
		for _, example := range diagnostic.Examples {
			reasons = append(reasons, fmt.Sprintf("%s: %s: %s", example.Kind, example.File, example.Message))
		}
		coverage = append(coverage, ssaconfig.InputCoverage{
			Input:    input,
			Language: string(program.GetLanguage()),
			Scanned:  len(program.Program.FileList),
			Failed:   failed,
			Reasons:  reasons,
			Partial:  diagnostic.Incomplete(),
		})
	}
	return coverage
}

// publishCoverage copies the recorded input coverage into the reporter.
// Every snapshot written after this call carries it, including the final one,
// so a reader of the exported SARIF or IRify document can tell a partial
// archive from a complete scan.
func publishCoverage(cfg *Config, recorder *stageOutcomeRecorder) {
	if cfg == nil || cfg.Reporter == nil || recorder == nil {
		return
	}
	coverage := recorder.Coverage()
	if len(coverage) == 0 {
		return
	}
	cfg.Reporter.SetCoverage(coverage)
}

// saveProjectReport writes the report the stages of this project scan have
// streamed into. Every stage saves its own snapshot as it ends; this call
// supersedes those with the finished document.
func saveProjectReport(cfg *Config) {
	if cfg == nil || cfg.Reporter == nil {
		return
	}
	if err := cfg.Reporter.Save(); err != nil {
		log.Errorf("save report failed: %v", err)
	}
}

func scaleInfoFromRecorder(recorder *stageOutcomeRecorder) *RuleProcessInfoList {
	if recorder == nil {
		return nil
	}
	scale := recorder.Scale()
	if scale.TotalFiles <= 0 && scale.TotalBytes <= 0 && scale.TotalLines <= 0 {
		return nil
	}
	return &RuleProcessInfoList{
		TotalFiles:      scale.TotalFiles,
		HandlerFiles:    scale.HandlerFiles,
		PrehandlerFiles: scale.PrehandlerFiles,
		TotalBytes:      scale.TotalBytes,
		TotalLines:      scale.TotalLines,
	}
}

func captureProgramEvidence(recorder *stageOutcomeRecorder, prog *ssaapi.Program) {
	if recorder == nil || prog == nil {
		return
	}
	if stats, err := prog.GetSourceStatistics(); err == nil && stats != nil {
		recorder.observeAnalyzedSource(stats)
	}
}

func compileProductProject(ctx context.Context, cfg *ssaconfig.Config, extra ...ssaconfig.Option) (*ssaapi.Program, error) {
	if cfg == nil {
		return nil, utils.Errorf("ScanProject: compile config is nil")
	}
	if CompileProject != nil {
		return CompileProject(ctx, cfg, extra...)
	}
	return CompileProjectDefault(ctx, cfg, extra...)
}

// CompileProjectDefault compiles a project through ssaapi.ParseProject.
//
// It is the fallback when ssa_compile is not linked, so it does not auto-detect
// the project. The production path is the compiler ssa_compile registers.
func CompileProjectDefault(ctx context.Context, cfg *ssaconfig.Config, extra ...ssaconfig.Option) (*ssaapi.Program, error) {
	if cfg == nil {
		return nil, utils.Errorf("ScanProject: compile config is nil")
	}
	raw, err := cfg.ToJSONString()
	if err != nil {
		return nil, utils.Wrapf(err, "ScanProject: serialize compile config failed")
	}
	opts := []ssaconfig.Option{
		ssaconfig.WithConfigJson(raw),
		ssaconfig.WithContext(ctx),
		copyExtraInfoOption(cfg),
	}
	opts = append(opts, extra...)
	progs, err := ssaapi.ParseProject(opts...)
	if err != nil {
		return nil, err
	}
	if len(progs) == 0 || progs[0] == nil {
		return nil, utils.Errorf("ScanProject: compile result is empty")
	}
	return progs[0], nil
}

// copyExtraInfoOption forwards options that must stay in-process (struct
// rules, process callbacks) onto the compile config.
func copyExtraInfoOption(src *ssaconfig.Config) ssaconfig.Option {
	return func(dst *ssaconfig.Config) error {
		if src == nil || dst == nil {
			return nil
		}
		for key, values := range src.ExtraInfo {
			for _, value := range values {
				dst.SetExtraInfo(key, value)
			}
		}
		return nil
	}
}

func reloadCompiledProgram(prog *ssaapi.Program) (*ssaapi.Program, error) {
	if prog == nil || prog.Program == nil || prog.Program.DatabaseKind == ssa.ProgramCacheMemory {
		return prog, nil
	}
	return ssaapi.ReloadProgramFromDatabaseChecked(prog)
}

func loadNamedPrograms(cfg *Config) error {
	if cfg == nil {
		return utils.Errorf("scan config is nil")
	}
	for _, name := range cfg.GetProgramNames() {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		prog, err := ssaapi.FromDatabase(name)
		if err != nil {
			return utils.Wrapf(err, "load program %s", name)
		}
		if prog != nil {
			available, reason := prog.MemoryFactsCoverage()
			if reporter, ok := cfg.Reporter.(interface {
				SetMemoryFactsCoverage(string, bool, string)
			}); ok {
				reporter.SetMemoryFactsCoverage(name, available, reason)
			}
			if !available {
				return utils.Errorf("program %s: memory-fact analyses unavailable: %s", name, reason)
			}
			cfg.Programs = append(cfg.Programs, prog)
		}
	}
	if len(cfg.Programs) == 0 {
		return utils.Errorf("no compiled program loaded")
	}
	return nil
}

func structCompileOptions(cfg *Config, retainValues bool) []ssaconfig.Option {
	opts := []ssaconfig.Option{
		ssaapi.WithStructRuleWorkLimit(cfg.GetScanRuleWorkLimit()),
		ssaapi.WithStructIncludeWorkLimit(cfg.GetScanIncludeWorkLimit()),
		ssaapi.WithStructResultsRetained(retainValues),
	}
	// Compile-time struct rules hand each risk to the scan. The compile does
	// not receive the runtime; the callback submits into its collect.
	if cfg != nil && cfg.scanRuntime != nil {
		rt := cfg.scanRuntime
		opts = append(opts, ssaapi.WithOnRisk(func(risk *schema.SSARisk, audits ...func(*gorm.DB) error) {
			rt.SubmitRisk(risk, audits...)
		}))
	}
	// Struct rules use the same final SyntaxFlow result-save guard as SSA rules.
	if cfg != nil && cfg.IsNoSaveRisk() {
		opts = append(opts, ssaconfig.WithNoSaveRisk(true))
	}
	rules := cfg.customRules()
	if cfg.IsTaskLocalRuleInput() {
		rules = filterTaskLocalSyntaxFlowRulesByNames(rules, cfg.SyntaxFlowRule)
	}
	opts = append(opts, ssaapi.WithStructRuleLoader(&cfg.rulePreparationState().loader))
	var structRules []*schema.SyntaxFlowRule
	for _, rule := range rules {
		if rule != nil && rule.IsStructMode() && strings.TrimSpace(rule.Content) != "" {
			structRules = append(structRules, rule)
		}
	}
	if len(structRules) > 0 {
		return append(opts, ssaapi.WithStructRules(structRules...))
	}
	if cfg.hasExplicitRuleInputs() {
		return opts
	}
	// No explicit rule input: builtin struct rules must obey the same
	// RuleFilter the source and SSA stages use. They run inside compile, so
	// without this step --rk/--rg never reached them and every builtin struct
	// rule produced alerts. No filter keeps the old "run all builtin" behavior.
	if cfg == nil || cfg.GetRuleFilter() == nil {
		return append(opts, ssaapi.WithStructRule(true))
	}
	builtin, err := loadStructRulesByFilter(consts.GetGormProfileDatabase(), cfg.GetRuleFilter())
	if err != nil {
		log.Errorf("[struct_scan] load builtin struct rules by filter failed: %v", err)
		return opts
	}
	if len(builtin) == 0 {
		log.Infof("[struct_scan] rule filter selected no struct rules")
		return opts
	}
	return append(opts, ssaapi.WithStructRules(builtin...))
}

// Use the same mode and rule sources as the compile-time and program scans.
// General rules are applicable even if the frontend has no language-specific rules.
func projectCompileRuleLanguages(cfg *Config, mode productModeSelection) (map[ssaconfig.Language]struct{}, error) {
	modes := make([]string, 0, 2)
	if mode.review {
		modes = append(modes, StructMode)
	}
	if mode.analyze {
		modes = append(modes, SSAMode)
	}
	languages := make(map[ssaconfig.Language]struct{})
	if len(modes) == 0 {
		return languages, nil
	}
	if cfg.hasExplicitRuleInputs() {
		rules, _, err := cfg.preparedRuleInputs()
		if err != nil {
			return nil, err
		}
		if cfg.IsTaskLocalRuleInput() {
			rules = filterTaskLocalSyntaxFlowRulesByNames(rules, cfg.SyntaxFlowRule)
		}
		for _, rule := range rules {
			switch schema.ValidRuleMode(rule.Mode) {
			case schema.SFR_MODE_STRUCT:
				if mode.review && strings.TrimSpace(rule.Content) != "" {
					languages[ssaconfig.CanonicalLanguage(rule.Language)] = struct{}{}
				}
			case schema.SFR_MODE_SSA:
				if mode.analyze {
					languages[ssaconfig.CanonicalLanguage(rule.Language)] = struct{}{}
				}
			}
		}
		return languages, nil
	}
	db := consts.GetGormProfileDatabase()
	if db == nil {
		return nil, utils.Error("profile database is not ready")
	}
	db = yakit.ApplySyntaxFlowRuleModeFilter(yakit.FilterSyntaxFlowRule(db, cfg.GetRuleFilter()), modes)
	var declarations []sql.NullString
	if err := db.Pluck("syntax_flow_rules.language", &declarations).Error; err != nil {
		return nil, err
	}
	for _, declared := range declarations {
		languages[ssaconfig.CanonicalLanguage(ssaconfig.Language(declared.String))] = struct{}{}
	}
	return languages, nil
}

// loadStructRulesByFilter resolves builtin struct rules through a
// SyntaxFlowRuleFilter. The mode filter is fixed to struct because only those
// rules can run in the compile-time struct stage.
func loadStructRulesByFilter(db *gorm.DB, filter *ypb.SyntaxFlowRuleFilter) ([]*schema.SyntaxFlowRule, error) {
	if db == nil {
		return nil, utils.Error("profile database is not ready")
	}
	db = yakit.FilterSyntaxFlowRule(db, filter)
	db = yakit.ApplySyntaxFlowRuleModeFilter(db, []string{string(schema.SFR_MODE_STRUCT)})
	var rules []*schema.SyntaxFlowRule
	if err := db.Find(&rules).Error; err != nil {
		return nil, err
	}
	return rules, nil
}

func countSourceRules(cfg *Config) int64 {
	if cfg == nil {
		return 0
	}
	var n int64
	for _, rule := range cfg.customRules() {
		if rule != nil && rule.IsSourceMode() {
			n++
		}
	}
	return n
}

func attachLiveSourceTarget(cfg *Config, dir string) error {
	if cfg == nil {
		return utils.Errorf("scan config is nil")
	}
	fsys := filesys.NewUnifiedFS(filesys.NewRelLocalFs(dir))
	opt := sfpattern.DefaultLoadOptions()
	store, err := sfpattern.OpenStreamingSource(fsys, &opt, sfpattern.DefaultSourceInFlight)
	if err != nil {
		return err
	}
	if len(store.Paths()) == 0 {
		store, err = sfpattern.OpenStreamingSource(fsys, nil, sfpattern.DefaultSourceInFlight)
		if err != nil {
			return err
		}
	}
	store = filterCompileExcludedSourcePaths(cfg.Config, store)
	name := "source-target"
	if n := strings.TrimSpace(cfg.GetProjectName()); n != "" {
		name = n
	} else if n := strings.TrimSpace(cfg.GetProgramName()); n != "" {
		name = n
	}
	cfg.QueryTargets = append(cfg.QueryTargets, ssaapi.NewSourceQueryTargetFromStore(name, store))
	return nil
}

// filterCompileExcludedSourceFiles drops files the compile exclude scope would
// skip: user exclude patterns merged with the built-in defaults, honoring
// WithCompileDisableDefaultExcludes — the same scope the compile walk applies.
// The source stage loads the live directory directly instead of reading the
// compiled program, so without this filter compile-excluded files re-enter the
// scan through source-mode rules (e.g. *_test.go in a CI diff alerting via
// source-go-listen-and-serve).
func filterCompileExcludedSourcePaths(sc *ssaconfig.Config, store *sfpattern.StreamingSource) *sfpattern.StreamingSource {
	if store == nil || sc == nil || len(store.Paths()) == 0 {
		return store
	}
	var userExclude []string
	if sc.SSACompile != nil {
		userExclude = sc.SSACompile.ExcludeFiles
	}
	exclude := ssaconfig.BuildCompileExcludeFunc(userExclude, sc.GetCodeSourceLocalFile(), !sc.GetCompileDisableDefaultExcludes())
	return store.FilterPaths(func(path string) bool {
		return !exclude(path)
	})
}

func inspectLiveSourceOptions(cfg *Config, emit func(ProductStage, float64, *RuleProcessInfoList)) []ssaconfig.Option {
	opts := sharedScanCallbackOptions(cfg)
	if cfg != nil && len(cfg.QueryTargets) > 0 {
		opts = append(opts, WithQueryTargets(cfg.QueryTargets...))
	}
	opts = append(opts,
		ssaconfig.WithRuleFilterMode(string(schema.SFR_MODE_SOURCE)),
		WithProcessCallback(wrapStageProcess(cfg, StageInspect, emit)),
	)
	return opts
}

func sharedScanCallbackOptions(cfg *Config) []ssaconfig.Option {
	opts := []ssaconfig.Option{}
	if cfg == nil {
		return opts
	}
	opts = append(opts, withRulePreparation(cfg.rulePreparationState()))
	if language := cfg.GetLanguage(); language != "" && cfg.allLanguages == "" {
		opts = append(opts, ssaconfig.WithProjectLanguage(language))
	}
	// ScanProject starts nested scans via StartScan, which rebuilds the
	// config from the forwarded options only. Rule-detail reporting must be
	// forwarded explicitly or every per-rule snapshot inside a product scan
	// degrades to counter-only events.
	if cfg.ScanTaskCallback != nil && cfg.ProcessWithRule {
		opts = append(opts, WithProcessRuleDetail(true))
	}
	if dir := strings.TrimSpace(cfg.GetDebugDir()); dir != "" {
		opts = append(opts, ssaconfig.WithDebugDir(dir))
	}
	if cfg.resultCallback != nil {
		opts = append(opts, WithScanResultCallback(cfg.resultCallback))
	}
	if cfg.errorCallback != nil {
		opts = append(opts, WithErrorCallback(cfg.errorCallback))
	}
	if cfg.pauseCheck != nil {
		opts = append(opts, WithPauseFunc(cfg.pauseCheck))
	}
	if cfg.Reporter != nil {
		opts = append(opts, WithReporter(cfg.Reporter))
	}
	if cfg.GetScanIgnoreLanguage() {
		opts = append(opts, ssaconfig.WithScanIgnoreLanguage(true))
	}
	opts = append(opts, copySyntaxFlowRuleOptions(cfg)...)
	opts = append(opts, ssaconfig.WithSyntaxFlowMemory(cfg.GetSyntaxFlowMemory()),
		ssaconfig.WithSyntaxFlowResultKind(cfg.GetSyntaxFlowResultKind()))
	if cfg.HasScanConcurrency() {
		// Copying the fallback (CPU count) here would turn an unset concurrency
		// into an explicit one and defeat the memory-budget sizing downstream.
		opts = append(opts, ssaconfig.WithScanConcurrency(cfg.GetScanConcurrency()))
	}
	// Nested stages rebuild their config, including the rule and library budget policy.
	opts = append(opts,
		ssaconfig.WithScanRuleTimeout(cfg.GetScanRuleTimeout()),
		ssaconfig.WithScanRuleWorkLimit(cfg.GetScanRuleWorkLimit()),
		ssaconfig.WithScanIncludeWorkLimit(cfg.GetScanIncludeWorkLimit()),
	)
	// Propagate the risk-persistence setting to nested scan stages.
	if cfg.IsNoSaveRisk() {
		opts = append(opts, ssaconfig.WithNoSaveRisk(true))
	}
	// Nested stage scans rebuild their config from these options only; without
	// the runtime they would start a second collect and could not cover an
	// earlier mode's finding.
	if cfg.scanRuntime != nil {
		opts = append(opts, WithScanRuntime(cfg.scanRuntime))
	}
	return opts
}

// copySyntaxFlowRuleOptions keeps the dispatch-scoped snapshot (task_local)
// and any inline rule_input / rule_filter when ScanProject starts a nested
// StartScan. Dropping them made product scans query the empty node sfdb and
// finish with Total Rules = 0.
func copySyntaxFlowRuleOptions(cfg *Config) []ssaconfig.Option {
	if cfg == nil || cfg.Config == nil || cfg.SyntaxFlowRule == nil {
		return nil
	}
	raw, err := json.Marshal(map[string]any{
		"SyntaxFlowRule": cfg.SyntaxFlowRule,
	})
	if err != nil {
		return nil
	}
	return []ssaconfig.Option{ssaconfig.WithJsonRawConfig(raw)}
}

// programStageOptions runs the program stage: one rule set over the loaded
// programs, filtered to the modes whose own stage did not run. Program.Query
// executes each rule by the mode it declares.
func programStageOptions(
	cfg *Config,
	emit func(ProductStage, float64, *RuleProcessInfoList),
	stage ProductStage,
	modes []string,
) []ssaconfig.Option {
	opts := sharedScanCallbackOptions(cfg)
	if cfg != nil {
		if len(cfg.Programs) > 0 {
			opts = append(opts, WithPrograms(cfg.Programs...))
		}
		if names := cfg.GetProgramNames(); len(names) > 0 {
			opts = append(opts, ssaconfig.WithProgramNames(names...))
		}
	}
	if len(modes) > 0 {
		opts = append(opts, ssaconfig.WithRuleFilterMode(modes...))
	}
	opts = append(opts, WithProcessCallback(func(taskID, status string, progress float64, info *RuleProcessInfoList) {
		emit(stage, progress, info)
		if cfg != nil && cfg.ProcessCallback != nil {
			cfg.ProcessCallback(taskID, status, progress, info)
		}
	}))
	return opts
}

func programScanOptions(cfg *Config) []ssaconfig.Option {
	opts := sharedScanCallbackOptions(cfg)
	if cfg == nil {
		return opts
	}
	if len(cfg.Programs) > 0 {
		opts = append(opts, WithPrograms(cfg.Programs...))
	}
	if names := cfg.GetProgramNames(); len(names) > 0 {
		opts = append(opts, ssaconfig.WithProgramNames(names...))
	}
	if len(cfg.QueryTargets) > 0 {
		opts = append(opts, WithQueryTargets(cfg.QueryTargets...))
	}
	return opts
}

func scanOptionsFromProjectConfig(cfg *Config) []ssaconfig.Option {
	opts := programScanOptions(cfg)
	if cfg != nil && cfg.ProcessCallback != nil {
		opts = append(opts, WithProcessCallback(cfg.ProcessCallback))
	}
	if cfg != nil && len(cfg.GetRuleFilterMode()) > 0 {
		opts = append(opts, ssaconfig.WithRuleFilterMode(cfg.GetRuleFilterMode()...))
	}
	return opts
}
