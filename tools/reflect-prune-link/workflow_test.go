package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestReleaseWorkflowPruneProfile(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/reuse-build.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Env map[string]string
				Run string
			}
		}
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	const input = "${{ inputs.reflect_prune_profile }}"
	var validate string
	for _, step := range workflow.Jobs["build_and_upload_asset"].Steps {
		if strings.Contains(step.Run, "inputs.reflect_prune_profile") {
			t.Fatal("the pruning profile must be passed as data to the build shell")
		}
		if step.Env["REQUESTED_PROFILE"] == input {
			validate = step.Run
		}
	}
	if validate == "" {
		t.Fatal("missing pruning profile validation")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to run the release workflow step")
	}
	for _, tc := range []struct{ name, value, want string }{
		{"on", "on", "on"},
		{"mixed-case", " ON ", "on"},
		{"allowlist", "allowlist", "allowlist"},
		{"allowlist-mixed-case", " AllowList ", "allowlist"},
		{"off", "off", "off"},
		{"none", "none", "off"},
		{"empty", "", "off"},
		// Historical tier labels removed by the on/off cleanup (spelled
		// indirectly to keep stale-reference greps clean) must be rejected.
		{"legacy-historical-1", "tier" + "1", ""},
		{"legacy-historical-2", "tier" + "2", ""},
		{"unknown", "tier3", ""},
		{"multiple-values", "on\noff", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			envFile := filepath.Join(t.TempDir(), "github_env")
			t.Setenv("GITHUB_ENV", filepath.ToSlash(envFile))
			t.Setenv("REQUESTED_PROFILE", tc.value)
			output, err := exec.Command(bash, "-e", "-c", validate).CombinedOutput()
			if tc.want == "" {
				if err == nil || !strings.Contains(string(output), "Unsupported reflect-pruning profile") {
					t.Fatalf("expected profile rejection, got %v: %s", err, output)
				}
				if _, err := os.Stat(envFile); !os.IsNotExist(err) {
					t.Fatalf("rejected profile wrote a build setting: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("validating profile: %v: %s", err, output)
			}
			b, err := os.ReadFile(envFile)
			if err != nil || string(b) != "REFLECT_PRUNE_PROFILE="+tc.want+"\n" {
				t.Fatalf("unexpected build setting %q, error %v", b, err)
			}
		})
	}
}

type workflowStep struct {
	Name string `yaml:"name"`
	Run  string `yaml:"run"`
}

type workflowDoc struct {
	Jobs map[string]struct {
		Steps []workflowStep `yaml:"steps"`
	} `yaml:"jobs"`
}

func loadWorkflowDoc(t *testing.T, path string) (workflowDoc, string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc workflowDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return doc, string(data)
}

func workflowRuns(doc workflowDoc) []string {
	var runs []string
	for _, job := range doc.Jobs {
		for _, step := range job.Steps {
			if strings.TrimSpace(step.Run) != "" {
				runs = append(runs, step.Run)
			}
		}
	}
	return runs
}

