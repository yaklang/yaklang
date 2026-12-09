// Command reflect-prune-link builds and wraps a non-invasive patched Go linker
// (via `go build -overlay` + `-toolexec`) to selectively prune unused
// reflect-only exported methods on internal packages during release builds.
//
// It never modifies GOROOT and works on Linux (including read-only GOROOT in
// manylinux2014 containers), macOS, and Windows.
//
// Usage:
//
//	# 1. Build the patched Go linker once:
//	reflect-prune-link prepare -o /tmp/yak-link
//
//	# 2. Pass as -toolexec to `go build`:
//	# 2. Pass as -toolexec to `go build`:
//	go build -toolexec="/tmp/reflect-prune-link exec --link /tmp/yak-link --profile on --" ...
//
//	# 3. Maximum-size-reduction mode (default-prune-all + fixed keep allowlist):
//	go build -toolexec="/tmp/reflect-prune-link exec --link /tmp/yak-link --profile allowlist --strict-keep --" ...

package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

//go:embed cacheid.go
var cacheIDSource string

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "prepare":
		if err := runPrepare(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "reflect-prune-link prepare: %v\n", err)
			os.Exit(1)
		}
	case "exec":
		os.Exit(runExec(os.Args[2:]))
	case "patterns":
		if err := runPatterns(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "reflect-prune-link patterns: %v\n", err)
			os.Exit(1)
		}
	case "allowlist":
		if err := runAllowlist(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "reflect-prune-link allowlist: %v\n", err)
			os.Exit(1)
		}
	case "check-report":
		if err := runCheckReport(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "reflect-prune-link check-report: %v\n", err)
			os.Exit(1)
		}
	case "profiles":
		for _, name := range []string{"on", "off"} {
			fmt.Printf("%s:\n", name)
			patterns, err := ResolveProfilePatterns(name)
			if err != nil {
				fmt.Fprintf(os.Stderr, "reflect-prune-link profiles: %v\n", err)
				os.Exit(1)
			}
			if strings.TrimSpace(patterns) == "" {
				fmt.Printf("  (no pruning)\n")
				continue
			}
			for _, p := range strings.Split(patterns, ",") {
				fmt.Printf("  %s\n", p)
			}
		}
		rules, err := DefaultKeepAllowlist()
		if err != nil {
			fmt.Fprintf(os.Stderr, "reflect-prune-link profiles: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("allowlist (%d keep rules):\n", len(rules))
		for _, rule := range rules {
			fmt.Printf("  %s\n", rule)
		}
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  reflect-prune-link prepare -o <patched-link-path>")
	fmt.Fprintln(os.Stderr, "  reflect-prune-link exec --link <patched-link-path> [--profile on|off|allowlist] [--keep-file <allowlist>] [--strict-keep] [--verbose] -- <tool> <args...>")
	fmt.Fprintln(os.Stderr, "  reflect-prune-link patterns [--profile on|off]")
	fmt.Fprintln(os.Stderr, "  reflect-prune-link allowlist [--keep-file <allowlist>]   print canonical keep rules (default: embedded keep_allowlist.txt)")
	fmt.Fprintln(os.Stderr, "  reflect-prune-link check-report [--min-pruned 1] [--top 10] <report.json>")
	fmt.Fprintln(os.Stderr, "  reflect-prune-link profiles")
	fmt.Fprintln(os.Stderr, "env:")
	fmt.Fprintln(os.Stderr, "  YAK_REFLECT_PRUNE_EXCLUDE / YAK_REFLECT_PRUNE_EXCLUDE_FILE  explicit prune patterns (overrides --profile)")
	fmt.Fprintln(os.Stderr, "  YAK_REFLECT_PRUNE_KEEP_RULES / YAK_REFLECT_PRUNE_KEEP_FILE    keep allowlist rules (enables allowlist mode)")
	fmt.Fprintln(os.Stderr, "  YAK_REFLECT_PRUNE_STRICT_KEEP=1                              fail the link if a keep rule matches 0 reachable methods")
	fmt.Fprintln(os.Stderr, "  YAK_REFLECT_PRUNE_VERBOSE=1                                  print per-package/per-rule pruned method counts to stderr")
	fmt.Fprintln(os.Stderr, "  YAK_REFLECT_PRUNE_REPORT=<path>                              write pruned_by_package + kept_by_rule JSON summary")
	fmt.Fprintln(os.Stderr, "  YAK_REFLECT_PRUNE_DEBUG_SYMBOLS=1                            print every candidate receiver symbol (diagnostics)")
}

func runPatterns(args []string) error {
	fs := flag.NewFlagSet("patterns", flag.ContinueOnError)
	profile := fs.String("profile", "on", "built-in reflect-prune profile (on, off; allowlist is keep-rule based)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	patterns, err := ResolveProfilePatterns(*profile)
	if err != nil {
		return err
	}
	fmt.Println(patterns)
	return nil
}

// runAllowlist prints the canonical keep rules of the embedded allowlist (or of
// an external --keep-file), so generators and CI can inspect exactly what the
// linker will keep.
func runAllowlist(args []string) error {
	fs := flag.NewFlagSet("allowlist", flag.ContinueOnError)
	keepFile := fs.String("keep-file", "", "keep allowlist file (default: embedded keep_allowlist.txt)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var (
		rules []KeepRule
		err   error
	)
	if strings.TrimSpace(*keepFile) != "" {
		rules, err = LoadKeepAllowlist(*keepFile)
	} else {
		rules, err = DefaultKeepAllowlist()
	}
	if err != nil {
		return err
	}
	fmt.Print(FormatKeepAllowlist(rules))
	return nil
}

type pruneReportSummary struct {
	Mode            string         `json:"mode"`
	TotalPruned     int            `json:"total_pruned"`
	PrunedByPackage map[string]int `json:"pruned_by_package"`
}

func runCheckReport(args []string) error {
	fs := flag.NewFlagSet("check-report", flag.ContinueOnError)
	minPruned := fs.Int("min-pruned", 1, "minimum required total_pruned count")
	top := fs.Int("top", 10, "maximum number of top pruned packages to display")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: reflect-prune-link check-report [--min-pruned 1] [--top 10] <report.json>")
	}
	return checkPruneReport(fs.Arg(0), *minPruned, *top, os.Stdout)
}

func checkPruneReport(reportPath string, minPruned, top int, out io.Writer) error {
	data, err := os.ReadFile(reportPath)
	if err != nil {
		return fmt.Errorf("read report %s: %w", reportPath, err)
	}
	var report pruneReportSummary
	if err := json.Unmarshal(data, &report); err != nil {
		return fmt.Errorf("parse report %s: %w", reportPath, err)
	}
	if report.TotalPruned < minPruned {
		return fmt.Errorf("total_pruned=%d is below minimum %d (mode=%q)", report.TotalPruned, minPruned, report.Mode)
	}
	if minPruned > 0 && len(report.PrunedByPackage) == 0 {
		return fmt.Errorf("pruned_by_package is empty despite total_pruned=%d", report.TotalPruned)
	}

	type pkgCount struct {
		pkg   string
		count int
	}
	entries := make([]pkgCount, 0, len(report.PrunedByPackage))
	for pkg, count := range report.PrunedByPackage {
		entries = append(entries, pkgCount{pkg: pkg, count: count})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].count != entries[j].count {
			return entries[i].count > entries[j].count
		}
		return entries[i].pkg < entries[j].pkg
	})

	fmt.Fprintf(out, "total pruned: %d (packages: %d)\n", report.TotalPruned, len(entries))
	limit := len(entries)
	if top > 0 && top < limit {
		limit = top
	}
	for _, entry := range entries[:limit] {
		fmt.Fprintf(out, "%8d  %s\n", entry.count, entry.pkg)
	}
	return nil
}

