package service

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
	"github.com/yaklang/yaklang/common/yak/reify"
)

const (
	analyzerVersionEnv = "REIFY_ANALYZER_VERSION"
	loaderVersionEnv   = "REIFY_LOADER_VERSION"
)

// WithArtifactCache scopes an in-process artifact cache to ctx. Parsed
// artifacts are reused within the same context and closed when done.
func WithArtifactCache(ctx context.Context) (context.Context, func()) {
	return reify.WithArtifactCache(ctx)
}

// AnalyzerVersion is the derived-layer project cache key.
func AnalyzerVersion() string {
	if version := strings.TrimSpace(os.Getenv(analyzerVersionEnv)); version != "" {
		return version
	}
	return "reify-analyzer/" + binaryBuildIdentity()
}

// LoaderVersion is the base-layer project cache key.
func LoaderVersion() string {
	if version := strings.TrimSpace(os.Getenv(loaderVersionEnv)); version != "" {
		return version
	}
	return "reify-loader/" + binaryBuildIdentity()
}

func binaryDepVersionTag(dep *debug.Module) (string, bool) {
	if dep == nil {
		return "", false
	}
	if dep.Replace != nil {
		v := dep.Replace.Path + "@" + dep.Replace.Version
		if dep.Replace.Sum != "" {
			v += "#" + dep.Replace.Sum
		}
		return v, true
	}
	v := dep.Version
	if dep.Sum != "" {
		v += "#" + dep.Sum
	}
	return v, false
}

func binaryBuildIdentityFromInfo(info *debug.BuildInfo) string {
	if info == nil {
		return "unknown+" + runtime.Version()
	}
	commit := "unknown"
	modified := false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			commit = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	version := info.Main.Version
	if version == "" {
		version = "devel"
	}
	identity := version + "+" + commit + "+" + runtime.Version()
	for _, dep := range info.Deps {
		switch dep.Path {
		case "github.com/yaklang/yaklang", "github.com/yaklang/javajive":
			tag, replaced := binaryDepVersionTag(dep)
			identity += "+" + dep.Path[strings.LastIndex(dep.Path, "/")+1:] + "=" + tag
			if replaced {
				modified = modified || true
			}
		}
	}
	if modified {
		identity += "+dirty"
		if exe, err := os.Executable(); err == nil {
			if st, err := os.Stat(exe); err == nil {
				identity += fmt.Sprintf("+bin=%x:%x", st.Size(), st.ModTime().UnixNano())
			}
		}
	}
	return identity
}

func binaryBuildIdentity() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown+" + runtime.Version()
	}
	return binaryBuildIdentityFromInfo(info)
}

type cacheOptionsKey struct{}

// WithCacheOptions carries cache-related options through the request context.
func WithCacheOptions(ctx context.Context, o Options) context.Context {
	return context.WithValue(ctx, cacheOptionsKey{}, o)
}

func mergeCacheOptions(ctx context.Context, o Options) Options {
	if ctx == nil {
		return o
	}
	override, ok := ctx.Value(cacheOptionsKey{}).(Options)
	if !ok {
		return o
	}
	if override.ProjectStore != "" {
		o.ProjectStore = override.ProjectStore
	}
	o.NoCache = o.NoCache || override.NoCache
	o.Refresh = o.Refresh || override.Refresh
	o.CacheStatus = o.CacheStatus || override.CacheStatus
	if o.Format == "" && override.Format != "" {
		o.Format = override.Format
	}
	if o.Arch == "" && override.Arch != "" {
		o.Arch = override.Arch
	}
	if o.Bits == 0 && override.Bits != 0 {
		o.Bits = override.Bits
	}
	if o.TargetEndian == "" && override.TargetEndian != "" {
		o.TargetEndian = override.TargetEndian
	}
	if !o.HasBaseAddr && override.HasBaseAddr {
		o.BaseAddr = override.BaseAddr
		o.HasBaseAddr = true
	}
	if o.TargetMode == "" && override.TargetMode != "" {
		o.TargetMode = override.TargetMode
	}
	return o
}

// inputSnapshot only carries the resolved input path; the artifact cache in
// common/yak/reify owns parsed-image reuse.
type inputSnapshot struct {
	Path string
}

// cachedReport executes one uncached service call. There is no JSON report
// cache: project queries reuse SQLite and parsed artifacts reuse the
// in-process artifact cache.
func cachedReport(ctx context.Context, command, path string, o Options, build func(context.Context, *inputSnapshot) *schema.Report) *schema.Report {
	snap := &inputSnapshot{Path: path}
	report := build(ctx, snap)
	if report != nil && o.Deterministic {
		zeroReportTiming(report)
	}
	return report
}

func zeroReportTiming(report *schema.Report) {
	if report == nil {
		return
	}
	if report.Stats != nil {
		report.Stats.ElapsedMS = 0
	}
}
