package engine

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/match"
	"github.com/yaklang/yaklang/common/suricata/rule"
	"github.com/yaklang/yaklang/common/suricata/state"
)

type Config struct {
	Epoch               uint64
	MaxStreamBytes      int
	MaxTotalStreamBytes int64
	MaxFlows            int
	UDPFlowTimeout      time.Duration
	State               state.Config
	OnAlert             func(Alert)
	OnDiagnostic        func(Diagnostic)
	// DisablePrefilter turns off minirehs/protocol prefiltering and evaluates
	// every rule linearly. Primarily intended for differential equivalence
	// verification and benchmarking.
	DisablePrefilter bool
	// RetainFullRuleAST keeps the caller's full parsed *rule.Rule (including
	// Raw, Metadata, Reference, SettingMap and ContentRules) referenced from
	// compiled plans and emitted Alerts. By default (false), StatefulEngine
	// detaches parse-only AST bloat into a compact runtime rule slab after
	// compilation so long-lived matching engines minimize heap usage without
	// mutating the caller's input rules.
	RetainFullRuleAST bool
}

type PrefilterStats struct {
	Enabled                bool
	ActiveRules            int
	CandidatesEvaluated    uint64
	RulesSkipped           uint64
	StreamFastFailHTTP     uint64
	StreamFastFailTLS      uint64
	DecompressedHTTPBodies uint64
	Reloads                uint64
}

type Stats struct {
	Events       uint64
	PacketEvents uint64
	StreamEvents uint64
	Transactions uint64
	Alerts       uint64
	Suppressed   uint64
	Diagnostics  uint64
	ActiveFlows  int
	State        state.Stats
	Capture      AdapterStats
	Prefilter    PrefilterStats
}

type ruleSnapshot struct {
	plans            []*CompiledRulePlan
	prefilter        *enginePrefilter
	txHTTPPlans      []int
	txTLSPlans       []int
	smbDCERPCPlans   []int
	smbFilePlans     []int
	tcpFileSizePlans []int
	hasHTTPPlans     bool
	hasTLSPlans      bool
	hasDNSPlans      bool
	hasDCERPCPlans   bool
	hasSMBPlans      bool
	hasAppLayerPlans bool
}

const numFlowShards = 64

type flowShard struct {
	mu             sync.Mutex
	flows          map[FlowKey]*flowRuntime
	tombstones     map[FlowKey]struct{}
	tombstoneOrder []FlowKey
}

type StatefulEngine struct {
	epoch             uint64
	maxStreamBytes    int
	disablePrefilter  bool
	retainFullRuleAST bool
	snapshotMu        sync.RWMutex
	snapshot          *ruleSnapshot
	store             *state.Store
	onAlert           func(Alert)
	onDiagnostic      func(Diagnostic)

	shards              [numFlowShards]flowShard
	activeFlows         atomic.Int64
	closed              atomic.Bool
	streamBytes         atomic.Int64
	maxFlows            int
	maxTotalStreamBytes int64

	captureMu      sync.Mutex
	captureAdapter *PcapAdapter
	captureOption  pcaputil.CaptureOption
	hasDNSPlans    atomic.Bool
	hasDCERPCPlans atomic.Bool

	udpMu         sync.Mutex
	udpIndex      map[udpTupleKey]*flowRuntime
	udpOrder      []*flowRuntime
	udpFlows      atomic.Int64
	udpGeneration atomic.Uint64
	udpTimeout    time.Duration
	nextUDPExpiry time.Time // protected by udpMu

	events                 atomic.Uint64
	packetEvents           atomic.Uint64
	streamEvents           atomic.Uint64
	transactions           atomic.Uint64
	alerts                 atomic.Uint64
	suppressed             atomic.Uint64
	diagnostics            atomic.Uint64
	candidatesEvaluated    atomic.Uint64
	rulesSkipped           atomic.Uint64
	streamFastFailHTTP     atomic.Uint64
	streamFastFailTLS      atomic.Uint64
	decompressedHTTPBodies atomic.Uint64
	reloads                atomic.Uint64
}

var emptyRuntimeContentRuleConfig rule.ContentRuleConfig

func hasRuntimeContentConfig(cfg *rule.ContentRuleConfig) bool {
	return cfg.DNS != nil ||
		cfg.HTTPConfig != nil ||
		cfg.IPConfig != nil ||
		cfg.TcpConfig != nil ||
		cfg.IcmpConfig != nil ||
		cfg.TLSConfig != nil ||
		cfg.HTTP2Config != nil ||
		cfg.SNMPConfig != nil ||
		cfg.DCERPCConfig != nil ||
		cfg.FileSize != nil ||
		cfg.FileSizeDir != 0 ||
		cfg.AppLayerProtocol != "" ||
		cfg.AppLayerProtocolNegated ||
		len(cfg.AppLayerProtocols) > 0 ||
		len(cfg.AppLayerEvents) > 0 ||
		cfg.FTPBounce ||
		cfg.ASN1 != nil
}

func slimRuntimeRuleASTs(plans []*CompiledRulePlan) {
	if len(plans) == 0 {
		return
	}
	nonEmptyCfgCount := 0
	for _, plan := range plans {
		if plan != nil && plan.Rule != nil && plan.Rule.ContentRuleConfig != nil && hasRuntimeContentConfig(plan.Rule.ContentRuleConfig) {
			nonEmptyCfgCount++
		}
	}
	ruleSlab := make([]rule.Rule, len(plans))
	var cfgSlab []rule.ContentRuleConfig
	if nonEmptyCfgCount > 0 {
		cfgSlab = make([]rule.ContentRuleConfig, nonEmptyCfgCount)
	}
	cfgIdx := 0
	for i, plan := range plans {
		if plan == nil || plan.Rule == nil {
			continue
		}
		orig := plan.Rule
		dst := &ruleSlab[i]
		*dst = rule.Rule{
			Sid:                orig.Sid,
			Gid:                orig.Gid,
			Rev:                orig.Rev,
			Action:             orig.Action,
			Protocol:           orig.Protocol,
			Direction:          orig.Direction,
			Message:            orig.Message,
			ClassType:          orig.ClassType,
			Priority:           orig.Priority,
			Target:             orig.Target,
			SourceAddress:      orig.SourceAddress,
			DestinationAddress: orig.DestinationAddress,
			SourcePort:         orig.SourcePort,
			DestinationPort:    orig.DestinationPort,
		}
		if srcCfg := orig.ContentRuleConfig; srcCfg != nil {
			if hasRuntimeContentConfig(srcCfg) {
				c := &cfgSlab[cfgIdx]
				cfgIdx++
				*c = rule.ContentRuleConfig{
					DNS:                     srcCfg.DNS,
					HTTPConfig:              srcCfg.HTTPConfig,
					IPConfig:                srcCfg.IPConfig,
					TcpConfig:               srcCfg.TcpConfig,
					IcmpConfig:              srcCfg.IcmpConfig,
					TLSConfig:               srcCfg.TLSConfig,
					HTTP2Config:             srcCfg.HTTP2Config,
					SNMPConfig:              srcCfg.SNMPConfig,
					DCERPCConfig:            srcCfg.DCERPCConfig,
					FileSize:                srcCfg.FileSize,
					FileSizeDir:             srcCfg.FileSizeDir,
					AppLayerProtocol:        srcCfg.AppLayerProtocol,
					AppLayerProtocolNegated: srcCfg.AppLayerProtocolNegated,
					AppLayerProtocols:       srcCfg.AppLayerProtocols,
					AppLayerEvents:          srcCfg.AppLayerEvents,
					FTPBounce:               srcCfg.FTPBounce,
					ASN1:                    srcCfg.ASN1,
				}
				dst.ContentRuleConfig = c
			} else {
				dst.ContentRuleConfig = &emptyRuntimeContentRuleConfig
			}
		}
		plan.Rule = dst
		plan.Matcher.RebindRule(dst)
	}
}

func compileRuleSnapshot(rules []*rule.Rule, disablePrefilter, retainFullRuleAST bool) (*ruleSnapshot, error) {
	identities := make(map[[2]int]struct{}, len(rules))
	planSlab := make([]CompiledRulePlan, len(rules))
	plans := make([]*CompiledRulePlan, 0, len(rules))
	var txHTTPPlans, txTLSPlans, smbDCERPCPlans, smbFilePlans, tcpFileSizePlans []int
	var hasHTTPPlans, hasTLSPlans, hasDNSPlans, hasDCERPCPlans, hasSMBPlans, hasAppLayerPlans bool
	for index, current := range rules {
		if current == nil || current.Sid <= 0 {
			return nil, fmt.Errorf("stateful rule requires a positive sid")
		}
		identity := [2]int{current.Gid, current.Sid}
		if _, exists := identities[identity]; exists {
			return nil, fmt.Errorf("duplicate stateful rule identity gid=%d sid=%d", current.Gid, current.Sid)
		}
		identities[identity] = struct{}{}
		plan := &planSlab[index]
		if err := compileStatefulRuleInto(current, plan); err != nil {
			return nil, fmt.Errorf("compile stateful rule sid=%d: %w", current.Sid, err)
		}
		plan.Index = uint64(index + 1)
		if plan.isHTTP {
			hasHTTPPlans = true
			if plan.isTransactional && plan.acceptsStream {
				txHTTPPlans = append(txHTTPPlans, index)
			}
		}
		if plan.isTLS {
			hasTLSPlans = true
			if plan.isTransactional && plan.acceptsStream {
				txTLSPlans = append(txTLSPlans, index)
			}
		}
		if plan.isDNS {
			hasDNSPlans = true
		}
		if plan.usesDCERPC {
			hasDCERPCPlans = true
		}
		if plan.isSMBDCERPC && plan.acceptsStream {
			smbDCERPCPlans = append(smbDCERPCPlans, index)
			hasSMBPlans = true
		}
		if plan.usesSMBFileOrSize && plan.acceptsStream {
			smbFilePlans = append(smbFilePlans, index)
			hasSMBPlans = true
		}
		if plan.isTCPFileSize && plan.acceptsStream {
			tcpFileSizePlans = append(tcpFileSizePlans, index)
		}
		if plan.hasAppLayerCheck {
			hasAppLayerPlans = true
		}
		plans = append(plans, plan)
	}
	var pf *enginePrefilter
	if !disablePrefilter && len(plans) > 0 {
		pf = buildEnginePrefilter(plans)
	}
	if !retainFullRuleAST && len(plans) > 0 {
		slimRuntimeRuleASTs(plans)
	}
	return &ruleSnapshot{
		plans:            plans,
		prefilter:        pf,
		txHTTPPlans:      txHTTPPlans,
		txTLSPlans:       txTLSPlans,
		smbDCERPCPlans:   smbDCERPCPlans,
		smbFilePlans:     smbFilePlans,
		tcpFileSizePlans: tcpFileSizePlans,
		hasHTTPPlans:     hasHTTPPlans,
		hasTLSPlans:      hasTLSPlans,
		hasDNSPlans:      hasDNSPlans,
		hasDCERPCPlans:   hasDCERPCPlans,
		hasSMBPlans:      hasSMBPlans,
		hasAppLayerPlans: hasAppLayerPlans,
	}, nil
}

