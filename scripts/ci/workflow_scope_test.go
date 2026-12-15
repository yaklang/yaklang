package main_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Exercise the actual workflow configuration so heavy traffic corpus suites
// (which now live in github.com/yaklang/shark) cannot be silently re-added
// to every PR's Essential Tests matrix.
func TestTrafficWorkflowIsolation(t *testing.T) {
	type workflow struct {
		Jobs map[string]struct {
			Strategy struct {
				Matrix struct {
					Include []struct {
						Configs string `yaml:"test_configs"`
					} `yaml:"include"`
				} `yaml:"matrix"`
			} `yaml:"strategy"`
		} `yaml:"jobs"`
	}
	b, err := os.ReadFile("../../.github/workflows/essential-tests.yml")
	if err != nil {
		t.Fatal(err)
	}
	var essential workflow
	if err := yaml.Unmarshal(b, &essential); err != nil {
		t.Fatal(err)
	}
	for jobName, job := range essential.Jobs {
		for _, suite := range job.Strategy.Matrix.Include {
			if suite.Configs == "" {
				continue
			}
			var configs []struct{ Package string }
			if err := json.Unmarshal([]byte(suite.Configs), &configs); err != nil {
				t.Fatalf("%s: %v", jobName, err)
			}
			for _, config := range configs {
				if strings.HasPrefix(config.Package, "./common/bin-parser") || strings.HasPrefix(config.Package, "./common/pcapx") {
					t.Errorf("unconditional suite %s contains traffic tests: %s", jobName, config.Package)
				}
			}
		}
	}
	if _, err := os.Stat("../../.github/workflows/bin-parser-tests.yml"); !os.IsNotExist(err) {
		t.Fatal("bin-parser-tests.yml was migrated to github.com/yaklang/shark and must not exist in yaklang")
	}
}