func goEnv(key string) (string, error) {
	out, err := exec.Command("go", "env", key).Output()
	if err != nil {
		return "", fmt.Errorf("go env %s: %w", key, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func runPrepare(args []string) error {
	fs := flag.NewFlagSet("prepare", flag.ContinueOnError)
	outPath := fs.String("o", "", "output path for the patched Go linker binary")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*outPath) == "" {
		return errors.New("-o <patched-link-path> is required")
	}
	absOut, err := filepath.Abs(*outPath)
	if err != nil {
		return err
	}

	goroot, err := goEnv("GOROOT")
	if err != nil {
		return err
	}
	hostOS, err := goEnv("GOHOSTOS")
	if err != nil {
		return err
	}
	hostArch, err := goEnv("GOHOSTARCH")
	if err != nil {
		return err
	}

	deadcodePath := filepath.Join(goroot, "src", "cmd", "link", "internal", "ld", "deadcode.go")
	orig, err := os.ReadFile(deadcodePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", deadcodePath, err)
	}
	patched, err := PatchDeadcodeSource(orig)
	if err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "yak-reflect-prune-overlay-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	patchedFile := filepath.Join(tmpDir, "deadcode.go")
	if err := os.WriteFile(patchedFile, patched, 0o600); err != nil {
		return err
	}

	// Only the prepared cmd/link gets the direct version hook. The wrapper
	// uses the same code for -toolexec without changing the host toolchain.
	cacheFile := filepath.Join(tmpDir, "yak_prune_cacheid.go")
	const directHook = "\nfunc init() { reportDirectLinkVersion() }\n"
	if err := os.WriteFile(cacheFile, []byte(cacheIDSource+directHook), 0o600); err != nil {
		return err
	}
	overlay := struct {
		Replace map[string]string `json:"Replace"`
	}{
		Replace: map[string]string{
			deadcodePath: patchedFile,
			filepath.Join(goroot, "src", "cmd", "link", "yak_prune_cacheid.go"): cacheFile,
		},
	}
	overlayBytes, err := json.Marshal(overlay)
	if err != nil {
		return err
	}
	overlayFile := filepath.Join(tmpDir, "overlay.json")
	if err := os.WriteFile(overlayFile, overlayBytes, 0o600); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return err
	}

	cmd := exec.Command("go", "build", "-overlay="+overlayFile, "-o", absOut, "cmd/link")
	cmd.Dir = filepath.Join(goroot, "src")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"CGO_ENABLED=0",
		"GOOS="+hostOS,
		"GOARCH="+hostArch,
	)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build patched cmd/link: %w", err)
	}
	return nil
}

