package engine

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/match"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

type streamPrefixGuard struct {
	offset   int
	maxEnd   int
	literal  []byte
	caseless bool
}

type streamReqLit struct {
	literal  []byte
	caseless bool
}

type CompiledRulePlan struct {
	Index             uint64
	Rule              *rule.Rule
	Matcher           *match.Matcher
	Flow              *rule.FlowRule
	Tag               *rule.TagRule
	Options           []rule.StateOption
	Threshold         *rule.ThresholdingConfig
	StreamSize        []*rule.StateMetricRule
	FlowAge           []*rule.StateMetricRule
	FlowPkts          []*rule.StateMetricRule
	FlowBytes         []*rule.StateMetricRule
	anchoredPrefix    *streamPrefixGuard
	reqStreamLits     []streamReqLit
	extraEvidenceLits []streamReqLit

	streamOverlapBytes int32
	NoAlert            bool

	// Cached protocol/view classifications computed once at compile time so the
	// hot inspection path does not repeatedly walk ContentRules.
	isHTTP             bool
	isHTTP2            bool
	isTLS              bool
	isDNS              bool
	isTransactional    bool
	usesDCERPC         bool
	isSMBDCERPC        bool
	usesSMBFileOrSize  bool
	isTCPFileSize      bool
	hasAppLayerCheck   bool
	hasContentOrDCERPC bool
	pureLiteralStream  bool
	acceptsPacket      bool
	acceptsStream      bool
}

func (p *CompiledRulePlan) streamOverlap() int {
	return int(p.streamOverlapBytes)
}

// CompileStatefulRule compiles a rule for the unified engine. It accepts every
// stateless rule the matcher supports, stateful HTTP over TCP, and stateful
// UDP/DNS over the UDP pseudo-flow.
func CompileStatefulRule(r *rule.Rule) (*CompiledRulePlan, error) {
	plan := new(CompiledRulePlan)
	if err := compileStatefulRuleInto(r, plan); err != nil {
		return nil, err
	}
	return plan, nil
}