func NewStatefulEngine(rules []*rule.Rule, config Config) (*StatefulEngine, error) {
	if config.Epoch == 0 {
		config.Epoch = 1
	}
	if config.MaxStreamBytes <= 0 {
		config.MaxStreamBytes = 8 << 20
	}
	if config.MaxTotalStreamBytes <= 0 {
		config.MaxTotalStreamBytes = 256 << 20
	}
	if config.MaxFlows <= 0 {
		config.MaxFlows = 65536
	}
	if config.UDPFlowTimeout <= 0 {
		config.UDPFlowTimeout = 30 * time.Second
	}
	stateConfig := config.State
	if stateConfig.Shards == 0 {
		stateConfig = state.DefaultConfig()
	}
	store, err := state.NewStore(stateConfig, nil)
	if err != nil {
		return nil, err
	}
	snapshot, err := compileRuleSnapshot(rules, config.DisablePrefilter, config.RetainFullRuleAST)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	engine := &StatefulEngine{
		epoch:               config.Epoch,
		maxStreamBytes:      config.MaxStreamBytes,
		maxTotalStreamBytes: config.MaxTotalStreamBytes,
		maxFlows:            config.MaxFlows,
		disablePrefilter:    config.DisablePrefilter,
		retainFullRuleAST:   config.RetainFullRuleAST,
		snapshot:            snapshot,
		store:               store,
		onAlert:             config.OnAlert,
		onDiagnostic:        config.OnDiagnostic,
		udpIndex:            make(map[udpTupleKey]*flowRuntime),
		udpTimeout:          config.UDPFlowTimeout,
	}
	for i := range engine.shards {
		engine.shards[i].flows = make(map[FlowKey]*flowRuntime)
		engine.shards[i].tombstones = make(map[FlowKey]struct{})
	}
	engine.hasDNSPlans.Store(snapshot.hasDNSPlans)
	engine.hasDCERPCPlans.Store(snapshot.hasDCERPCPlans)
	// Keep UDP pseudo-flow generations disjoint from pcaputil TCP generation
	// numbers so the engine's FlowKey map cannot collide across transports.
	engine.udpGeneration.Store(uint64(1) << 63)
	return engine, nil
}

// Reload compiles a replacement rule set and prefilter off the hot path, then
// atomically swaps it into the running engine without dropping active flows or
// flow state. If compilation fails, the active rule set remains unchanged.
func (e *StatefulEngine) Reload(rules []*rule.Rule) error {
	if e == nil || e.closed.Load() {
		return fmt.Errorf("suricata engine is closed")
	}
	next, err := compileRuleSnapshot(rules, e.disablePrefilter, e.retainFullRuleAST)
	if err != nil {
		return err
	}
	e.snapshotMu.Lock()
	if e.closed.Load() {
		e.snapshotMu.Unlock()
		if next.prefilter != nil {
			next.prefilter.close()
		}
		return fmt.Errorf("suricata engine is closed")
	}
	prev := e.snapshot
	e.snapshot = next
	e.hasDNSPlans.Store(next.hasDNSPlans)
	e.hasDCERPCPlans.Store(next.hasDCERPCPlans)
	e.snapshotMu.Unlock()

	// All readers that held snapshotMu.RLock() for prev have exited before
	// Lock() was granted, so closing prev.prefilter here is race-free.
	if prev != nil && prev.prefilter != nil {
		prev.prefilter.close()
	}
	e.reloads.Add(1)
	return nil
}

func (e *StatefulEngine) Handle(event InspectionEvent) Result {
	if e == nil || e.closed.Load() {
		return Result{}
	}
	if e.events.Add(1)%1024 == 0 && event.View != ViewFlowCreated && event.View != ViewFlowClosed {
		e.cleanupUDPFlows(eventTime(event))
		_, _ = e.store.Cleanup(eventTime(event))
	}
	var flowCapacityExceeded bool
	switch event.View {
	case ViewPhysicalPacket:
		// No compiled rule targets raw physical frames directly; avoid
		// scanning every rule plan on each captured packet.
		return Result{}
	case ViewFlowCreated:
		shard := e.shardFor(event.Flow.Key)
		shard.mu.Lock()
		delete(shard.tombstones, event.Flow.Key)
		shard.mu.Unlock()
		e.flow(event.Flow.Key, true)
		return Result{}
	case ViewFlowClosed:
		result := e.closeFlow(event)
		e.dispatchCallbacks(result)
		return result
	case ViewNormalizedPacket:
		e.packetEvents.Add(1)
		event, flowCapacityExceeded = e.attachUDPFlow(event)
	case ViewStream:
		e.streamEvents.Add(1)
	case ViewTransaction:
		e.transactions.Add(1)
		if event.Protocol == nil || event.Protocol.Status != "decoded" || event.Protocol.Completeness == "incomplete" || event.Protocol.Error != "" {
			var result Result
			message := "protocol transaction is not complete"
			if event.Protocol != nil && event.Protocol.Error != "" {
				message = event.Protocol.Error
			}
			e.diagnostic(&result, event, nil, "protocol-event", message)
			e.dispatchCallbacks(result)
			return result
		}
		if event.Protocol.Protocol == "dcerpc" && event.Flow.Key.Generation != 0 {
			if flow := e.flow(event.Flow.Key, true); flow != nil {
				flow.mu.Lock()
				if !flow.closed {
					flow.observeProtocolEvent(event.Protocol)
				}
				flow.mu.Unlock()
			}
		}
		// Complete decoded transactions do not currently match packet/stream
		// rule plans unless explicitly enabled; fast-fail when prefilter is on.
		if !e.disablePrefilter {
			return Result{}
		}
	}
	result := e.inspect(event, flowCapacityExceeded)
	e.dispatchCallbacks(result)
	return result
}

func (e *StatefulEngine) Close() error {
	if e == nil || !e.closed.CompareAndSwap(false, true) {
		return nil
	}
	e.snapshotMu.Lock()
	prev := e.snapshot
	e.snapshot = &ruleSnapshot{}
	e.snapshotMu.Unlock()
	if prev != nil && prev.prefilter != nil {
		prev.prefilter.close()
	}
	e.udpMu.Lock()
	e.udpIndex = make(map[udpTupleKey]*flowRuntime)
	e.udpOrder = nil
	e.udpFlows.Store(0)
	e.nextUDPExpiry = time.Time{}
	e.udpMu.Unlock()
	for i := range e.shards {
		shard := &e.shards[i]
		shard.mu.Lock()
		shard.flows = make(map[FlowKey]*flowRuntime)
		shard.tombstones = make(map[FlowKey]struct{})
		shard.tombstoneOrder = nil
		shard.mu.Unlock()
	}
	e.activeFlows.Store(0)
	e.streamBytes.Store(0)
	return e.store.Close()
}

func (e *StatefulEngine) Stats() Stats {
	stateStats := e.store.Stats()
	active := int(e.activeFlows.Load())
	if active < 0 {
		active = 0
	}
	e.snapshotMu.RLock()
	activeRules := 0
	prefilterEnabled := false
	if e.snapshot != nil {
		activeRules = len(e.snapshot.plans)
		prefilterEnabled = e.snapshot.prefilter != nil
	}
	e.snapshotMu.RUnlock()
	return Stats{
		Events:       e.events.Load(),
		PacketEvents: e.packetEvents.Load(),
		StreamEvents: e.streamEvents.Load(),
		Transactions: e.transactions.Load(),
		Alerts:       e.alerts.Load(),
		Suppressed:   e.suppressed.Load(),
		Diagnostics:  e.diagnostics.Load(),
		ActiveFlows:  active,
		State:        stateStats,
		Capture:      e.CaptureStats(),
		Prefilter: PrefilterStats{
			Enabled:                prefilterEnabled,
			ActiveRules:            activeRules,
			CandidatesEvaluated:    e.candidatesEvaluated.Load(),
			RulesSkipped:           e.rulesSkipped.Load(),
			StreamFastFailHTTP:     e.streamFastFailHTTP.Load(),
			StreamFastFailTLS:      e.streamFastFailTLS.Load(),
			DecompressedHTTPBodies: e.decompressedHTTPBodies.Load(),
			Reloads:                e.reloads.Load(),
		},
	}
}

func (e *StatefulEngine) shardFor(key FlowKey) *flowShard {
	h := key.Generation ^ (key.Generation >> 17) ^ uint64(key.Domain.Section)*0x9e3779b97f4a7c15 ^ uint64(key.Domain.Interface)*0xbf58476d1ce4e5b9 ^ uint64(len(key.Domain.Encapsulation))
	return &e.shards[h&(numFlowShards-1)]
}

