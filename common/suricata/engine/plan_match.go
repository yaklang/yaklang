package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/match"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

func (p *CompiledRulePlan) acceptsView(view InspectionView) bool {
	if p.Rule != nil {
		if p.Rule.Direction == "=>" {
			return view == ViewStream
		}
		if p.Rule.ContentRuleConfig != nil && p.Rule.ContentRuleConfig.FileSize != nil {
			return view == ViewStream
		}
		if rule.UsesRawBytes(p.Rule) || rule.UsesDSize(p.Rule) || rule.UsesPacketHeaderBuffers(p.Rule) {
			return view == ViewNormalizedPacket
		}
		if len(p.StreamSize) > 0 && p.Rule.Protocol != "tcp-pkt" {
			return view == ViewStream
		}
		switch p.Rule.Protocol {
		case "http", "http1", "http2":
			// Stateful HTTP/HTTP2 rules inspect the ordered per-direction TCP
			// stream so split requests/responses/frames are parsed together.
			// Explicit stateless/no_stream rules stay on the packet lane.
			if p.Flow == nil || (!p.Flow.Stateless && !p.Flow.NoStream) {
				return view == ViewStream
			}
			return view == ViewNormalizedPacket
		case "tcp", "smtp", "ftp", "ftp-data", "smb", "ssh", "dcerpc", "rdp", "telnet", "sip", "tcp-stream":
			// handled below
		case "tls":
			// Stateful TLS handshake fields (SNI, JA3, certificates) are parsed
			// from the ordered stream so split records are visible. Explicit
			// stateless/no_stream rules keep the packet view.
			if p.Flow == nil || (!p.Flow.Stateless && !p.Flow.NoStream) {
				return view == ViewStream
			}
			return view == ViewNormalizedPacket
		case "tcp-pkt":
			// tcp-pkt is explicitly packet-scoped, including stateless rules
			// and rules without payload content.
			return view == ViewNormalizedPacket
		case "dns":
			if p.Flow != nil && (p.Flow.NoStream || p.Flow.Stateless) {
				return view == ViewNormalizedPacket
			}
			return view == ViewNormalizedPacket || view == ViewStream
		default:
			// UDP/ICMP are evaluated from packet buffers.
			return view == ViewNormalizedPacket
		}
	}
	if p.Flow != nil {
		if p.Flow.OnlyStream {
			return view == ViewStream
		}
		if p.Flow.NoStream || p.Flow.Stateless {
			return view == ViewNormalizedPacket
		}
	}
	// An anchored raw TCP rule can match either the start of a segment
	// or the start of the reassembled stream.
	if view == ViewNormalizedPacket && p.Rule != nil && p.Rule.Protocol == "tcp" && !p.isHTTP && hasRawContentWindow(p.Rule) {
		return true
	}
	if p.Rule != nil && p.Rule.ContentRuleConfig != nil && (p.Rule.ContentRuleConfig.TLSConfig != nil || p.Rule.ContentRuleConfig.HTTPConfig != nil || rule.UsesHTTPBuffers(p.Rule) || rule.UsesTLSBuffers(p.Rule)) {
		if p.Flow == nil || (!p.Flow.NoStream && !p.Flow.Stateless) {
			return view == ViewStream
		}
		return view == ViewNormalizedPacket
	}
	if hasPayloadRule(p.Rule) || rule.UsesDCERPC(p.Rule) || (p.hasAppLayerCheck && (p.Flow == nil || (!p.Flow.NoStream && !p.Flow.Stateless))) {
		return view == ViewStream
	}
	return view == ViewNormalizedPacket
}

