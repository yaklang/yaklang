package engine

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net"
	"runtime"
	"strings"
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
	"golang.org/x/net/http2/hpack"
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
	require.EqualValues(t, 4, engine.streamBytes.Load())
	engine.Handle(InspectionEvent{View: ViewFlowClosed, Flow: flow})
	require.Zero(t, engine.streamBytes.Load())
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
	totalOrder := 0
	for i := range adapter.joinShards {
		sh := &adapter.joinShards[i]
		sh.mu.Lock()
		totalOrder += len(sh.order)
		sh.mu.Unlock()
	}
	require.LessOrEqual(t, totalOrder, adapter.maxJoin*2)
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

func TestTCPFinPiggybackHalfCloseAndOutOfWindowRST(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert http any any -> any any (flow:established,to_server; http.method; content:"GET"; sid:9915201; rev:1;)
alert http any any -> any any (flow:established,to_client; http.stat_code; content:"200"; sid:9915202; rev:1;)
`)
	require.NoError(t, err)

	runFlow := func(t *testing.T, mode string) map[int]int {
		t.Helper()
		var mu sync.Mutex
		counts := map[int]int{}
		eng, err := NewStatefulEngine(rules, Config{
			OnAlert: func(a Alert) {
				mu.Lock()
				counts[a.Rule.Sid]++
				mu.Unlock()
			},
		})
		require.NoError(t, err)
		defer eng.Close()

		adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
		require.NoError(t, err)
		analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
		require.NoError(t, err)

		base := time.Unix(1700030000, 0)
		cSeq, sSeq := uint32(101), uint32(201)
		feedTCP(t, analyzer, base, 46000, 8080, 100, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 46000, 200, 101, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46000, 8080, cSeq, sSeq, "ack", nil)

		req := []byte("GET /" + mode + " HTTP/1.1\r\nHost: x\r\n\r\n")
		resp := []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
		switch mode {
		case "fin-piggyback":
			feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46000, 8080, cSeq, sSeq, "ack,psh,fin", req)
			cSeq += uint32(len(req)) + 1
			feedTCP(t, analyzer, base.Add(4*time.Millisecond), 8080, 46000, sSeq, cSeq, "ack,psh,fin", resp)
			sSeq += uint32(len(resp)) + 1
			feedTCP(t, analyzer, base.Add(5*time.Millisecond), 46000, 8080, cSeq, sSeq, "ack", nil)
		case "half-close":
			feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46000, 8080, cSeq, sSeq, "ack,psh", req)
			cSeq += uint32(len(req))
			feedTCP(t, analyzer, base.Add(4*time.Millisecond), 46000, 8080, cSeq, sSeq, "fin,ack", nil)
			cSeq++
			feedTCP(t, analyzer, base.Add(5*time.Millisecond), 8080, 46000, sSeq, cSeq, "ack,psh,fin", resp)
		case "out-of-window-rst":
			rstRaw := serializeTCP(t, 46000, 8080, cSeq+500000, 0, "rst", nil)
			_ = analyzer.Feed(rstRaw, gopacket.CaptureInfo{Timestamp: base.Add(3 * time.Millisecond), CaptureLength: len(rstRaw), Length: len(rstRaw)}, layers.LinkTypeEthernet)
			feedTCP(t, analyzer, base.Add(4*time.Millisecond), 46000, 8080, cSeq, sSeq, "ack,psh", req)
			cSeq += uint32(len(req))
			feedTCP(t, analyzer, base.Add(5*time.Millisecond), 8080, 46000, sSeq, cSeq, "ack,psh", resp)
		default:
			t.Fatalf("unknown mode %s", mode)
		}
		closeErr := analyzer.Close()
		if mode == "out-of-window-rst" {
			if closeErr != nil {
				require.ErrorContains(t, closeErr, "TCP RST does not match")
			}
		} else {
			require.NoError(t, closeErr)
		}

		mu.Lock()
		defer mu.Unlock()
		return counts
	}

	for _, mode := range []string{"fin-piggyback", "half-close", "out-of-window-rst"} {
		t.Run(mode, func(t *testing.T) {
			counts := runFlow(t, mode)
			require.Equal(t, map[int]int{9915201: 1, 9915202: 1}, counts)
		})
	}
}

func TestUDPScanFloodEvictsUnestablishedBeforeStarvingTCP(t *testing.T) {
	rules, err := rule.ParseStrictRule(`alert http any any -> any any (flow:established,to_server; http.uri; content:"/after-udp-flood"; sid:9915210; rev:1;)`)
	require.NoError(t, err)

	var matches atomic.Int32
	eng, err := NewStatefulEngine(rules, Config{
		MaxFlows: 8,
		State:    state.Config{MaxFlows: 8},
		OnAlert:  func(Alert) { matches.Add(1) },
	})
	require.NoError(t, err)
	defer eng.Close()

	adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
	require.NoError(t, err)
	analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
	require.NoError(t, err)

	base := time.Unix(1700031000, 0)
	for i := 0; i < 32; i++ {
		raw := serializeUDP(t, "10.0.0.10", "10.0.0.20", uint16(20000+i), 5353, gopacket.Payload([]byte("scan")))
		ts := base.Add(time.Duration(i) * time.Millisecond)
		require.NoError(t, analyzer.Feed(raw, gopacket.CaptureInfo{Timestamp: ts, CaptureLength: len(raw), Length: len(raw)}, layers.LinkTypeEthernet))
	}

	tBase := base.Add(100 * time.Millisecond)
	req := []byte("GET /after-udp-flood HTTP/1.1\r\nHost: x\r\n\r\n")
	feedTCP(t, analyzer, tBase, 46100, 8080, 10, 0, "syn", nil)
	feedTCP(t, analyzer, tBase.Add(time.Millisecond), 8080, 46100, 20, 11, "syn,ack", nil)
	feedTCP(t, analyzer, tBase.Add(2*time.Millisecond), 46100, 8080, 11, 21, "ack", nil)
	feedTCP(t, analyzer, tBase.Add(3*time.Millisecond), 46100, 8080, 11, 21, "ack,psh", req)
	require.NoError(t, analyzer.Close())

	require.Equal(t, int32(1), matches.Load())
}

func TestHTTPFramingHead1xxSmugglingCloseEOFAndCompaction(t *testing.T) {
	t.Run("head-1xx-and-bare-lf-cl-te", func(t *testing.T) {
		rules, err := rule.ParseStrictRule(`
alert http any any -> any any (flow:established,to_server; http.uri; content:"/second"; sid:9915220; rev:1;)
alert http any any -> any any (flow:established,to_client; http.stat_code; content:"100"; sid:9915221; rev:1;)
alert http any any -> any any (flow:established,to_client; http.stat_code; content:"200"; sid:9915222; rev:1;)
alert http any any -> any any (flow:established,to_server; http.uri; content:"/smuggled-lf"; sid:9915223; rev:1;)
`)
		require.NoError(t, err)

		for _, disablePrefilter := range []bool{false, true} {
			name := "prefilter"
			if disablePrefilter {
				name = "linear"
			}
			t.Run(name, func(t *testing.T) {
				var mu sync.Mutex
				counts := map[int]int{}
				eng, err := NewStatefulEngine(rules, Config{
					DisablePrefilter: disablePrefilter,
					OnAlert: func(a Alert) {
						mu.Lock()
						counts[a.Rule.Sid]++
						mu.Unlock()
					},
				})
				require.NoError(t, err)
				defer eng.Close()

				adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
				require.NoError(t, err)
				analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
				require.NoError(t, err)

				base := time.Unix(1700032000, 0)
				cSeq, sSeq := uint32(11), uint32(21)
				feedTCP(t, analyzer, base, 46200, 8080, 10, 0, "syn", nil)
				feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 46200, 20, 11, "syn,ack", nil)
				feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46200, 8080, cSeq, sSeq, "ack", nil)

				reqs := []byte("HEAD /probe HTTP/1.1\r\nHost: x\r\n\r\nGET /second HTTP/1.1\r\nHost: x\r\n\r\nPOST /lf-clte HTTP/1.1\nHost: x\nContent-Length: 4\nTransfer-Encoding: chunked\n\n0\n\nGET /smuggled-lf HTTP/1.1\nHost: x\n\n")
				resps := []byte("HTTP/1.1 200 OK\r\nContent-Length: 99999\r\n\r\nHTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
				feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46200, 8080, cSeq, sSeq, "ack,psh", reqs)
				cSeq += uint32(len(reqs))
				feedTCP(t, analyzer, base.Add(4*time.Millisecond), 8080, 46200, sSeq, cSeq, "ack,psh", resps)
				require.NoError(t, analyzer.Close())

				mu.Lock()
				defer mu.Unlock()
				require.Equal(t, map[int]int{
					9915220: 1,
					9915221: 1,
					9915222: 2,
					9915223: 1,
				}, counts)
			})
		}
	})

	t.Run("close-delimited-eof-vs-truncated", func(t *testing.T) {
		rules, err := rule.ParseStrictRule(`
alert http any any -> any any (flow:established,to_client; http.response_body; content:"eof-secret-token"; sid:9915224; rev:1;)
alert http any any -> any any (flow:established,to_client; http.stat_code; content:"200"; sid:9915225; rev:1;)
`)
		require.NoError(t, err)

		var mu sync.Mutex
		counts := map[int]int{}
		eng, err := NewStatefulEngine(rules, Config{
			OnAlert: func(a Alert) {
				mu.Lock()
				counts[a.Rule.Sid]++
				mu.Unlock()
			},
		})
		require.NoError(t, err)
		defer eng.Close()

		adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
		require.NoError(t, err)
		analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
		require.NoError(t, err)

		base := time.Unix(1700033000, 0)
		reqEOF := []byte("GET /eof HTTP/1.0\r\nHost: x\r\n\r\n")
		respEOF := []byte("HTTP/1.0 200 OK\r\nServer: legacy\r\n\r\neof-secret-token")
		feedTCP(t, analyzer, base, 46301, 8080, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 46301, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46301, 8080, 11, 21, "ack", nil)
		feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46301, 8080, 11, 21, "ack,psh", reqEOF)
		feedTCP(t, analyzer, base.Add(4*time.Millisecond), 8080, 46301, 21, uint32(11+len(reqEOF)), "ack,psh", respEOF)

		reqTrunc := []byte("GET /trunc HTTP/1.0\r\nHost: x\r\n\r\n")
		respTrunc := []byte("HTTP/1.0 200 OK\r\nServer: legacy\r\n")
		feedTCP(t, analyzer, base.Add(10*time.Millisecond), 46302, 8080, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(11*time.Millisecond), 8080, 46302, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(12*time.Millisecond), 46302, 8080, 11, 21, "ack", nil)
		feedTCP(t, analyzer, base.Add(13*time.Millisecond), 46302, 8080, 11, 21, "ack,psh", reqTrunc)
		feedTCP(t, analyzer, base.Add(14*time.Millisecond), 8080, 46302, 21, uint32(11+len(reqTrunc)), "ack,psh", respTrunc)
		require.NoError(t, analyzer.Close())

		mu.Lock()
		defer mu.Unlock()
		// libhtp finalizes a header block truncated by connection close
		// (SV http-close-headers), so the truncated response exposes
		// http.stat_code 200; its body rule must still not fire.
		require.Equal(t, map[int]int{9915224: 1, 9915225: 2}, counts)
	})

	t.Run("keepalive-compaction-beyond-max-stream-bytes", func(t *testing.T) {
		rules, err := rule.ParseStrictRule(`alert http any any -> any any (flow:established,to_server; http.uri; content:"/ka"; sid:9915226; rev:1;)`)
		require.NoError(t, err)

		var alerts, diags atomic.Int32
		eng, err := NewStatefulEngine(rules, Config{
			MaxStreamBytes:      2048,
			MaxTotalStreamBytes: 1 << 20,
			OnAlert:             func(Alert) { alerts.Add(1) },
			OnDiagnostic:        func(Diagnostic) { diags.Add(1) },
		})
		require.NoError(t, err)
		defer eng.Close()

		adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
		require.NoError(t, err)
		analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
		require.NoError(t, err)

		base := time.Unix(1700034000, 0)
		cSeq, sSeq := uint32(11), uint32(21)
		feedTCP(t, analyzer, base, 46400, 8080, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 46400, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46400, 8080, cSeq, sSeq, "ack", nil)

		pad := strings.Repeat("a", 300)
		for i := 0; i < 20; i++ {
			req := []byte(fmt.Sprintf("GET /ka/%02d HTTP/1.1\r\nHost: x\r\nX-Pad: %s\r\n\r\n", i, pad))
			feedTCP(t, analyzer, base.Add(time.Duration(3+i)*time.Millisecond), 46400, 8080, cSeq, sSeq, "ack,psh", req)
			cSeq += uint32(len(req))
		}
		require.NoError(t, analyzer.Close())

		require.Equal(t, int32(20), alerts.Load())
		require.Zero(t, diags.Load())
	})
}

func TestDNSOverTCPSplitAndPipelinedStream(t *testing.T) {
	rules, err := rule.ParseStrictRule(`alert dns any any -> any any (dns.query; content:"evil.example.test"; sid:9915301; rev:1;)`)
	require.NoError(t, err)

	serializeTCPDNS := func(id uint16, name string) []byte {
		dns := &layers.DNS{
			ID:        id,
			RD:        true,
			Questions: []layers.DNSQuestion{{Name: []byte(name), Type: layers.DNSTypeA, Class: layers.DNSClassIN}},
		}
		buf := gopacket.NewSerializeBuffer()
		require.NoError(t, gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true}, dns))
		msg := buf.Bytes()
		framed := make([]byte, 2+len(msg))
		binary.BigEndian.PutUint16(framed[:2], uint16(len(msg)))
		copy(framed[2:], msg)
		return framed
	}

	first := serializeTCPDNS(1, "safe.example.test")
	second := serializeTCPDNS(2, "evil.example.test")
	combined := append(append([]byte(nil), first...), second...)
	splitAt := 6

	for _, disablePrefilter := range []bool{false, true} {
		name := "prefilter"
		if disablePrefilter {
			name = "linear"
		}
		t.Run(name, func(t *testing.T) {
			var alerts atomic.Int32
			eng, err := NewStatefulEngine(rules, Config{
				DisablePrefilter: disablePrefilter,
				OnAlert:          func(Alert) { alerts.Add(1) },
			})
			require.NoError(t, err)
			defer eng.Close()

			adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
			require.NoError(t, err)
			analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
			require.NoError(t, err)

			base := time.Unix(1700035000, 0)
			cSeq, sSeq := uint32(11), uint32(21)
			feedTCP(t, analyzer, base, 46500, 53, 10, 0, "syn", nil)
			feedTCP(t, analyzer, base.Add(time.Millisecond), 53, 46500, 20, 11, "syn,ack", nil)
			feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46500, 53, cSeq, sSeq, "ack", nil)

			feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46500, 53, cSeq, sSeq, "ack,psh", combined[:splitAt])
			cSeq += uint32(splitAt)
			feedTCP(t, analyzer, base.Add(4*time.Millisecond), 46500, 53, cSeq, sSeq, "ack,psh", combined[splitAt:])
			require.NoError(t, analyzer.Close())

			require.Equal(t, int32(1), alerts.Load())
		})
	}
}

func buildTestTLSClientHelloSNI(host string) []byte {
	sniExt := make([]byte, 9+len(host))
	binary.BigEndian.PutUint16(sniExt[0:2], 0)
	binary.BigEndian.PutUint16(sniExt[2:4], uint16(5+len(host)))
	binary.BigEndian.PutUint16(sniExt[4:6], uint16(3+len(host)))
	sniExt[6] = 0
	binary.BigEndian.PutUint16(sniExt[7:9], uint16(len(host)))
	copy(sniExt[9:], host)

	chBody := make([]byte, 2+32+1+2+2+2+2+len(sniExt))
	binary.BigEndian.PutUint16(chBody[0:2], 0x0303)
	chBody[34] = 0
	binary.BigEndian.PutUint16(chBody[35:37], 2)
	binary.BigEndian.PutUint16(chBody[37:39], 0x1301)
	chBody[39] = 1
	chBody[40] = 0
	binary.BigEndian.PutUint16(chBody[41:43], uint16(len(sniExt)))
	copy(chBody[43:], sniExt)

	hs := make([]byte, 4+len(chBody))
	hs[0] = 1
	hs[1] = byte(len(chBody) >> 16)
	hs[2] = byte(len(chBody) >> 8)
	hs[3] = byte(len(chBody))
	copy(hs[4:], chBody)

	rec := make([]byte, 5+len(hs))
	rec[0] = 22
	rec[1] = 0x03
	rec[2] = 0x01
	binary.BigEndian.PutUint16(rec[3:5], uint16(len(hs)))
	copy(rec[5:], hs)
	return rec
}

func TestCONNECTTunnelToTLSAndInnerHTTP(t *testing.T) {
	t.Run("connect-200-to-tls-sni", func(t *testing.T) {
		rules, err := rule.ParseStrictRule(`alert tls any any -> any any (flow:established,to_server; tls.sni; content:"inner.example.test"; sid:9915401; rev:1;)`)
		require.NoError(t, err)
		clientHello := buildTestTLSClientHelloSNI("inner.example.test")

		for _, disablePrefilter := range []bool{false, true} {
			name := "prefilter"
			if disablePrefilter {
				name = "linear"
			}
			t.Run(name, func(t *testing.T) {
				var alerts atomic.Int32
				eng, err := NewStatefulEngine(rules, Config{
					DisablePrefilter: disablePrefilter,
					OnAlert:          func(Alert) { alerts.Add(1) },
				})
				require.NoError(t, err)
				defer eng.Close()

				adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
				require.NoError(t, err)
				analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
				require.NoError(t, err)

				base := time.Unix(1700036000, 0)
				cSeq, sSeq := uint32(11), uint32(21)
				feedTCP(t, analyzer, base, 46600, 8080, 10, 0, "syn", nil)
				feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 46600, 20, 11, "syn,ack", nil)
				feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46600, 8080, cSeq, sSeq, "ack", nil)

				connReq := []byte("CONNECT inner.example.test:443 HTTP/1.1\r\nHost: inner.example.test:443\r\n\r\n")
				connResp := []byte("HTTP/1.1 200 Connection established\r\n\r\n")
				feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46600, 8080, cSeq, sSeq, "ack,psh", connReq)
				cSeq += uint32(len(connReq))
				feedTCP(t, analyzer, base.Add(4*time.Millisecond), 8080, 46600, sSeq, cSeq, "ack,psh", connResp)
				sSeq += uint32(len(connResp))
				feedTCP(t, analyzer, base.Add(5*time.Millisecond), 46600, 8080, cSeq, sSeq, "ack,psh", clientHello)
				require.NoError(t, analyzer.Close())

				require.Equal(t, int32(1), alerts.Load())
			})
		}
	})

	t.Run("connect-200-to-inner-http", func(t *testing.T) {
		rules, err := rule.ParseStrictRule(`alert http any any -> any any (flow:established,to_server; http.uri; content:"/tunneled/admin"; sid:9915402; rev:1;)`)
		require.NoError(t, err)

		var alerts atomic.Int32
		eng, err := NewStatefulEngine(rules, Config{OnAlert: func(Alert) { alerts.Add(1) }})
		require.NoError(t, err)
		defer eng.Close()

		adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
		require.NoError(t, err)
		analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
		require.NoError(t, err)

		base := time.Unix(1700037000, 0)
		cSeq, sSeq := uint32(11), uint32(21)
		feedTCP(t, analyzer, base, 46601, 8080, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 46601, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46601, 8080, cSeq, sSeq, "ack", nil)

		connReq := []byte("CONNECT inner.example.test:80 HTTP/1.1\r\nHost: inner.example.test:80\r\n\r\n")
		connResp := []byte("HTTP/1.1 200 Connection established\r\n\r\n")
		innerReq := []byte("GET /tunneled/%61dmin HTTP/1.1\r\nHost: inner.example.test\r\n\r\n")
		feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46601, 8080, cSeq, sSeq, "ack,psh", connReq)
		cSeq += uint32(len(connReq))
		feedTCP(t, analyzer, base.Add(4*time.Millisecond), 8080, 46601, sSeq, cSeq, "ack,psh", connResp)
		sSeq += uint32(len(connResp))
		feedTCP(t, analyzer, base.Add(5*time.Millisecond), 46601, 8080, cSeq, sSeq, "ack,psh", innerReq)
		require.NoError(t, analyzer.Close())

		require.Equal(t, int32(1), alerts.Load())
	})
}

func TestStatefulAppLayerProtocolAndContentlessStreamOnce(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert tcp any any -> any 8080 (flow:established,to_server; app-layer-protocol:!http; sid:9915410; rev:1;)
alert tcp any any -> any any (flow:established,to_client; app-layer-protocol:http; content:"200 OK"; sid:9915411; rev:1;)
alert tcp any any -> any 53 (flow:established,to_server; app-layer-protocol:dns; sid:9915412; rev:1;)
alert tcp any any -> any 9090 (flow:established,to_server; stream_size:client,>=,10; sid:9915413; rev:1;)
`)
	require.NoError(t, err)

	var mu sync.Mutex
	counts := map[int]int{}
	eng, err := NewStatefulEngine(rules, Config{
		OnAlert: func(a Alert) {
			mu.Lock()
			counts[a.Rule.Sid]++
			mu.Unlock()
		},
	})
	require.NoError(t, err)
	defer eng.Close()

	adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
	require.NoError(t, err)
	analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
	require.NoError(t, err)

	base := time.Unix(1700038000, 0)

	// 1. Split HTTP request + response on port 8080 (must lock to "http", no !http false positive).
	cSeq, sSeq := uint32(11), uint32(21)
	feedTCP(t, analyzer, base, 46700, 8080, 10, 0, "syn", nil)
	feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 46700, 20, 11, "syn,ack", nil)
	feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46700, 8080, cSeq, sSeq, "ack", nil)
	reqPart1 := []byte("GE")
	reqPart2 := []byte("T /ok HTTP/1.1\r\nHost: x\r\n\r\n")
	resp := []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46700, 8080, cSeq, sSeq, "ack,psh", reqPart1)
	cSeq += uint32(len(reqPart1))
	feedTCP(t, analyzer, base.Add(4*time.Millisecond), 46700, 8080, cSeq, sSeq, "ack,psh", reqPart2)
	cSeq += uint32(len(reqPart2))
	feedTCP(t, analyzer, base.Add(5*time.Millisecond), 8080, 46700, sSeq, cSeq, "ack,psh", resp)

	// 2. Two non-HTTP segments on port 8080 (must alert 9915410 once).
	cSeq, sSeq = 11, 21
	feedTCP(t, analyzer, base.Add(10*time.Millisecond), 46701, 8080, 10, 0, "syn", nil)
	feedTCP(t, analyzer, base.Add(11*time.Millisecond), 8080, 46701, 20, 11, "syn,ack", nil)
	feedTCP(t, analyzer, base.Add(12*time.Millisecond), 46701, 8080, cSeq, sSeq, "ack", nil)
	feedTCP(t, analyzer, base.Add(13*time.Millisecond), 46701, 8080, cSeq, sSeq, "ack,psh", []byte("CUSTOMPROTO_1\r\n"))
	cSeq += 15
	feedTCP(t, analyzer, base.Add(14*time.Millisecond), 46701, 8080, cSeq, sSeq, "ack,psh", []byte("CUSTOMPROTO_2\r\n"))

	// 3. Split DNS-over-TCP on port 53 (must alert 9915412 once).
	dnsLayer := &layers.DNS{
		ID:        9,
		RD:        true,
		Questions: []layers.DNSQuestion{{Name: []byte("tcpdns.example.test"), Type: layers.DNSTypeA, Class: layers.DNSClassIN}},
	}
	sbuf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(sbuf, gopacket.SerializeOptions{FixLengths: true}, dnsLayer))
	dnsMsg := sbuf.Bytes()
	framedDNS := make([]byte, 2+len(dnsMsg))
	binary.BigEndian.PutUint16(framedDNS[:2], uint16(len(dnsMsg)))
	copy(framedDNS[2:], dnsMsg)
	cSeq, sSeq = 11, 21
	feedTCP(t, analyzer, base.Add(20*time.Millisecond), 46702, 53, 10, 0, "syn", nil)
	feedTCP(t, analyzer, base.Add(21*time.Millisecond), 53, 46702, 20, 11, "syn,ack", nil)
	feedTCP(t, analyzer, base.Add(22*time.Millisecond), 46702, 53, cSeq, sSeq, "ack", nil)
	feedTCP(t, analyzer, base.Add(23*time.Millisecond), 46702, 53, cSeq, sSeq, "ack,psh", framedDNS[:5])
	cSeq += 5
	feedTCP(t, analyzer, base.Add(24*time.Millisecond), 46702, 53, cSeq, sSeq, "ack,psh", framedDNS[5:])

	// 4. Content-less stream_size on port 9090 across 6+6 bytes (must alert 9915413 once).
	cSeq, sSeq = 11, 21
	feedTCP(t, analyzer, base.Add(30*time.Millisecond), 46703, 9090, 10, 0, "syn", nil)
	feedTCP(t, analyzer, base.Add(31*time.Millisecond), 9090, 46703, 20, 11, "syn,ack", nil)
	feedTCP(t, analyzer, base.Add(32*time.Millisecond), 46703, 9090, cSeq, sSeq, "ack", nil)
	feedTCP(t, analyzer, base.Add(33*time.Millisecond), 46703, 9090, cSeq, sSeq, "ack,psh", []byte("aaaaaa"))
	cSeq += 6
	feedTCP(t, analyzer, base.Add(34*time.Millisecond), 46703, 9090, cSeq, sSeq, "ack,psh", []byte("bbbbbb"))
	cSeq += 6
	feedTCP(t, analyzer, base.Add(35*time.Millisecond), 46703, 9090, cSeq, sSeq, "ack,psh", []byte("cccccc"))

	require.NoError(t, analyzer.Close())

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, map[int]int{
		9915410: 1,
		9915411: 1,
		9915412: 1,
		9915413: 1,
	}, counts)
}