func compileStatefulRuleInto(r *rule.Rule, plan *CompiledRulePlan) error {
	matcher, err := match.CompileStatefulRule(r)
	if err != nil {
		return err
	}
	*plan = CompiledRulePlan{Rule: r, Matcher: matcher}
	if r != nil && r.ContentRuleConfig != nil {
		plan.Flow = r.ContentRuleConfig.Flow
		plan.Tag = r.ContentRuleConfig.Tag
		plan.Threshold = r.ContentRuleConfig.Thresholding
		maxLen := 0
		for _, content := range r.ContentRuleConfig.ContentRules {
			if content != nil && len(content.Content) > maxLen {
				maxLen = len(content.Content)
			}
		}
		if maxLen > 0 {
			plan.streamOverlapBytes = int32(maxLen - 1)
		}
	}
	if r != nil {
		for _, option := range r.StateOptions {
			if option.NoAlert || (option.FlowBits != nil && option.FlowBits.Operation == rule.FlowBitsNoAlert) {
				plan.NoAlert = true
			}
			if option.Metric != nil {
				switch option.Keyword {
				case "stream_size":
					plan.StreamSize = append(plan.StreamSize, option.Metric)
				case "flow.age":
					if strings.TrimSpace(option.Metric.Direction) != "" {
						return fmt.Errorf("flow.age does not accept a direction %q", option.Metric.Direction)
					}
					plan.FlowAge = append(plan.FlowAge, option.Metric)
				case "flow.pkts":
					if err := validateFlowMetricDirection(option.Keyword, option.Metric.Direction); err != nil {
						return err
					}
					plan.FlowPkts = append(plan.FlowPkts, option.Metric)
				case "flow.bytes":
					if err := validateFlowMetricDirection(option.Keyword, option.Metric.Direction); err != nil {
						return err
					}
					plan.FlowBytes = append(plan.FlowBytes, option.Metric)
				default:
					return fmt.Errorf("state option %s is not executable", option.Keyword)
				}
			}
			if option.XBits != nil {
				if err := validateXBitsOption(option.XBits); err != nil {
					return err
				}
			}
			if option.FlowInt != nil {
				if err := validateFlowIntOption(option.FlowInt); err != nil {
					return err
				}
			}
			if option.FlowBits != nil || option.FlowInt != nil || option.XBits != nil {
				plan.Options = append(plan.Options, option)
			}
		}
	}
	if len(plan.StreamSize) == 0 && r != nil && r.ContentRuleConfig != nil && r.ContentRuleConfig.StreamSize != nil {
		plan.StreamSize = append(plan.StreamSize, r.ContentRuleConfig.StreamSize)
	}
	if len(plan.FlowAge) == 0 && r != nil && r.ContentRuleConfig != nil && r.ContentRuleConfig.FlowAge != nil {
		if strings.TrimSpace(r.ContentRuleConfig.FlowAge.Direction) != "" {
			return fmt.Errorf("flow.age does not accept a direction %q", r.ContentRuleConfig.FlowAge.Direction)
		}
		plan.FlowAge = append(plan.FlowAge, r.ContentRuleConfig.FlowAge)
	}
	if len(plan.FlowPkts) == 0 && r != nil && r.ContentRuleConfig != nil && r.ContentRuleConfig.FlowPkts != nil {
		if err := validateFlowMetricDirection("flow.pkts", r.ContentRuleConfig.FlowPkts.Direction); err != nil {
			return err
		}
		plan.FlowPkts = append(plan.FlowPkts, r.ContentRuleConfig.FlowPkts)
	}
	if len(plan.FlowBytes) == 0 && r != nil && r.ContentRuleConfig != nil && r.ContentRuleConfig.FlowBytes != nil {
		if err := validateFlowMetricDirection("flow.bytes", r.ContentRuleConfig.FlowBytes.Direction); err != nil {
			return err
		}
		plan.FlowBytes = append(plan.FlowBytes, r.ContentRuleConfig.FlowBytes)
	}
	if err := plan.validateProtocolState(); err != nil {
		return err
	}
	if r != nil {
		isTCPProto := r.Protocol == "tcp" || r.Protocol == "tcp-pkt"
		usesSSH := rule.UsesSSHBuffers(r)
		usesHTTP := rule.UsesHTTPBuffers(r)
		usesTLS := rule.UsesTLSBuffers(r)
		plan.isHTTP = r.Protocol == "http" || r.Protocol == "http1" || (isTCPProto && !usesSSH && usesHTTP)
		plan.isHTTP2 = r.Protocol == "http2" || (r.ContentRuleConfig != nil && r.ContentRuleConfig.HTTP2Config != nil)
		plan.isTLS = r.Protocol == "tls" || (isTCPProto && !usesSSH && !usesHTTP && usesTLS)
		plan.isDNS = r.Protocol == "dns"
		plan.isTransactional = r.Direction == "=>"
		plan.usesDCERPC = rule.UsesDCERPC(r)
		plan.isSMBDCERPC = plan.usesDCERPC && (r.Protocol == "smb" || r.Protocol == "dcerpc")
		hasNonHTTPFileSize := r.ContentRuleConfig != nil && r.ContentRuleConfig.FileSize != nil && !plan.isHTTP && !plan.isHTTP2
		plan.usesSMBFileOrSize = (r.Protocol == "smb" && rule.UsesFileData(r)) || hasNonHTTPFileSize
		plan.isTCPFileSize = hasNonHTTPFileSize && r.Protocol == "tcp"
		plan.hasAppLayerCheck = r.ContentRuleConfig != nil && (r.ContentRuleConfig.AppLayerProtocol != "" || len(r.ContentRuleConfig.AppLayerProtocols) > 0 || len(r.ContentRuleConfig.AppLayerEvents) > 0)
		plan.hasContentOrDCERPC = hasPayloadRule(r) || plan.usesDCERPC
	}
	plan.acceptsPacket = plan.acceptsView(ViewNormalizedPacket)
	plan.acceptsStream = plan.acceptsView(ViewStream)
	classifyStreamGuards(r, plan)
	return nil
}

func isCaseOnlyPlanTransforms(transforms []string) bool {
	for _, t := range transforms {
		switch t {
		case "to_lowercase", "to_uppercase":
		default:
			return false
		}
	}
	return true
}

