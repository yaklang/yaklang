package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type workflowStep struct {
	Name            string            `yaml:"name"`
	Env             map[string]string `yaml:"env"`
	Run             string            `yaml:"run"`
	ContinueOnError any               `yaml:"continue-on-error"`
}

type workflowJob struct {
	Needs           any            `yaml:"needs"`
	ContinueOnError any            `yaml:"continue-on-error"`
	Steps           []workflowStep `yaml:"steps"`
}

type workflowDoc struct {
	On struct {
		PullRequest struct {
			Paths []string `yaml:"paths"`
		} `yaml:"pull_request"`
	} `yaml:"on"`
	Jobs map[string]workflowJob `yaml:"jobs"`
}

func loadWorkflowDoc(t *testing.T, rel string) workflowDoc {
	t.Helper()
	path := filepath.Join(moduleRoot(t), rel)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var doc workflowDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return doc
}

// TestEssentialWorkflowAnchorsTieredInlining keeps the CI wiring honest: a PR
// that changes tools/tiered-inlining must trigger Essential Tests, the anchors
// must run as a blocking gate, and essential-tests-gate must require them.
func TestEssentialWorkflowAnchorsTieredInlining(t *testing.T) {
	doc := loadWorkflowDoc(t, ".github/workflows/essential-tests.yml")

	hasToolsPath := false
	for _, p := range doc.On.PullRequest.Paths {
		if strings.TrimSpace(p) == "tools/**" {
			hasToolsPath = true
			break
		}
	}
	if !hasToolsPath {
		t.Errorf("essential-tests.yml pull_request.paths is missing %q (got %v)", "tools/**", doc.On.PullRequest.Paths)
	}

	job, ok := doc.Jobs["tiered-inlining-anchors"]
	if !ok {
		t.Fatal("essential-tests.yml has no tiered-inlining-anchors job")
	}
	if job.ContinueOnError != nil {
		t.Errorf("tiered-inlining-anchors must be a blocking gate, found continue-on-error=%v", job.ContinueOnError)
	}

	var ranTests, ranCheckProfiles bool
	for _, step := range job.Steps {
		if step.ContinueOnError != nil {
			t.Errorf("tiered-inlining-anchors step %q must not set continue-on-error", step.Name)
		}
		if strings.Contains(step.Run, "go test") && strings.Contains(step.Run, "./tools/tiered-inlining/...") {
			ranTests = true
		}
		if strings.Contains(step.Run, "--check-profiles") && strings.Contains(step.Run, "--profile=on") {
			ranCheckProfiles = true
		}
	}
	if !ranTests {
		t.Error("tiered-inlining-anchors does not run go test on ./tools/tiered-inlining/...")
	}
	if !ranCheckProfiles {
		t.Error("tiered-inlining-anchors does not run --check-profiles --profile=on")
	}

	gate, ok := doc.Jobs["essential-tests-gate"]
	if !ok {
		t.Fatal("essential-tests.yml has no essential-tests-gate job")
	}
	needs, ok := gate.Needs.([]any)
	if !ok {
		t.Fatalf("essential-tests-gate needs is not a sequence: %T", gate.Needs)
	}
	gateHasAnchors := false
	for _, item := range needs {
		if s, ok := item.(string); ok && s == "tiered-inlining-anchors" {
			gateHasAnchors = true
			break
		}
	}
	if !gateHasAnchors {
		t.Errorf("essential-tests-gate does not require tiered-inlining-anchors (needs=%v)", needs)
	}
}