func TestSOCKS5TunnelFlowMetricsAndPaddedHTTP2PrefilterEquivalence(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert tls any any -> any 1080 (flow:established,to_server; app-layer-protocol:tls; tls.sni; content:"socks-tls.example.test"; sid:9915501; rev:1;)
alert http any any -> any 1080 (flow:established,to_server; app-layer-protocol:http; http.host; content:"socks-http.example.test"; http.uri; content:"/inner"; sid:9915502; rev:1;)
alert http any any -> any 8480 (flow:established,to_server; http.uri; content:"/h2-padded"; http.header; content:"x-pad: yes"; http.request_body; content:"h2body"; sid:9915503; rev:1;)
alert tcp any any -> any 9095 (flow:established,to_server; flow.age:>=5; flow.pkts:toserver,3; flow.bytes:toserver,180; content:"AGE-OK"; sid:9915504; rev:1;)
`)
	require.NoError(t, err)

	// Build minimal TLS ClientHello with SNI socks-tls.example.test.
	sniHost := []byte("socks-tls.example.test")
	sniExt := make([]byte, 9+len(sniHost))
	binary.BigEndian.PutUint16(sniExt[2:4], uint16(5+len(sniHost)))
	binary.BigEndian.PutUint16(sniExt[4:6], uint16(3+len(sniHost)))
	binary.BigEndian.PutUint16(sniExt[7:9], uint16(len(sniHost)))
	copy(sniExt[9:], sniHost)
	chBody := make([]byte, 45+len(sniExt))
	binary.BigEndian.PutUint16(chBody[0:2], 0x0303)
	binary.BigEndian.PutUint16(chBody[35:37], 2)
	binary.BigEndian.PutUint16(chBody[37:39], 0x1301)
	chBody[39] = 1
	binary.BigEndian.PutUint16(chBody[41:43], uint16(len(sniExt)))
	copy(chBody[43:], sniExt)
	hs := append([]byte{1, byte(len(chBody) >> 16), byte(len(chBody) >> 8), byte(len(chBody))}, chBody...)
	tlsCH := append([]byte{22, 0x03, 0x01, byte(len(hs) >> 8), byte(len(hs))}, hs...)

	// Build padded + priority HTTP/2 HEADERS + CONTINUATION + padded DATA.
	var hdrBuf bytes.Buffer
	enc := hpack.NewEncoder(&hdrBuf)
	for _, kv := range [][2]string{
		{":method", "POST"},
		{":scheme", "http"},
		{":authority", "h2.example.test"},
		{":path", "/h2-padded"},
		{"x-pad", "yes"},
	} {
		require.NoError(t, enc.WriteField(hpack.HeaderField{Name: kv[0], Value: kv[1]}))
	}
	hpackBytes := hdrBuf.Bytes()
	splitAt := len(hpackBytes) / 2
	// HEADERS with PADDED(0x08)|PRIORITY(0x20), padLen=2, 5B priority, first half, 2B padding
	h1Payload := append([]byte{2, 0, 0, 0, 1, 15}, hpackBytes[:splitAt]...)
	h1Payload = append(h1Payload, 0, 0)
	h1Frame := make([]byte, 9+len(h1Payload))
	h1Frame[0], h1Frame[1], h1Frame[2] = byte(len(h1Payload)>>16), byte(len(h1Payload)>>8), byte(len(h1Payload))
	h1Frame[3], h1Frame[4] = 1, 0x28
	binary.BigEndian.PutUint32(h1Frame[5:9], 1)
	copy(h1Frame[9:], h1Payload)
	// CONTINUATION with END_HEADERS(0x04)
	contPayload := hpackBytes[splitAt:]
	contFrame := make([]byte, 9+len(contPayload))
	contFrame[0], contFrame[1], contFrame[2] = byte(len(contPayload)>>16), byte(len(contPayload)>>8), byte(len(contPayload))
	contFrame[3], contFrame[4] = 9, 0x04
	binary.BigEndian.PutUint32(contFrame[5:9], 1)
	copy(contFrame[9:], contPayload)
	// Padded DATA with END_STREAM(0x01)|PADDED(0x08), padLen=1
	dataPayload := append(append([]byte{1}, []byte("h2body")...), 0xaa)
	dataFrame := make([]byte, 9+len(dataPayload))
	dataFrame[0], dataFrame[1], dataFrame[2] = byte(len(dataPayload)>>16), byte(len(dataPayload)>>8), byte(len(dataPayload))
	dataFrame[3], dataFrame[4] = 0, 0x09
	binary.BigEndian.PutUint32(dataFrame[5:9], 1)
	copy(dataFrame[9:], dataPayload)

	socksCliGreeting := []byte{0x05, 0x01, 0x00}
	socksSrvChoice := []byte{0x05, 0x00}
	socksCliConnect := []byte{0x05, 0x01, 0x00, 0x01, 127, 0, 0, 1, 0x01, 0xbb}
	socksSrvReply := []byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}

	runReplay := func(disablePrefilter bool) map[int]int {
		var mu sync.Mutex
		counts := map[int]int{}
		eng, err := NewStatefulEngine(rules, Config{
			DisablePrefilter: disablePrefilter,
			OnAlert: func(a Alert) {
				mu.Lock()
				counts[a.Rule.Sid]++
				mu.Unlock()
			},
		})
		require.NoError(t, err)
		defer eng.Close()

		adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
		require.NoError(t, err)
		analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
		require.NoError(t, err)
		base := time.Unix(1700040000, 0)

		// Flow 1: SOCKS5 -> inner TLS
		cSeq, sSeq := uint32(11), uint32(21)
		feedTCP(t, analyzer, base, 46800, 1080, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(time.Millisecond), 1080, 46800, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46800, 1080, cSeq, sSeq, "ack", nil)
		for _, seg := range []struct {
			c2s  bool
			data []byte
		}{
			{true, socksCliGreeting},
			{false, socksSrvChoice},
			{true, socksCliConnect},
			{false, socksSrvReply},
			{true, tlsCH},
		} {
			if seg.c2s {
				feedTCP(t, analyzer, base.Add(3*time.Millisecond), 46800, 1080, cSeq, sSeq, "ack,psh", seg.data)
				cSeq += uint32(len(seg.data))
			} else {
				feedTCP(t, analyzer, base.Add(4*time.Millisecond), 1080, 46800, sSeq, cSeq, "ack,psh", seg.data)
				sSeq += uint32(len(seg.data))
			}
		}

		// Flow 2: SOCKS5 -> inner HTTP/1.1
		cSeq, sSeq = 11, 21
		feedTCP(t, analyzer, base.Add(10*time.Millisecond), 46801, 1080, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(11*time.Millisecond), 1080, 46801, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(12*time.Millisecond), 46801, 1080, cSeq, sSeq, "ack", nil)
		httpReq := []byte("GET /inner HTTP/1.1\r\nHost: socks-http.example.test\r\n\r\n")
		for _, seg := range []struct {
			c2s  bool
			data []byte
		}{
			{true, socksCliGreeting},
			{false, socksSrvChoice},
			{true, socksCliConnect},
			{false, socksSrvReply},
			{true, httpReq},
		} {
			if seg.c2s {
				feedTCP(t, analyzer, base.Add(13*time.Millisecond), 46801, 1080, cSeq, sSeq, "ack,psh", seg.data)
				cSeq += uint32(len(seg.data))
			} else {
				feedTCP(t, analyzer, base.Add(14*time.Millisecond), 1080, 46801, sSeq, cSeq, "ack,psh", seg.data)
				sSeq += uint32(len(seg.data))
			}
		}

		// Flow 3: Split padded/continuation HTTP/2 h2c
		cSeq, sSeq = 11, 21
		feedTCP(t, analyzer, base.Add(20*time.Millisecond), 46802, 8480, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(21*time.Millisecond), 8480, 46802, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(22*time.Millisecond), 46802, 8480, cSeq, sSeq, "ack", nil)
		var h2Stream []byte
		h2Stream = append(h2Stream, []byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n")...)
		h2Stream = append(h2Stream, make([]byte, 9)...)
		h2Stream[len("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n")+3] = 4
		h2Stream = append(h2Stream, h1Frame...)
		h2Stream = append(h2Stream, contFrame...)
		h2Stream = append(h2Stream, dataFrame...)
		feedTCP(t, analyzer, base.Add(23*time.Millisecond), 46802, 8480, cSeq, sSeq, "ack,psh", h2Stream)

		// Flow 4: flow.age >= 5 + flow.pkts + flow.bytes
		cSeq, sSeq = 11, 21
		feedTCP(t, analyzer, base.Add(30*time.Millisecond), 46803, 9095, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(31*time.Millisecond), 9095, 46803, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(32*time.Millisecond), 46803, 9095, cSeq, sSeq, "ack", nil)
		agePayload := []byte("AGE-OK")
		feedTCP(t, analyzer, base.Add(6*time.Second), 46803, 9095, cSeq, sSeq, "ack,psh", agePayload)

		require.NoError(t, analyzer.Close())
		mu.Lock()
		defer mu.Unlock()
		return counts
	}

	want := map[int]int{9915501: 1, 9915502: 1, 9915503: 1, 9915504: 1}
	require.Equal(t, want, runReplay(false))
	require.Equal(t, want, runReplay(true))
}

func TestPopulatePacketEndpointsAndUDPOverflowPorts(t *testing.T) {
	rules, err := rule.ParseStrictRule(`alert udp any any -> any 5353 (msg:"stateless udp"; content:"probe"; sid:9915601; rev:1;)`)
	require.NoError(t, err)
	eng, err := NewStatefulEngine(rules, Config{MaxFlows: 1, State: state.DefaultConfig()})
	require.NoError(t, err)
	defer eng.Close()

	// Direct ViewNormalizedPacket inspection (without pre-populated FlowSnapshot)
	// must extract both src and dst transport ports cleanly.
	eth := &layers.Ethernet{SrcMAC: []byte{0, 1, 2, 3, 4, 5}, DstMAC: []byte{6, 7, 8, 9, 10, 11}, EthernetType: layers.EthernetTypeIPv4}
	ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, SrcIP: []byte{192, 0, 2, 10}, DstIP: []byte{224, 0, 0, 251}, Protocol: layers.IPProtocolUDP}
	udp := &layers.UDP{SrcPort: 45123, DstPort: 5353}
	require.NoError(t, udp.SetNetworkLayerForChecksum(ip))
	buf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, eth, ip, udp, gopacket.Payload([]byte("probe-direct"))))
	pkt := gopacket.NewPacket(buf.Bytes(), layers.LayerTypeEthernet, gopacket.Default)
	res := eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Packet: pkt, Timestamp: time.Unix(1700000100, 0)})
	require.Len(t, res.Alerts, 1)
	require.Equal(t, uint16(45123), res.Alerts[0].Flow.First.Port)
	require.Equal(t, uint16(5353), res.Alerts[0].Flow.Second.Port)

	// Overflow flow table (MaxFlows=1 already occupied) still preserves ports on stateless alert.
	ip2 := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, SrcIP: []byte{192, 0, 2, 20}, DstIP: []byte{224, 0, 0, 251}, Protocol: layers.IPProtocolUDP}
	udp2 := &layers.UDP{SrcPort: 49999, DstPort: 5353}
	require.NoError(t, udp2.SetNetworkLayerForChecksum(ip2))
	buf2 := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(buf2, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, eth, ip2, udp2, gopacket.Payload([]byte("probe-overflow"))))
	pkt2 := gopacket.NewPacket(buf2.Bytes(), layers.LayerTypeEthernet, gopacket.Default)
	res2 := eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Packet: pkt2, Timestamp: time.Unix(1700000101, 0)})
	require.Len(t, res2.Alerts, 1)
	require.Equal(t, uint16(49999), res2.Alerts[0].Flow.First.Port)
	require.Equal(t, uint16(5353), res2.Alerts[0].Flow.Second.Port)
}

func TestHTTP2LongConnectionExceedsOldFrameLimitAndCompacts(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert http any any -> any any (flow:to_server,established; http.uri; content:"/h2-first"; sid:9915610; rev:1;)
alert http any any -> any any (flow:to_server,established; http.uri; content:"/h2-five-thousand"; sid:9915611; rev:1;)
`)
	require.NoError(t, err)
	// Tight MaxStreamBytes forces multiple HTTP/2 stream compactions over 5,000 requests (~140 KB total).
	var diagKinds []string
	eng, err := NewStatefulEngine(rules, Config{
		MaxStreamBytes: 16 << 10,
		State:          state.DefaultConfig(),
		OnDiagnostic: func(d Diagnostic) {
			diagKinds = append(diagKinds, d.Kind+":"+d.Message)
		},
	})
	require.NoError(t, err)
	defer eng.Close()

	adapter, err := NewPcapAdapter(128, func(ev InspectionEvent) { eng.Handle(ev) })
	require.NoError(t, err)
	analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
	require.NoError(t, err)

	base := time.Unix(1700008000, 0)
	cSeq, sSeq := uint32(11), uint32(21)
	feedTCP(t, analyzer, base, 46901, 8080, 10, 0, "syn", nil)
	feedTCP(t, analyzer, base.Add(time.Millisecond), 8080, 46901, 20, 11, "syn,ack", nil)
	feedTCP(t, analyzer, base.Add(2*time.Millisecond), 46901, 8080, cSeq, sSeq, "ack", nil)

	var encBuf bytes.Buffer
	enc := hpack.NewEncoder(&encBuf)
	encodeReq := func(streamID uint32, path string) []byte {
		encBuf.Reset()
		_ = enc.WriteField(hpack.HeaderField{Name: ":method", Value: "GET"})
		_ = enc.WriteField(hpack.HeaderField{Name: ":path", Value: path})
		_ = enc.WriteField(hpack.HeaderField{Name: ":scheme", Value: "http"})
		_ = enc.WriteField(hpack.HeaderField{Name: ":authority", Value: "h2.local"})
		hb := append([]byte(nil), encBuf.Bytes()...)
		frame := make([]byte, 9+len(hb))
		frame[0] = byte(len(hb) >> 16)
		frame[1] = byte(len(hb) >> 8)
		frame[2] = byte(len(hb))
		frame[3] = 1    // HEADERS
		frame[4] = 0x05 // END_STREAM | END_HEADERS
		frame[5] = byte(streamID >> 24)
		frame[6] = byte(streamID >> 16)
		frame[7] = byte(streamID >> 8)
		frame[8] = byte(streamID)
		copy(frame[9:], hb)
		return frame
	}

	var batch []byte
	batch = append(batch, []byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n")...)
	settings := make([]byte, 9)
	settings[3] = 4 // SETTINGS
	batch = append(batch, settings...)
	for i := 1; i <= 5000; i++ {
		path := "/ok"
		if i == 1 {
			path = "/h2-first"
		} else if i == 5000 {
			path = "/h2-five-thousand"
		}
		batch = append(batch, encodeReq(uint32(2*i-1), path)...)
		if len(batch) >= 2048 || i == 5000 {
			feedTCP(t, analyzer, base.Add(time.Duration(i+10)*time.Millisecond), 46901, 8080, cSeq, sSeq, "ack,psh", batch)
			cSeq += uint32(len(batch))
			batch = batch[:0]
		}
	}
	require.NoError(t, analyzer.Close())

	require.Equal(t, uint64(2), eng.Stats().Alerts)
	for _, d := range diagKinds {
		require.False(t, strings.HasPrefix(d, "stream-limit:"), d)
	}
}