func classifyStreamGuards(r *rule.Rule, plan *CompiledRulePlan) {
	if r == nil || plan == nil || r.ContentRuleConfig == nil {
		return
	}
	if plan.isHTTP || plan.isHTTP2 || plan.isTLS || plan.isDNS || r.Protocol == "smtp" ||
		rule.UsesSSHBuffers(r) || rule.UsesFileData(r) {
		return
	}
	rules := r.ContentRuleConfig.ContentRules
	if len(rules) == 0 {
		return
	}
	if cr0 := rules[0]; cr0 != nil && cr0.Modifier == modifier.Default && !cr0.Negative && !cr0.RawBytes &&
		len(cr0.Content) > 0 && cr0.PCREParsed == nil && !cr0.DotPrefix && !cr0.Base64Data &&
		cr0.OffsetVar == "" && cr0.DepthVar == "" && isCaseOnlyPlanTransforms(cr0.Transforms) {
		caseless := cr0.Nocase || len(cr0.Transforms) > 0
		if cr0.StartsWith {
			plan.anchoredPrefix = &streamPrefixGuard{
				offset:   0,
				maxEnd:   len(cr0.Content),
				literal:  cr0.Content,
				caseless: caseless,
			}
		} else if cr0.Depth != nil && *cr0.Depth > 0 {
			off := 0
			if cr0.Offset != nil {
				if *cr0.Offset < 0 {
					off = -1
				} else {
					off = *cr0.Offset
				}
			}
			if off >= 0 {
				plan.anchoredPrefix = &streamPrefixGuard{
					offset:   off,
					maxEnd:   off + *cr0.Depth,
					literal:  cr0.Content,
					caseless: caseless,
				}
			}
		}
	}

	if len(plan.StreamSize) == 0 && len(plan.FlowAge) == 0 && len(plan.FlowPkts) == 0 && len(plan.FlowBytes) == 0 {
		for _, cr := range rules {
			if cr != nil && cr.Modifier == modifier.Default && !cr.Negative && !cr.RawBytes &&
				len(cr.Content) >= 2 && cr.PCREParsed == nil && !cr.DotPrefix && !cr.Base64Data &&
				isCaseOnlyPlanTransforms(cr.Transforms) {
				caseless := cr.Nocase || len(cr.Transforms) > 0
				plan.reqStreamLits = append(plan.reqStreamLits, streamReqLit{
					literal:  cr.Content,
					caseless: caseless,
				})
			}
		}
	}

	if plan.usesDCERPC || plan.hasAppLayerCheck ||
		len(plan.StreamSize) > 0 || len(plan.FlowAge) > 0 || len(plan.FlowPkts) > 0 || len(plan.FlowBytes) > 0 ||
		rule.UsesRawBytes(r) || rule.UsesPacketHeaderBuffers(r) ||
		r.ContentRuleConfig.ASN1 != nil || r.ContentRuleConfig.FileSize != nil ||
		r.ContentRuleConfig.FTPBounce || r.ContentRuleConfig.SNMPConfig != nil {
		return
	}
	for _, cr := range rules {
		if cr == nil || cr.Modifier != modifier.Default || cr.Negative || cr.RawBytes || len(cr.Content) == 0 ||
			cr.PCREParsed != nil || cr.IsDataAt != "" || cr.BSize != "" || cr.DSize != "" ||
			len(cr.ByteOps) > 0 || len(cr.ByteTests) > 0 || cr.ByteTest != "" ||
			len(cr.ByteJumps) > 0 || cr.ByteJump != "" || cr.ByteExtract != "" || cr.ByteMath != "" ||
			cr.Base64Decode != "" || cr.Base64Data || !isCaseOnlyPlanTransforms(cr.Transforms) {
			return
		}
	}
	plan.pureLiteralStream = true
	for _, cr := range rules {
		if cr != nil && len(cr.Content) == 1 {
			caseless := cr.Nocase || len(cr.Transforms) > 0
			plan.extraEvidenceLits = append(plan.extraEvidenceLits, streamReqLit{
				literal:  cr.Content,
				caseless: caseless,
			})
		}
	}
}

func validateFlowMetricDirection(keyword, dir string) error {
	switch strings.ToLower(strings.TrimSpace(dir)) {
	case "", "toserver", "to_server", "client", "toclient", "to_client", "server", "both", "either":
		return nil
	default:
		return fmt.Errorf("invalid %s direction %q", keyword, dir)
	}
}