// linkFilterSettings is the fully resolved filter passed to the patched linker
// and folded into its build-cache identity.
type linkFilterSettings struct {
	patterns   string // legacy comma-separated exclude patterns
	filterFile string // legacy exclude file
	keepRules  string // canonical line-based keep allowlist
	keepFile   string // keep allowlist source file (identity/diagnostics)
	allowlist  bool   // true when keep rules drive the filter
}

func (s linkFilterSettings) active() bool {
	return s.allowlist || strings.TrimSpace(s.patterns) != "" || strings.TrimSpace(s.filterFile) != ""
}

// resolveLinkFilter resolves the effective filter with the following
// precedence (explicit environment always wins over the profile):
//
//  1. YAK_REFLECT_PRUNE_KEEP_RULES / YAK_REFLECT_PRUNE_KEEP_FILE (keep allowlist)
//  2. --keep-file <path> (keep allowlist, used when the environment is unset;
//     validated and canonicalised here)
//  3. --profile allowlist (embedded keep_allowlist.txt)
//  4. YAK_REFLECT_PRUNE_EXCLUDE / _FILE (explicit prune patterns)
//  5. --profile <on|off> (built-in prune patterns)
func resolveLinkFilter(profile, keepFileFlag string) (linkFilterSettings, error) {
	var s linkFilterSettings
	s.patterns = strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_EXCLUDE"))
	s.filterFile = strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_EXCLUDE_FILE"))
	s.keepRules = strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_KEEP_RULES"))
	s.keepFile = strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_KEEP_FILE"))

	if keepFileFlag != "" && s.keepFile == "" {
		s.keepFile = strings.TrimSpace(keepFileFlag)
	}
	// Canonicalise any keep file into rules so the patched linker never has to
	// resolve a relative path from Go's package working directory, and so
	// invalid keep allowlists fail before the build starts.
	if s.keepFile != "" {
		abs, err := filepath.Abs(s.keepFile)
		if err != nil {
			return s, fmt.Errorf("resolve keep file %s: %w", s.keepFile, err)
		}
		rules, err := linkfilter.LoadKeepAllowlist(abs)
		if err != nil {
			return s, err
		}
		s.keepFile = abs
		s.keepRules = linkfilter.FormatKeepAllowlist(rules)
		s.allowlist = true
	}
	if s.keepRules != "" {
		rules, err := linkfilter.ParseKeepAllowlist(s.keepRules)
		if err != nil {
			return s, err
		}
		s.keepRules = linkfilter.FormatKeepAllowlist(rules)
		s.allowlist = true
		return s, nil
	}

	if strings.EqualFold(strings.TrimSpace(profile), "allowlist") {
		rules, err := DefaultKeepAllowlist()
		if err != nil {
			return s, err
		}
		s.keepRules = FormatKeepAllowlist(rules)
		s.allowlist = true
		return s, nil
	}

	if s.patterns != "" || s.filterFile != "" {
		return s, nil
	}
	patterns, err := ResolveProfilePatterns(profile)
	if err != nil {
		return s, err
	}
	s.patterns = patterns
	return s, nil
}