func TestAuditSVAndScaleCorrectnessRegressions(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert http any any -> any any (msg:"no-flow http uri with raw spaces"; http.uri; content:"/raw space"; sid:9915701; rev:1;)
alert http any any -> any any (msg:"space before neg empty ua"; http.user_agent; content: !"u"; sid:9915702; rev:1;)
alert tls any any -> any any (msg:"no-flow split tls sni"; tls.sni; content:"sv-noflow.example.test"; sid:9915703; rev:1;)
alert tcp any any -> any 8083 (msg:"tcp hdr option bytes"; flags:S; tcp.hdr; content:"|02 04|"; sid:9915704; rev:1;)
alert tcp any any -> any 8084 (msg:"multi app-layer neg + compact hex"; flow:to_server; app-layer-protocol:!http; app-layer-protocol:!tls; content:"|43555354|"; sid:9915705; rev:1;)
alert tcp any any -> any 8085 (msg:"ored isnotset all clear"; content:"ZERO"; flowbits:isnotset,fb_a|fb_b; sid:9915708; rev:1;)
alert tcp any any -> any 8085 (msg:"set fb1"; content:"ONE"; flowbits:set,fb_a; noalert; sid:9915706; rev:1;)
alert tcp any any -> any 8085 (msg:"ored isset"; content:"TWO"; flowbits:isset,fb_b|fb_a; sid:9915707; rev:1;)
alert tcp any any -> any 8085 (msg:"ored isnotset partial"; content:"TWO"; flowbits:isnotset,fb_a|fb_b; sid:9915710; rev:1;)
alert tcp any any -> any 8085 (msg:"set fb2"; content:"TWO"; flowbits:set,fb_b; noalert; sid:9915709; rev:1;)
alert tcp any any -> any 8085 (msg:"ored isnotset all set"; content:"THREE"; flowbits:isnotset,fb_a|fb_b; sid:9915715; rev:1;)
alert tcp any any -> any 8086 (msg:"endswith distance within"; content:"yYYYYYYYYYYYYYYYY"; distance:9; within:29; endswith; sid:9915711; rev:1;)
alert tcp-pkt any any -> any 8087 (msg:"ipv4 hdr sticky relative byte_math add/sub"; ipv4.hdr; byte_extract:1,0,ext,relative; byte_math:bytes 1,offset 1,oper +,rvalue ext,result sumv; byte_test:2,<,sumv,2; byte_math:bytes 1,offset 1,oper -,rvalue ext,result diffv; byte_test:1,<,diffv,9; sid:9915712; rev:1;)
alert http any any -> any any (msg:"multi-mb nocase scan"; flow:to_server,established; http.request_body; content:"NOT_IN_THIS_LARGE_BODY"; nocase; sid:9915713; rev:1;)
alert http any any -> any any (msg:"base64_data initial within"; flow:to_server,established; http.request_body; base64_decode:bytes 16; base64_data; content:"|ff 01|"; within:2; sid:9915714; rev:1;)
`)
	require.NoError(t, err)

	var mu sync.Mutex
	counts := map[int]int{}
	eng, err := NewStatefulEngine(rules, Config{
		State: state.DefaultConfig(),
		OnAlert: func(a Alert) {
			mu.Lock()
			counts[a.Rule.Sid]++
			mu.Unlock()
		},
	})
	require.NoError(t, err)
	defer eng.Close()

	adapter, err := NewPcapAdapter(128, func(ev InspectionEvent) { eng.Handle(ev) })
	require.NoError(t, err)
	analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
	require.NoError(t, err)

	base := time.Unix(1700050000, 0)
	handshake := func(cPort, sPort uint16, tOff time.Duration) (uint32, uint32) {
		cSeq, sSeq := uint32(11), uint32(21)
		feedTCP(t, analyzer, base.Add(tOff), cPort, sPort, 10, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(tOff+time.Millisecond), sPort, cPort, 20, 11, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(tOff+2*time.Millisecond), cPort, sPort, cSeq, sSeq, "ack", nil)
		return cSeq, sSeq
	}

	// 1. Split HTTP request with raw spaces in URI, empty User-Agent, and large body (fast nocase).
	cSeq, sSeq := handshake(47001, 80, 0)
	bigBody := strings.Repeat("Z", 1<<20) + "a" + strings.Repeat("Z", 1<<20)
	httpHdr := fmt.Sprintf("POST /raw space/path HTTP/1.1\r\nHost: ex.test\r\nUser-Agent:\r\nContent-Length: %d\r\n\r\n", len(bigBody))
	reqBytes := append([]byte(httpHdr), bigBody...)
	startScan := time.Now()
	feedTCP(t, analyzer, base.Add(3*time.Millisecond), 47001, 80, cSeq, sSeq, "ack,psh", reqBytes[:12])
	cSeq += 12
	for off := 12; off < len(reqBytes); off += 16384 {
		end := min(off+16384, len(reqBytes))
		feedTCP(t, analyzer, base.Add(4*time.Millisecond), 47001, 80, cSeq, sSeq, "ack,psh", reqBytes[off:end])
		cSeq += uint32(end - off)
	}
	require.Less(t, time.Since(startScan), 2*time.Second)

	// 2. Missing User-Agent must NOT satisfy content:!"u" on 9915702, while base64_data within:2 must match prefix only.
	cSeq, sSeq = handshake(47002, 80, 100*time.Millisecond)
	feedTCP(t, analyzer, base.Add(103*time.Millisecond), 47002, 80, cSeq, sSeq, "ack,psh",
		[]byte("POST /ok HTTP/1.1\r\nHost: ex.test\r\nContent-Length: 4\r\n\r\n/wEA"))
	cSeq, sSeq = handshake(47003, 80, 150*time.Millisecond)
	feedTCP(t, analyzer, base.Add(153*time.Millisecond), 47003, 80, cSeq, sSeq, "ack,psh",
		[]byte("POST /ok2 HTTP/1.1\r\nHost: ex.test\r\nContent-Length: 8\r\n\r\nAAA//wEA"))

	// 3. Split TLS ClientHello without flow: + duplicate re-send must fire 9915703 once.
	sniHost := []byte("sv-noflow.example.test")
	sniExt := make([]byte, 9+len(sniHost))
	binary.BigEndian.PutUint16(sniExt[2:4], uint16(5+len(sniHost)))
	binary.BigEndian.PutUint16(sniExt[4:6], uint16(3+len(sniHost)))
	binary.BigEndian.PutUint16(sniExt[7:9], uint16(len(sniHost)))
	copy(sniExt[9:], sniHost)
	chBody := make([]byte, 45+len(sniExt))
	binary.BigEndian.PutUint16(chBody[0:2], 0x0303)
	binary.BigEndian.PutUint16(chBody[35:37], 2)
	binary.BigEndian.PutUint16(chBody[37:39], 0x1301)
	chBody[39] = 1
	binary.BigEndian.PutUint16(chBody[41:43], uint16(len(sniExt)))
	copy(chBody[43:], sniExt)
	hs := append([]byte{1, byte(len(chBody) >> 16), byte(len(chBody) >> 8), byte(len(chBody))}, chBody...)
	tlsCH := append([]byte{22, 0x03, 0x01, byte(len(hs) >> 8), byte(len(hs))}, hs...)
	cSeq, sSeq = handshake(47004, 443, 200*time.Millisecond)
	feedTCP(t, analyzer, base.Add(203*time.Millisecond), 47004, 443, cSeq, sSeq, "ack,psh", tlsCH[:15])
	cSeq += 15
	feedTCP(t, analyzer, base.Add(204*time.Millisecond), 47004, 443, cSeq, sSeq, "ack,psh", tlsCH[15:])
	cSeq += uint32(len(tlsCH) - 15)
	feedTCP(t, analyzer, base.Add(205*time.Millisecond), 47004, 443, cSeq, sSeq, "ack,psh", tlsCH)

	// 4. tcp.hdr MSS option on SYN packet (port 8083).
	eth := &layers.Ethernet{SrcMAC: []byte{0, 1, 2, 3, 4, 5}, DstMAC: []byte{6, 7, 8, 9, 10, 11}, EthernetType: layers.EthernetTypeIPv4}
	ip := &layers.IPv4{Version: 4, IHL: 5, TTL: 64, SrcIP: []byte{192, 0, 2, 10}, DstIP: []byte{198, 51, 100, 20}, Protocol: layers.IPProtocolTCP}
	synPkt := &layers.TCP{
		SrcPort: 47005, DstPort: 8083, Seq: 100, SYN: true, Window: 65535,
		Options: []layers.TCPOption{{OptionType: layers.TCPOptionKindMSS, OptionLength: 4, OptionData: []byte{0x05, 0xb4}}},
	}
	require.NoError(t, synPkt.SetNetworkLayerForChecksum(ip))
	sbuf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(sbuf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, eth, ip, synPkt))
	synRaw := append([]byte(nil), sbuf.Bytes()...)
	require.NoError(t, analyzer.Feed(synRaw, gopacket.CaptureInfo{Timestamp: base.Add(250 * time.Millisecond), CaptureLength: len(synRaw), Length: len(synRaw)}, layers.LinkTypeEthernet))

	// 5. Multiple app-layer-protocol:!http; app-layer-protocol:!tls; + compact hex |43555354|.
	cSeq, sSeq = handshake(47006, 8084, 300*time.Millisecond)
	feedTCP(t, analyzer, base.Add(303*time.Millisecond), 47006, 8084, cSeq, sSeq, "ack,psh", []byte("RAW-CUST-DATA"))

	// 6. ORed flowbits (port 8085).
	cSeq, sSeq = handshake(47007, 8085, 350*time.Millisecond)
	feedTCP(t, analyzer, base.Add(352*time.Millisecond), 47007, 8085, cSeq, sSeq, "ack,psh", []byte("ZERO"))
	cSeq += 4
	feedTCP(t, analyzer, base.Add(353*time.Millisecond), 47007, 8085, cSeq, sSeq, "ack,psh", []byte("ONE"))
	cSeq += 3
	feedTCP(t, analyzer, base.Add(354*time.Millisecond), 47007, 8085, cSeq, sSeq, "ack,psh", []byte("TWO"))
	cSeq += 3
	feedTCP(t, analyzer, base.Add(355*time.Millisecond), 47007, 8085, cSeq, sSeq, "ack,psh", []byte("THREE"))

	// 7. endswith + distance/within: 34B matches, 39B rejects (port 8086).
	cSeq, sSeq = handshake(47008, 8086, 400*time.Millisecond)
	feedTCP(t, analyzer, base.Add(403*time.Millisecond), 47008, 8086, cSeq, sSeq, "ack,psh", []byte("xxxxxxxxxxxxxxxxxyYYYYYYYYYYYYYYYY"))
	cSeq, sSeq = handshake(47009, 8086, 420*time.Millisecond)
	feedTCP(t, analyzer, base.Add(423*time.Millisecond), 47009, 8086, cSeq, sSeq, "ack,psh", []byte("xxxxxxxxxxxxxxxxxXXXXXyYYYYYYYYYYYYYYYY"))

	// 8. ipv4.hdr + sticky relative byte_extract + byte_math +/- (port 8087).
	cSeq, sSeq = handshake(47010, 8087, 450*time.Millisecond)
	feedTCP(t, analyzer, base.Add(453*time.Millisecond), 47010, 8087, cSeq, sSeq, "ack,psh", []byte("IPHDR"))

	require.NoError(t, analyzer.Close())
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, map[int]int{
		9915701: 1,
		9915702: 1,
		9915703: 1,
		9915704: 1,
		9915705: 1,
		9915707: 1,
		9915708: 1,
		9915710: 1,
		9915711: 1,
		9915712: 3,
		9915714: 1,
	}, counts)
}

func TestTLSHandshakeClosureAllocationAndPrecisionRound2(t *testing.T) {
	rules, err := rule.ParseStrictRule(`
alert tls any any -> any any (msg:"tls sni"; flow:established,to_server; tls.sni; content:"tls-closure.example.test"; sid:9915801; rev:1;)
alert tls any any -> any any (msg:"tls flowbit setter"; flow:established,to_server; tls.sni; content:"tls-closure.example.test"; flowbits:set,tls_seen_round2; noalert; sid:9915802; rev:1;)
alert tls any any -> any any (msg:"tls flowbit checker"; flow:established,to_client; tls.random; isdataat:1; flowbits:isset,tls_seen_round2; sid:9915803; rev:1;)
alert tcp any any -> any 8091 (msg:"clamped distance within"; flow:established,to_server; content:"HEAD"; content:"TAIL"; distance:2; within:8; sid:9915804; rev:1;)
alert tcp any any -> any 8091 (msg:"neg relative"; flow:established,to_server; content:"HEAD"; content:!"FORBIDDEN"; distance:0; within:16; sid:9915805; rev:1;)
alert http any any -> any any (msg:"unrecognized ntlm auth"; flow:established,to_server; app-layer-event:http.request_auth_unrecognized; sid:9915806; rev:1;)
alert ip any any -> any any (msg:"ipv6 ext hdr chain"; ipv6.hdr; content:"|11 00 00 00 00 00 00 00|"; offset:40; endswith; sid:9915807; rev:1;)
alert tcp any any -> any 25 (msg:"smtp attachment before inline"; flow:established,to_server; content:"Content-Disposition|3a| attachment|3b|"; nocase; content:".zip|22|"; nocase; within:128; file_data; content:".pdf.exe"; within:64; sid:9915808; rev:1;)
alert tcp any any -> any 8092 (msg:"doh2 dns equiv"; app-layer-protocol:dns; sid:9915809; rev:1;)
alert tcp any any -> any 8092 (msg:"doh2 http2 equiv"; app-layer-protocol:http2; sid:9915810; rev:1;)
alert tcp any any -> any 8092 (msg:"doh2 neg dns suppressed"; app-layer-protocol:!dns; sid:9915811; rev:1;)
`)
	require.NoError(t, err)

	var mu sync.Mutex
	counts := map[int]int{}
	eng, err := NewStatefulEngine(rules, Config{
		State: state.DefaultConfig(),
		OnAlert: func(a Alert) {
			mu.Lock()
			counts[a.Rule.Sid]++
			mu.Unlock()
		},
	})
	require.NoError(t, err)
	defer eng.Close()

	adapter, err := NewPcapAdapter(128, func(ev InspectionEvent) { eng.Handle(ev) })
	require.NoError(t, err)
	adapter.borrowEventSlices = true
	analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
	require.NoError(t, err)

	base := time.Unix(1700060000, 0)
	handshake := func(cPort, sPort uint16, tOff time.Duration) (uint32, uint32) {
		cSeq, sSeq := uint32(101), uint32(201)
		feedTCP(t, analyzer, base.Add(tOff), cPort, sPort, 100, 0, "syn", nil)
		feedTCP(t, analyzer, base.Add(tOff+time.Millisecond), sPort, cPort, 200, 101, "syn,ack", nil)
		feedTCP(t, analyzer, base.Add(tOff+2*time.Millisecond), cPort, sPort, cSeq, sSeq, "ack", nil)
		return cSeq, sSeq
	}

	// 1. Multi-MB TLS ApplicationData must stop re-parsing once ChangeCipherSpec closes the handshake.
	sniHost := []byte("tls-closure.example.test")
	sniExt := make([]byte, 9+len(sniHost))
	binary.BigEndian.PutUint16(sniExt[2:4], uint16(5+len(sniHost)))
	binary.BigEndian.PutUint16(sniExt[4:6], uint16(3+len(sniHost)))
	binary.BigEndian.PutUint16(sniExt[7:9], uint16(len(sniHost)))
	copy(sniExt[9:], sniHost)
	chBody := make([]byte, 45+len(sniExt))
	binary.BigEndian.PutUint16(chBody[0:2], 0x0303)
	binary.BigEndian.PutUint16(chBody[35:37], 2)
	binary.BigEndian.PutUint16(chBody[37:39], 0x1301)
	chBody[39] = 1
	binary.BigEndian.PutUint16(chBody[41:43], uint16(len(sniExt)))
	copy(chBody[43:], sniExt)
	hs := append([]byte{1, byte(len(chBody) >> 16), byte(len(chBody) >> 8), byte(len(chBody))}, chBody...)
	tlsCH := append([]byte{22, 0x03, 0x01, byte(len(hs) >> 8), byte(len(hs))}, hs...)

	shBody := make([]byte, 38)
	binary.BigEndian.PutUint16(shBody[0:2], 0x0303)
	shBody[2] = 0x42
	binary.BigEndian.PutUint16(shBody[35:37], 0x1301)
	shHS := append([]byte{2, 0, 0, byte(len(shBody))}, shBody...)
	tlsSH := append([]byte{22, 0x03, 0x03, byte(len(shHS) >> 8), byte(len(shHS))}, shHS...)
	tlsCCS := []byte{20, 0x03, 0x03, 0x00, 0x01, 0x01}

	cSeq, sSeq := handshake(48001, 443, 0)
	feedTCP(t, analyzer, base.Add(3*time.Millisecond), 48001, 443, cSeq, sSeq, "ack,psh", tlsCH)
	cSeq += uint32(len(tlsCH))
	feedTCP(t, analyzer, base.Add(4*time.Millisecond), 443, 48001, sSeq, cSeq, "ack,psh", append(tlsSH, tlsCCS...))
	sSeq += uint32(len(tlsSH) + len(tlsCCS))

	appChunk := make([]byte, 16384)
	appChunk[0], appChunk[1], appChunk[2] = 23, 0x03, 0x03
	binary.BigEndian.PutUint16(appChunk[3:5], uint16(len(appChunk)-5))
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	for i := 0; i < 256; i++ {
		feedTCP(t, analyzer, base.Add(time.Duration(5+i)*time.Millisecond), 443, 48001, sSeq, cSeq, "ack,psh", appChunk)
		sSeq += uint32(len(appChunk))
	}
	runtime.ReadMemStats(&m1)
	require.Less(t, m1.TotalAlloc-m0.TotalAlloc, uint64(128<<20), "encrypted TLS ApplicationData should not trigger multi-hundred-MB handshake cloning")

	// 2. Relative distance/within clamping + negated relative on port 8091.
	cSeq, sSeq = handshake(48002, 8091, time.Second)
	feedTCP(t, analyzer, base.Add(time.Second+3*time.Millisecond), 48002, 8091, cSeq, sSeq, "ack,psh", []byte("HEAD--TAIL"))

	// 3. HTTP NTLM Authorization triggers request_auth_unrecognized while Bearer stays silent.
	cSeq, sSeq = handshake(48003, 80, 2*time.Second)
	feedTCP(t, analyzer, base.Add(2*time.Second+3*time.Millisecond), 48003, 80, cSeq, sSeq, "ack,psh",
		[]byte("PROPFIND /webdav HTTP/1.1\r\nHost: ex.test\r\nAuthorization: NTLM TlRMTVNT\r\n\r\n"))
	cSeq, sSeq = handshake(48004, 80, 3*time.Second)
	feedTCP(t, analyzer, base.Add(3*time.Second+3*time.Millisecond), 48004, 80, cSeq, sSeq, "ack,psh",
		[]byte("GET /ok HTTP/1.1\r\nHost: ex.test\r\nAuthorization: Bearer tok\r\n\r\n"))

	// 4. IPv6 chained HopByHop + DestinationOptions + Routing extension headers.
	extPay := make([]byte, 24+8)
	copy(extPay[0:8], []byte{60, 0, 1, 4, 0, 0, 0, 0})
	copy(extPay[8:16], []byte{43, 0, 1, 4, 0, 0, 0, 0})
	copy(extPay[16:24], []byte{17, 0, 0, 0, 0, 0, 0, 0})
	binary.BigEndian.PutUint16(extPay[24:26], 5353)
	binary.BigEndian.PutUint16(extPay[26:28], 5354)
	binary.BigEndian.PutUint16(extPay[28:30], 8)
	rawIP6 := &layers.Ethernet{SrcMAC: []byte{0, 1, 2, 3, 4, 5}, DstMAC: []byte{6, 7, 8, 9, 10, 11}, EthernetType: layers.EthernetTypeIPv6}
	ip6Hdr := &layers.IPv6{
		Version:    6,
		NextHeader: layers.IPProtocolIPv6HopByHop,
		HopLimit:   64,
		Length:     uint16(len(extPay)),
		SrcIP:      net.ParseIP("2001:db8::1"),
		DstIP:      net.ParseIP("2001:db8::2"),
	}
	sbuf := gopacket.NewSerializeBuffer()
	require.NoError(t, gopacket.SerializeLayers(sbuf, gopacket.SerializeOptions{}, rawIP6, ip6Hdr, gopacket.Payload(extPay)))
	ip6Bytes := append([]byte(nil), sbuf.Bytes()...)
	require.NoError(t, analyzer.Feed(ip6Bytes, gopacket.CaptureInfo{Timestamp: base.Add(4 * time.Second), CaptureLength: len(ip6Bytes), Length: len(ip6Bytes)}, layers.LinkTypeEthernet))

	// 5. SMTP multipart with inline body followed by base64 attachment.
	zipHdr := append([]byte{0x50, 0x4b, 0x03, 0x04, 0x14, 0x00, 0x00, 0x00}, []byte("Instructions.pdf.exe")...)
	b64Attach := base64.StdEncoding.EncodeToString(zipHdr)
	smtpPayload := "EHLO mail.test\r\nMAIL FROM:<a@test>\r\nRCPT TO:<b@test>\r\nDATA\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"bnd9\"\r\n\r\n" +
		"--bnd9\r\nContent-Type: text/plain\r\nContent-Disposition: inline\r\n\r\n" +
		strings.Repeat("Inline text before attachment. ", 10) + "\r\n" +
		"--bnd9\r\nContent-Disposition: attachment; filename=\"Instructions.zip\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		b64Attach + "\r\n--bnd9--\r\n.\r\n"
	cSeq, sSeq = handshake(48005, 25, 5*time.Second)
	feedTCP(t, analyzer, base.Add(5*time.Second+3*time.Millisecond), 48005, 25, cSeq, sSeq, "ack,psh", []byte(smtpPayload))

	// 6. DoH2 (DNS over HTTP/2) matches dns and http2 once per flow while suppressing !dns across SETTINGS + HEADERS.
	var encBuf bytes.Buffer
	enc := hpack.NewEncoder(&encBuf)
	_ = enc.WriteField(hpack.HeaderField{Name: ":method", Value: "GET"})
	_ = enc.WriteField(hpack.HeaderField{Name: ":path", Value: "/dns-query?dns=AAABAAABAAAAAAABA3d3dw"})
	_ = enc.WriteField(hpack.HeaderField{Name: ":scheme", Value: "http"})
	_ = enc.WriteField(hpack.HeaderField{Name: ":authority", Value: "dns.google"})
	_ = enc.WriteField(hpack.HeaderField{Name: "accept", Value: "application/dns-message"})
	hb := append([]byte(nil), encBuf.Bytes()...)
	h2HdrFrame := make([]byte, 9+len(hb))
	h2HdrFrame[0], h2HdrFrame[1], h2HdrFrame[2] = byte(len(hb)>>16), byte(len(hb)>>8), byte(len(hb))
	h2HdrFrame[3] = 1
	h2HdrFrame[4] = 0x05
	h2HdrFrame[8] = 1
	copy(h2HdrFrame[9:], hb)
	settings := make([]byte, 9)
	settings[3] = 4

	cSeq, sSeq = handshake(48006, 8092, 6*time.Second)
	preface := append([]byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"), settings...)
	feedTCP(t, analyzer, base.Add(6*time.Second+3*time.Millisecond), 48006, 8092, cSeq, sSeq, "ack,psh", preface)
	cSeq += uint32(len(preface))
	feedTCP(t, analyzer, base.Add(6*time.Second+4*time.Millisecond), 48006, 8092, cSeq, sSeq, "ack,psh", h2HdrFrame)
	feedTCP(t, analyzer, base.Add(6*time.Second+5*time.Millisecond), 8092, 48006, sSeq, cSeq+uint32(len(h2HdrFrame)), "ack,psh", settings)

	require.NoError(t, analyzer.Close())
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, map[int]int{
		9915801: 1,
		9915803: 1,
		9915804: 1,
		9915805: 1,
		9915806: 1,
		9915807: 1,
		9915808: 1,
		9915809: 1,
		9915810: 1,
	}, counts)
}