func (e *StatefulEngine) tryReserveFlowSlot() bool {
	for {
		cur := e.activeFlows.Load()
		if cur >= int64(e.maxFlows) {
			return false
		}
		if e.activeFlows.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

func (e *StatefulEngine) tryReserveStreamBytes(delta int64) bool {
	if delta <= 0 {
		return true
	}
	for {
		cur := e.streamBytes.Load()
		if cur+delta > e.maxTotalStreamBytes {
			return false
		}
		if e.streamBytes.CompareAndSwap(cur, cur+delta) {
			return true
		}
	}
}

func (e *StatefulEngine) subStreamBytes(delta int64) {
	if delta <= 0 {
		return
	}
	for {
		cur := e.streamBytes.Load()
		next := cur - delta
		if next < 0 {
			next = 0
		}
		if e.streamBytes.CompareAndSwap(cur, next) {
			return
		}
	}
}

func (e *StatefulEngine) flow(key FlowKey, create bool) *flowRuntime {
	if key.Generation == 0 {
		return nil
	}
	shard := e.shardFor(key)
	shard.mu.Lock()
	if _, closed := shard.tombstones[key]; closed {
		shard.mu.Unlock()
		return nil
	}
	flow := shard.flows[key]
	if flow != nil || !create {
		shard.mu.Unlock()
		return flow
	}
	reserved := e.tryReserveFlowSlot()
	if !reserved && e.udpFlows.Load() > 0 {
		shard.mu.Unlock()
		if e.evictOneUnestablishedUDP() {
			shard.mu.Lock()
			if _, closed := shard.tombstones[key]; closed {
				shard.mu.Unlock()
				return nil
			}
			flow = shard.flows[key]
			if flow == nil {
				reserved = e.tryReserveFlowSlot()
			}
		} else {
			shard.mu.Lock()
		}
	}
	if flow == nil && reserved {
		flow = &flowRuntime{}
		shard.flows[key] = flow
		reserved = false
	}
	shard.mu.Unlock()
	if reserved {
		e.activeFlows.Add(-1)
	}
	return flow
}

func (e *StatefulEngine) closeFlow(event InspectionEvent) Result {
	var result Result
	shard := e.shardFor(event.Flow.Key)
	shard.mu.Lock()
	flow := shard.flows[event.Flow.Key]
	shard.mu.Unlock()
	if flow != nil {
		flow.mu.Lock()
		defer flow.mu.Unlock()
		if !flow.closed && !flow.incomplete && !event.Flow.PendingGaps {
			e.flushCloseDelimitedHTTP(flow, event, &result)
			e.flushSMBEOF(flow, event, &result)
		}
		flow.closed = true
		flow.incomplete = event.Flow.PendingGaps
	}
	shard.mu.Lock()
	if shard.flows[event.Flow.Key] == flow {
		delete(shard.flows, event.Flow.Key)
		if flow != nil {
			e.activeFlows.Add(-1)
			e.subStreamBytes(int64(len(flow.stream[0]) + len(flow.stream[1])))
		}
	}
	shard.tombstones[event.Flow.Key] = struct{}{}
	shard.tombstoneOrder = append(shard.tombstoneOrder, event.Flow.Key)
	tombstoneCap := max(8, (e.maxFlows+numFlowShards-1)/numFlowShards)
	for len(shard.tombstoneOrder) > tombstoneCap {
		oldest := shard.tombstoneOrder[0]
		shard.tombstoneOrder = shard.tombstoneOrder[1:]
		delete(shard.tombstones, oldest)
	}
	shard.mu.Unlock()
	if key, err := stateFlowKey(e.epoch, event.Flow); err == nil {
		_, _ = e.store.DeleteFlow(key)
	}
	return result
}

func (e *StatefulEngine) releaseFlowStream(flow *flowRuntime, direction int) {
	released := len(flow.stream[direction])
	flow.stream[direction] = nil
	flow.tcpLiterals[direction] = tcpLiteralCandidates{}
	flow.tlsHandshakeDone[direction] = false
	flow.tlsPlaintextEnd[direction] = 0
	flow.tlsHandshake[direction] = nil
	flow.tlsDoneReloads[direction] = 0
	flow.tlsDoneStateVer[direction] = 0
	flow.h2Decoders[direction] = nil
	e.subStreamBytes(int64(released))
}

// compactConsumedHTTPStream slides unconsumed trailing bytes to index 0 when a
// long-lived keep-alive HTTP connection approaches MaxStreamBytes or the
// global stream budget.
func (e *StatefulEngine) compactConsumedHTTPStream(flow *flowRuntime, direction int) {
	consumed := flow.httpNextOffset[direction]
	if consumed <= 0 || direction < 0 || direction > 1 {
		return
	}
	buf := flow.stream[direction]
	if consumed >= len(buf) {
		flow.stream[direction] = nil
	} else {
		remaining := len(buf) - consumed
		copy(buf[:remaining], buf[consumed:])
		flow.stream[direction] = buf[:remaining]
	}
	flow.httpNextOffset[direction] = 0
	if flow.httpTunnelOffset[direction] > 0 {
		flow.httpTunnelOffset[direction] = max(0, flow.httpTunnelOffset[direction]-consumed)
	}
	if flow.dnsNextOffset[direction] > 0 {
		flow.dnsNextOffset[direction] = max(0, flow.dnsNextOffset[direction]-consumed)
	}
	flow.tcpLiterals[direction] = tcpLiteralCandidates{}
	for k, cur := range flow.streamCursor {
		if k.direction == direction {
			flow.streamCursor[k] = max(0, cur-consumed)
		}
	}
	e.subStreamBytes(int64(consumed))
}

type httpStreamMessage struct {
	offset       int
	payload      []byte
	headResponse bool
}

type dnsStreamMessage struct {
	offset   int
	wire     []byte
	provider *match.DNSBufferProvider
}

func extractHTTPMessages(flow *flowRuntime, direction int, fullStreamPayload []byte, eof bool) (messages []httpStreamMessage, nextOffset int, hasTrailing bool, looksLike bool) {
	httpStart := flow.httpNextOffset[direction]
	hasTrailing = httpStart < len(fullStreamPayload)
	nextOffset = httpStart
	for nextOffset < len(fullStreamPayload) {
		if nextOffset > 0 {
			skip := 0
			for skip < 16 && nextOffset+skip < len(fullStreamPayload) && (fullStreamPayload[nextOffset+skip] == '\n' || fullStreamPayload[nextOffset+skip] == '\r') {
				skip++
			}
			if skip > 0 {
				if !match.LooksLikeHTTP(fullStreamPayload[nextOffset+skip:]) {
					break
				}
				nextOffset += skip
			}
		}
		remaining := fullStreamPayload[nextOffset:]
		if !match.LooksLikeHTTP(remaining) {
			break
		}
		looksLike = true
		headExpected := len(flow.httpPendingHead[direction]) > 0 && flow.httpPendingHead[direction][0]
		isLineResp, method, statusCode, lineOK := match.InspectHTTPFirstLine(remaining)
		connectSuccessResp := flow.httpPendingConnect && direction != flow.httpConnectDir && lineOK && isLineResp && statusCode >= 200 && statusCode < 300
		framingHead := headExpected || connectSuccessResp
		length, complete, isResp, isHeadReq, isInterimResp := match.HTTPMessageFraming(remaining, framingHead, eof)
		var msgPayload []byte
		var advance int
		if complete && length > 0 && nextOffset+length <= len(fullStreamPayload) {
			msgPayload = fullStreamPayload[nextOffset : nextOffset+length]
			advance = length
		} else if eof {
			synth, ok := match.TerminateTruncatedHTTPHeaders(remaining)
			if !ok {
				break
			}
			sl, sc, sr, sh, si := match.HTTPMessageFraming(synth, framingHead, true)
			if !sc || sl != len(synth) {
				break
			}
			isResp, isHeadReq, isInterimResp = sr, sh, si
			msgPayload = synth
			advance = len(remaining)
		} else {
			break
		}
		if !isResp {
			peer := 1 - direction
			if len(flow.httpPendingHead[peer]) < 64 {
				flow.httpPendingHead[peer] = append(flow.httpPendingHead[peer], isHeadReq)
			}
			if lineOK && strings.EqualFold(method, "CONNECT") {
				flow.httpPendingConnect = true
				flow.httpConnectDir = direction
				flow.httpTunnelOffset[direction] = nextOffset + advance
			}
		} else {
			if !isInterimResp && len(flow.httpPendingHead[direction]) > 0 {
				flow.httpPendingHead[direction] = flow.httpPendingHead[direction][1:]
			}
			if connectSuccessResp && !isInterimResp {
				flow.httpPendingConnect = false
				flow.httpTunneled = true
				flow.httpTunnelOffset[direction] = nextOffset + advance
			}
		}
		messages = append(messages, httpStreamMessage{
			offset:       nextOffset,
			payload:      msgPayload,
			headResponse: isResp && framingHead,
		})
		nextOffset += advance
	}
	return messages, nextOffset, hasTrailing, looksLike
}

func (e *StatefulEngine) flushCloseDelimitedHTTP(flow *flowRuntime, closeEvent InspectionEvent, result *Result) {
	e.snapshotMu.RLock()
	defer e.snapshotMu.RUnlock()
	snap := e.snapshot
	if snap == nil || (!snap.hasHTTPPlans && len(snap.tcpFileSizePlans) == 0) || len(snap.plans) == 0 {
		return
	}
	plans := snap.plans
	prefilter := snap.prefilter
	if prefilter != nil && !prefilter.streamHTTP.hasPlans && len(snap.txHTTPPlans) == 0 && len(snap.tcpFileSizePlans) == 0 {
		return
	}
	observeSOCKS5Tunnel(flow)
	for dir := 0; dir < 2; dir++ {
		if flow.streamOverflow[dir] || flow.lastStreamPacket[dir] == nil {
			continue
		}
		fullStream := flow.stream[dir]
		if flow.httpNextOffset[dir] >= len(fullStream) {
			continue
		}
		pkt := flow.lastStreamPacket[dir]
		headerMeta := extractPacketHeaderMeta(pkt)
		synth := InspectionEvent{
			View:       ViewStream,
			Timestamp:  flow.lastStreamTime[dir],
			Flow:       closeEvent.Flow,
			Direction:  dir,
			Packet:     pkt,
			PacketData: flow.lastStreamData[dir],
			References: flow.lastStreamRefs[dir],
		}
		if synth.Timestamp.IsZero() {
			synth.Timestamp = closeEvent.Timestamp
		}
		if flow.h2Confirmed {
			h2Start := flow.httpNextOffset[dir]
			if tunnelOff := flow.httpTunnelOffset[dir]; tunnelOff > h2Start && tunnelOff <= len(fullStream) && flow.httpTunneled {
				h2Start = tunnelOff
			}
			dec := flow.h2Decoders[dir]
			if dec == nil {
				dec = match.NewHTTP2StreamDecoder()
				flow.h2Decoders[dir] = dec
			}
			h2Payload := fullStream[h2Start:]
			if h2Msgs, consumed := dec.Consume(pkt, h2Payload, true); len(h2Msgs) > 0 || consumed > 0 {
				if len(h2Msgs) > 0 {
					e.evalHTTPProviders(snap, plans, prefilter, headerMeta, synth, flow, h2Payload, h2Msgs, result)
				}
				if h2Start+consumed > flow.httpNextOffset[dir] {
					flow.httpNextOffset[dir] = h2Start + consumed
				}
			}
			continue
		}
		messages, nextOffset, _, _ := extractHTTPMessages(flow, dir, fullStream, true)
		if len(messages) == 0 {
			continue
		}
		for _, msg := range messages {
			var sharedHTTP *match.HTTPBufferProvider
			if prefilter != nil {
				if prefilter.streamHTTP.hasPlans {
					collector := prefilter.acquireCollector()
					sharedHTTP = prefilter.collectHTTPStreamCandidates(collector, pkt, headerMeta, msg.payload, msg.headResponse)
					candidates := collector.sorted()
					e.candidatesEvaluated.Add(uint64(len(candidates)))
					if prefilter.streamHTTP.planCount > len(candidates) {
						e.rulesSkipped.Add(uint64(prefilter.streamHTTP.planCount - len(candidates)))
					}
					for _, idx := range candidates {
						e.evalHTTPPlan(plans[idx], idx, synth, flow, msg.payload, headerMeta, sharedHTTP, result)
					}
					if sharedHTTP != nil && sharedHTTP.WasDecompressed() {
						e.decompressedHTTPBodies.Add(1)
					}
					prefilter.releaseCollector(collector)
				} else if len(snap.txHTTPPlans) > 0 || len(snap.tcpFileSizePlans) > 0 {
					sharedHTTP = match.ParseHTTPStreamFramed(pkt, msg.payload, msg.headResponse)
				}
			} else {
				sharedHTTP = match.ParseHTTPStreamFramed(pkt, msg.payload, msg.headResponse)
				for idx, plan := range plans {
					if !plan.isHTTP {
						continue
					}
					e.candidatesEvaluated.Add(1)
					e.evalHTTPPlan(plan, idx, synth, flow, msg.payload, headerMeta, sharedHTTP, result)
				}
			}
			e.onHTTPMessageComplete(snap, flow, dir, synth, msg.payload, sharedHTTP, result)
		}
		flow.httpNextOffset[dir] = nextOffset
	}
}

func (e *StatefulEngine) evalHTTPProviders(
	snap *ruleSnapshot,
	plans []*CompiledRulePlan,
	prefilter *enginePrefilter,
	headerMeta packetHeaderMeta,
	event InspectionEvent,
	flow *flowRuntime,
	payload []byte,
	providers []*match.HTTPBufferProvider,
	result *Result,
) {
	for _, provider := range providers {
		if prefilter != nil {
			if prefilter.streamHTTP.hasPlans {
				collector := prefilter.acquireCollector()
				prefilter.collectParsedHTTPStream(collector, headerMeta, provider)
				candidates := collector.sorted()
				e.candidatesEvaluated.Add(uint64(len(candidates)))
				if prefilter.streamHTTP.planCount > len(candidates) {
					e.rulesSkipped.Add(uint64(prefilter.streamHTTP.planCount - len(candidates)))
				}
				for _, idx := range candidates {
					e.evalHTTPPlan(plans[idx], idx, event, flow, payload, headerMeta, provider, result)
				}
				if provider != nil && provider.WasDecompressed() {
					e.decompressedHTTPBodies.Add(1)
				}
				prefilter.releaseCollector(collector)
			}
		} else {
			for idx, plan := range plans {
				if !plan.isHTTP {
					continue
				}
				e.candidatesEvaluated.Add(1)
				e.evalHTTPPlan(plan, idx, event, flow, payload, headerMeta, provider, result)
			}
		}
		e.onHTTPMessageComplete(snap, flow, event.Direction, event, payload, provider, result)
	}
}

func (e *StatefulEngine) evalSpecialStreamPlan(
	plan *CompiledRulePlan,
	event InspectionEvent,
	flow *flowRuntime,
	payload []byte,
	headerMeta packetHeaderMeta,
	opts match.StreamEvalOptions,
	result *Result,
) bool {
	if plan == nil || !plan.acceptsStream {
		return false
	}
	if !matchFlow(plan.Flow, flow, event.Direction) {
		return false
	}
	if headerMeta.hasAddr && !matchRuleHeaderFast(plan.Rule, headerMeta) {
		return false
	}
	if len(plan.StreamSize) > 0 && !plan.matchStreamSize(flow, false) {
		return false
	}
	if !plan.matchFlowMetrics(flow, event.Timestamp) {
		return false
	}
	matched, _, err := plan.matchWithOptions(event, flow, payload, opts)
	if err != nil {
		e.diagnostic(result, event, plan.Rule, "match-error", err.Error())
		return false
	}
	if !matched {
		return false
	}
	stateResult, err := e.applyState(plan, event, flow)
	if err != nil {
		e.diagnostic(result, event, plan.Rule, "state-error", err.Error())
		return false
	}
	if !stateResult.qualified {
		return true
	}
	if !stateResult.emit || plan.NoAlert {
		e.suppressed.Add(1)
		return true
	}
	alert := buildAlert(plan.Rule, event)
	result.Alerts = append(result.Alerts, alert)
	e.alerts.Add(1)
	return true
}

func (e *StatefulEngine) onHTTPMessageComplete(
	snap *ruleSnapshot,
	flow *flowRuntime,
	dir int,
	event InspectionEvent,
	payload []byte,
	provider *match.HTTPBufferProvider,
	result *Result,
) {
	if snap == nil || flow == nil || provider == nil {
		return
	}
	if len(snap.tcpFileSizePlans) > 0 {
		if body := provider.Get(modifier.FileData); len(body) > 0 {
			headerMeta := extractPacketHeaderMeta(event.Packet)
			appProto := "http"
			if flow.appProto != "" {
				appProto = flow.appProto
			}
			opts := match.StreamEvalOptions{
				SharedHTTP:       provider,
				FlowAppProto:     appProto,
				StatefulFileMode: true,
			}
			for _, idx := range snap.tcpFileSizePlans {
				e.evalSpecialStreamPlan(snap.plans[idx], event, flow, payload, headerMeta, opts, result)
			}
		}
	}
	if len(snap.txHTTPPlans) == 0 {
		return
	}
	if provider.IsRequest() && !provider.IsResponse() {
		if len(flow.httpReqQueue) < 64 {
			flow.httpReqQueue = append(flow.httpReqQueue, provider)
		}
		return
	}
	if !provider.IsResponse() {
		return
	}
	if bytes.Equal(provider.Get(modifier.HTTPStatCode), []byte("100")) {
		return
	}
	if len(flow.httpReqQueue) == 0 {
		return
	}
	req := flow.httpReqQueue[0]
	flow.httpReqQueue = flow.httpReqQueue[1:]
	txProv := match.NewTransactionalHTTPProvider(req, provider)
	if txProv == nil {
		return
	}
	clientDir := 1 - dir
	if flow.roleConfirmed {
		clientDir = flow.clientDirectionIndex()
	}
	txPkt := flow.lastStreamPacket[clientDir]
	txData := flow.lastStreamData[clientDir]
	txRefs := flow.lastStreamRefs[clientDir]
	if txPkt == nil {
		txPkt = event.Packet
		txData = event.PacketData
		txRefs = event.References
	}
	txEvent := InspectionEvent{
		View:       ViewStream,
		Timestamp:  event.Timestamp,
		Flow:       event.Flow,
		Direction:  clientDir,
		Packet:     txPkt,
		PacketData: txData,
		References: txRefs,
	}
	txMeta := extractPacketHeaderMeta(txEvent.Packet)
	appProto := "http"
	if flow.appProto != "" {
		appProto = flow.appProto
	}
	opts := match.StreamEvalOptions{
		SharedHTTP:       txProv,
		FlowAppProto:     appProto,
		StatefulFileMode: true,
	}
	for _, idx := range snap.txHTTPPlans {
		e.evalSpecialStreamPlan(snap.plans[idx], txEvent, flow, payload, txMeta, opts, result)
	}
}

func (e *StatefulEngine) evalTransactionalTLS(
	snap *ruleSnapshot,
	flow *flowRuntime,
	dir int,
	event InspectionEvent,
	tlsPayload []byte,
	sharedTLS *match.TLSBufferProvider,
	result *Result,
) {
	if snap == nil || flow == nil || len(snap.txTLSPlans) == 0 {
		return
	}
	if sharedTLS != nil && dir >= 0 && dir <= 1 {
		flow.tlsHandshake[dir] = sharedTLS
	}
	clientDir := 0
	if flow.roleConfirmed {
		clientDir = flow.clientDirectionIndex()
	}
	serverDir := 1 - clientDir
	if flow.tlsHandshake[clientDir] == nil || flow.tlsHandshake[serverDir] == nil {
		return
	}
	txTLS := match.NewTransactionalTLSProvider(flow.tlsHandshake[clientDir], flow.tlsHandshake[serverDir])
	if txTLS == nil {
		return
	}
	txPkt := flow.lastStreamPacket[clientDir]
	txData := flow.lastStreamData[clientDir]
	txRefs := flow.lastStreamRefs[clientDir]
	if txPkt == nil {
		txPkt = event.Packet
		txData = event.PacketData
		txRefs = event.References
	}
	txEvent := InspectionEvent{
		View:       ViewStream,
		Timestamp:  event.Timestamp,
		Flow:       event.Flow,
		Direction:  clientDir,
		Packet:     txPkt,
		PacketData: txData,
		References: txRefs,
	}
	txMeta := extractPacketHeaderMeta(txEvent.Packet)
	appProto := "tls"
	if flow.appProto != "" {
		appProto = flow.appProto
	}
	opts := match.StreamEvalOptions{
		SharedTLS:        txTLS,
		FlowAppProto:     appProto,
		StatefulFileMode: true,
	}
	for _, idx := range snap.txTLSPlans {
		plan := snap.plans[idx]
		if plan == nil || plan.Rule == nil {
			continue
		}
		txKey := ruleDirection{gid: plan.Rule.Gid, sid: plan.Rule.Sid, direction: -2}
		if flow.tlsMatched[txKey] {
			continue
		}
		if e.evalSpecialStreamPlan(plan, txEvent, flow, tlsPayload, txMeta, opts, result) {
			if flow.tlsMatched == nil {
				flow.tlsMatched = make(map[ruleDirection]bool, 2)
			}
			flow.tlsMatched[txKey] = true
		}
	}
}

func fileSubDir(flow *flowRuntime, dir int) uint8 {
	if flow == nil {
		return rule.SubDirAny
	}
	toSrv, known := flow.toServer(dir)
	if !known {
		return rule.SubDirAny
	}
	if toSrv {
		return rule.SubDirToServer
	}
	return rule.SubDirToClient
}

func looksLikeSMBStream(b []byte) bool {
	if len(b) >= 4 && b[0] == 0x81 {
		return true
	}
	return len(b) >= 8 && b[0] == 0x00 &&
		(bytes.Equal(b[4:8], []byte{0xff, 'S', 'M', 'B'}) ||
			bytes.Equal(b[4:8], []byte{0xfe, 'S', 'M', 'B'}) ||
			bytes.Equal(b[4:8], []byte{0xfd, 'S', 'M', 'B'}))
}

func (e *StatefulEngine) evalSMBFiles(
	snap *ruleSnapshot,
	flow *flowRuntime,
	baseEvent InspectionEvent,
	ts time.Time,
	files []match.SMBFileTransfer,
	result *Result,
) {
	if snap == nil || flow == nil || len(snap.smbFilePlans) == 0 || len(files) == 0 {
		return
	}
	for _, f := range files {
		if len(f.Data) == 0 {
			continue
		}
		pkt := flow.lastStreamPacket[f.Direction]
		data := flow.lastStreamData[f.Direction]
		refs := flow.lastStreamRefs[f.Direction]
		if pkt == nil {
			pkt = baseEvent.Packet
			data = baseEvent.PacketData
			refs = baseEvent.References
		}
		fileEvent := InspectionEvent{
			View:       ViewStream,
			Timestamp:  ts,
			Flow:       baseEvent.Flow,
			Direction:  f.Direction,
			Packet:     pkt,
			PacketData: data,
			References: refs,
		}
		fileMeta := extractPacketHeaderMeta(fileEvent.Packet)
		opts := match.StreamEvalOptions{
			StatefulFileMode: true,
			HasExplicitFile:  true,
			ExplicitFileData: f.Data,
			ExplicitFileDir:  fileSubDir(flow, f.Direction),
			FlowAppProto:     "smb",
		}
		for _, idx := range snap.smbFilePlans {
			e.evalSpecialStreamPlan(snap.plans[idx], fileEvent, flow, f.Data, fileMeta, opts, result)
		}
	}
}

func (e *StatefulEngine) evalSMBAndDCERPC(
	snap *ruleSnapshot,
	flow *flowRuntime,
	event InspectionEvent,
	fullStreamPayload []byte,
	result *Result,
) {
	if snap == nil || flow == nil || event.Direction < 0 || event.Direction > 1 {
		return
	}
	if !snap.hasSMBPlans && !snap.hasDCERPCPlans {
		return
	}
	if flow.smbTracker != nil || looksLikeSMBStream(fullStreamPayload) || looksLikeSMBStream(flow.stream[1-event.Direction]) {
		if flow.smbTracker == nil {
			flow.smbTracker = match.NewSMBStreamTracker()
		}
		if flow.appProto == "" {
			flow.appProto = "smb"
		}
		off := flow.smbStreamOffset[event.Direction]
		if off > len(fullStreamPayload) {
			off = len(fullStreamPayload)
		}
		delta := fullStreamPayload[off:]
		flow.smbStreamOffset[event.Direction] = len(fullStreamPayload)
		if len(delta) == 0 {
			return
		}
		pipeChunks, completedFiles := flow.smbTracker.Consume(event.Direction, delta)
		for pDir := 0; pDir < 2; pDir++ {
			if len(pipeChunks[pDir]) == 0 {
				continue
			}
			pdus := flow.dcerpcState.FeedPipeBytes(pDir, pipeChunks[pDir])
			if len(pdus) == 0 || len(snap.smbDCERPCPlans) == 0 {
				continue
			}
			pkt := flow.lastStreamPacket[pDir]
			data := flow.lastStreamData[pDir]
			refs := flow.lastStreamRefs[pDir]
			if pkt == nil {
				pkt = event.Packet
				data = event.PacketData
				refs = event.References
			}
			pduEvent := InspectionEvent{
				View:       ViewStream,
				Timestamp:  event.Timestamp,
				Flow:       event.Flow,
				Direction:  pDir,
				Packet:     pkt,
				PacketData: data,
				References: refs,
			}
			pduMeta := extractPacketHeaderMeta(pduEvent.Packet)
			opts := match.StreamEvalOptions{
				DCERPCBindings:   flow.dcerpcState.Bindings,
				DCERPCCallOpnums: flow.dcerpcState.CallOpnums,
				FlowAppProto:     "smb",
				StatefulFileMode: true,
			}
			for _, pdu := range pdus {
				for _, idx := range snap.smbDCERPCPlans {
					e.evalSpecialStreamPlan(snap.plans[idx], pduEvent, flow, pdu, pduMeta, opts, result)
				}
			}
		}
		e.evalSMBFiles(snap, flow, event, event.Timestamp, completedFiles, result)
		return
	}
	if snap.hasDCERPCPlans && len(fullStreamPayload) >= 16 && fullStreamPayload[0] == 5 && (fullStreamPayload[1] == 0 || fullStreamPayload[1] == 1) {
		off := flow.dcerpcStreamOffset[event.Direction]
		if off > len(fullStreamPayload) {
			off = len(fullStreamPayload)
		}
		delta := fullStreamPayload[off:]
		flow.dcerpcStreamOffset[event.Direction] = len(fullStreamPayload)
		if len(delta) == 0 {
			return
		}
		pdus := flow.dcerpcState.FeedPipeBytes(event.Direction, delta)
		if len(pdus) == 0 || len(snap.smbDCERPCPlans) == 0 {
			return
		}
		pduMeta := extractPacketHeaderMeta(event.Packet)
		appProto := flow.appProto
		if appProto == "" {
			appProto = "dcerpc"
		}
		opts := match.StreamEvalOptions{
			DCERPCBindings:   flow.dcerpcState.Bindings,
			DCERPCCallOpnums: flow.dcerpcState.CallOpnums,
			FlowAppProto:     appProto,
			StatefulFileMode: true,
		}
		for _, pdu := range pdus {
			for _, idx := range snap.smbDCERPCPlans {
				e.evalSpecialStreamPlan(snap.plans[idx], event, flow, pdu, pduMeta, opts, result)
			}
		}
	}
}

func (e *StatefulEngine) flushSMBEOF(flow *flowRuntime, closeEvent InspectionEvent, result *Result) {
	if flow == nil || flow.smbTracker == nil {
		return
	}
	e.snapshotMu.RLock()
	defer e.snapshotMu.RUnlock()
	snap := e.snapshot
	if snap == nil || len(snap.smbFilePlans) == 0 {
		return
	}
	files := flow.smbTracker.FlushEOF()
	e.evalSMBFiles(snap, flow, closeEvent, eventTime(closeEvent), files, result)
}

func (e *StatefulEngine) evalHTTPPlan(plan *CompiledRulePlan, index int, event InspectionEvent, flow *flowRuntime, payload []byte, headerMeta packetHeaderMeta, sharedHTTP *match.HTTPBufferProvider, result *Result) {
	if !plan.isHTTP || !plan.acceptsStream || plan.isTransactional || plan.isSMBDCERPC || plan.usesSMBFileOrSize {
		return
	}
	if !matchFlow(plan.Flow, flow, event.Direction) {
		return
	}
	if headerMeta.hasAddr && !matchRuleHeaderFast(plan.Rule, headerMeta) {
		return
	}
	if len(plan.StreamSize) > 0 && !plan.matchStreamSize(flow, false) {
		return
	}
	if !plan.matchFlowMetrics(flow, event.Timestamp) {
		return
	}
	appProto := "http"
	if flow != nil && flow.appProto != "" {
		appProto = flow.appProto
	}
	matched, _, err := plan.matchWithShared(event, flow, payload, sharedHTTP, nil, nil, appProto)
	if err != nil {
		e.diagnostic(result, event, plan.Rule, "match-error", err.Error())
		return
	}
	if !matched {
		return
	}
	stateResult, err := e.applyState(plan, event, flow)
	if err != nil {
		e.diagnostic(result, event, plan.Rule, "state-error", err.Error())
		return
	}
	if !stateResult.qualified {
		return
	}
	if !stateResult.emit || plan.NoAlert {
		e.suppressed.Add(1)
		return
	}
	alert := buildAlert(plan.Rule, event)
	result.Alerts = append(result.Alerts, alert)
	e.alerts.Add(1)
}

func (e *StatefulEngine) inspect(event InspectionEvent, flowCapacityExceeded bool) Result {
	var result Result
	if event.View == ViewNormalizedPacket {
		populatePacketEndpoints(&event)
	}
	flow := e.flow(event.Flow.Key, event.Flow.Key.Generation != 0 && event.Flow.IPProtocol != uint8(layers.IPProtocolUDP))
	if flow != nil {
		flow.mu.Lock()
		if flow.closed {
			flow.mu.Unlock()
			flow = nil
		} else {
			defer flow.mu.Unlock()
		}
	}
	flowUnavailable := flowCapacityExceeded || (event.Flow.Key.Generation != 0 && flow == nil)
	if flowUnavailable {
		e.diagnostic(&result, event, nil, "flow-unavailable", "flow is closed or engine flow capacity was exceeded")
		if event.View != ViewNormalizedPacket {
			return result
		}
	}
	if flow != nil {
		if event.View == ViewNormalizedPacket {
			e.emitTaggedAlerts(flow, event, &result)
			if event.Direction >= 0 && event.Direction < len(flow.packetMatches) {
				clear(flow.packetMatches[event.Direction])
			}
		}
		if flow.transport == 0 {
			flow.transport = event.Flow.IPProtocol
			if flow.transport == 0 {
				flow.transport = uint8(layers.IPProtocolTCP)
			}
		}
		if event.View == ViewNormalizedPacket && event.Packet != nil {
			if tcp, _ := event.Packet.Layer(layers.LayerTypeTCP).(*layers.TCP); tcp != nil {
				flow.observeTCP(event.Direction, tcp)
			} else if event.Packet.Layer(layers.LayerTypeDNS) != nil && flow.appProto == "" {
				flow.appProto = "dns"
			} else if udp, _ := event.Packet.Layer(layers.LayerTypeUDP).(*layers.UDP); udp != nil && flow.appProto == "" {
				if detected := match.DetectAppLayerProtocol(udp.LayerPayload()); detected != "" {
					flow.appProto = detected
				}
			}
		}
		if event.View == ViewNormalizedPacket {
			wireBytes := len(event.PacketData)
			if wireBytes == 0 && event.Packet != nil {
				wireBytes = len(event.Packet.Data())
			}
			flow.observeFlowPacket(event.Direction, wireBytes, event.Timestamp)
		}
		if event.View == ViewStream {
			if event.Flow.PendingGaps || flow.incomplete {
				e.diagnostic(&result, event, nil, "incomplete-flow", "stream event rejected because the flow has pending gaps")
				return result
			}
			if event.Direction < 0 || event.Direction > 1 {
				e.diagnostic(&result, event, nil, "invalid-direction", "stream event has an invalid direction")
				return result
			}
			if flow.streamOverflow[event.Direction] {
				return result
			}
			if len(flow.stream[event.Direction])+len(event.Payload) > e.maxStreamBytes && flow.httpNextOffset[event.Direction] > 0 {
				e.compactConsumedHTTPStream(flow, event.Direction)
			}
			if len(flow.stream[event.Direction])+len(event.Payload) > e.maxStreamBytes {
				flow.streamOverflow[event.Direction] = true
				e.releaseFlowStream(flow, event.Direction)
				e.diagnostic(&result, event, nil, "stream-limit", "stream buffer capacity exceeded")
				return result
			}
			delta := int64(len(event.Payload))
			if !e.tryReserveStreamBytes(delta) {
				if flow.httpNextOffset[event.Direction] > 0 {
					e.compactConsumedHTTPStream(flow, event.Direction)
				}
				if !e.tryReserveStreamBytes(delta) {
					flow.streamOverflow[event.Direction] = true
					e.releaseFlowStream(flow, event.Direction)
					e.diagnostic(&result, event, nil, "stream-global-limit", "global stream buffer capacity exceeded")
					return result
				}
			}
			flow.stream[event.Direction] = append(flow.stream[event.Direction], event.Payload...)
			if event.Packet != nil {
				flow.lastStreamPacket[event.Direction] = event.Packet
				flow.lastStreamData[event.Direction] = event.PacketData
				flow.lastStreamTime[event.Direction] = event.Timestamp
				flow.lastStreamRefs[event.Direction] = event.References
			}
		}
	}

	e.snapshotMu.RLock()
	defer e.snapshotMu.RUnlock()
	snap := e.snapshot
	if snap == nil || len(snap.plans) == 0 {
		return result
	}
	plans := snap.plans
	prefilter := snap.prefilter

	httpOffset := 0
	var httpPayload []byte
	var httpHeadResponse bool
	var fullStreamPayload []byte
	var tlsStreamPayload []byte
	var httpMessages []httpStreamMessage
	var httpHasTrailing bool
	var httpLooksLike bool
	nextHTTPOffset := 0
	var dnsMessages []dnsStreamMessage
	var dnsPayload []byte
	var sharedDNS *match.DNSBufferProvider
	nextDNSOffset := 0
	var h2Messages []*match.HTTPBufferProvider
	var h2Payload []byte
	nextH2Offset := 0
	if event.View == ViewStream && flow != nil {
		observeSOCKS5Tunnel(flow)
		fullStreamPayload = flow.stream[event.Direction]
		tlsStreamPayload = fullStreamPayload
		if tunnelOff := flow.httpTunnelOffset[event.Direction]; tunnelOff > 0 && tunnelOff <= len(fullStreamPayload) && (flow.httpTunneled || (flow.httpPendingConnect && event.Direction == flow.httpConnectDir)) {
			tlsStreamPayload = fullStreamPayload[tunnelOff:]
		}
		if match.LooksLikeHTTP2ClientPreface(tlsStreamPayload) {
			flow.h2Confirmed = true
		}
		httpStart := flow.httpNextOffset[event.Direction]
		httpOffset = httpStart
		if !flow.h2Confirmed && (snap.hasHTTPPlans || len(snap.tcpFileSizePlans) > 0 || ((snap.hasTLSPlans || snap.hasAppLayerPlans) && !flow.httpTunneled)) {
			httpMessages, nextHTTPOffset, httpHasTrailing, httpLooksLike = extractHTTPMessages(flow, event.Direction, fullStreamPayload, false)
			if len(httpMessages) > 0 {
				httpOffset = httpMessages[0].offset
				httpPayload = httpMessages[0].payload
				httpHeadResponse = httpMessages[0].headResponse
			}
		} else {
			httpHasTrailing = httpStart < len(fullStreamPayload)
		}
		if (snap.hasHTTPPlans || snap.hasAppLayerPlans) && flow.h2Confirmed {
			h2Start := flow.httpNextOffset[event.Direction]
			if tunnelOff := flow.httpTunnelOffset[event.Direction]; tunnelOff > h2Start && tunnelOff <= len(fullStreamPayload) && flow.httpTunneled {
				h2Start = tunnelOff
			}
			dec := flow.h2Decoders[event.Direction]
			if dec == nil {
				dec = match.NewHTTP2StreamDecoder()
				flow.h2Decoders[event.Direction] = dec
			}
			h2Payload = fullStreamPayload[h2Start:]
			var h2Consumed int
			h2Messages, h2Consumed = dec.Consume(event.Packet, h2Payload, false)
			nextH2Offset = h2Start + h2Consumed
			for _, msg := range h2Messages {
				if msg != nil && msg.IsDoH() {
					flow.appProto = "doh2"
					break
				}
			}
			if !snap.hasHTTPPlans {
				h2Messages = nil
			}
		}
		if snap.hasDNSPlans && flow.dnsNextOffset[event.Direction] >= 0 {
			nextDNSOffset = flow.dnsNextOffset[event.Direction]
			for nextDNSOffset < len(fullStreamPayload) {
				msgLen, wire, complete, invalid := match.TCPDNSMessageFraming(fullStreamPayload[nextDNSOffset:])
				if invalid {
					if nextDNSOffset == 0 {
						flow.dnsNextOffset[event.Direction] = -1
					}
					break
				}
				if !complete || msgLen <= 0 {
					break
				}
				provider := match.ParseTCPDNSMessage(wire)
				if provider == nil {
					if nextDNSOffset == 0 {
						flow.dnsNextOffset[event.Direction] = -1
					}
					break
				}
				dnsMessages = append(dnsMessages, dnsStreamMessage{
					offset:   nextDNSOffset,
					wire:     wire,
					provider: provider,
				})
				nextDNSOffset += msgLen
			}
			if len(dnsMessages) > 0 {
				dnsPayload = dnsMessages[0].wire
				sharedDNS = dnsMessages[0].provider
			}
		}
		observeStreamAppProto(flow, fullStreamPayload, tlsStreamPayload, len(httpMessages) > 0 || httpLooksLike, len(dnsMessages) > 0)
		e.evalSMBAndDCERPC(snap, flow, event, fullStreamPayload, &result)
	}

	var sharedHTTP *match.HTTPBufferProvider
	var sharedTLS *match.TLSBufferProvider
	var headerMeta packetHeaderMeta
	currentReloads := e.reloads.Load()

	evalPlan := func(index int) {
		plan := plans[index]
		if plan.isTransactional || plan.isSMBDCERPC || plan.usesSMBFileOrSize {
			return
		}
		if flowUnavailable && !plan.stateless() {
			return
		}
		switch event.View {
		case ViewNormalizedPacket:
			if !plan.acceptsPacket {
				return
			}
		case ViewStream:
			if !plan.acceptsStream {
				return
			}
		default:
			if !plan.acceptsView(event.View) {
				return
			}
		}
		if !matchFlow(plan.Flow, flow, event.Direction) {
			return
		}
		if headerMeta.hasAddr && !matchRuleHeaderFast(plan.Rule, headerMeta) {
			return
		}
		if len(plan.StreamSize) > 0 {
			if !plan.matchStreamSize(flow, event.View == ViewNormalizedPacket) {
				return
			}
		}
		if !plan.matchFlowMetrics(flow, event.Timestamp) {
			return
		}
		var streamKey ruleDirection
		if plan.Rule != nil {
			streamKey = ruleDirection{gid: plan.Rule.Gid, sid: plan.Rule.Sid, direction: event.Direction}
		} else {
			streamKey = ruleDirection{sid: -index - 1, direction: event.Direction}
		}
		var streamPayload []byte
		cursor := 0
		isHTTP := plan.isHTTP
		isTLS := plan.isTLS
		isDNS := plan.isDNS
		if event.View == ViewStream && flow != nil && isTLS && flow.tlsMatched[streamKey] {
			// TLS buffers are handshake-scoped. Once a rule matched a
			// direction, later stream frames repeat the same certificate or
			// SNI data and must not produce duplicate alerts or state effects.
			return
		}
		if event.View == ViewStream && flow != nil && isTLS && flow.tlsHandshakeDone[event.Direction] &&
			flow.tlsDoneReloads[event.Direction] == currentReloads &&
			flow.tlsDoneStateVer[event.Direction] == flow.stateMutations {
			return
		}
		streamOnce := event.View == ViewStream && !isHTTP && !isTLS && !isDNS && !plan.hasContentOrDCERPC
		streamOnceKey := streamKey
		if streamOnce && plan.hasAppLayerCheck && len(plan.StreamSize) == 0 && len(plan.FlowAge) == 0 && len(plan.FlowPkts) == 0 && len(plan.FlowBytes) == 0 &&
			(plan.Flow == nil || (!plan.Flow.ToServer && !plan.Flow.ToClient)) {
			streamOnceKey.direction = -1
		}
		if streamOnce && flow != nil && flow.streamOnceMatched[streamOnceKey] {
			return
		}
		if event.View == ViewStream && flow != nil {
			switch {
			case isHTTP:
				cursor = httpOffset
				streamPayload = httpPayload
				if len(streamPayload) == 0 {
					return
				}
			case isTLS:
				streamPayload = tlsStreamPayload
				if len(streamPayload) == 0 {
					return
				}
			case isDNS:
				streamPayload = dnsPayload
				if len(streamPayload) == 0 {
					return
				}
			default:
				cursor = flow.streamCursor[streamKey]
				streamPayload = fullStreamPayload
				if flow.streamCursor == nil {
					flow.streamCursor = make(map[ruleDirection]int, 4)
				}
				flow.streamCursor[streamKey] = len(streamPayload)
			}
		}
		var planHTTP *match.HTTPBufferProvider
		if isHTTP {
			planHTTP = sharedHTTP
		}
		var planTLS *match.TLSBufferProvider
		if isTLS {
			planTLS = sharedTLS
		}
		var planDNS *match.DNSBufferProvider
		if isDNS {
			planDNS = sharedDNS
		}
		effectiveAppProto := ""
		if plan.hasAppLayerCheck && flow != nil {
			effectiveAppProto = flow.appProto
			if effectiveAppProto == "" {
				if event.View == ViewStream {
					effectiveAppProto = "undetermined"
				} else if event.Packet != nil && flow.transport == uint8(layers.IPProtocolTCP) {
					if tl := event.Packet.TransportLayer(); tl != nil && len(tl.LayerPayload()) == 0 {
						effectiveAppProto = "undetermined"
					}
				}
			}
		}
		if event.View == ViewStream && !isHTTP && !isTLS && !isDNS && !streamOnce {
			if g := plan.anchoredPrefix; g != nil {
				end := min(len(streamPayload), g.maxEnd)
				if end < g.offset+len(g.literal) || !match.ContainsLiteral(streamPayload[g.offset:end], g.literal, g.caseless) {
					return
				}
			}
			if cursor > 0 && plan.pureLiteralStream && !plan.hasNewStreamEvidence(streamPayload, cursor) {
				return
			}
			if flow != nil && len(streamPayload) >= 64<<10 && len(plan.reqStreamLits) > 1 {
				if flow.tcpMissingReloads[event.Direction] != currentReloads {
					flow.tcpMissingLit[event.Direction] = nil
					flow.tcpMissingReloads[event.Direction] = currentReloads
				}
				missingMap := flow.tcpMissingLit[event.Direction]
				if st, cached := missingMap[index]; cached && int(st.litIdx) < len(plan.reqStreamLits) && st.checkedLen <= len(streamPayload) {
					req := plan.reqStreamLits[st.litIdx]
					deltaStart := max(0, st.checkedLen-len(req.literal)+1)
					if !match.ContainsLiteral(streamPayload[deltaStart:], req.literal, req.caseless) {
						st.checkedLen = len(streamPayload)
						missingMap[index] = st
						return
					}
					delete(missingMap, index)
				}
				for k, req := range plan.reqStreamLits {
					if !match.ContainsLiteral(streamPayload, req.literal, req.caseless) {
						if missingMap == nil {
							missingMap = make(map[int]tcpMissingLitState, 8)
							flow.tcpMissingLit[event.Direction] = missingMap
						}
						if len(missingMap) < 512 {
							missingMap[index] = tcpMissingLitState{litIdx: uint16(k), checkedLen: len(streamPayload)}
						}
						return
					}
				}
			}
		}
		matched, evidenceEnd, err := plan.matchWithShared(event, flow, streamPayload, planHTTP, planTLS, planDNS, effectiveAppProto)
		if err != nil {
			e.diagnostic(&result, event, plan.Rule, "match-error", err.Error())
			return
		}
		if !matched {
			return
		}
		if event.View == ViewStream && !isHTTP && !isTLS && !isDNS && !streamOnce && evidenceEnd <= cursor {
			return
		}
		var packetMetadata *gopacket.PacketMetadata
		if plan.acceptsPacket && plan.acceptsStream && flow != nil && event.Packet != nil &&
			event.Direction >= 0 && event.Direction < len(flow.packetMatches) {
			// The adapter passes the same packet to both views. Apply each
			// qualification once per packet.
			packetMetadata = event.Packet.Metadata()
			if event.View == ViewStream && packetMetadata != nil && flow.packetMatches[event.Direction][plan] == packetMetadata {
				return
			}
		}
		stateResult, err := e.applyState(plan, event, flow)
		if err != nil {
			e.diagnostic(&result, event, plan.Rule, "state-error", err.Error())
			return
		}
		if event.View == ViewStream && flow != nil && isTLS {
			if flow.tlsMatched == nil {
				flow.tlsMatched = make(map[ruleDirection]bool, 2)
			}
			flow.tlsMatched[streamKey] = true
		}
		if streamOnce && flow != nil {
			if flow.streamOnceMatched == nil {
				flow.streamOnceMatched = make(map[ruleDirection]bool)
			}
			flow.streamOnceMatched[streamOnceKey] = true
		}
		if !stateResult.qualified {
			return
		}
		if event.View == ViewNormalizedPacket && packetMetadata != nil {
			matches := &flow.packetMatches[event.Direction]
			if *matches == nil {
				*matches = make(map[*CompiledRulePlan]*gopacket.PacketMetadata)
			}
			(*matches)[plan] = packetMetadata
		}
		if !stateResult.emit || plan.NoAlert {
			e.suppressed.Add(1)
			return
		}
		alert := buildAlert(plan.Rule, event)
		result.Alerts = append(result.Alerts, alert)
		e.alerts.Add(1)
		if plan.Tag != nil && flow != nil {
			tag := flowTag{plan: plan, unit: plan.Tag.Unit}
			switch plan.Tag.Unit {
			case "packets":
				tag.remaining = uint64(plan.Tag.Count)
			case "seconds":
				tag.expiresAt = eventTime(event).Add(time.Duration(plan.Tag.Count) * time.Second)
			}
			flow.tags = append(flow.tags, tag)
		}
	}

	if prefilter != nil && (event.View == ViewStream || event.View == ViewNormalizedPacket) {
		collector := prefilter.acquireCollector()
		if event.View == ViewStream {
			var httpFastFailed, tlsFastFailed bool
			sharedHTTP, sharedTLS, headerMeta, httpFastFailed, tlsFastFailed = prefilter.collectStreamCandidates(collector, event.Packet, flow, event.Direction, fullStreamPayload, tlsStreamPayload, httpPayload, httpHeadResponse, httpHasTrailing, httpLooksLike, sharedDNS, currentReloads)
			if httpFastFailed {
				e.streamFastFailHTTP.Add(1)
			}
			if tlsFastFailed {
				e.streamFastFailTLS.Add(1)
			}
		} else {
			headerMeta = prefilter.collectPacketCandidates(collector, event.Packet)
		}
		candidates := collector.sorted()
		e.candidatesEvaluated.Add(uint64(len(candidates)))
		if len(plans) > len(candidates) {
			e.rulesSkipped.Add(uint64(len(plans) - len(candidates)))
		}
		for _, index := range candidates {
			evalPlan(index)
		}
		if sharedHTTP != nil && sharedHTTP.WasDecompressed() {
			e.decompressedHTTPBodies.Add(1)
		}
		prefilter.releaseCollector(collector)
	} else {
		if event.View == ViewStream && len(httpPayload) > 0 && snap.hasHTTPPlans {
			sharedHTTP = match.ParseHTTPStreamFramed(event.Packet, httpPayload, httpHeadResponse)
		}
		if event.View == ViewStream && len(tlsStreamPayload) > 0 && snap.hasTLSPlans && match.LooksLikeTLS(tlsStreamPayload) {
			if flow != nil && flow.tlsHandshakeDone[event.Direction] {
				if flow.tlsDoneReloads[event.Direction] != currentReloads || flow.tlsDoneStateVer[event.Direction] != flow.stateMutations {
					tlsInput := tlsStreamPayload[:min(len(tlsStreamPayload), max(flow.tlsPlaintextEnd[event.Direction], 5))]
					sharedTLS = match.ParseTLSStream(event.Packet, tlsInput)
				}
			} else {
				sharedTLS = match.ParseTLSStream(event.Packet, tlsStreamPayload)
			}
		}
		e.candidatesEvaluated.Add(uint64(len(plans)))
		for index := range plans {
			evalPlan(index)
		}
	}
	if event.View == ViewStream && flow != nil && len(httpPayload) > 0 {
		if sharedHTTP == nil && (len(snap.txHTTPPlans) > 0 || len(snap.tcpFileSizePlans) > 0) {
			sharedHTTP = match.ParseHTTPStreamFramed(event.Packet, httpPayload, httpHeadResponse)
		}
		e.onHTTPMessageComplete(snap, flow, event.Direction, event, httpPayload, sharedHTTP, &result)
	}
	if event.View == ViewStream && flow != nil && len(snap.txTLSPlans) > 0 && len(tlsStreamPayload) > 0 {
		if sharedTLS == nil && match.LooksLikeTLS(tlsStreamPayload) {
			if flow.tlsHandshakeDone[event.Direction] {
				if flow.tlsDoneReloads[event.Direction] != currentReloads || flow.tlsDoneStateVer[event.Direction] != flow.stateMutations {
					tlsInput := tlsStreamPayload[:min(len(tlsStreamPayload), max(flow.tlsPlaintextEnd[event.Direction], 5))]
					sharedTLS = match.ParseTLSStream(event.Packet, tlsInput)
				}
			} else {
				sharedTLS = match.ParseTLSStream(event.Packet, tlsStreamPayload)
			}
		}
		e.evalTransactionalTLS(snap, flow, event.Direction, event, tlsStreamPayload, sharedTLS, &result)
	}
	if event.View == ViewStream && flow != nil && event.Direction >= 0 && event.Direction <= 1 {
		if flow.tlsHandshakeDone[event.Direction] {
			flow.tlsDoneReloads[event.Direction] = currentReloads
			flow.tlsDoneStateVer[event.Direction] = flow.stateMutations
		} else if sharedTLS != nil && sharedTLS.HandshakeClosed() {
			flow.tlsHandshakeDone[event.Direction] = true
			flow.tlsPlaintextEnd[event.Direction] = sharedTLS.PlaintextEnd()
			flow.tlsDoneReloads[event.Direction] = currentReloads
			flow.tlsDoneStateVer[event.Direction] = flow.stateMutations
		}
	}

	// Evaluate any decoded plaintext HTTP/2 (h2c) transactions in this stream event.
	if len(h2Messages) > 0 {
		if !headerMeta.hasAddr && event.Packet != nil {
			headerMeta = extractPacketHeaderMeta(event.Packet)
		}
		e.evalHTTPProviders(snap, plans, prefilter, headerMeta, event, flow, h2Payload, h2Messages, &result)
	}

	// Evaluate any subsequent coalesced/pipelined HTTP messages in the same
	// stream event using only HTTP rules while keeping non-HTTP TCP/TLS rules
	// evaluated once above.
	for i := 1; i < len(httpMessages); i++ {
		httpOffset = httpMessages[i].offset
		httpPayload = httpMessages[i].payload
		httpHeadResponse = httpMessages[i].headResponse
		if prefilter != nil {
			if prefilter.streamHTTP.hasPlans {
				collector := prefilter.acquireCollector()
				sharedHTTP = prefilter.collectHTTPStreamCandidates(collector, event.Packet, headerMeta, httpPayload, httpHeadResponse)
				candidates := collector.sorted()
				e.candidatesEvaluated.Add(uint64(len(candidates)))
				if prefilter.streamHTTP.planCount > len(candidates) {
					e.rulesSkipped.Add(uint64(prefilter.streamHTTP.planCount - len(candidates)))
				}
				for _, index := range candidates {
					evalPlan(index)
				}
				if sharedHTTP != nil && sharedHTTP.WasDecompressed() {
					e.decompressedHTTPBodies.Add(1)
				}
				prefilter.releaseCollector(collector)
			} else if len(snap.txHTTPPlans) > 0 || len(snap.tcpFileSizePlans) > 0 {
				sharedHTTP = match.ParseHTTPStreamFramed(event.Packet, httpPayload, httpHeadResponse)
			} else {
				sharedHTTP = nil
			}
		} else {
			sharedHTTP = match.ParseHTTPStreamFramed(event.Packet, httpPayload, httpHeadResponse)
			for index, plan := range plans {
				if !plan.isHTTP {
					continue
				}
				e.candidatesEvaluated.Add(1)
				evalPlan(index)
			}
		}
		if flow != nil {
			e.onHTTPMessageComplete(snap, flow, event.Direction, event, httpPayload, sharedHTTP, &result)
		}
	}

	// Evaluate any subsequent framed DNS-over-TCP messages in the same stream event.
	for i := 1; i < len(dnsMessages); i++ {
		dnsPayload = dnsMessages[i].wire
		sharedDNS = dnsMessages[i].provider
		if prefilter != nil {
			if !prefilter.pktDNS.hasPlans {
				continue
			}
			collector := prefilter.acquireCollector()
			prefilter.collectDNSStreamCandidates(collector, headerMeta, sharedDNS)
			candidates := collector.sorted()
			e.candidatesEvaluated.Add(uint64(len(candidates)))
			if prefilter.pktDNS.planCount > len(candidates) {
				e.rulesSkipped.Add(uint64(prefilter.pktDNS.planCount - len(candidates)))
			}
			for _, index := range candidates {
				evalPlan(index)
			}
			prefilter.releaseCollector(collector)
		} else {
			for index, plan := range plans {
				if !plan.isDNS {
					continue
				}
				e.candidatesEvaluated.Add(1)
				evalPlan(index)
			}
		}
	}

	// Advance the per-direction HTTP and DNS message cursors only after every
	// rule has seen all complete messages.
	if event.View == ViewStream && flow != nil {
		if flow.h2Confirmed {
			if nextH2Offset > flow.httpNextOffset[event.Direction] {
				flow.httpNextOffset[event.Direction] = nextH2Offset
			}
		} else if len(httpMessages) > 0 {
			flow.httpNextOffset[event.Direction] = nextHTTPOffset
		}
		if len(dnsMessages) > 0 {
			flow.dnsNextOffset[event.Direction] = nextDNSOffset
		}
	}
	return result
}

func (e *StatefulEngine) diagnostic(result *Result, event InspectionEvent, currentRule *rule.Rule, kind, message string) {
	diagnostic := Diagnostic{Timestamp: event.Timestamp, Flow: event.Flow, Kind: kind, Message: message, Rule: currentRule}
	result.Diagnostics = append(result.Diagnostics, diagnostic)
	e.diagnostics.Add(1)
}

// dispatchCallbacks runs external alert and diagnostic hooks outside all engine
// locks so callbacks can safely call Close, Reload, or Handle without deadlocking.
func (e *StatefulEngine) dispatchCallbacks(result Result) {
	if e.onDiagnostic != nil {
		for _, diagnostic := range result.Diagnostics {
			e.onDiagnostic(diagnostic)
		}
	}
	if e.onAlert != nil {
		for _, alert := range result.Alerts {
			e.onAlert(alert)
		}
	}
}

func buildAlert(currentRule *rule.Rule, event InspectionEvent) Alert {
	alert := Alert{Timestamp: event.Timestamp, Rule: currentRule, Flow: event.Flow, Direction: event.Direction, View: event.View, References: append([]pcaputil.PacketReference(nil), event.References...)}
	if currentRule != nil {
		alert.Target = currentRule.Target
	}
	if event.Protocol != nil {
		alert.Protocol = event.Protocol.Protocol
		alert.Profile = event.Protocol.Profile
		alert.EventID = event.Protocol.ID
		alert.FlowID = event.Protocol.FlowID
		alert.TCPFlowID = event.Protocol.TCPFlowID
		alert.TransactionID = event.Protocol.TransactionID
		alert.ResponseTo = event.Protocol.ResponseTo
		alert.Summary = event.Protocol.Summary
	}
	return alert
}

func populatePacketEndpoints(event *InspectionEvent) {
	if event == nil || event.Packet == nil || event.Flow.First.Address.IsValid() {
		return
	}
	network := event.Packet.NetworkLayer()
	if network == nil {
		return
	}
	flow := network.NetworkFlow()
	source, ok := netip.AddrFromSlice(flow.Src().Raw())
	if !ok {
		return
	}
	destination, ok := netip.AddrFromSlice(flow.Dst().Raw())
	if !ok {
		return
	}
	var sourcePort, destinationPort uint16
	if transport := event.Packet.TransportLayer(); transport != nil {
		transportFlow := transport.TransportFlow()
		if raw := transportFlow.Src().Raw(); len(raw) == 2 {
			sourcePort = binary.BigEndian.Uint16(raw)
		} else if p, err := strconv.ParseUint(transportFlow.Src().String(), 10, 16); err == nil {
			sourcePort = uint16(p)
		}
		if raw := transportFlow.Dst().Raw(); len(raw) == 2 {
			destinationPort = binary.BigEndian.Uint16(raw)
		} else if p, err := strconv.ParseUint(transportFlow.Dst().String(), 10, 16); err == nil {
			destinationPort = uint16(p)
		}
	}
	event.Flow.First = Endpoint{Address: source.Unmap(), Port: sourcePort}
	event.Flow.Second = Endpoint{Address: destination.Unmap(), Port: destinationPort}
	switch network := network.(type) {
	case *layers.IPv4:
		event.Flow.IPv4 = true
		event.Flow.IPProtocol = uint8(network.Protocol)
	case *layers.IPv6:
		event.Flow.IPv6 = true
		event.Flow.IPProtocol = uint8(network.NextHeader)
	}
}

func (e *StatefulEngine) emitTaggedAlerts(flow *flowRuntime, event InspectionEvent, result *Result) {
	if flow == nil || len(flow.tags) == 0 {
		return
	}
	now := eventTime(event)
	kept := flow.tags[:0]
	for index := range flow.tags {
		tag := flow.tags[index]
		switch tag.unit {
		case "seconds":
			if !now.Before(tag.expiresAt) {
				continue
			}
			e.emitTaggedAlert(tag.plan, event, result)
			kept = append(kept, tag)
		case "packets":
			if tag.remaining == 0 {
				continue
			}
			e.emitTaggedAlert(tag.plan, event, result)
			tag.remaining--
			if tag.remaining > 0 {
				kept = append(kept, tag)
			}
		}
	}
	flow.tags = kept
}

func (e *StatefulEngine) emitTaggedAlert(plan *CompiledRulePlan, event InspectionEvent, result *Result) {
	if plan == nil || plan.Rule == nil {
		return
	}
	alert := buildAlert(plan.Rule, event)
	alert.Tagged = true
	result.Alerts = append(result.Alerts, alert)
	e.alerts.Add(1)
}

func eventTime(event InspectionEvent) time.Time {
	if event.Timestamp.IsZero() {
		return time.Now()
	}
	return event.Timestamp
}

func observeStreamAppProto(flow *flowRuntime, fullPayload, tlsPayload []byte, httpDetected, dnsDetected bool) {
	if flow == nil {
		return
	}
	if flow.httpTunneled && len(tlsPayload) > 0 {
		switch {
		case match.LooksLikeTLS(tlsPayload):
			flow.appProto = "tls"
			return
		case match.LooksLikeHTTP2(tlsPayload):
			if !match.HasHTTP2HeadersFrame(tlsPayload) && len(tlsPayload) < 4096 {
				return
			}
			flow.appProto = "http2"
			return
		case match.LooksLikeSSH(tlsPayload):
			flow.appProto = "ssh"
			return
		case match.LooksLikeHTTP(tlsPayload):
			flow.appProto = "http"
			return
		}
	}
	if flow.appProto != "" || len(fullPayload) == 0 {
		return
	}
	switch {
	case httpDetected || match.LooksLikeHTTP(fullPayload):
		flow.appProto = "http"
		return
	case match.LooksLikeHTTP2(fullPayload):
		if !match.HasHTTP2HeadersFrame(fullPayload) && len(fullPayload) < 4096 {
			return
		}
		flow.appProto = "http2"
		return
	case match.LooksLikeTLS(fullPayload):
		flow.appProto = "tls"
		return
	case dnsDetected:
		flow.appProto = "dns"
		return
	case len(fullPayload) >= 14:
		if _, wire, complete, invalid := match.TCPDNSMessageFraming(fullPayload); complete && !invalid && match.ParseTCPDNSMessage(wire) != nil {
			flow.appProto = "dns"
			return
		}
	}
	if detected := match.DetectAppLayerProtocol(fullPayload); detected != "" {
		flow.appProto = detected
		return
	}
	if len(flow.dcerpcBindings) > 0 {
		flow.appProto = "dcerpc"
		return
	}
	if looksLikePartialProtocolPrefix(fullPayload) {
		return
	}
	flow.appProto = "unknown"
}

var partialProtocolPrefixes = [][]byte{
	[]byte("GET "),
	[]byte("POST "),
	[]byte("PUT "),
	[]byte("HEAD "),
	[]byte("DELETE "),
	[]byte("OPTIONS "),
	[]byte("CONNECT "),
	[]byte("TRACE "),
	[]byte("PATCH "),
	[]byte("HTTP/"),
	[]byte("SSH-"),
	[]byte("PRI "),
}

func looksLikePartialProtocolPrefix(payload []byte) bool {
	if len(payload) == 0 {
		return true
	}
	// Partial TLS record header or record spanning multiple TCP segments.
	if payload[0] >= 20 && payload[0] <= 23 {
		if len(payload) == 1 || (payload[1] == 3 && (len(payload) < 5 || len(payload) < 5+(int(payload[3])<<8|int(payload[4])))) {
			return true
		}
	}
	// Partial DNS-over-TCP length-prefixed message (RFC 1035 §4.2.2).
	if len(payload) >= 2 && payload[0] <= 0x0f {
		msgLen := int(payload[0])<<8 | int(payload[1])
		if msgLen >= 12 && msgLen <= 4096 && len(payload) < 2+msgLen {
			if len(payload) < 8 {
				return true
			}
			qdCount := int(payload[6])<<8 | int(payload[7])
			if qdCount >= 1 && qdCount <= 16 {
				return true
			}
		}
	}
	for _, prefix := range partialProtocolPrefixes {
		if len(payload) < len(prefix) && bytes.HasPrefix(prefix, payload) {
			return true
		}
	}
	if h2Pref := []byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"); len(payload) < len(h2Pref) && bytes.HasPrefix(h2Pref, payload) {
		return true
	}
	// Partial SOCKS5 client/server greeting or CONNECT handshake before inner tunnel protocol starts.
	if payload[0] == 0x05 && len(payload) < 64 {
		return true
	}
	return false
}
