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

var allEssentialUnits = []string{
	"ipc",
	"resources",
	"ssa",
	"ai",
	"network",
	"core",
	"yakgrpc",
	"coreplugin",
	"startup",
	"slim",
	"anchors",
}

var mainlineGoUnits = []string{
	"ssa",
	"ai",
	"network",
	"core",
	"yakgrpc",
	"coreplugin",
	"startup",
	"slim",
	"anchors",
}

func runScopeScript(t *testing.T, args ...string) (map[string]string, string, error) {
	t.Helper()
	outFile := filepath.Join(t.TempDir(), "github_output.txt")
	fullArgs := append([]string{"./detect-essential-scope.sh", "--github-output", outFile}, args...)
	cmd := exec.Command("bash", fullArgs...)
	rawOut, err := cmd.CombinedOutput()
	if err != nil {
		return nil, string(rawOut), err
	}
	b, readErr := os.ReadFile(outFile)
	if readErr != nil {
		t.Fatalf("read github output: %v", readErr)
	}
	outputs := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("malformed github output line: %q", line)
		}
		outputs[k] = v
	}
	return outputs, string(rawOut), nil
}

func selectedUnitSet(t *testing.T, outputs map[string]string) []string {
	t.Helper()
	raw := outputs["selected_units"]
	if raw == "" || raw == "none" {
		return nil
	}
	parts := strings.Split(raw, ",")
	slices.Sort(parts)
	return parts
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	slices.Sort(out)
	return out
}