func validateFlowIntOption(option *rule.StateValueOption) error {
	if option == nil {
		return fmt.Errorf("flowint option is nil")
	}
	if strings.TrimSpace(option.Name) == "" {
		return fmt.Errorf("flowint requires a name")
	}
	switch strings.ToLower(strings.TrimSpace(option.Operation)) {
	case "+", "-", "=", "==", "!=", "<", ">", "<=", ">=":
		if len(option.Arguments) != 1 {
			return fmt.Errorf("flowint %s requires exactly one integer argument", option.Operation)
		}
		if _, err := strconv.ParseInt(strings.TrimSpace(option.Arguments[0]), 10, 64); err != nil {
			return fmt.Errorf("flowint %s argument %q must be an integer", option.Operation, option.Arguments[0])
		}
	case "isset", "isnotset":
		if len(option.Arguments) != 0 {
			return fmt.Errorf("flowint %s does not accept an argument", option.Operation)
		}
	default:
		return fmt.Errorf("unsupported flowint operation %q", option.Operation)
	}
	return nil
}

func validateXBitsOption(option *rule.StateValueOption) error {
	if option == nil {
		return fmt.Errorf("xbits option is nil")
	}
	if strings.TrimSpace(option.Name) == "" {
		return fmt.Errorf("xbits requires a name")
	}
	switch option.Operation {
	case "set", "unset", "toggle", "isset", "isnotset":
	default:
		return fmt.Errorf("unsupported xbits operation %q", option.Operation)
	}
	switch strings.ToLower(strings.TrimSpace(option.Track)) {
	case "ip_src", "ip_dst", "ip_pair":
	default:
		return fmt.Errorf("xbits track %q must be ip_src, ip_dst or ip_pair", option.Track)
	}
	if option.Expire != nil && *option.Expire < 0 {
		return fmt.Errorf("xbits expire must be non-negative")
	}
	return nil
}

