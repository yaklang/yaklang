package engine

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
	"github.com/yaklang/yaklang/common/suricata/rule"
	"github.com/yaklang/yaklang/common/suricata/state"
)

func TestLateEventCannotReviveClosedGeneration(t *testing.T) {
	engine, err := NewStatefulEngine(nil, Config{State: state.DefaultConfig()})
	require.NoError(t, err)
	defer engine.Close()
	flow := testFlowSnapshot(1)
	engine.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow})
	engine.Handle(InspectionEvent{View: ViewFlowClosed, Flow: flow})
	result := engine.Handle(InspectionEvent{View: ViewStream, Flow: flow, Direction: 0, Payload: []byte("late")})
	require.Len(t, result.Diagnostics, 1)
	require.Equal(t, "flow-unavailable", result.Diagnostics[0].Kind)
	require.Zero(t, engine.Stats().ActiveFlows)
}

func TestLatePacketKeepsStatelessInspectionAfterFlowClose(t *testing.T) {
	packetRule := &rule.Rule{
		Action: "alert", Protocol: "tcp-pkt", Direction: "->", Sid: 1702,
		SourceAddress: &rule.AddressRule{Any: true}, DestinationAddress: &rule.AddressRule{Any: true},
		SourcePort: &rule.PortRule{Any: true}, DestinationPort: &rule.PortRule{Any: true},
		SettingMap:        map[string]string{"dsize": "0"},
		ContentRuleConfig: &rule.ContentRuleConfig{},
	}
	flowRule := *packetRule
	flowRule.Sid++
	flowRule.ContentRuleConfig = &rule.ContentRuleConfig{Flow: &rule.FlowRule{Established: true}}
	engine, err := NewStatefulEngine([]*rule.Rule{packetRule, &flowRule}, Config{State: state.DefaultConfig()})
	require.NoError(t, err)
	defer engine.Close()
	flow := testFlowSnapshot(6)
	engine.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow})
	engine.Handle(InspectionEvent{View: ViewFlowClosed, Flow: flow})
	packet := gopacket.NewPacket(serializeTCP(t, 47000, 80, 101, 201, "ack", nil), layers.LayerTypeEthernet, gopacket.Default)
	result := engine.Handle(InspectionEvent{
		View: ViewNormalizedPacket, Flow: flow, Packet: packet, References: []pcaputil.PacketReference{packetRef(3)},
	})
	require.Len(t, result.Alerts, 1)
	require.Equal(t, packetRule.Sid, result.Alerts[0].Rule.Sid)
	require.Equal(t, []pcaputil.PacketReference{packetRef(3)}, result.Alerts[0].References)
	require.Len(t, result.Diagnostics, 1)
	require.Equal(t, "flow-unavailable", result.Diagnostics[0].Kind)
	require.Zero(t, engine.Stats().ActiveFlows)
}

func TestTCPDSizeUsesPacketViewWithPayloadChecks(t *testing.T) {
	current := &rule.Rule{
		Action: "alert", Protocol: "tcp", Direction: "->", Sid: 1704,
		SourceAddress: &rule.AddressRule{Any: true}, DestinationAddress: &rule.AddressRule{Any: true},
		SourcePort: &rule.PortRule{Any: true}, DestinationPort: &rule.PortRule{Any: true},
		ContentRuleConfig: &rule.ContentRuleConfig{
			ContentRules: []*rule.ContentRule{{DSize: "2", IsDataAt: "2"}},
		},
	}
	plan, err := CompileStatefulRule(current)
	require.NoError(t, err)
	require.True(t, plan.acceptsPacket)
	require.False(t, plan.acceptsStream)

	current.ContentRuleConfig.Flow = &rule.FlowRule{OnlyStream: true}
	_, err = CompileStatefulRule(current)
	require.ErrorContains(t, err, "dsize")
}

