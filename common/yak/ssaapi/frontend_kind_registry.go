package ssaapi

import (
	"context"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// This file owns the frontend-kind registry: which broad classes of input a
// compile can consume, how each class recognises an input, and what
// preprocessing it needs before a language frontend (or the binary lifter)
// produces SSA.
//
// A registration does not compile anything by itself. ssa_compile registers
// the real source and binary kinds because it owns the compile drivers; this
// package only stores and resolves the declarations, so syntaxflow_scan can
// decide which kinds to run without importing reify or the Java decompiler.

// FrontendKindPrepared is the source tree a registration produced for the
// compile. LocalDir is read instead of the original input; Cleanup removes the
// temporary tree after the compile finished.
type FrontendKindPrepared struct {
	// Language is the source language frontend that compiles LocalDir. It is
	// empty when the kind builds SSA directly (native binary).
	Language ssaconfig.Language
	// LocalDir is the directory the compile reads instead of the input.
	LocalDir string
	// Cleanup releases LocalDir when it is a temporary directory.
	Cleanup func()
}

// FrontendKindRegistration declares one frontend.
//
// Kind is the broad class the caller requests (source or binary). Subtype is
// an internal detail of a kind (native / java-archive); a kind may register
// several subtypes, and the reported program kind never includes the subtype.
type FrontendKindRegistration struct {
	Kind     ssaconfig.FrontendKind
	Subtype  string
	Language ssaconfig.Language
	// Match reports whether one input file belongs to this registration. It is
	// called per file; the caller expands directories. A nil Match is the
	// catch-all for its kind (the source kind).
	Match func(ctx context.Context, path string) (bool, error)
	// Prepare turns the input into a source tree another language frontend can
	// compile. It is nil when the kind needs no preprocessing (source, native).
	Prepare  func(ctx context.Context, path string) (*FrontendKindPrepared, error)
	Describe string
}

// FrontendKindPlan is a registration resolved for one target.
type FrontendKindPlan struct {
	Kind     ssaconfig.FrontendKind
	Subtype  string
	Language ssaconfig.Language
	// Run is false when the target is claimed by another kind or does not
	// match this kind. Reason says why.
	Run    bool
	Reason string
	// HideArchives is set on the source plan when the binary plan claims the
	// archives in a directory: the source compile must not expand them.
	HideArchives bool
	// Prepare is carried from the registration for the running kind.
	Prepare  func(ctx context.Context, path string) (*FrontendKindPrepared, error)
	Describe string
}

var (
	frontendKindMu sync.RWMutex
	// frontendKindRegistrations groups registrations by top-level kind.
	frontendKindRegistrations = make(map[ssaconfig.FrontendKind][]FrontendKindRegistration)
)

func init() {
	// The source kind is the base kind: every build that can resolve a project
	// has it, even when ssa_compile (which registers the binary kind) is not
	// linked. Without it a fallback caller would fail to resolve the default
	// request instead of compiling source as before.
	MustRegisterFrontendKind(FrontendKindRegistration{
		Kind:     ssaconfig.FrontendKindSource,
		Describe: "source language frontends selected by language detection",
	})
}

// RegisterFrontendKind adds one registration. It is meant for init() time; a
// duplicate (kind, subtype) pair is rejected so a second registration cannot
// silently replace the first.
func RegisterFrontendKind(reg FrontendKindRegistration) error {
	kind, err := ssaconfig.ParseFrontendKind(string(reg.Kind))
	if err != nil {
		return err
	}
	reg.Kind = kind
	reg.Subtype = strings.ToLower(strings.TrimSpace(reg.Subtype))
	if kind.IsSource() && reg.Subtype != "" {
		return utils.Errorf("source frontend kind has no subtypes, got %q", reg.Subtype)
	}
	if kind == ssaconfig.FrontendKindBinary && reg.Subtype == "" {
		return utils.Errorf("binary frontend registration requires a subtype")
	}

	frontendKindMu.Lock()
	defer frontendKindMu.Unlock()
	for _, existing := range frontendKindRegistrations[kind] {
		if existing.Subtype == reg.Subtype {
			return utils.Errorf("frontend kind %q subtype %q is already registered", kind, reg.Subtype)
		}
	}
	frontendKindRegistrations[kind] = append(frontendKindRegistrations[kind], reg)
	return nil
}

// MustRegisterFrontendKind is RegisterFrontendKind for init() time: a broken
// registration is a programming error and must stop the build.
func MustRegisterFrontendKind(reg FrontendKindRegistration) {
	if err := RegisterFrontendKind(reg); err != nil {
		panic(err)
	}
}

// FrontendKindRegistrations returns the registrations of one kind. The source
// kind has a single catch-all entry; the binary kind returns every subtype.
func FrontendKindRegistrations(kind ssaconfig.FrontendKind) []FrontendKindRegistration {
	kind = ssaconfig.NormalizeFrontendKind(kind)
	frontendKindMu.RLock()
	defer frontendKindMu.RUnlock()
	out := make([]FrontendKindRegistration, len(frontendKindRegistrations[kind]))
	copy(out, frontendKindRegistrations[kind])
	return out
}

// FrontendKindsWithRegistrations lists the kinds that have at least one
// registration, in canonical order. It reports what this build can run.
func FrontendKindsWithRegistrations() []ssaconfig.FrontendKind {
	frontendKindMu.RLock()
	defer frontendKindMu.RUnlock()
	out := make([]ssaconfig.FrontendKind, 0, len(frontendKindRegistrations))
	for _, kind := range ssaconfig.GetAllFrontendKinds() {
		if len(frontendKindRegistrations[kind]) > 0 {
			out = append(out, kind)
		}
	}
	return out
}

// MatchBinaryInput reports the first binary registration that claims one file.
// It is used by discovery over a directory and by the single-file path.
func MatchBinaryInput(ctx context.Context, path string) (registration *FrontendKindRegistration, err error) {
	for _, reg := range FrontendKindRegistrations(ssaconfig.FrontendKindBinary) {
		if reg.Match == nil {
			continue
		}
		matched, matchErr := reg.Match(ctx, path)
		if matchErr != nil {
			return nil, utils.Wrapf(matchErr, "match binary input %s (subtype %s)", path, reg.Subtype)
		}
		if matched {
			copied := reg
			return &copied, nil
		}
	}
	return nil, nil
}

// ResolveFrontendKindPlans turns the requested kinds into runnable plans for
// one target.
//
// Claim rules keep one input from being compiled twice:
//   - a file claimed by the binary kind is not compiled by the source kind;
//   - when both kinds run on a directory, the source kind hides archives so the
//     binary kind is the only one that decompiles them.
//
// A requested kind with no registration is an error: silently skipping it would
// report a successful scan that never looked at that class of input.
func ResolveFrontendKindPlans(ctx context.Context, requested []ssaconfig.FrontendKind, target string) ([]FrontendKindPlan, error) {
	kinds, err := normalizeRequestedFrontendKinds(requested)
	if err != nil {
		return nil, err
	}

	target = strings.TrimSpace(target)
	if target == "" {
		return nil, utils.Error("frontend kind resolution requires a target")
	}
	if isRemoteCodeSource(target) {
		// A remote input is cloned before compiling; it is never a binary file
		// at resolve time. The source kind still runs: the clone happens in the
		// compile driver.
		plans := resolvePlansForTarget(kinds, target, false, false, nil)
		for i := range plans {
			if plans[i].Kind == ssaconfig.FrontendKindBinary {
				plans[i].Run = false
				plans[i].Reason = "remote code source is not collected yet; binary inputs require a local target"
			}
		}
		return plans, nil
	}

	info, err := os.Stat(target)
	if err != nil {
		return nil, utils.Wrapf(err, "inspect target %s", target)
	}
	isDir := info.IsDir()

	var matchedBinary *FrontendKindPlan
	if !isDir && containsKind(kinds, ssaconfig.FrontendKindBinary) {
		reg, err := MatchBinaryInput(ctx, target)
		if err != nil {
			return nil, err
		}
		if reg != nil {
			matchedBinary = &FrontendKindPlan{
				Kind:     ssaconfig.FrontendKindBinary,
				Subtype:  reg.Subtype,
				Language: reg.Language,
				Run:      true,
				Prepare:  reg.Prepare,
				Describe: reg.Describe,
			}
		}
	}

	binaryRunsOnDir := isDir && containsKind(kinds, ssaconfig.FrontendKindBinary)
	plans := resolvePlansForTarget(kinds, target, isDir, binaryRunsOnDir, matchedBinary)
	if matchedBinary != nil {
		// A single binary file is claimed by the binary kind; the source kind
		// must not try to compile it as source.
		for i := range plans {
			if plans[i].Kind.IsSource() {
				plans[i].Run = false
				plans[i].Reason = "target is a binary input claimed by the binary kind"
			}
		}
	}
	return plans, nil
}

func resolvePlansForTarget(
	kinds []ssaconfig.FrontendKind,
	target string,
	isDir, binaryRunsOnDir bool,
	matchedBinary *FrontendKindPlan,
) []FrontendKindPlan {
	plans := make([]FrontendKindPlan, 0, len(kinds))
	for _, kind := range kinds {
		switch {
		case kind.IsSource():
			plan := FrontendKindPlan{
				Kind:     ssaconfig.FrontendKindSource,
				Run:      true,
				Describe: "source language frontends",
			}
			if binaryRunsOnDir {
				// Archives in the tree belong to the binary kind; the source
				// compile must see a tree without them.
				plan.HideArchives = true
			}
			plans = append(plans, plan)
		case kind == ssaconfig.FrontendKindBinary:
			if matchedBinary != nil {
				plans = append(plans, *matchedBinary)
				continue
			}
			if binaryRunsOnDir {
				plans = append(plans, FrontendKindPlan{
					Kind:     ssaconfig.FrontendKindBinary,
					Run:      true,
					Describe: "binary inputs discovered under a directory",
				})
				continue
			}
			plans = append(plans, FrontendKindPlan{
				Kind:   ssaconfig.FrontendKindBinary,
				Run:    false,
				Reason: "target does not match any binary input",
			})
		}
	}
	return plans
}

func normalizeRequestedFrontendKinds(requested []ssaconfig.FrontendKind) ([]ssaconfig.FrontendKind, error) {
	if len(requested) == 0 {
		requested = []ssaconfig.FrontendKind{ssaconfig.FrontendKindSource}
	}
	seen := make(map[ssaconfig.FrontendKind]struct{}, len(requested))
	out := make([]ssaconfig.FrontendKind, 0, len(requested))
	for _, raw := range requested {
		kind, err := ssaconfig.ParseFrontendKind(string(raw))
		if err != nil {
			return nil, err
		}
		if len(FrontendKindRegistrations(kind)) == 0 {
			return nil, utils.Errorf(
				"frontend kind %q is not available in this build (registered: %v)",
				kind, FrontendKindsWithRegistrations(),
			)
		}
		if _, ok := seen[kind]; ok {
			continue
		}
		seen[kind] = struct{}{}
		out = append(out, kind)
	}
	// Canonical order keeps logs and program ordering stable.
	order := make(map[ssaconfig.FrontendKind]int)
	for i, kind := range ssaconfig.GetAllFrontendKinds() {
		order[kind] = i
	}
	sort.SliceStable(out, func(i, j int) bool { return order[out[i]] < order[out[j]] })
	return out, nil
}

func containsKind(kinds []ssaconfig.FrontendKind, want ssaconfig.FrontendKind) bool {
	for _, kind := range kinds {
		if kind == want {
			return true
		}
	}
	return false
}

func isRemoteCodeSource(target string) bool {
	return strings.Contains(target, "://")
}

// logFrontendKindPlans records the resolved schedule once per project scan. It
// makes a skipped kind visible instead of letting a short run look accidental.
func LogFrontendKindPlans(plans []FrontendKindPlan) {
	for _, plan := range plans {
		switch {
		case plan.Run && plan.Subtype != "":
			log.Infof("[code-scan] frontend kind=%s subtype=%s run=true language=%s", plan.Kind, plan.Subtype, plan.Language)
		case plan.Run:
			log.Infof("[code-scan] frontend kind=%s run=true", plan.Kind)
		default:
			log.Infof("[code-scan] frontend kind=%s run=false reason=%s", plan.Kind, plan.Reason)
		}
	}
}