// validateProtocolState allows HTTP/TLS state over TCP stream reassembly,
// packet-scoped tcp-pkt state over the TCP flowRuntime, and UDP/DNS state over
// the bounded UDP pseudo-flow. Other protocols remain stateless until their
// flow tracker exists.
func (p *CompiledRulePlan) validateProtocolState() error {
	if p.Rule == nil {
		return nil
	}
	protocol := p.Rule.Protocol
	switch protocol {
	case "tcp", "http", "http1", "http2", "smtp", "ftp", "ftp-data", "smb", "ssh", "dcerpc", "rdp", "telnet", "sip", "tcp-stream":
		// These protocols are carried over the same TCP flowRuntime that drives
		// the handshake, direction, flowbits and threshold state.
		if len(p.StreamSize) > 0 && p.Flow != nil && (p.Flow.Stateless || p.Flow.NoStream) {
			return fmt.Errorf("%s rules cannot use stream_size with stateless/no_stream", protocol)
		}
		return nil
	case "tls":
		// TLS handshake and certificate records are parsed from the ordered
		// TCP stream so a certificate split across segments is still visible.
		if len(p.StreamSize) > 0 && p.Flow != nil && (p.Flow.Stateless || p.Flow.NoStream) {
			return fmt.Errorf("%s rules cannot use stream_size with stateless/no_stream", protocol)
		}
		return nil
	case "tcp-pkt":
		// tcp-pkt is packet-scoped by definition. stream_size uses the
		// sequence-deduplicated packet byte counters.
		if p.Flow != nil && p.Flow.OnlyStream {
			return fmt.Errorf("%s rules cannot use only_stream", protocol)
		}
		return nil
	case "ip", "ipv4", "ipv6":
		if len(p.StreamSize) > 0 {
			return fmt.Errorf("stream_size requires a TCP stream")
		}
		if len(p.FlowAge) > 0 || len(p.FlowPkts) > 0 || len(p.FlowBytes) > 0 {
			return fmt.Errorf("flow metrics require a TCP/UDP flow for %s rules", protocol)
		}
		if p.Threshold != nil && strings.EqualFold(p.Threshold.Track, "by_flow") {
			return fmt.Errorf("threshold track by_flow requires a TCP/UDP flow for %s rules", protocol)
		}
		if p.Flow != nil {
			if p.Flow.OnlyStream || p.Flow.Established || p.Flow.NotEstablished || p.Flow.ToServer || p.Flow.ToClient {
				return fmt.Errorf("stateful flow tracking for %s rules is not supported", protocol)
			}
		}
		for _, option := range p.Options {
			if option.FlowInt != nil || option.XBits != nil {
				return fmt.Errorf("state option %s requires a TCP/UDP flow for %s rules", option.Keyword, protocol)
			}
		}
		return nil
	case "icmp", "icmpv6":
		if len(p.StreamSize) > 0 {
			return fmt.Errorf("stream_size requires a TCP stream")
		}
		if len(p.FlowAge) > 0 || len(p.FlowPkts) > 0 || len(p.FlowBytes) > 0 {
			return fmt.Errorf("flow metrics require a TCP/UDP flow for %s rules", protocol)
		}
		if p.Threshold != nil && strings.EqualFold(p.Threshold.Track, "by_flow") {
			return fmt.Errorf("threshold track by_flow requires a TCP/UDP flow for %s rules", protocol)
		}
		if p.Flow != nil {
			if p.Flow.OnlyStream || p.Flow.Established || p.Flow.NotEstablished || p.Flow.ToServer || p.Flow.ToClient {
				return fmt.Errorf("stateful flow tracking for %s rules is not supported", protocol)
			}
		}
		for _, option := range p.Options {
			if option.FlowBits != nil || option.FlowInt != nil || option.XBits != nil {
				return fmt.Errorf("state option %s requires a TCP/UDP flow for %s rules", option.Keyword, protocol)
			}
		}
		return nil
	case "udp", "dns", "ike", "bittorrent-dht", "snmp":
		if len(p.StreamSize) > 0 {
			return fmt.Errorf("stream_size requires a TCP stream")
		}
		if p.Flow != nil && p.Flow.OnlyStream {
			return fmt.Errorf("%s rules cannot use only_stream", protocol)
		}
		// UDP/DNS use the engine's bounded UDP pseudo-flow.
		return nil
	default:
		if p.Flow != nil {
			if p.Flow.OnlyStream {
				return fmt.Errorf("%s rules cannot use only_stream", protocol)
			}
			if p.Flow.Established || p.Flow.NotEstablished || p.Flow.ToServer || p.Flow.ToClient {
				return fmt.Errorf("stateful flow tracking for %s rules is not supported; only stateless %s rules are supported", protocol, protocol)
			}
		}
		if len(p.StreamSize) > 0 {
			return fmt.Errorf("stream_size requires a TCP stream")
		}
		if len(p.FlowAge) > 0 || len(p.FlowPkts) > 0 || len(p.FlowBytes) > 0 {
			return fmt.Errorf("flow metrics require TCP/UDP flow state")
		}
		if p.Threshold != nil {
			return fmt.Errorf("threshold for %s rules requires non-TCP flow state", protocol)
		}
		if p.NoAlert {
			return fmt.Errorf("state option noalert for %s rules requires non-TCP flow state", protocol)
		}
		for _, option := range p.Options {
			if option.FlowBits != nil || option.FlowInt != nil || option.XBits != nil || option.NoAlert {
				return fmt.Errorf("state option %s for %s rules requires non-TCP flow state", option.Keyword, protocol)
			}
		}
		return nil
	}
}

// stateless reports whether the plan can run without a flowRuntime. Direct
// MatchPacket/MatchStream calls and packet-view inspection use this gate.
func (p *CompiledRulePlan) stateless() bool {
	if p.NoAlert || p.Threshold != nil || len(p.StreamSize) > 0 || len(p.FlowAge) > 0 || len(p.FlowPkts) > 0 || len(p.FlowBytes) > 0 || p.Tag != nil {
		return false
	}
	if p.Flow != nil {
		if p.Flow.Established || p.Flow.NotEstablished || p.Flow.ToServer || p.Flow.ToClient || p.Flow.OnlyStream {
			return false
		}
	}
	for _, option := range p.Options {
		if option.FlowBits != nil || option.FlowInt != nil || option.XBits != nil || option.NoAlert {
			return false
		}
	}
	return true
}