func TestTCPDepthChecksPacketsAndReassembly(t *testing.T) {
	depth := 2
	current := &rule.Rule{
		Action: "alert", Protocol: "tcp", Direction: "->", Sid: 1705,
		SourceAddress: &rule.AddressRule{Any: true}, DestinationAddress: &rule.AddressRule{Any: true},
		SourcePort: &rule.PortRule{Any: true}, DestinationPort: &rule.PortRule{Any: true},
		ContentRuleConfig: &rule.ContentRuleConfig{
			ContentRules: []*rule.ContentRule{{Content: []byte{1, 2}, Depth: &depth}},
		},
	}
	engine, err := NewStatefulEngine([]*rule.Rule{current}, Config{State: state.DefaultConfig()})
	require.NoError(t, err)
	defer engine.Close()

	inspect := func(flow FlowSnapshot, seq uint32, payload []byte) (Result, Result) {
		raw := serializeTCP(t, 47000, 80, seq, 1, "ack,psh", payload)
		event := InspectionEvent{
			View: ViewNormalizedPacket, Flow: flow, Packet: gopacket.NewPacket(raw, layers.LayerTypeEthernet, gopacket.Default),
		}
		packet := engine.Handle(event)
		event.View, event.Payload = ViewStream, payload
		return packet, engine.Handle(event)
	}

	flow := testFlowSnapshot(7)
	inspect(flow, 1, []byte{0, 0})
	packet, stream := inspect(flow, 3, []byte{1, 2})
	require.Len(t, packet.Alerts, 1)
	require.Empty(t, stream.Alerts)

	flow = testFlowSnapshot(8)
	inspect(flow, 1, []byte{1})
	packet, stream = inspect(flow, 2, []byte{2})
	require.Empty(t, packet.Alerts)
	require.Len(t, stream.Alerts, 1)

	flow = testFlowSnapshot(9)
	packet, stream = inspect(flow, 1, []byte{1, 2})
	require.Len(t, packet.Alerts, 1)
	require.Empty(t, stream.Alerts)
}

func TestHandshakeRejectsWrongACKAndSurvivesSYNRetransmit(t *testing.T) {
	flow := &flowRuntime{streamCursor: make(map[ruleDirection]int)}
	flow.observeTCP(0, tcpLayer(100, 0, true, false, false))
	flow.observeTCP(1, tcpLayer(200, 999, true, true, false))
	flow.observeTCP(0, tcpLayer(101, 201, false, true, false))
	require.False(t, flow.established)
	flow.observeTCP(1, tcpLayer(200, 101, true, true, false))
	flow.observeTCP(0, tcpLayer(101, 201, false, true, false))
	require.True(t, flow.established)
	flow.observeTCP(0, tcpLayer(100, 0, true, false, false))
	require.True(t, flow.established)
}

func TestStreamEvidenceCursorDoesNotReplayOldMultiContent(t *testing.T) {
	rules, err := rule.ParseStrictRule(`alert tcp any any -> any any (flow:established,only_stream; content:"A"; content:"B"; distance:0; sid:1701;)`)
	require.NoError(t, err)
	engine, err := NewStatefulEngine(rules, Config{State: state.DefaultConfig()})
	require.NoError(t, err)
	defer engine.Close()
	flow := testFlowSnapshot(2)
	runtime := engine.flow(flow.Key, true)
	runtime.established = true
	packet := buildTCPPacketForBenchmark(t)
	first := engine.Handle(InspectionEvent{View: ViewStream, Timestamp: time.Unix(1, 0), Flow: flow, Direction: 0, Packet: packet, Payload: []byte("AB")})
	require.Len(t, first.Alerts, 1)
	second := engine.Handle(InspectionEvent{View: ViewStream, Timestamp: time.Unix(2, 0), Flow: flow, Direction: 0, Packet: packet, Payload: []byte("A")})
	require.Empty(t, second.Alerts)
}