// TestReleaseWorkflowInliningProfile verifies that reuse-build.yml passes
// inputs.inlining_profile strictly as environment data, normalizes on/off, and
// rejects unsupported or legacy tier names loudly.
func TestReleaseWorkflowInliningProfile(t *testing.T) {
	doc := loadWorkflowDoc(t, ".github/workflows/reuse-build.yml")
	job, ok := doc.Jobs["build_and_upload_asset"]
	if !ok {
		t.Fatal("reuse-build.yml has no build_and_upload_asset job")
	}

	const inputExpr = "${{ inputs.inlining_profile }}"
	var validate string
	for _, step := range job.Steps {
		if strings.Contains(step.Run, "inputs.inlining_profile") {
			t.Fatalf("step %q interpolates inputs.inlining_profile directly into shell; pass it via env", step.Name)
		}
		if step.Env["REQUESTED_INLINING_PROFILE"] == inputExpr {
			validate = step.Run
		}
	}
	if validate == "" {
		t.Fatal("reuse-build.yml is missing the tiered-inlining profile validation step")
	}

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to exercise the release workflow validation step")
	}

	for _, tc := range []struct{ name, value, want string }{
		{"on", "on", "on"},
		{"mixed-case", " ON ", "on"},
		{"off", "off", "off"},
		{"none", "none", "off"},
		{"default", "default", "off"},
		{"empty", "", "off"},
		{"legacy-a", "tier" + "A", ""},
		{"legacy-b", "tier" + "B", ""},
		{"all", "all", ""},
		{"multiline", "on\noff", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			envFile := filepath.Join(t.TempDir(), "github_env")
			t.Setenv("GITHUB_ENV", filepath.ToSlash(envFile))
			t.Setenv("REQUESTED_INLINING_PROFILE", tc.value)
			out, err := exec.Command(bash, "-e", "-c", validate).CombinedOutput()
			if tc.want == "" {
				if err == nil || !strings.Contains(string(out), "Unsupported tiered-inlining profile") {
					t.Fatalf("expected profile rejection, got %v: %s", err, out)
				}
				if _, err := os.Stat(envFile); !os.IsNotExist(err) {
					t.Fatalf("rejected profile wrote GITHUB_ENV: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("validating profile %q: %v: %s", tc.value, err, out)
			}
			got, err := os.ReadFile(envFile)
			if err != nil || string(got) != "INLINING_PROFILE="+tc.want+"\n" {
				t.Fatalf("GITHUB_ENV = %q (%v), want INLINING_PROFILE=%s", got, err, tc.want)
			}
		})
	}
}

// TestReleaseWorkflowOnOffInputsAreQuoted guards against YAML 1.1 boolean
// coercion in GitHub Actions: unquoted `on` / `off` scalars in workflow
// `options:` or `default:` are parsed as `true` / `false`.
func TestReleaseWorkflowOnOffInputsAreQuoted(t *testing.T) {
	rootDir := moduleRoot(t)
	assertQuotedOnOff := func(t *testing.T, rel string, n *yaml.Node, field string) {
		t.Helper()
		if n == nil || n.Kind != yaml.ScalarNode {
			return
		}
		lower := strings.ToLower(strings.TrimSpace(n.Value))
		if lower != "on" && lower != "off" {
			return
		}
		if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) == 0 {
			t.Errorf("%s:%d: %s scalar %q must be quoted so GitHub Actions YAML 1.1 does not coerce it to a boolean", rel, n.Line, field, n.Value)
		}
	}

	for _, rel := range []string{
		".github/workflows/reuse-build.yml",
		".github/workflows/exp-cross-build.yml",
	} {
		data, err := os.ReadFile(filepath.Join(rootDir, rel))
		if err != nil {
			t.Fatal(err)
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		var walk func(n *yaml.Node, parentKey string)
		walk = func(n *yaml.Node, parentKey string) {
			if n == nil {
				return
			}
			switch n.Kind {
			case yaml.DocumentNode:
				for _, c := range n.Content {
					walk(c, "")
				}
			case yaml.MappingNode:
				for i := 0; i+1 < len(n.Content); i += 2 {
					k := n.Content[i].Value
					v := n.Content[i+1]
					if k == "default" {
						assertQuotedOnOff(t, rel, v, "default")
					}
					walk(v, k)
				}
			case yaml.SequenceNode:
				for _, c := range n.Content {
					if parentKey == "options" {
						assertQuotedOnOff(t, rel, c, "options")
					}
					walk(c, parentKey)
				}
			}
		}
		walk(&doc, "")
	}
}
