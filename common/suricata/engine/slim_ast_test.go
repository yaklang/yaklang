package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
	"github.com/yaklang/yaklang/common/suricata/rule"
	"github.com/yaklang/yaklang/common/suricata/state"
)

func TestStatefulEngineSlimsRuntimeRuleASTWithoutMutatingCaller(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert tcp any any -> any 8081 (msg:"pure literal 1B+multi"; flow:established,to_server; content:"Z"; content:"ALPHA"; distance:0; within:16; classtype:trojan-activity; metadata:created_at 2026_01_01; sid:9920001; rev:3;)
alert tcp any any -> any 8081 (msg:"neg rel pcre"; flow:established,to_server; content:"HEAD"; content:!"FORBID"; distance:0; within:16; pcre:"/HEAD.*OK/"; sid:9920002; rev:2;)
alert http any any -> any any (msg:"http multi hdr"; flow:established,to_server; http.header_names; content:"X-Slim"; nocase; http.uri; content:"/slim-path"; sid:9920003; rev:1;)
alert tls any any -> any any (msg:"tls sni slim"; flow:established,to_server; tls.sni; content:"slim.example.test"; sid:9920004; rev:1;)
`)
	require.NoError(t, err)
	require.Len(t, rules, 4)

	origRaw0 := rules[0].Raw
	origSettingLen0 := len(rules[0].SettingMap)
	origContentLen0 := len(rules[0].ContentRuleConfig.ContentRules)
	origMetaLen0 := len(rules[0].Metadata)

	runScenario := func(retainFull bool) []Alert {
		var alerts []Alert
		eng, err := NewStatefulEngine(rules, Config{
			State:             state.DefaultConfig(),
			RetainFullRuleAST: retainFull,
			OnAlert: func(a Alert) {
				alerts = append(alerts, a)
			},
		})
		require.NoError(t, err)
		defer eng.Close()

		eng.snapshotMu.RLock()
		plans := eng.snapshot.plans
		eng.snapshotMu.RUnlock()
		if retainFull {
			require.Same(t, rules[0], plans[0].Rule)
		} else {
			require.NotSame(t, rules[0], plans[0].Rule)
			require.Empty(t, plans[0].Rule.Raw)
			require.Nil(t, plans[0].Rule.SettingMap)
			require.Nil(t, plans[0].Rule.Metadata)
			require.Nil(t, plans[0].Rule.Reference)
			require.Nil(t, plans[0].Rule.ContentRuleConfig.ContentRules)
			require.Equal(t, &emptyRuntimeContentRuleConfig, plans[0].Rule.ContentRuleConfig)
			// Matcher.Clone().matcher.Rule is indirectly exercised on alert emission & address/protocol checks.
		}

		// Caller's parsed rules must stay completely unmutated.
		require.Equal(t, origRaw0, rules[0].Raw)
		require.Equal(t, origSettingLen0, len(rules[0].SettingMap))
		require.Equal(t, origContentLen0, len(rules[0].ContentRuleConfig.ContentRules))
		require.Equal(t, origMetaLen0, len(rules[0].Metadata))

		adapter, err := NewPcapAdapter(64, func(ev InspectionEvent) { eng.Handle(ev) })
		require.NoError(t, err)
		analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
		require.NoError(t, err)

		base := time.Unix(1700100000, 0)
		// Flow 1: pure literal 1B + multi + PCRE.
		feedTCP(t, analyzer, base, 41001, 8081, 100, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(time.Millisecond), 8081, 41001, 200, 101, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(2*time.Millisecond), 41001, 8081, 101, 201, "ack", nil)
		feedTCP(t, analyzer, base.Add(3*time.Millisecond), 41001, 8081, 101, 201, "ack,psh", []byte("Z-ALPHA HEAD-mid-OK"))

		// Flow 2: HTTP header_names + uri.
		httpReq := []byte("GET /slim-path HTTP/1.1\r\nHost: example.com\r\nX-Slim: 1\r\n\r\n")
		feedTCP(t, analyzer, base.Add(10*time.Millisecond), 41002, 80, 100, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(11*time.Millisecond), 80, 41002, 200, 101, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(12*time.Millisecond), 41002, 80, 101, 201, "ack", nil)
		feedTCP(t, analyzer, base.Add(13*time.Millisecond), 41002, 80, 101, 201, "ack,psh", httpReq)

		// Flow 3: TLS SNI.
		tlsCH := buildTestTLSClientHelloSNI("slim.example.test")
		feedTCP(t, analyzer, base.Add(20*time.Millisecond), 41003, 443, 100, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(21*time.Millisecond), 443, 41003, 200, 101, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(22*time.Millisecond), 41003, 443, 101, 201, "ack", nil)
		feedTCP(t, analyzer, base.Add(23*time.Millisecond), 41003, 443, 101, 201, "ack,psh", tlsCH)

		require.NoError(t, analyzer.Close())
		return alerts
	}

	slimAlerts := runScenario(false)
	fullAlerts := runScenario(true)

	require.Len(t, slimAlerts, 4)
	require.Len(t, fullAlerts, 4)
	for i := range slimAlerts {
		require.Equal(t, fullAlerts[i].Rule.Sid, slimAlerts[i].Rule.Sid)
		require.Equal(t, fullAlerts[i].Rule.Gid, slimAlerts[i].Rule.Gid)
		require.Equal(t, fullAlerts[i].Rule.Rev, slimAlerts[i].Rule.Rev)
		require.Equal(t, fullAlerts[i].Rule.Message, slimAlerts[i].Rule.Message)
		require.Equal(t, fullAlerts[i].Rule.ClassType, slimAlerts[i].Rule.ClassType)
		require.Equal(t, fullAlerts[i].Rule.Action, slimAlerts[i].Rule.Action)
		require.Equal(t, fullAlerts[i].Rule.Protocol, slimAlerts[i].Rule.Protocol)
	}

	// Verify Reload also applies runtime AST slimming and evaluates updated rules cleanly.
	eng, err := NewStatefulEngine(rules, Config{State: state.DefaultConfig()})
	require.NoError(t, err)
	defer eng.Close()

	reloadedRules, err := rule.ParseStrictRule(`
alert tcp any any -> any 8082 (msg:"reloaded slim"; flow:established,to_server; content:"RELOAD_OK"; sid:9920010; rev:1;)
`)
	require.NoError(t, err)
	require.NoError(t, eng.Reload(reloadedRules))

	eng.snapshotMu.RLock()
	require.Len(t, eng.snapshot.plans, 1)
	require.NotSame(t, reloadedRules[0], eng.snapshot.plans[0].Rule)
	require.Nil(t, eng.snapshot.plans[0].Rule.ContentRuleConfig.ContentRules)
	require.Equal(t, "RELOAD_OK", string(reloadedRules[0].ContentRuleConfig.ContentRules[0].Content))
	eng.snapshotMu.RUnlock()
}