func TestGlobalStreamBudgetAndFlowCapacity(t *testing.T) {
	engine, err := NewStatefulEngine(nil, Config{MaxFlows: 1, MaxStreamBytes: 16, MaxTotalStreamBytes: 4, State: state.DefaultConfig()})
	require.NoError(t, err)
	defer engine.Close()
	flow1, flow2 := testFlowSnapshot(3), testFlowSnapshot(4)
	engine.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow1})
	result := engine.Handle(InspectionEvent{View: ViewStream, Flow: flow1, Direction: 0, Payload: []byte("12345")})
	require.Len(t, result.Diagnostics, 1)
	require.Equal(t, "stream-global-limit", result.Diagnostics[0].Kind)
	engine.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow2})
	result = engine.Handle(InspectionEvent{View: ViewStream, Flow: flow2, Direction: 0, Payload: []byte("x")})
	require.Len(t, result.Diagnostics, 1)
	require.Equal(t, "flow-unavailable", result.Diagnostics[0].Kind)
}

func TestStreamLimitReleasesOnlyTheAffectedDirection(t *testing.T) {
	engine, err := NewStatefulEngine(nil, Config{MaxStreamBytes: 4, MaxTotalStreamBytes: 8})
	require.NoError(t, err)
	defer engine.Close()
	flow := testFlowSnapshot(10)
	engine.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow})

	engine.Handle(InspectionEvent{View: ViewStream, Flow: flow, Direction: 1, Payload: []byte{1, 2, 3}})
	engine.Handle(InspectionEvent{View: ViewStream, Flow: flow, Direction: 0, Payload: []byte{4, 5, 6, 7}})
	limited := engine.Handle(InspectionEvent{View: ViewStream, Flow: flow, Direction: 0, Payload: []byte{8}})
	require.Len(t, limited.Diagnostics, 1)
	require.Equal(t, "stream-limit", limited.Diagnostics[0].Kind)

	engine.Handle(InspectionEvent{View: ViewStream, Flow: flow, Direction: 0, Payload: []byte{9, 10}})
	engine.Handle(InspectionEvent{View: ViewStream, Flow: flow, Direction: 1, Payload: []byte{11}})
	runtime := engine.flow(flow.Key, false)
	require.Empty(t, runtime.stream[0])
	require.Equal(t, []byte{1, 2, 3, 11}, runtime.stream[1])
	require.EqualValues(t, 4, engine.streamBytes)
	engine.Handle(InspectionEvent{View: ViewFlowClosed, Flow: flow})
	require.Zero(t, engine.streamBytes)
}

func TestAdapterJoinOrderCompactsAfterSuccessfulJoins(t *testing.T) {
	adapter, err := NewPcapAdapter(4, func(InspectionEvent) {})
	require.NoError(t, err)
	for number := uint64(1); number <= 100; number++ {
		ref := packetRef(number)
		adapter.remember(ref, packetSnapshot{data: []byte{1}})
		_, ok := adapter.take(ref)
		require.True(t, ok)
	}
	adapter.joinMu.Lock()
	defer adapter.joinMu.Unlock()
	require.LessOrEqual(t, len(adapter.joinOrder), adapter.maxJoin*2)
}