func runExec(args []string) int {
	// Parse wrapper flags up to "--" (or first non-flag argument).
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	linkPath := fs.String("link", "", "path to the patched Go linker binary")
	profile := fs.String("profile", "on", "built-in reflect-prune profile (on, off, allowlist)")
	keepFile := fs.String("keep-file", "", "keep allowlist file (enables allowlist mode; overrides --profile)")
	strictKeep := fs.Bool("strict-keep", false, "fail the link if any keep allowlist rule matches 0 reachable methods")
	verbose := fs.Bool("verbose", false, "print pruned method summary to stderr")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(os.Stderr, "reflect-prune-link exec: %v\n", err)
		return 2
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, "reflect-prune-link exec: missing tool invocation")
		return 2
	}

	settings, err := resolveLinkFilter(*profile, *keepFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "reflect-prune-link exec: %v\n", err)
		return 2
	}

	tool := rest[0]
	toolArgs := rest[1:]
	targetTool := tool
	env := os.Environ()

	base := strings.ToLower(filepath.Base(tool))
	isLinker := base == "link" || base == "link.exe"
	if isLinker && *linkPath != "" && settings.active() {
		targetTool = *linkPath
		env = append(env,
			"YAK_REFLECT_PRUNE_EXCLUDE="+settings.patterns,
			"YAK_REFLECT_PRUNE_EXCLUDE_FILE="+settings.filterFile,
			"YAK_REFLECT_PRUNE_KEEP_RULES="+settings.keepRules,
			"YAK_REFLECT_PRUNE_KEEP_FILE="+settings.keepFile,
		)
		if *strictKeep || strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_STRICT_KEEP")) == "1" {
			env = append(env, "YAK_REFLECT_PRUNE_STRICT_KEEP=1")
		}
		if isVersionProbe(toolArgs) {
			if err := printPrunedLinkVersion(tool, toolArgs, *linkPath, settings); err != nil {
				fmt.Fprintf(os.Stderr, "reflect-prune-link version: %v\n", err)
				return 1
			}
			return 0
		}
		if *verbose {
			env = append(env, "YAK_REFLECT_PRUNE_VERBOSE=1")
		}
	}

	cmd := exec.Command(targetTool, toolArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "reflect-prune-link exec: run %s: %v\n", targetTool, err)
		return 1
	}
	return 0
}

// Go uses the linker's -V=full output to decide whether to reuse a binary.
// Both the patched executable and its filter affect the resulting method set.
func printPrunedLinkVersion(tool string, args []string, linker string, settings linkFilterSettings) error {
	version, err := exec.Command(tool, args...).Output()
	if err != nil {
		return err
	}
	return printLinkFilterVersion(string(version), linker, settings.patterns, settings.filterFile, settings.keepRules, settings.keepFile)
}

func isVersionProbe(args []string) bool {
	for _, a := range args {
		if a == "-V" || strings.HasPrefix(a, "-V=") {
			return true
		}
	}
	return false
}
