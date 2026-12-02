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
		{"tier1", "tier1", "tier1"},
		{"tier2", "tier2", "tier2"},
		{"mixed-case", " Tier2 ", "tier2"},
		{"off", "off", "off"},
		{"none", "none", "off"},
		{"empty", "", "off"},
		{"unknown", "tier3", ""},
		{"multiple-values", "tier1\ntier2", ""},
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