func TestDuplicateStatefulRuleIdentityRejected(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert tcp any any -> any any (sid:1801;)
alert tcp any any -> any any (sid:1801;)
`)
	require.NoError(t, err)
	_, err = NewStatefulEngine(rules, Config{State: state.DefaultConfig()})
	require.ErrorContains(t, err, "duplicate")
}

func TestConcurrentCloseAndStreamDoesNotDeadlock(t *testing.T) {
	engine, err := NewStatefulEngine(nil, Config{State: state.DefaultConfig()})
	require.NoError(t, err)
	defer engine.Close()
	flow := testFlowSnapshot(5)
	engine.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			engine.Handle(InspectionEvent{View: ViewStream, Flow: flow, Direction: 0, Payload: []byte("x")})
		}
	}()
	go func() {
		defer wg.Done()
		engine.Handle(InspectionEvent{View: ViewFlowClosed, Flow: flow})
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("concurrent close and stream deadlocked")
	}
}

func TestUDPCleanupDoesNotWaitForTCPFlow(t *testing.T) {
	engine, err := NewStatefulEngine(nil, Config{})
	require.NoError(t, err)
	defer engine.Close()
	flow := engine.flow(testFlowSnapshot(11).Key, true)
	flow.mu.Lock()
	defer flow.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		engine.cleanupUDPFlows(time.Unix(1, 0))
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("UDP cleanup waited for a TCP flow lock")
	}
}

func testFlowSnapshot(generation uint64) FlowSnapshot {
	return FlowSnapshot{Key: FlowKey{Generation: generation}}
}

func packetRef(number uint64) pcaputil.PacketReference {
	return pcaputil.PacketReference{Number: number}
}

func tcpLayer(seq, ack uint32, syn, ackFlag, rst bool) *layers.TCP {
	return &layers.TCP{Seq: seq, Ack: ack, SYN: syn, ACK: ackFlag, RST: rst}
}

func TestCallbacksDoNotDeadlockOnReentry(t *testing.T) {
	rules, err := rule.ParseStrictRule(`alert tcp-pkt any any -> any any (sid:9915100; rev:1;)`)
	require.NoError(t, err)
	packet := buildTCPPacketForBenchmark(t)

	runWithin := func(name string, fn func()) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			fn()
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s deadlocked inside callback", name)
		}
	}

	t.Run("close-in-alert", func(t *testing.T) {
		var eng *StatefulEngine
		var callbacks atomic.Int32
		eng, err := NewStatefulEngine(rules, Config{
			OnAlert: func(Alert) {
				callbacks.Add(1)
				require.NoError(t, eng.Close())
			},
		})
		require.NoError(t, err)
		defer eng.Close()
		flow := testFlowSnapshot(101)
		eng.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow})
		runWithin("close-in-alert", func() {
			res := eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: time.Unix(1, 0), Flow: flow, Packet: packet})
			require.Len(t, res.Alerts, 1)
			require.Empty(t, res.Diagnostics)
		})
		require.Equal(t, int32(1), callbacks.Load())
		require.Equal(t, uint64(1), eng.Stats().Alerts)
	})

	t.Run("reload-in-alert", func(t *testing.T) {
		var eng *StatefulEngine
		var callbacks atomic.Int32
		eng, err := NewStatefulEngine(rules, Config{
			OnAlert: func(Alert) {
				callbacks.Add(1)
				require.NoError(t, eng.Reload(nil))
			},
		})
		require.NoError(t, err)
		defer eng.Close()
		flow := testFlowSnapshot(102)
		eng.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow})
		runWithin("reload-in-alert", func() {
			res := eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: time.Unix(1, 0), Flow: flow, Packet: packet})
			require.Len(t, res.Alerts, 1)
		})
		require.Equal(t, int32(1), callbacks.Load())
		require.Equal(t, uint64(1), eng.Stats().Alerts)
		require.Equal(t, uint64(1), eng.Stats().Prefilter.Reloads)
		require.Zero(t, eng.Stats().Prefilter.ActiveRules)
	})

	t.Run("retire-in-diagnostic", func(t *testing.T) {
		var eng *StatefulEngine
		var callbacks atomic.Int32
		flow := testFlowSnapshot(103)
		eng, err := NewStatefulEngine(rules, Config{
			OnDiagnostic: func(Diagnostic) {
				callbacks.Add(1)
				eng.Handle(InspectionEvent{View: ViewFlowClosed, Flow: flow})
			},
		})
		require.NoError(t, err)
		defer eng.Close()
		eng.Handle(InspectionEvent{View: ViewFlowCreated, Flow: flow})
		runWithin("retire-in-diagnostic", func() {
			res := eng.Handle(InspectionEvent{View: ViewStream, Direction: 2, Flow: flow})
			require.Len(t, res.Diagnostics, 1)
			require.Equal(t, "invalid-direction", res.Diagnostics[0].Kind)
		})
		require.Equal(t, int32(1), callbacks.Load())
		require.Equal(t, uint64(1), eng.Stats().Diagnostics)
		require.Zero(t, eng.Stats().ActiveFlows)
	})
}

func TestUDPFlowCapacityExhaustionFailsClosed(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert udp any any -> any any (dsize:>0; sid:9915101; rev:1;)
alert udp any any -> any any (flow:established; dsize:>0; sid:9915102; rev:1;)
alert udp any any -> any any (flow:to_client; dsize:>0; sid:9915103; rev:1;)
`)
	require.NoError(t, err)
	var mu sync.Mutex
	var alertSIDs []int
	var diagKinds []string
	eng, err := NewStatefulEngine(rules, Config{
		MaxFlows: 1,
		OnAlert: func(a Alert) {
			mu.Lock()
			alertSIDs = append(alertSIDs, a.Rule.Sid)
			mu.Unlock()
		},
		OnDiagnostic: func(d Diagnostic) {
			mu.Lock()
			diagKinds = append(diagKinds, d.Kind)
			mu.Unlock()
		},
	})
	require.NoError(t, err)
	defer eng.Close()

	// Fill the single flow table slot before feeding a UDP packet.
	eng.Handle(InspectionEvent{View: ViewFlowCreated, Flow: testFlowSnapshot(1)})
	raw := serializeUDP(t, "192.0.2.50", "192.0.2.51", 45000, 4545, gopacket.Payload([]byte("PRESSURE-CONTROL")))
	pkt := gopacket.NewPacket(raw, layers.LayerTypeEthernet, gopacket.Default)
	res := eng.Handle(InspectionEvent{
		View:       ViewNormalizedPacket,
		Timestamp:  time.Unix(1, 0),
		Packet:     pkt,
		References: []pcaputil.PacketReference{packetRef(1)},
	})
	require.Len(t, res.Alerts, 1)
	require.Equal(t, 9915101, res.Alerts[0].Rule.Sid)
	require.Len(t, res.Diagnostics, 1)
	require.Equal(t, "flow-unavailable", res.Diagnostics[0].Kind)

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []int{9915101}, alertSIDs)
	require.Equal(t, []string{"flow-unavailable"}, diagKinds)
	require.Equal(t, uint64(1), eng.Stats().Alerts)
}