func TestEssentialScopeRouting(t *testing.T) {
	cases := []struct {
		name      string
		args      []string
		wantUnits []string
		wantYak   string
	}{
		{
			name:      "pure AI change avoids unrelated and cross-OS units while keeping startup and slim",
			args:      []string{"--file", "common/ai/aid/aireact/reactloops/exec.go"},
			wantUnits: []string{"ai", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "AI promptloader also runs resources",
			args:      []string{"--file", "common/ai/aid/aicommon/promptloader/loader.go"},
			wantUnits: []string{"ai", "resources", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "AI yakscripttools test also runs network",
			args:      []string{"--file", "common/ai/aid/aitool/buildinaitools/yakscripttools/test/crawler_test.go"},
			wantUnits: []string{"ai", "network", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "AI aiforge IoC provider triggers all blank-import consumers",
			args:      []string{"--file", "common/ai/aiforge/forges_register.go"},
			wantUnits: []string{"ai", "yakgrpc", "network", "core", "ssa", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "AI aireducer triggers ai and network (crawler/js_ai)",
			args:      []string{"--file", "common/aireducer/reducer.go"},
			wantUnits: []string{"ai", "network", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "AI aispec/plugins_rag IoC triggers ai and yakgrpc",
			args:      []string{"--file", "common/ai/rag/plugins_rag/exports.go"},
			wantUnits: []string{"ai", "yakgrpc", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "yakgrpc aihttp root & aivizhttp trigger yakgrpc because their tests live there",
			args:      []string{"--file", "common/yakgrpc/aivizhttp/handler.go"},
			wantUnits: []string{"ai", "yakgrpc", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "yakgrpc aihttp/tests & airaghttp stay scoped to ai",
			args:      []string{"--file", "common/yakgrpc/airaghttp/server.go"},
			wantUnits: []string{"ai", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "memfit-cli triggers ai and core (imported by yakcmds)",
			args:      []string{"--file", "common/yak/cmd/yakcmds/memfit-cli/main.go"},
			wantUnits: []string{"ai", "core", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "SSA and language frontends",
			args:      []string{"--file", "common/yak/ssa/memory.go", "--file", "common/yak/php/php2ssa/builder.go"},
			wantUnits: []string{"ssa", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "static_analyzer IoC rules trigger ssa core and yakgrpc",
			args:      []string{"--file", "common/yak/static_analyzer/score_rules/plugin_score_rules.go"},
			wantUnits: []string{"ssa", "core", "yakgrpc", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "ssaconfig triggers ssa yakgrpc and coreplugin",
			args:      []string{"--file", "common/yak/ssaapi/ssaconfig/config.go"},
			wantUnits: []string{"ssa", "yakgrpc", "coreplugin", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "Reify runs SSA because ssaapi lowir memory tests import it",
			args:      []string{"--file", "common/yak/reify/core/lowir2ssa/lift.go"},
			wantUnits: []string{"ssa", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "sfdb runs ssa resources startup and slim",
			args:      []string{"--file", "common/syntaxflow/sfdb/db.go"},
			wantUnits: []string{"ssa", "resources", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "isolated ssa2llvm skips essential units",
			args:      []string{"--file", "common/yak/ssa2llvm/compiler/emit.go"},
			wantUnits: nil,
			wantYak:   "false",
		},
		{
			name:      "engineendpoint runs ipc startup and slim only",
			args:      []string{"--file", "common/utils/engineendpoint/endpoint.go"},
			wantUnits: []string{"ipc", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "ipc script alone skips yak build",
			args:      []string{"--file", "scripts/ci/test-ipc-smoke.ps1"},
			wantUnits: []string{"ipc"},
			wantYak:   "false",
		},
		{
			name:      "resource script alone skips yak build",
			args:      []string{"--file", "scripts/generate-compressed-assets.sh"},
			wantUnits: []string{"resources"},
			wantYak:   "false",
		},
		{
			name:      "reflect-prune and tiered-inlining tools trigger anchors unit",
			args:      []string{"--file", "tools/reflect-prune-link/main.go", "--file", "tools/tiered-inlining/main.go"},
			wantUnits: []string{"anchors", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "test-reflect-prune.sh triggers anchors unit",
			args:      []string{"--file", "scripts/ci/test-reflect-prune.sh"},
			wantUnits: []string{"anchors", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "yak CLI commands also trigger anchors unit",
			args:      []string{"--file", "common/yak/cmd/yak.go"},
			wantUnits: []string{"core", "startup", "slim", "anchors"},
			wantYak:   "true",
		},
		{
			name:      "bin-parser covers mainline importers",
			args:      []string{"--file", "common/bin-parser/parser/mysql.go"},
			wantUnits: []string{"core", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "pcapx covers mainline importers without ssa or cross-OS",
			args:      []string{"--file", "common/pcapx/pcapdb/db.go"},
			wantUnits: []string{"core", "network", "ai", "coreplugin", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "trafficfixture covers core network and yakgrpc",
			args:      []string{"--file", "internal/trafficfixture/loader.go"},
			wantUnits: []string{"core", "network", "yakgrpc", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "yakgrpc root handler",
			args:      []string{"--file", "common/yakgrpc/grpc_mitm.go"},
			wantUnits: []string{"yakgrpc", "coreplugin", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "yakgrpc register_mcp IoC triggers core too",
			args:      []string{"--file", "common/yakgrpc/register_mcp.go"},
			wantUnits: []string{"yakgrpc", "coreplugin", "core", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "yakgrpc ypb triggers all mainline Go units",
			args:      []string{"--file", "common/yakgrpc/ypb/yak.pb.go"},
			wantUnits: mainlineGoUnits,
			wantYak:   "true",
		},
		{
			name:      "yakgrpc yakit triggers all mainline Go units",
			args:      []string{"--file", "common/yakgrpc/yakit/ssa_risk.go"},
			wantUnits: mainlineGoUnits,
			wantYak:   "true",
		},
		{
			name:      "coreplugin only change",
			args:      []string{"--file", "common/coreplugin/sql_test.go"},
			wantUnits: []string{"coreplugin", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "vulinbox triggers coreplugin and core (mustpass init)",
			args:      []string{"--file", "common/vulinbox/route.go"},
			wantUnits: []string{"coreplugin", "core", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "tlsutils IoC triggers core network yakgrpc coreplugin",
			args:      []string{"--file", "common/utils/tlsutils/tls.go"},
			wantUnits: []string{"core", "network", "yakgrpc", "coreplugin", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "httptpl IoC triggers network core yakgrpc coreplugin",
			args:      []string{"--file", "common/yak/httptpl/httptpl.go"},
			wantUnits: []string{"network", "core", "yakgrpc", "coreplugin", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "yso triggers core and coreplugin (Fastjson/Shiro plugins)",
			args:      []string{"--file", "common/yso/c3p0.go"},
			wantUnits: []string{"core", "coreplugin", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "fp triggers core and yakgrpc",
			args:      []string{"--file", "common/fp/fingerprint/rule/model.go"},
			wantUnits: []string{"core", "yakgrpc", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "docs alongside SSA do not trigger fallback",
			args:      []string{"--file", "common/yak/ssa/memory.go", "--file", "docs/memory/design.md", "--file", "README.md"},
			wantUnits: []string{"ssa", "startup", "slim"},
			wantYak:   "true",
		},
		{
			name:      "go.mod falls back to all units",
			args:      []string{"--file", "go.mod"},
			wantUnits: allEssentialUnits,
			wantYak:   "true",
		},
		{
			name:      "unclassified new directory falls back to all units",
			args:      []string{"--file", "common/brand_new_unclassified_module/foo.go"},
			wantUnits: allEssentialUnits,
			wantYak:   "true",
		},
		{
			name:      "empty file list falls back to all units",
			args:      nil,
			wantUnits: allEssentialUnits,
			wantYak:   "true",
		},
		{
			name:      "PR label ci:full forces all units",
			args:      []string{"--file", "common/ai/aid/foo.go", "--labels", "enhancement,CI:Full"},
			wantUnits: allEssentialUnits,
			wantYak:   "true",
		},
		{
			name:      "manual units override respects exact selection",
			args:      []string{"--file", "go.mod", "--units", "ssa,ai"},
			wantUnits: []string{"ssa", "ai"},
			wantYak:   "true",
		},
		{
			name:      "manual units none",
			args:      []string{"--units", "none"},
			wantUnits: nil,
			wantYak:   "false",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outputs, raw, err := runScopeScript(t, tc.args...)
			if err != nil {
				t.Fatalf("script failed: %v\n%s", err, raw)
			}
			got := selectedUnitSet(t, outputs)
			want := sortedCopy(tc.wantUnits)
			if !slices.Equal(got, want) {
				t.Fatalf("selected units = %v, want %v\nstdout:\n%s", got, want, raw)
			}
			if outputs["needs_yak"] != tc.wantYak {
				t.Fatalf("needs_yak = %q, want %q", outputs["needs_yak"], tc.wantYak)
			}
		})
	}

	t.Run("unknown manual unit fails", func(t *testing.T) {
		_, _, err := runScopeScript(t, "--units", "nonexistent_unit")
		if err == nil {
			t.Fatal("expected error for unknown unit")
		}
	})
}

func TestEssentialWorkflowStructureAndConfigAlignment(t *testing.T) {
	type step struct {
		Uses string            `yaml:"uses"`
		Env  map[string]string `yaml:"env"`
		Run  string            `yaml:"run"`
	}
	type job struct {
		Needs    yaml.Node         `yaml:"needs"`
		Outputs  map[string]string `yaml:"outputs"`
		Strategy struct {
			Matrix struct {
				Include []struct {
					Name       string `yaml:"name"`
					ConfigFile string `yaml:"test_config_file"`
					Configs    string `yaml:"test_configs"`
				} `yaml:"include"`
			} `yaml:"matrix"`
		} `yaml:"strategy"`
		Steps []step `yaml:"steps"`
	}
	type workflow struct {
		Jobs map[string]job `yaml:"jobs"`
	}

	wfBytes, err := os.ReadFile("../../.github/workflows/essential-tests.yml")
	if err != nil {
		t.Fatal(err)
	}
	var wf workflow
	if err := yaml.Unmarshal(wfBytes, &wf); err != nil {
		t.Fatalf("unmarshal essential-tests.yml: %v", err)
	}

	// Verify composite action exists and is valid YAML.
	actionBytes, err := os.ReadFile("../../.github/actions/run-essential-suite/action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var actionDoc map[string]any
	if err := yaml.Unmarshal(actionBytes, &actionDoc); err != nil {
		t.Fatalf("unmarshal run-essential-suite/action.yml: %v", err)
	}

	// Verify all job needs exist and form a DAG.
	extractNeeds := func(n yaml.Node) []string {
		switch n.Kind {
		case yaml.ScalarNode:
			if n.Value != "" {
				return []string{n.Value}
			}
		case yaml.SequenceNode:
			out := make([]string, 0, len(n.Content))
			for _, c := range n.Content {
				out = append(out, c.Value)
			}
			return out
		}
		return nil
	}
	for name, j := range wf.Jobs {
		for _, dep := range extractNeeds(j.Needs) {
			if _, ok := wf.Jobs[dep]; !ok {
				t.Fatalf("job %q references unknown dependency %q", name, dep)
			}
		}
	}
	visitState := make(map[string]int, len(wf.Jobs))
	var dfs func(string)
	dfs = func(name string) {
		visitState[name] = 1
		for _, dep := range extractNeeds(wf.Jobs[name].Needs) {
			if visitState[dep] == 1 {
				t.Fatalf("cycle detected in essential-tests.yml involving %q -> %q", name, dep)
			}
			if visitState[dep] == 0 {
				dfs(dep)
			}
		}
		visitState[name] = 2
	}
	for name := range wf.Jobs {
		if visitState[name] == 0 {
			dfs(name)
		}
	}

	// Verify every job invoking a local ./.github/actions/... checks out first.
	for name, j := range wf.Jobs {
		checkedOut := false
		for _, s := range j.Steps {
			if strings.HasPrefix(s.Uses, "actions/checkout@") {
				checkedOut = true
			}
			if strings.HasPrefix(s.Uses, "./.github/actions/") && !checkedOut {
				t.Errorf("job %q calls local action %q before actions/checkout", name, s.Uses)
			}
		}
	}

	// Verify check-wip outputs and essential-tests-gate wire every unit.
	checkWip, ok := wf.Jobs["check-wip"]
	if !ok {
		t.Fatal("missing check-wip job")
	}
	gate, ok := wf.Jobs["essential-tests-gate"]
	if !ok || len(gate.Steps) == 0 {
		t.Fatal("missing essential-tests-gate job or step")
	}
	for _, u := range allEssentialUnits {
		if _, ok := checkWip.Outputs["run_"+u]; !ok {
			t.Errorf("check-wip missing output run_%s", u)
		}
		envKey := "RUN_" + strings.ToUpper(u)
		if _, ok := gate.Steps[0].Env[envKey]; !ok {
			t.Errorf("essential-tests-gate missing env %s", envKey)
		}
		if !strings.Contains(gate.Steps[0].Run, `check_unit "`+u+`"`) {
			t.Errorf("essential-tests-gate does not check unit %q", u)
		}
	}

	// Verify all matrix suites and config files route to their owning unit.
	jobToUnit := map[string]string{
		"test-network":             "network",
		"test-core":                "core",
		"test-ssa":                 "ssa",
		"test-ai":                  "ai",
		"test-prepared-yakgrpc":    "yakgrpc",
		"test-prepared-coreplugin": "coreplugin",
	}
	type pkgCfg struct {
		Package string `json:"package"`
	}
	totalSuites := 0
	for jobName, expectedUnit := range jobToUnit {
		j, ok := wf.Jobs[jobName]
		if !ok {
			t.Fatalf("missing expected unit job %q", jobName)
		}
		totalSuites += len(j.Strategy.Matrix.Include)
		for _, suite := range j.Strategy.Matrix.Include {
			var cfgs []pkgCfg
			switch {
			case suite.ConfigFile != "":
				b, err := os.ReadFile("../../" + suite.ConfigFile)
				if err != nil {
					t.Fatalf("%s (%s): %v", jobName, suite.ConfigFile, err)
				}
				if err := json.Unmarshal(b, &cfgs); err != nil {
					t.Fatalf("%s (%s): %v", jobName, suite.ConfigFile, err)
				}
			case suite.Configs != "":
				if err := json.Unmarshal([]byte(suite.Configs), &cfgs); err != nil {
					t.Fatalf("%s (%s): %v", jobName, suite.Name, err)
				}
			}
			for _, cfg := range cfgs {
				norm := strings.TrimPrefix(cfg.Package, "./")
				norm = strings.TrimSuffix(norm, "/...")
				norm = strings.TrimSuffix(norm, "/.")
				probe := norm + "/probe.go"
				outputs, raw, err := runScopeScript(t, "--file", probe)
				if err != nil {
					t.Fatalf("classify %s failed: %v\n%s", probe, err, raw)
				}
				if outputs["run_"+expectedUnit] != "true" {
					t.Errorf("job %s suite %q package %s routed to %q, expected unit %q",
						jobName, suite.Name, cfg.Package, outputs["selected_units"], expectedUnit)
				}
			}
		}
	}
	if totalSuites != 25 {
		t.Fatalf("expected 25 matrix suites across unit jobs, got %d", totalSuites)
	}
}
