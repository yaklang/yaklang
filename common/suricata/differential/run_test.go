package differential

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/internal/trafficfixture"
)

func TestRelativeContentOnReplay(t *testing.T) {
	wantSIDs := []int{9901020, 0, 0, 9901023, 9901024, 9901025, 9901026}
	cases := relativeContentCases()
	require.Len(t, cases, len(wantSIDs))
	for i, test := range cases {
		t.Run(test.Name, func(t *testing.T) {
			test.Engines = []Engine{EngineYaklang}
			result, err := runCase(context.Background(), t.TempDir(), test, Options{})
			require.NoError(t, err)
			require.Empty(t, result.Local.Error)
			require.Zero(t, result.Local.Stats.Capture.JoinMisses)
			require.Equal(t, 1, result.Local.RuleStats.Loaded)
			if wantSIDs[i] == 0 {
				require.Empty(t, result.Local.Alerts)
				return
			}
			require.Equal(t, []Alert{{GID: 1, SID: wantSIDs[i], Rev: 1, Count: 1, Msg: test.Name}}, result.Local.Alerts)
		})
	}
}

func TestYaklangDNSQueryCountOnPinnedCapture(t *testing.T) {
	const fixture = "../../bin-parser/testdata/protocol-corpus/captures/ndpi/ndpi-dns.pcap"
	pcapPath, err := trafficfixture.Materialize(fixture, t.TempDir())
	require.NoError(t, err)

	rulesPath := filepath.Join(t.TempDir(), "dns.rules")
	require.NoError(t, os.WriteFile(rulesPath, []byte(`alert dns any any -> any any (dns.query.name; content:"www.github.com"; sid:9902001; rev:1;)`), 0o600))

	result := RunYaklang(rulesPath, pcapPath)
	require.Empty(t, result.Error)
	require.Equal(t, []Alert{{GID: 1, SID: 9902001, Rev: 1, Count: 2}}, result.Alerts)
}

func TestCompareResults(t *testing.T) {
	results := []Result{
		{Engine: EngineYaklang, Alerts: []Alert{{GID: 1, SID: 10, Rev: 1, Count: 2}, {GID: 1, SID: 11, Rev: 1, Count: 1}}},
		{Engine: EngineSuricata, Alerts: []Alert{{GID: 1, SID: 10, Rev: 1, Count: 1}, {GID: 1, SID: 12, Rev: 1, Count: 1}}},
	}
	comparison := compareResults(results)
	require.False(t, comparison.Equal)
	require.Equal(t, []AlertIdentity{{GID: 1, SID: 11, Rev: 1}}, comparison.LocalOnly)
	require.Equal(t, []AlertIdentity{{GID: 1, SID: 12, Rev: 1}}, comparison.ReferenceOnly)
	require.Equal(t, []CountMismatch{{Engine: EngineSuricata, Identity: AlertIdentity{GID: 1, SID: 10, Rev: 1}, Local: 2, Reference: 1}}, comparison.CountMismatch)
}

func TestCompareResultsReportsRunnerFailure(t *testing.T) {
	comparison := compareResults([]Result{
		{Engine: EngineYaklang},
		{Engine: EngineSnort, Error: "failed"},
	})
	require.False(t, comparison.Equal)
	require.Equal(t, "failed", comparison.Failures[EngineSnort])
}

func TestCompareResultsRejectsDifferentRuleLoadCounts(t *testing.T) {
	comparison := compareResults([]Result{
		{Engine: EngineYaklang, RuleStats: &RuleStats{Loaded: 2}},
		{Engine: EngineSuricata, RuleStats: &RuleStats{Loaded: 1}},
	})
	require.False(t, comparison.Equal)
	require.Equal(t, "rule load count differs: local=2 reference=1", comparison.Failures[EngineSuricata])
}