func TestCoalescedAndSplitHTTPTransactions(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert http any any -> any any (flow:established,to_server; http.uri; content:"/ready-a"; startswith; bsize:8; sid:9915001; rev:1;)
alert http any any -> any any (flow:established,to_server; http.uri; content:"/ready-b"; startswith; bsize:8; sid:9915002; rev:1;)
alert http any any -> any any (flow:established,to_server; http.method; content:"GET"; bsize:3; sid:9915003; rev:1;)
alert http any any -> any any (flow:established,to_client; http.stat_code; content:"200"; bsize:3; sid:9915004; rev:1;)
alert http any any -> any any (flow:established,to_client; http.stat_code; content:"204"; bsize:3; sid:9915005; rev:1;)
alert http any any -> any any (flow:established,to_server; http.user_agent; content:!"DifferentClient"; sid:9915006; rev:1;)
alert tcp any any -> any any (flow:established,to_server,only_stream; content:"Host: example.test"; sid:9915090; rev:1;)
`)
	require.NoError(t, err)

	req1 := []byte("GET /ready-a HTTP/1.1\r\nHost: example.test\r\nUser-Agent: AuditClient\r\n\r\n")
	req2 := []byte("GET /ready-b HTTP/1.1\r\nHost: example.test\r\n\r\n")
	resp1 := []byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
	resp2 := []byte("HTTP/1.1 204 No Content\r\n\r\n")

	for _, disablePrefilter := range []bool{false, true} {
		for _, split := range []bool{false, true} {
			name := "coalesced"
			if split {
				name = "split-coalesced"
			}
			if disablePrefilter {
				name += "-linear"
			} else {
				name += "-prefilter"
			}
			t.Run(name, func(t *testing.T) {
				var mu sync.Mutex
				sidCounts := map[int]int{}
				eng, err := NewStatefulEngine(rules, Config{
					DisablePrefilter: disablePrefilter,
					OnAlert: func(a Alert) {
						mu.Lock()
						sidCounts[a.Rule.Sid]++
						mu.Unlock()
					},
				})
				require.NoError(t, err)
				defer eng.Close()

				adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
				require.NoError(t, err)
				analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
				require.NoError(t, err)

				base := time.Unix(1700020000, 0)
				cSeq, sSeq := uint32(11), uint32(21)
				feedTCP(t, analyzer, base, 45000, 8080, 10, 0, "syn", nil)
				feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 45000, 20, 11, "syn,ack", nil)
				feedTCP(t, analyzer, base.Add(2*time.Millisecond), 45000, 8080, 11, 21, "ack", nil)

				if split {
					part1 := req1[:21]
					part2 := append(append([]byte(nil), req1[21:]...), req2...)
					feedTCP(t, analyzer, base.Add(3*time.Millisecond), 45000, 8080, cSeq, sSeq, "ack,psh", part1)
					cSeq += uint32(len(part1))
					feedTCP(t, analyzer, base.Add(4*time.Millisecond), 45000, 8080, cSeq, sSeq, "ack,psh", part2)
					cSeq += uint32(len(part2))

					rPart1 := resp1[:12]
					rPart2 := append(append([]byte(nil), resp1[12:]...), resp2...)
					feedTCP(t, analyzer, base.Add(5*time.Millisecond), 8080, 45000, sSeq, cSeq, "ack,psh", rPart1)
					sSeq += uint32(len(rPart1))
					feedTCP(t, analyzer, base.Add(6*time.Millisecond), 8080, 45000, sSeq, cSeq, "ack,psh", rPart2)
					sSeq += uint32(len(rPart2))
				} else {
					reqs := append(append([]byte(nil), req1...), req2...)
					feedTCP(t, analyzer, base.Add(3*time.Millisecond), 45000, 8080, cSeq, sSeq, "ack,psh", reqs)
					cSeq += uint32(len(reqs))
					resps := append(append([]byte(nil), resp1...), resp2...)
					feedTCP(t, analyzer, base.Add(4*time.Millisecond), 8080, 45000, sSeq, cSeq, "ack,psh", resps)
					sSeq += uint32(len(resps))
				}
				feedTCP(t, analyzer, base.Add(7*time.Millisecond), 45000, 8080, cSeq, sSeq, "fin,ack", nil)
				require.NoError(t, analyzer.Close())

				mu.Lock()
				defer mu.Unlock()
				expected := map[int]int{
					9915001: 1,
					9915002: 1,
					9915003: 2,
					9915004: 1,
					9915005: 1,
					9915006: 1,
					9915090: 1,
				}
				require.Equal(t, expected, sidCounts)
			})
		}
	}
}

func TestConcurrentLifecycleReloadAndCloseRace(t *testing.T) {
	rules, err := rule.ParseStrictRule(`alert tcp-pkt any any -> any any (sid:9915100; rev:1;)`)
	require.NoError(t, err)
	packet := buildTCPPacketForBenchmark(t)
	var matches atomic.Uint64

	for round := 0; round < 16; round++ {
		eng, err := NewStatefulEngine(rules, Config{
			OnAlert: func(Alert) { matches.Add(1) },
		})
		require.NoError(t, err)
		var group sync.WaitGroup
		for n := 0; n < 4; n++ {
			group.Add(1)
			go func(generation uint64) {
				defer group.Done()
				f := testFlowSnapshot(generation)
				eng.Handle(InspectionEvent{View: ViewFlowCreated, Flow: f})
				for j := 0; j < 32; j++ {
					r := eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Flow: f, Packet: packet})
					require.Len(t, r.Alerts, 1)
					require.Empty(t, r.Diagnostics)
				}
				eng.Handle(InspectionEvent{View: ViewFlowClosed, Flow: f})
			}(uint64(n + 1))
		}
		group.Add(1)
		go func() {
			defer group.Done()
			for j := 0; j < 4; j++ {
				require.NoError(t, eng.Reload(rules))
			}
		}()
		group.Wait()
		require.Zero(t, eng.Stats().ActiveFlows)
		require.NoError(t, eng.Close())
	}
	require.Equal(t, uint64(16*4*32), matches.Load())
}