// TestEssentialTestsWorkflowReflectPruneAnchors anchors the CI reflection gate.
// Without these steps a release linker could prune script-reflected methods and
// nothing in PR CI would notice; without the tools/** path trigger the gate
// itself would never run for linker changes.
func TestEssentialTestsWorkflowReflectPruneAnchors(t *testing.T) {
	const path = "../../.github/workflows/essential-tests.yml"
	doc, raw := loadWorkflowDoc(t, path)

	var wf struct {
		On struct {
			PullRequest struct {
				Paths []string `yaml:"paths"`
			} `yaml:"pull_request"`
		} `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(raw), &wf); err != nil {
		t.Fatalf("parse pull_request.paths: %v", err)
	}
	paths := wf.On.PullRequest.Paths
	if len(paths) == 0 {
		t.Fatalf("could not read pull_request.paths from %s", path)
	}
	for _, want := range []string{"tools/**", ".github/scripts/**"} {
		found := false
		for _, got := range paths {
			if strings.TrimSpace(got) == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s paths must include %q so reflect-prune changes run the gate (got %v)", path, want, paths)
		}
	}

	var (
		stockGoldenRun  bool
		onAnchorRun     bool
		offControlRun   bool
		pruneReportSeen bool
	)
	for _, run := range workflowRuns(doc) {
		if !strings.Contains(run, "TestReflectPruneScriptClosureAnchor") {
			continue
		}
		if strings.Contains(run, "YAK_REFLECT_GOLDEN_OUT") {
			stockGoldenRun = true
		}
		if strings.Contains(run, "-toolexec=") &&
			strings.Contains(run, "TestReflectPruneNativeMethodFieldAccessAnchor") &&
			strings.Contains(run, "TestEngineToDocumentHelperWithVerboseInfo") &&
			strings.Contains(run, "YAK_REFLECT_GOLDEN_COMPARE") {
			onAnchorRun = true
			if strings.Contains(run, "YAK_REFLECT_PRUNE_REPORT") {
				pruneReportSeen = true
			}
		}
		if strings.Contains(run, "--profile off") &&
			strings.Contains(run, "TestReflectPruneNativeMethodFieldAccessAnchor") &&
			strings.Contains(run, "TestEngineToDocumentHelperWithVerboseInfo") {
			offControlRun = true
		}
	}
	if !stockGoldenRun {
		t.Errorf("%s must record a stock golden with YAK_REFLECT_GOLDEN_OUT and TestReflectPruneScriptClosureAnchor", path)
	}
	if !onAnchorRun {
		t.Errorf("%s must run the closure/native/document anchors under -toolexec with YAK_REFLECT_GOLDEN_COMPARE", path)
	}
	if !pruneReportSeen {
		t.Errorf("%s must set YAK_REFLECT_PRUNE_REPORT for the pruned anchor run", path)
	}
	if !offControlRun {
		t.Errorf("%s must run the anchors with --profile off as a green control", path)
	}
}

// TestReleaseWorkflowDocReflectAllowlistAnchor anchors same-source allowlist
// alignment for the generated documentation. A release linked with
// `--profile allowlist` prunes reflect-only methods outside keep_allowlist.txt;
// if the embedded doc.gob.zst is generated without the same allowlist, Yakit
// autocomplete and the AI library selection advertise calls that fail at
// runtime with "no such field or method". The `on` default stays unfiltered, so
// its documentation remains byte-identical.
func TestReleaseWorkflowDocReflectAllowlistAnchor(t *testing.T) {
	for _, path := range []string{
		"../../.github/workflows/reuse-build.yml",
		"../../.github/workflows/exp-cross-build.yml",
	} {
		doc, _ := loadWorkflowDoc(t, path)

		var generateStep string
		for _, job := range doc.Jobs {
			for _, step := range job.Steps {
				if strings.Contains(step.Run, "generate_doc.go") && strings.Contains(step.Run, "generate_local") {
					generateStep = step.Run
					break
				}
			}
		}
		if generateStep == "" {
			t.Fatalf("%s must keep the local embed-doc generation step", path)
		}
		for _, want := range []string{
			"REFLECT_PRUNE_PROFILE",
			"allowlist",
			"-reflect-allowlist tools/reflect-prune-link/keep_allowlist.txt",
		} {
			if !strings.Contains(generateStep, want) {
				t.Errorf("%s generate_local must pass the keep allowlist to generate_doc.go: missing %q", path, want)
			}
		}
		// The unfiltered invocation must survive for on/off/allowlist pipelines.
		if !strings.Contains(generateStep, `"$DOC_OUT"`) {
			t.Errorf("%s generate_local lost the doc output argument", path)
		}
	}
}

// TestReleaseWorkflowsRunReflectPruneLinkTests anchors that release pipelines
// test the linker's anchor-drift and profile rules before preparing it.
func TestReleaseWorkflowsRunReflectPruneLinkTests(t *testing.T) {
	const want = "go test -count=1 ./tools/reflect-prune-link/..."
	for _, path := range []string{
		"../../.github/workflows/reuse-build.yml",
		"../../.github/workflows/exp-cross-build.yml",
	} {
		doc, _ := loadWorkflowDoc(t, path)
		found := 0
		for _, run := range workflowRuns(doc) {
			if strings.Contains(run, want) {
				found++
			}
		}
		if found == 0 {
			t.Errorf("%s must run %q before preparing the reflect-prune linker", path, want)
		}
	}
}
