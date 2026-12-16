package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type essentialWorkflow struct {
	On struct {
		PullRequest struct {
			Paths []string `yaml:"paths"`
		} `yaml:"pull_request"`
		WorkflowDispatch struct {
			Inputs map[string]struct {
				Default string   `yaml:"default"`
				Options []string `yaml:"options"`
			} `yaml:"inputs"`
		} `yaml:"workflow_dispatch"`
	} `yaml:"on"`
	Jobs map[string]struct {
		Needs interface{} `yaml:"needs"`
		If    string      `yaml:"if"`
		Steps []struct {
			Name string `yaml:"name"`
			ID   string `yaml:"id"`
			Run  string `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func loadEssentialWorkflow(t *testing.T) essentialWorkflow {
	t.Helper()
	b, err := os.ReadFile("../../.github/workflows/essential-tests.yml")
	if err != nil {
		t.Fatal(err)
	}
	var w essentialWorkflow
	if err := yaml.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestEssentialWorkflowIsolationStructure(t *testing.T) {
	w := loadEssentialWorkflow(t)

	// 1. Workflow-level leaf exclusions & invariants.
	paths := w.On.PullRequest.Paths
	for _, want := range []string{
		"common/**",
		"!common/yak/ssa2llvm/**",
		"!common/yak/reify/**",
		"internal/trafficfixture/**",
		"tools/**",
		"ci_antiviral_check/**",
	} {
		if !slices.Contains(paths, want) {
			t.Errorf("essential-tests.yml on.pull_request.paths missing %q", want)
		}
	}

	// 2. Reify workflow must cover its sole external consumer so !common/yak/reify/** has zero coverage loss.
	reifyBytes, err := os.ReadFile("../../.github/workflows/reify-tests.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(reifyBytes), "./common/yak/ssaapi/test/memory/lowir") {
		t.Fatal("reify-tests.yml must run ./common/yak/ssaapi/test/memory/lowir alongside ./common/yak/reify/...")
	}

	// 3. Isolated job guards.
	expectedIf := map[string]string{
		"prepare-yak":             "needs.check-wip.outputs.run_prepare_yak == 'true'",
		"ipc-smoke":               "needs.check-wip.outputs.run_ipc == 'true'",
		"embedded-resources":      "needs.check-wip.outputs.run_resources == 'true'",
		"reflect-prune-anchors":   "needs.check-wip.outputs.run_reflect_prune == 'true'",
		"tiered-inlining-anchors": "needs.check-wip.outputs.run_tiered_inlining == 'true'",
		"sfweb-isolated":          "needs.check-wip.outputs.run_sfweb == 'true'",
		"slim-gate":               "needs.check-wip.outputs.run_mainline == 'true'",
		"prepared-startup":        "needs.check-wip.outputs.run_mainline == 'true'",
		"prepare-yakgrpc":         "needs.check-wip.outputs.run_mainline == 'true'",
		"prepare-coreplugin":      "needs.check-wip.outputs.run_mainline == 'true'",
		"test-local":              "needs.check-wip.outputs.run_mainline == 'true'",
	}
	for jobName, needle := range expectedIf {
		job, ok := w.Jobs[jobName]
		if !ok {
			t.Fatalf("missing job %q in essential-tests.yml", jobName)
		}
		if !strings.Contains(job.If, needle) {
			t.Errorf("job %q if=%q missing %q", jobName, job.If, needle)
		}
	}

	// 4. Essential Tests Gate must depend on every lane.
	gate, ok := w.Jobs["essential-tests-gate"]
	if !ok {
		t.Fatal("missing essential-tests-gate job")
	}
	var gateNeeds []string
	switch v := gate.Needs.(type) {
	case []interface{}:
		for _, item := range v {
			if s, ok := item.(string); ok {
				gateNeeds = append(gateNeeds, s)
			}
		}
	}
	for _, want := range []string{
		"check-wip", "prepare-yak", "slim-gate", "reflect-prune-anchors",
		"tiered-inlining-anchors", "embedded-resources", "ipc-smoke",
		"sfweb-isolated", "prepared-startup", "test-local",
		"test-prepared-yakgrpc", "test-prepared-coreplugin",
	} {
		if !slices.Contains(gateNeeds, want) {
			t.Errorf("essential-tests-gate missing needs entry %q", want)
		}
	}
}

func TestEssentialWorkflowHardcodedClassifier(t *testing.T) {
	w := loadEssentialWorkflow(t)
	checkWip, ok := w.Jobs["check-wip"]
	if !ok {
		t.Fatal("missing check-wip job")
	}
	var script string
	for _, step := range checkWip.Steps {
		if step.ID == "scope" {
			script = step.Run
			break
		}
	}
	if script == "" {
		t.Fatal("missing step with id=scope in check-wip")
	}

	type wantFlags struct {
		prepareYak     bool
		mainline       bool
		ipc            bool
		resources      bool
		reflectPrune   bool
		tieredInlining bool
		sfweb          bool
	}

	runClassifier := func(t *testing.T, eventName, dispatchScope string, files []string) wantFlags {
		t.Helper()
		tmp := t.TempDir()
		outFile := filepath.Join(tmp, "github_output")
		cmd := exec.Command("bash", "-c", script)
		env := append(os.Environ(),
			"SHOULD_RUN=true",
			"EVENT_NAME="+eventName,
			"DISPATCH_SCOPE="+dispatchScope,
			"GITHUB_OUTPUT="+outFile,
		)
		if files != nil {
			filesPath := filepath.Join(tmp, "files.txt")
			if err := os.WriteFile(filesPath, []byte(strings.Join(files, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			env = append(env, "CLASSIFY_FILES_FILE="+filesPath)
		}
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("classifier script failed: %v\noutput:\n%s", err, string(out))
		}
		raw, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatal(err)
		}
		kv := make(map[string]string)
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				kv[k] = v
			}
		}
		return wantFlags{
			prepareYak:     kv["run_prepare_yak"] == "true",
			mainline:       kv["run_mainline"] == "true",
			ipc:            kv["run_ipc"] == "true",
			resources:      kv["run_resources"] == "true",
			reflectPrune:   kv["run_reflect_prune"] == "true",
			tieredInlining: kv["run_tiered_inlining"] == "true",
			sfweb:          kv["run_sfweb"] == "true",
		}
	}

	cases := []struct {
		name          string
		eventName     string
		dispatchScope string
		files         []string
		want          wantFlags
	}{
		{
			name:      "aireact edits run mainline (incl yakgrpc) and skip macOS/Win ipc & resources & anchors",
			eventName: "pull_request",
			files:     []string{"common/ai/aid/aireact/exec.go"},
			want:      wantFlags{prepareYak: true, mainline: true},
		},
		{
			name:      "ssa php frontend runs mainline and skips ipc/resources/anchors",
			eventName: "pull_request",
			files:     []string{"common/yak/php/parser.go"},
			want:      wantFlags{prepareYak: true, mainline: true},
		},
		{
			name:      "yakgrpc edits run mainline and skip ipc/resources/anchors",
			eventName: "pull_request",
			files:     []string{"common/yakgrpc/grpc_ai_re-act.go"},
			want:      wantFlags{prepareYak: true, mainline: true},
		},
		{
			name:      "engineendpoint runs BOTH ipc-smoke and mainline (browser + yak/cmd import it)",
			eventName: "pull_request",
			files:     []string{"common/utils/engineendpoint/endpoint.go"},
			want:      wantFlags{prepareYak: true, mainline: true, ipc: true},
		},
		{
			name:      "ipc smoke script runs ONLY ipc-smoke without prepare-yak",
			eventName: "pull_request",
			files:     []string{"scripts/ci/test-ipc-smoke.ps1"},
			want:      wantFlags{ipc: true},
		},
		{
			name:      "promptloader markdown asset runs embedded-resources AND mainline",
			eventName: "pull_request",
			files:     []string{"common/ai/aid/aicommon/promptloader/prompts/system.md"},
			want:      wantFlags{prepareYak: true, mainline: true, resources: true},
		},
		{
			name:      "gzip_embed runs embedded-resources AND mainline",
			eventName: "pull_request",
			files:     []string{"common/utils/gzip_embed/reader.go"},
			want:      wantFlags{prepareYak: true, mainline: true, resources: true},
		},
		{
			name:      "tools/tiered-inlining runs ONLY tiered-inlining-anchors without prepare-yak",
			eventName: "pull_request",
			files:     []string{"tools/tiered-inlining/gcflags.go"},
			want:      wantFlags{tieredInlining: true},
		},
		{
			name:      "tools/reflect-prune-link runs ONLY prepare-yak + reflect-prune-anchors",
			eventName: "pull_request",
			files:     []string{"tools/reflect-prune-link/patch.go"},
			want:      wantFlags{prepareYak: true, reflectPrune: true},
		},
		{
			name:      "common/sfweb only runs prepare-yak + sfweb-isolated",
			eventName: "pull_request",
			files:     []string{"common/sfweb/route_scan.go"},
			want:      wantFlags{prepareYak: true, sfweb: true},
		},
		{
			name:      "common/sfweb + yakgrpc runs mainline and disables duplicate sfweb-isolated",
			eventName: "pull_request",
			files:     []string{"common/sfweb/route_scan.go", "common/yakgrpc/server.go"},
			want:      wantFlags{prepareYak: true, mainline: true, sfweb: false},
		},
		{
			name:      "common/log runs mainline + tiered-inlining-anchors (log_caller_test.go imports it)",
			eventName: "pull_request",
			files:     []string{"common/log/log.go"},
			want:      wantFlags{prepareYak: true, mainline: true, tieredInlining: true},
		},
		{
			name:      "go.mod triggers full scope",
			eventName: "pull_request",
			files:     []string{"go.mod"},
			want:      wantFlags{prepareYak: true, mainline: true, ipc: true, resources: true, reflectPrune: true, tieredInlining: true},
		},
		{
			name:      "essential-tests.yml edit triggers full scope",
			eventName: "pull_request",
			files:     []string{".github/workflows/essential-tests.yml"},
			want:      wantFlags{prepareYak: true, mainline: true, ipc: true, resources: true, reflectPrune: true, tieredInlining: true},
		},
		{
			name:      "empty file list fails open to full scope",
			eventName: "pull_request",
			files:     []string{},
			want:      wantFlags{prepareYak: true, mainline: true, ipc: true, resources: true, reflectPrune: true, tieredInlining: true},
		},
		{
			name:          "workflow_dispatch full runs all lanes",
			eventName:     "workflow_dispatch",
			dispatchScope: "full",
			want:          wantFlags{prepareYak: true, mainline: true, ipc: true, resources: true, reflectPrune: true, tieredInlining: true},
		},
		{
			name:          "workflow_dispatch ipc runs only ipc",
			eventName:     "workflow_dispatch",
			dispatchScope: "ipc",
			want:          wantFlags{ipc: true},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runClassifier(t, tc.eventName, tc.dispatchScope, tc.files)
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// Guard the compiler invariant that justifies one-way isolation of ipc-smoke:
// common/utils/engineendpoint must not import any internal yaklang package.
// If an internal dependency is ever introduced, this test fails so maintainers
// know mainline edits can now affect ipc-smoke.
func TestIPCSmokeZeroInternalImports(t *testing.T) {
	cmd := exec.Command("go", "list", "-json", "../../common/utils/engineendpoint")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list engineendpoint failed: %v", err)
	}
	var pkg struct {
		Imports      []string `json:"Imports"`
		TestImports  []string `json:"TestImports"`
		XTestImports []string `json:"XTestImports"`
	}
	if err := json.Unmarshal(out, &pkg); err != nil {
		t.Fatal(err)
	}
	const modPrefix = "github.com/yaklang/yaklang/"
	all := append(append(pkg.Imports, pkg.TestImports...), pkg.XTestImports...)
	for _, imp := range all {
		if strings.HasPrefix(imp, modPrefix) {
			t.Errorf("common/utils/engineendpoint now imports internal package %q; update ipc-smoke isolation rules in essential-tests.yml", imp)
		}
	}
}