func (p *CompiledRulePlan) matchFlowMetrics(flow *flowRuntime, ts time.Time) bool {
	if len(p.FlowAge) == 0 && len(p.FlowPkts) == 0 && len(p.FlowBytes) == 0 {
		return true
	}
	if flow == nil {
		return false
	}
	if len(p.FlowAge) > 0 {
		ageSecs := 0
		if !flow.firstSeen.IsZero() && !ts.IsZero() {
			if diff := ts.Unix() - flow.firstSeen.Unix(); diff > 0 {
				ageSecs = int(diff)
			}
		}
		for _, metric := range p.FlowAge {
			if metric == nil || metric.Range == nil || !metric.Range.Match(ageSecs) {
				return false
			}
		}
	}
	if len(p.FlowPkts) > 0 && !matchFlowCountMetrics(flow, flow.pktCount, p.FlowPkts) {
		return false
	}
	if len(p.FlowBytes) > 0 && !matchFlowCountMetrics(flow, flow.byteCount, p.FlowBytes) {
		return false
	}
	return true
}

func matchFlowCountMetrics(flow *flowRuntime, counts [2]uint64, metrics []*rule.StateMetricRule) bool {
	total := int(counts[0] + counts[1])
	for _, metric := range metrics {
		if metric == nil || metric.Range == nil {
			return false
		}
		dir := strings.ToLower(strings.TrimSpace(metric.Direction))
		switch dir {
		case "":
			if !metric.Range.Match(total) {
				return false
			}
		case "toserver", "to_server", "client":
			if !flow.roleConfirmed || !metric.Range.Match(int(counts[flow.clientDirectionIndex()])) {
				return false
			}
		case "toclient", "to_client", "server":
			if !flow.roleConfirmed || !metric.Range.Match(int(counts[1-flow.clientDirectionIndex()])) {
				return false
			}
		case "both":
			if !flow.roleConfirmed {
				return false
			}
			cIdx := flow.clientDirectionIndex()
			if !metric.Range.Match(int(counts[cIdx])) || !metric.Range.Match(int(counts[1-cIdx])) {
				return false
			}
		case "either":
			if !metric.Range.Match(int(counts[0])) && !metric.Range.Match(int(counts[1])) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (p *CompiledRulePlan) matchStreamSize(flow *flowRuntime, packetView bool) bool {
	if len(p.StreamSize) == 0 {
		return true
	}
	if flow == nil || !flow.roleConfirmed {
		return false
	}
	if flow.transport != 0 && flow.transport != uint8(layers.IPProtocolTCP) {
		return false
	}
	var clientBytes, serverBytes int
	clientKnown, serverKnown := true, true
	if packetView {
		clientBytes = int(flow.tcpPacketBytes[flow.synDirection])
		serverBytes = int(flow.tcpPacketBytes[1-flow.synDirection])
	} else {
		clientBytes = len(flow.stream[flow.synDirection])
		serverBytes = len(flow.stream[1-flow.synDirection])
		clientKnown = !flow.streamOverflow[flow.synDirection]
		serverKnown = !flow.streamOverflow[1-flow.synDirection]
	}
	for _, metric := range p.StreamSize {
		if metric == nil || metric.Range == nil {
			return false
		}
		clientMatches := clientKnown && metric.Range.Match(clientBytes)
		serverMatches := serverKnown && metric.Range.Match(serverBytes)
		switch strings.ToLower(strings.TrimSpace(metric.Direction)) {
		case "client":
			if !clientMatches {
				return false
			}
		case "server":
			if !serverMatches {
				return false
			}
		case "both":
			if !clientMatches || !serverMatches {
				return false
			}
		case "either":
			if !clientMatches && !serverMatches {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (p *CompiledRulePlan) match(event InspectionEvent, flow *flowRuntime, streamPayload []byte) (bool, int, error) {
	return p.matchWithShared(event, flow, streamPayload, nil, nil, nil, "")
}

func (p *CompiledRulePlan) matchWithShared(event InspectionEvent, flow *flowRuntime, streamPayload []byte, sharedHTTP *match.HTTPBufferProvider, sharedTLS *match.TLSBufferProvider, sharedDNS *match.DNSBufferProvider, flowAppProto string) (bool, int, error) {
	return p.matchWithOptions(event, flow, streamPayload, match.StreamEvalOptions{
		SharedHTTP:       sharedHTTP,
		SharedTLS:        sharedTLS,
		SharedDNS:        sharedDNS,
		FlowAppProto:     flowAppProto,
		StatefulFileMode: true,
	})
}

func (p *CompiledRulePlan) matchWithOptions(event InspectionEvent, flow *flowRuntime, streamPayload []byte, opts match.StreamEvalOptions) (bool, int, error) {
	matcher := p.acquireMatcher()
	defer p.releaseMatcher(matcher)
	opts.StatefulFileMode = true
	if p.usesDCERPC && flow != nil {
		if len(opts.DCERPCBindings) == 0 {
			if len(flow.dcerpcState.Bindings) > 0 {
				opts.DCERPCBindings = flow.dcerpcState.Bindings
			} else if len(flow.dcerpcBindings) > 0 {
				opts.DCERPCBindings = flow.dcerpcBindings
			}
		}
		if len(opts.DCERPCCallOpnums) == 0 && len(flow.dcerpcState.CallOpnums) > 0 {
			opts.DCERPCCallOpnums = flow.dcerpcState.CallOpnums
		}
	}
	switch event.View {
	case ViewNormalizedPacket:
		if event.Packet == nil {
			return false, 0, fmt.Errorf("packet reference could not be joined to a flow")
		}
		if len(opts.DCERPCBindings) > 0 || opts.FlowAppProto != "" {
			matched, err := matcher.MatchPackageWithOptions(event.Packet, opts)
			return matched, 0, err
		}
		matched, err := matcher.MatchPackageWithError(event.Packet)
		return matched, 0, err
	case ViewStream:
		if event.Packet == nil {
			return false, 0, fmt.Errorf("stream has no associated header packet")
		}
		if flow == nil || event.Direction < 0 || event.Direction > 1 || flow.streamOverflow[event.Direction] {
			return false, 0, nil
		}
		return matcher.MatchStreamEvidenceWithOptions(event.Packet, streamPayload, opts)
	default:
		return false, 0, nil
	}
}

func (p *CompiledRulePlan) hasNewStreamEvidence(stream []byte, cursor int) bool {
	if p.Rule == nil || p.Rule.ContentRuleConfig == nil {
		return false
	}
	for _, content := range p.Rule.ContentRuleConfig.ContentRules {
		if content == nil || len(content.Content) == 0 || content.Negative || content.PCREParsed != nil {
			continue
		}
		start := cursor - len(content.Content) + 1
		if start < 0 {
			start = 0
		}
		caseless := content.Nocase || len(content.Transforms) > 0
		if match.ContainsLiteral(stream[start:], content.Content, caseless) {
			return true
		}
	}
	if p.pureLiteralStream {
		return false
	}
	// PCRE and state-only rules need the full matcher to decide whether new data
	// produces a match; advancing the cursor still prevents old-only replays.
	return cursor < len(stream)
}

func hasPayloadRule(current *rule.Rule) bool {
	return current != nil && current.ContentRuleConfig != nil && len(current.ContentRuleConfig.ContentRules) > 0
}

func hasRawContentWindow(current *rule.Rule) bool {
	config := current.ContentRuleConfig
	if config == nil || config.AppLayerProtocol != "" || len(config.AppLayerProtocols) > 0 {
		return false
	}
	anchored := false
	for _, content := range config.ContentRules {
		if content == nil {
			continue
		}
		if content.Modifier != modifier.Default {
			return false
		}
		if len(content.Content) > 0 && (content.StartsWith || content.Depth != nil || content.Offset != nil || content.DepthVar != "" || content.OffsetVar != "") {
			anchored = true
		}
	}
	return anchored
}

func matchFlow(config *rule.FlowRule, flow *flowRuntime, direction int) bool {
	if config == nil {
		return true
	}
	if flow == nil {
		return !config.Established && !config.NotEstablished && !config.ToServer && !config.ToClient && !config.OnlyStream
	}
	if config.Established && !flow.established {
		return false
	}
	if config.NotEstablished && flow.established {
		return false
	}
	if config.ToServer || config.ToClient {
		toServer, known := flow.toServer(direction)
		if !known || config.ToServer && !toServer || config.ToClient && toServer {
			return false
		}
	}
	return true
}
