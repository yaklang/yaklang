package syntaxflow_scan

import (
	"context"
	"os"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// projectCompileJob is one registered frontend this run compiles.
type projectCompileJob struct {
	Frontend ssaapi.LanguageFrontend
	// Config is the source compile config of a source job.
	Config *ssaconfig.Config
	// Target is the original project target of a binary job.
	Target string
}

func (j projectCompileJob) isBinary() bool {
	return j.Frontend.Kind == ssaapi.LanguageKindBinary
}

func (j projectCompileJob) label() string {
	if j.isBinary() {
		return "binary " + string(j.Frontend.Language)
	}
	if j.Frontend.Language == "" {
		return "source"
	}
	return "source language " + string(j.Frontend.Language)
}

// projectFrontendRequest is the set of frontends this run compiles.
//
// It is resolved before code-source collection: collection may retarget the
// config at an extracted tree, while a binary frontend must see the original
// archive or executable.
type projectFrontendRequest struct {
	Source      bool
	Binary      bool
	Target      string
	TargetIsDir bool
}

// resolveProjectFrontendRequest turns the requested language kind into the set
// of frontends to run. An empty kind keeps the historical single-language run.
func resolveProjectFrontendRequest(ctx context.Context, cfg *Config) (projectFrontendRequest, error) {
	if cfg == nil || cfg.Config == nil {
		return projectFrontendRequest{}, utils.Error("scan config is nil")
	}
	request := projectFrontendRequest{Target: strings.TrimSpace(cfg.GetCodeSourceLocalFileOrURL())}
	switch cfg.allLanguages {
	case "":
		request.Source = true // the configured language only
	case ssaapi.LanguageKindSource:
		request.Source = true // every source language
	case ssaapi.LanguageKindBinary:
		request.Binary = true
	case ssaapi.LanguageKindAll:
		request.Source, request.Binary = true, true
	default:
		return request, utils.Errorf("unknown language kind %q (use source, binary, or all)", cfg.allLanguages)
	}
	if !request.Binary {
		return request, nil
	}
	binaryFrontends := ssaapi.LanguageFrontends(ssaapi.LanguageKindBinary)
	if len(binaryFrontends) == 0 {
		// No binary frontend is linked into this build. A combined request
		// keeps the source scan; a binary-only request has no job, and the
		// scan reports that no frontend compiled.
		request.Binary = false
		return request, nil
	}
	info, statErr := os.Stat(request.Target)
	if statErr != nil {
		// A remote target has no local artifact to lift. Only a request that
		// asks for binaries alone is an error; a combined request keeps source.
		if cfg.allLanguages == ssaapi.LanguageKindBinary {
			return request, utils.Errorf("binary frontend requires a local target: %s", request.Target)
		}
		request.Binary = false
		return request, nil
	}
	request.TargetIsDir = info.IsDir()
	// A single file that a binary frontend claims is not compiled twice by the
	// source frontend.
	if !info.IsDir() && request.Source {
		for _, frontend := range binaryFrontends {
			if frontend.Match == nil {
				continue
			}
			matched, matchErr := frontend.Match(ctx, request.Target)
			if matchErr != nil {
				log.Debugf("[code-scan] match %s: %v", request.Target, matchErr)
				continue
			}
			if matched {
				request.Source = false
				break
			}
		}
	}
	return request, nil
}

// projectCompileJobs expands the request into jobs. Source configs are built
// from the current config, i.e. after collect retargeted it at the real tree.
func projectCompileJobs(cfg *Config, request projectFrontendRequest) ([]projectCompileJob, error) {
	jobs := make([]projectCompileJob, 0, 2)
	if request.Source {
		configs, err := projectSourceConfigs(cfg, request.Binary && request.TargetIsDir)
		if err != nil {
			return nil, err
		}
		for _, child := range configs {
			jobs = append(jobs, projectCompileJob{
				Frontend: ssaapi.LanguageFrontend{
					Language:        child.GetLanguage(),
					LanguageBuilder: ssaapi.LanguageBuilder{Kind: ssaapi.LanguageKindSource},
				},
				Config: child,
			})
		}
	}
	if request.Binary {
		for _, frontend := range ssaapi.LanguageFrontends(ssaapi.LanguageKindBinary) {
			if frontend.Compile == nil {
				continue
			}
			jobs = append(jobs, projectCompileJob{Frontend: frontend, Target: request.Target})
		}
	}
	return jobs, nil
}

// projectSourceConfigs builds the source compile configs: one per source
// language when the run compiles every language, otherwise the project config
// itself (cloned so per-job options cannot leak into the scan config).
//
// hideArchives makes the source compile skip jar/war entries, because a binary
// frontend is the one that decompiles them.
func projectSourceConfigs(cfg *Config, hideArchives bool) ([]*ssaconfig.Config, error) {
	if cfg == nil || cfg.Config == nil {
		return nil, utils.Error("scan config is nil")
	}
	if cfg.allLanguages == ssaapi.LanguageKindSource || cfg.allLanguages == ssaapi.LanguageKindAll {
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

// lastProgram returns the final program of a job, or nil. The struct stage
// metrics are reported once per job.
func lastProgram(programs []*ssaapi.Program) *ssaapi.Program {
	if len(programs) == 0 {
		return nil
	}
	return programs[len(programs)-1]
}

// impliedArchiveLanguage reports a language a code source implies rather than
// one the caller asked for: a jar/war archive is Java by format.
func impliedArchiveLanguage(cfg *Config, language ssaconfig.Language) bool {
	return cfg != nil && cfg.Config != nil &&
		cfg.CodeSource != nil && cfg.CodeSource.Kind == ssaconfig.CodeSourceJar &&
		language == ssaconfig.JAVA
}
