package syntaxflow_scan

import (
	"context"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// projectCompileJob is one compile unit of a project scan.
//
// The source kind keeps its historical shape: one job per selected language.
// The binary kind keeps one job for the whole target because a single job
// builds one program per binary input (a directory may hold several).
type projectCompileJob struct {
	Kind     ssaconfig.FrontendKind
	Subtype  string
	Language ssaconfig.Language
	// Config is the per-language compile config of a source job. A binary job
	// compiles with Target and does not use a source config.
	Config *ssaconfig.Config
	// HideArchives makes the source compile skip jar/war entries, because the
	// binary kind is the one that decompiles them.
	HideArchives bool
	// Target is the original project target. It is resolved before code-source
	// collection, because collection may retarget the config at an extracted
	// tree and the binary kind must see the archive/executable itself.
	Target string
}

// projectFrontendSchedule is the resolved frontend request for one project run.
//
// It is resolved before code-source collection (collect may retarget the config
// at an extracted tree, and the binary kind must see the archive/executable
// itself) but expanded into compile jobs after collection, so source configs
// carry the collected tree.
type projectFrontendSchedule struct {
	Plans []ssaapi.FrontendKindPlan
	// BinaryTarget is the original project target.
	BinaryTarget string
}

// resolveProjectFrontendSchedule validates the requested kinds and resolves
// which of them claim the target.
func resolveProjectFrontendSchedule(ctx context.Context, cfg *Config) (*projectFrontendSchedule, error) {
	if cfg == nil || cfg.Config == nil {
		return nil, utils.Error("scan config is nil")
	}
	target := strings.TrimSpace(cfg.GetCodeSourceLocalFileOrURL())
	plans, err := ssaapi.ResolveFrontendKindPlans(ctx, cfg.GetFrontendKinds(), target)
	if err != nil {
		return nil, err
	}
	return &projectFrontendSchedule{Plans: plans, BinaryTarget: target}, nil
}

// compileJobs expands the schedule into compile jobs. Source configs are built
// from the current config, i.e. after collect retargeted it at the real tree.
func (s *projectFrontendSchedule) compileJobs(cfg *Config) ([]projectCompileJob, error) {
	if s == nil {
		return nil, nil
	}
	jobs := make([]projectCompileJob, 0, len(s.Plans))
	for _, plan := range s.Plans {
		if !plan.Run {
			continue
		}
		switch {
		case plan.Kind.IsSource():
			configs, err := projectSourceConfigs(cfg, plan.HideArchives)
			if err != nil {
				return nil, err
			}
			for _, child := range configs {
				jobs = append(jobs, projectCompileJob{
					Kind:         ssaconfig.FrontendKindSource,
					Config:       child,
					HideArchives: plan.HideArchives,
					Target:       s.BinaryTarget,
				})
			}
		case plan.Kind == ssaconfig.FrontendKindBinary:
			if CompileBinaryProject == nil {
				return nil, utils.Error(
					"binary frontend is not available in this build (ssa_compile is not linked)",
				)
			}
			jobs = append(jobs, projectCompileJob{
				Kind:     ssaconfig.FrontendKindBinary,
				Subtype:  plan.Subtype,
				Language: plan.Language,
				Target:   s.BinaryTarget,
			})
		}
	}
	return jobs, nil
}

// projectCompileJobs resolves and expands in one step. Tests and callers whose
// code source is already a local tree use it; ScanProject uses the two phases
// so collection can retarget the config first.
func projectCompileJobs(ctx context.Context, cfg *Config) ([]projectCompileJob, []ssaapi.FrontendKindPlan, error) {
	schedule, err := resolveProjectFrontendSchedule(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	jobs, err := schedule.compileJobs(cfg)
	if err != nil {
		return nil, schedule.Plans, err
	}
	return jobs, schedule.Plans, nil
}

// projectSourceConfigs builds the source compile configs for this run: one per
// language when --all-language is set, otherwise the project config itself
// (cloned so per-job options cannot leak into the scan config).
func projectSourceConfigs(cfg *Config, hideArchives bool) ([]*ssaconfig.Config, error) {
	if cfg == nil || cfg.Config == nil {
		return nil, utils.Error("scan config is nil")
	}
	if cfg.allLanguages {
		configs, err := projectLanguageConfigs(cfg.Config)
		if err != nil {
			return nil, err
		}
		if hideArchives {
			for _, child := range configs {
				if err := child.Update(ssaconfig.WithCodeSourceJarRecursiveParse(false)); err != nil {
					return nil, err
				}
			}
		}
		return configs, nil
	}

	raw, err := cfg.ToJSONRaw()
	if err != nil {
		return nil, err
	}
	opts := []ssaconfig.Option{
		ssaconfig.WithJsonRawConfig(raw),
		copyExtraInfoOption(cfg.Config),
		ssaconfig.WithFrontendKind(ssaconfig.FrontendKindSource),
	}
	if hideArchives {
		opts = append(opts, ssaconfig.WithCodeSourceJarRecursiveParse(false))
	}
	child, err := ssaconfig.NewCLIScanConfig(opts...)
	if err != nil {
		return nil, err
	}
	return []*ssaconfig.Config{child}, nil
}

// runnableKindCount counts the top-level kinds that will actually run. It
// decides whether a compile failure can be tolerated (more than one kind, or
// the all-language fan-out) or must end the run as before.
func runnableKindCount(plans []ssaapi.FrontendKindPlan) int {
	count := 0
	for _, plan := range plans {
		if plan.Run {
			count++
		}
	}
	return count
}

// hasRunningSourceKind reports whether the source kind still compiles.
func hasRunningSourceKind(plans []ssaapi.FrontendKindPlan) bool {
	for _, plan := range plans {
		if plan.Run && plan.Kind.IsSource() {
			return true
		}
	}
	return false
}

// compileJobLabel names a job in logs and errors: the language for a source
// job, the sub-type for a binary job.
func compileJobLabel(job projectCompileJob) string {
	if job.Kind.IsSource() {
		language := ""
		if job.Config != nil {
			language = string(job.Config.GetLanguage())
		}
		if language == "" {
			return "source"
		}
		return "source language " + language
	}
	if job.Subtype != "" {
		return "binary (" + job.Subtype + ")"
	}
	return "binary"
}

// lastProgram returns the final program of a job, or nil. The struct stage
// metrics are reported once per job.
func lastProgram(programs []*ssaapi.Program) *ssaapi.Program {
	if len(programs) == 0 {
		return nil
	}
	return programs[len(programs)-1]
}

func projectFrontendKinds(programs []*ssaapi.Program) []string {
	seen := make(map[string]struct{}, 2)
	for _, prog := range programs {
		if prog == nil {
			continue
		}
		seen[string(prog.GetFrontendKind())] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for _, kind := range ssaconfig.GetAllFrontendKinds() {
		if _, ok := seen[string(kind)]; ok {
			out = append(out, string(kind))
		}
	}
	sort.Strings(out)
	return out
}

// projectFrontendPrograms groups program names by kind for ProjectResult.
func projectFrontendPrograms(programs []*ssaapi.Program) map[string][]string {
	if len(programs) == 0 {
		return nil
	}
	out := make(map[string][]string, 2)
	for _, prog := range programs {
		if prog == nil {
			continue
		}
		name := strings.TrimSpace(prog.GetProgramName())
		if name == "" {
			continue
		}
		kind := string(prog.GetFrontendKind())
		out[kind] = append(out[kind], name)
	}
	for _, names := range out {
		sort.Strings(names)
	}
	return out
}

// reportFrontendKind stamps the report header with source, binary, or mixed.
// The report has one header field, so a run that compiled both kinds says so
// instead of claiming one of them.
func reportFrontendKind(cfg *Config, programs []*ssaapi.Program) {
	if cfg == nil || cfg.Reporter == nil {
		return
	}
	setter, ok := cfg.Reporter.(interface{ SetFrontendKind(string) })
	if !ok {
		return
	}
	kinds := projectFrontendKinds(programs)
	switch len(kinds) {
	case 0:
		return
	case 1:
		setter.SetFrontendKind(kinds[0])
	default:
		setter.SetFrontendKind("mixed")
	}
}

// logFrontendCompileSchedule records what the run will compile. A skipped kind
// is visible here instead of looking like a silent no-op.
func logFrontendCompileSchedule(plans []ssaapi.FrontendKindPlan, jobs []projectCompileJob) {
	ssaapi.LogFrontendKindPlans(plans)
	for _, job := range jobs {
		if job.Kind.IsSource() {
			log.Infof("[code-scan] compile job kind=source language=%s hide-archives=%v", job.Config.GetLanguage(), job.HideArchives)
			continue
		}
		log.Infof("[code-scan] compile job kind=binary subtype=%q target=%s", job.Subtype, job.Target)
	}
}
