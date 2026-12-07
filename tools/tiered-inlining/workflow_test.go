package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEssentialWorkflowAnchorsTieredInlining keeps the CI wiring honest: a PR
// that changes tools/tiered-inlining must trigger Essential Tests, the anchors
// must actually run, and --check-profiles must be a blocking gate.
func TestEssentialWorkflowAnchorsTieredInlining(t *testing.T) {
	root := moduleRoot(t)
	path := filepath.Join(root, ".github", "workflows", "essential-tests.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	workflow := string(data)

	// 1. `tools/**` must trigger Essential Tests on pull_request.
	pullRequestIdx := strings.Index(workflow, "pull_request:")
	if pullRequestIdx < 0 {
		t.Fatal("essential-tests.yml has no pull_request trigger")
	}
	pullRequest := workflow[pullRequestIdx:]
	if next := strings.Index(pullRequest[1:], "\non:"); next >= 0 {
		pullRequest = pullRequest[:next+2]
	}
	if !strings.Contains(pullRequest, `- "tools/**"`) {
		t.Errorf("essential-tests.yml pull_request.paths is missing %q", `- "tools/**"`)
	}

	// 2. The anchor job exists and runs both the unit tests and the gate.
	job := jobBlock(t, workflow, "tiered-inlining-anchors:")
	if !strings.Contains(job, "go test") || !strings.Contains(job, "./tools/tiered-inlining/...") {
		t.Errorf("tiered-inlining-anchors does not run go test on ./tools/tiered-inlining/...:\n%s", job)
	}
	if !strings.Contains(job, "--check-profiles") {
		t.Errorf("tiered-inlining-anchors does not run --check-profiles:\n%s", job)
	}

	// 3. --check-profiles must NOT be advisory anymore: the step that runs it,
	// and the job as a whole, may not contain continue-on-error.
	if strings.Contains(job, "continue-on-error") {
		t.Errorf("tiered-inlining-anchors must be a blocking gate, found continue-on-error:\n%s", job)
	}
	for _, step := range strings.Split(job, "- name:")[1:] {
		if strings.Contains(step, "--check-profiles") && strings.Contains(step, "continue-on-error") {
			t.Errorf("--check-profiles step must block CI, found continue-on-error:\n%s", step)
		}
	}

	// 4. The exploratory semantic-diff harness is not part of this commit.
	if strings.Contains(workflow, "semantic_diff_gate.sh") {
		t.Error("essential-tests.yml still references the exploratory semantic_diff_gate.sh")
	}

	// 5. The job must be wired into the aggregate gate as a requirement.
	gate := jobBlock(t, workflow, "essential-tests-gate:")
	if !strings.Contains(gate, "tiered-inlining-anchors") {
		t.Errorf("essential-tests-gate does not require tiered-inlining-anchors:\n%s", gate)
	}
}

// jobBlock returns the YAML text of the job whose header is header, up to the
// next top-level (2-space indented) job key.
func jobBlock(t *testing.T, workflow, header string) string {
	t.Helper()
	idx := strings.Index(workflow, header)
	if idx < 0 {
		t.Fatalf("essential-tests.yml has no %q job", strings.TrimSuffix(header, ":"))
	}
	rest := workflow[idx:]
	lines := strings.Split(rest, "\n")
	for i := 1; i < len(lines); i++ {
		line := lines[i]
		// Jobs live under `jobs:` and are indented by exactly two spaces.
		if len(line) > 2 && strings.HasPrefix(line, "  ") && line[2] != ' ' {
			return strings.Join(lines[:i], "\n")
		}
	}
	return rest
}
