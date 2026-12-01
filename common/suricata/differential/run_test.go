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
	require.NoError(t, os.WriteFile(rulesPath, []byte(`alert dns any any -> any any (dns.query; content:"www.github.com"; sid:9902001; rev:1;)`), 0o600))

	result := RunYaklang(rulesPath, pcapPath)
	require.Empty(t, result.Error)
	require.Equal(t, []Alert{{GID: 1, SID: 9902001, Rev: 1, Count: 2}}, result.Alerts)
}

func TestTrafficRuleAuditsOnReplay(t *testing.T) {
	for _, test := range []struct {
		fixture Case
		counts  map[int]int
	}{
		{dnsQuestionBuffersCase(), map[int]int{9907070: 2, 9907072: 1, 9907073: 1, 9907074: 1, 9907075: 1, 9907076: 1, 9907077: 1, 9907078: 1}},
		{httpRequestHeaderBuffersCase(), map[int]int{9907080: 1, 9907082: 1}},
		{httpURINormalizationAndProxyCase(), map[int]int{9907120: 1, 9907121: 1, 9907123: 1, 9907124: 1, 9907125: 1}},
		{httpHeaderOrderAndCookieCase(), map[int]int{9907130: 1, 9907131: 1, 9907133: 1, 9907134: 1}},
		{tlsJA3GreaseAndConnectCase(), map[int]int{9907140: 1, 9907141: 1, 9907142: 1}},
		{http2HPACKStickyBuffersCase(), map[int]int{
			9907150: 1, 9907151: 1, 9907152: 1, 9907153: 1, 9907154: 1, 9907155: 1,
			9907156: 1, 9907157: 1, 9907158: 1, 9907159: 1, 9907160: 1, 9907161: 1,
		}},
		{tlsCertValidityAndChainLenCase(), map[int]int{9907170: 1, 9907171: 1}},
		{flowMetricsPktsBytesAgeCase(), map[int]int{9907180: 1}},
		{thresholdBackoffAndIPv46AndSMTPCase(), map[int]int{9907190: 4, 9907195: 1, 9907200: 1, 9907201: 1}},
		{auditSyntaxAndProtocolSemanticsCase(), map[int]int{9907210: 1, 9907211: 1, 9907212: 1, 9907214: 1, 9907215: 1, 9907216: 1, 9907218: 1, 9907219: 1}},
		{byteOrientedRulesCase(), map[int]int{9907090: 2, 9907091: 2, 9907092: 1, 9907094: 1, 9907095: 1, 9907096: 1, 9907097: 2}},
		{backwardStreamWindowCase(), map[int]int{9907100: 1, 9907101: 1, 9907102: 1, 9907110: 1, 9907111: 1, 9907112: 1}},
	} {
		t.Run(test.fixture.Name, func(t *testing.T) {
			test.fixture.Engines = []Engine{EngineYaklang}
			result, err := runCase(context.Background(), t.TempDir(), test.fixture, Options{})
			require.NoError(t, err)
			require.Empty(t, result.Local.Error)
			require.Zero(t, result.Local.Stats.Capture.JoinMisses)
			counts := make(map[int]int, len(result.Local.Alerts))
			for _, alert := range result.Local.Alerts {
				counts[alert.SID] = alert.Count
			}
			require.Equal(t, test.counts, counts)
		})
	}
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
