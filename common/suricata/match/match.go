package match

import (
	"fmt"
	"slices"
	"sync"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/suricata/data"
	"github.com/yaklang/yaklang/common/suricata/data/modifier"
	"github.com/yaklang/yaklang/common/suricata/data/protocol"
	"github.com/yaklang/yaklang/common/suricata/rule"
)

// Matcher is the low-level rule evaluator. Its compiled program is immutable
// so a single Matcher can evaluate packets and streams concurrently using pooled
// per-call execution contexts. StatefulEngine embeds it per rule and adds flow
// state, alerts and capture binding. New code should prefer StatefulEngine;
// Matcher and Group remain for compatibility.
type Matcher struct {
	matcher *matchProgram
}

func CompileRule(r *rule.Rule) (*Matcher, error) {
	return compileValidatedRule(r, false)
}

// CompileStatefulRule accepts stateful-required diagnostics while preserving
// fail-closed behavior for unsupported rule semantics.
func CompileStatefulRule(r *rule.Rule) (*Matcher, error) {
	return compileValidatedRule(r, true)
}

func compileValidatedRule(r *rule.Rule, allowStateful bool) (*Matcher, error) {
	diagnostics := rule.ValidateRule(r)
	if allowStateful {
		diagnostics = slices.DeleteFunc(diagnostics, func(diagnostic rule.ValidationDiagnostic) bool {
			return diagnostic.Capability == rule.KeywordStatefulRequired
		})
	}
	if len(diagnostics) > 0 {
		return nil, &RuleCompileError{Diagnostics: diagnostics}
	}
	prog, err := compile(r)
	if err != nil {
		return nil, err
	}
	return &Matcher{
		matcher: prog,
	}, nil
}
func New(r *rule.Rule) *Matcher {
	prog, err := compile(r)
	if err != nil {
		log.Error(err)
		return &Matcher{}
	}
	return &Matcher{matcher: prog}
}

// Clone returns a lightweight handle sharing the immutable compiled program.
// Execution state uses pooled per-evaluation contexts so clones and shared
// matchers can run concurrently without locks.
func (m *Matcher) Clone() *Matcher {
	if m == nil || m.matcher == nil {
		return &Matcher{}
	}
	return &Matcher{matcher: m.matcher}
}

// Reset is kept for caller compatibility; Matcher no longer retains per-match
// mutable state between evaluations.
func (m *Matcher) Reset() {}

// RebindRule swaps the metadata/protocol Rule reference held by the compiled
// matcher before publishing it in a StatefulEngine snapshot.
func (m *Matcher) RebindRule(r *rule.Rule) {
	if m == nil || m.matcher == nil || r == nil {
		return
	}
	m.matcher.Rule = r
}

func (m *Matcher) Match(flow []byte) bool {
	if m == nil || m.matcher == nil || len(flow) == 0 {
		return false
	}
	pk := gopacket.NewPacket(flow, layers.LayerTypeEthernet, gopacket.NoCopy)
	return m.MatchPackage(pk)
}

func (m *Matcher) MatchHTTPFlow(flow *HttpFlow) bool {
	if m == nil || m.matcher == nil || flow == nil {
		return false
	}
	for _, packet := range flow.ToRequestPacket() {
		if m.MatchPackage(packet) {
			return true
		}
	}
	return false
}

func (m *Matcher) MatchPackage(pk gopacket.Packet) bool {
	matched, _ := m.MatchPackageWithError(pk)
	return matched
}

func (m *Matcher) MatchPackageWithError(pk gopacket.Packet) (bool, error) {
	if m == nil || m.matcher == nil || pk == nil {
		return false, nil
	}
	err, matched := m.matcher.Match(pk)
	return matched, err
}

// MatchStream evaluates payload rules against ordered reassembled bytes while
// retaining the real packet for header/address/port checks.
func (m *Matcher) MatchStream(pk gopacket.Packet, payload []byte) (bool, error) {
	matched, _, err := m.MatchStreamEvidence(pk, payload)
	return matched, err
}

// MatchStreamEvidence also returns the end offset of the complete signature's
// final payload evidence, allowing callers to suppress replay of old matches.
func (m *Matcher) MatchStreamEvidence(pk gopacket.Packet, payload []byte) (bool, int, error) {
	if m == nil || m.matcher == nil || pk == nil {
		return false, 0, nil
	}
	return m.matcher.MatchPayloadEvidence(pk, payload)
}

// MatchStreamEvidenceWithHTTP evaluates a stream rule using a pre-parsed HTTP
// buffer provider so the engine parses each HTTP message only once per event.
func (m *Matcher) MatchStreamEvidenceWithHTTP(pk gopacket.Packet, payload []byte, shared *HTTPBufferProvider) (bool, int, error) {
	return m.MatchStreamEvidenceWithShared(pk, payload, shared, nil)
}

// MatchStreamEvidenceWithShared evaluates a stream rule using pre-parsed HTTP
// and/or TLS buffer providers so the engine parses each stream once per event.
func (m *Matcher) MatchStreamEvidenceWithShared(pk gopacket.Packet, payload []byte, sharedHTTP *HTTPBufferProvider, sharedTLS *TLSBufferProvider) (bool, int, error) {
	return m.MatchStreamEvidenceWithDCERPC(pk, payload, sharedHTTP, sharedTLS, nil)
}

// MatchStreamEvidenceWithDCERPC evaluates a stream rule using pre-parsed HTTP
// and/or TLS buffer providers and optional flow-level DCE/RPC context bindings
// bridged from pcaputil protocol dissection.
func (m *Matcher) MatchStreamEvidenceWithDCERPC(pk gopacket.Packet, payload []byte, sharedHTTP *HTTPBufferProvider, sharedTLS *TLSBufferProvider, dcerpcBindings map[uint16]DCERPCBinding) (bool, int, error) {
	return m.MatchStreamEvidenceWithAll(pk, payload, sharedHTTP, sharedTLS, nil, dcerpcBindings)
}

// MatchStreamEvidenceWithAll evaluates a stream rule using pre-parsed HTTP,
// TLS, and/or DNS buffer providers and optional flow-level DCE/RPC bindings.
func (m *Matcher) MatchStreamEvidenceWithAll(pk gopacket.Packet, payload []byte, sharedHTTP *HTTPBufferProvider, sharedTLS *TLSBufferProvider, sharedDNS *DNSBufferProvider, dcerpcBindings map[uint16]DCERPCBinding) (bool, int, error) {
	return m.MatchStreamEvidenceWithContext(pk, payload, sharedHTTP, sharedTLS, sharedDNS, dcerpcBindings, "")
}

// StreamEvalOptions supplies shared per-stream providers, cross-direction
// DCE/RPC state, and completed-file context for stateful evaluation.
type StreamEvalOptions struct {
	SharedHTTP       *HTTPBufferProvider
	SharedTLS        *TLSBufferProvider
	SharedDNS        *DNSBufferProvider
	DCERPCBindings   map[uint16]DCERPCBinding
	DCERPCCallOpnums map[uint32]uint16
	FlowAppProto     string
	StatefulFileMode bool
	HasExplicitFile  bool
	ExplicitFileData []byte
	ExplicitFileDir  uint8
}

// MatchStreamEvidenceWithContext evaluates a stream rule with pre-parsed
// protocol providers, DCE/RPC bindings, and locked flow-level app-layer protocol.
func (m *Matcher) MatchStreamEvidenceWithContext(pk gopacket.Packet, payload []byte, sharedHTTP *HTTPBufferProvider, sharedTLS *TLSBufferProvider, sharedDNS *DNSBufferProvider, dcerpcBindings map[uint16]DCERPCBinding, flowAppProto string) (bool, int, error) {
	return m.MatchStreamEvidenceWithOptions(pk, payload, StreamEvalOptions{
		SharedHTTP:     sharedHTTP,
		SharedTLS:      sharedTLS,
		SharedDNS:      sharedDNS,
		DCERPCBindings: dcerpcBindings,
		FlowAppProto:   flowAppProto,
	})
}

// MatchStreamEvidenceWithOptions evaluates a stream rule with full shared
// protocol providers, persistent DCE/RPC state, and explicit file metadata.
func (m *Matcher) MatchStreamEvidenceWithOptions(pk gopacket.Packet, payload []byte, opts StreamEvalOptions) (bool, int, error) {
	if m == nil || m.matcher == nil || pk == nil {
		return false, 0, nil
	}
	return m.matcher.matchPayloadEvidenceWithOptions(pk, payload, opts)
}

// MatchPackageWithDCERPC evaluates a packet rule with optional flow-level
// DCE/RPC context bindings.
func (m *Matcher) MatchPackageWithDCERPC(pk gopacket.Packet, dcerpcBindings map[uint16]DCERPCBinding) (bool, error) {
	return m.MatchPackageWithContext(pk, dcerpcBindings, "")
}

// MatchPackageWithContext evaluates a packet rule with optional flow-level
// DCE/RPC context bindings and locked flow-level app-layer protocol.
func (m *Matcher) MatchPackageWithContext(pk gopacket.Packet, dcerpcBindings map[uint16]DCERPCBinding, flowAppProto string) (bool, error) {
	return m.MatchPackageWithOptions(pk, StreamEvalOptions{
		DCERPCBindings: dcerpcBindings,
		FlowAppProto:   flowAppProto,
	})
}

// MatchPackageWithOptions evaluates a packet rule with full StreamEvalOptions.
func (m *Matcher) MatchPackageWithOptions(pk gopacket.Packet, opts StreamEvalOptions) (bool, error) {
	if m == nil || m.matcher == nil || pk == nil {
		return false, nil
	}
	matched, _, err := m.matcher.matchPayloadEvidenceWithOptions(pk, nil, opts)
	return matched, err
}

type matchHandler func(*matchContext) error

type bufferProvider func(modifier modifier.Modifier) []byte
type directedBufferProvider func(modifier modifier.Modifier, subDir uint8) []byte

type jumpCursorState struct {
	position int
	active   bool
}

type matchContext struct {
	// matcher itself not designed for multi threads, you'd best clone it before use.
	// lock is used to protect the matcher from being used by multiple goroutines.
	lock sync.Mutex

	rejected bool
	pos      int

	provider    bufferProvider
	dirProvider directedBufferProvider
	buffer      map[modifier.Modifier][]byte

	Value map[string]any

	prevMatched  []data.Matched
	prevModifier modifier.Modifier
	prevEvidence map[data.Matched]int
	scratchSlots [2]*[]data.Matched
	jumpCursor   map[modifier.Modifier]jumpCursorState
	variables    map[string]int64
	bufferStart  [1]data.Matched

	PK                  gopacket.Packet
	Rule                *rule.Rule
	prog                *matchProgram
	overridePayload     []byte
	sharedHTTP          *httpProvider
	sharedTLS           *tlsProvider
	sharedDNS           *DNSBufferProvider
	dns                 *layers.DNS
	dcerpcBindings      map[uint16]DCERPCBinding
	dcerpcCallOpnums    map[uint32]uint16
	flowAppProto        string
	statefulFileMode    bool
	hasExplicitFile     bool
	explicitFileData    []byte
	explicitFileDir     uint8
	protocolEvidenceEnd int
	fileDataOffset      int

	workflow []matchHandler
}

type matchProgram struct {
	Rule               *rule.Rule
	workflow           []matchHandler
	payloadSteps       []payloadStep
	fastPattern        *fastPatternSpec
	dcerpcUsesStub     bool
	dcerpcSkipBindOnly bool
}

var matchContextPool = sync.Pool{
	New: func() any {
		c := &matchContext{pos: -1}
		c.Tidy()
		return c
	},
}

func acquireMatchContext(p *matchProgram) *matchContext {
	c := matchContextPool.Get().(*matchContext)
	c.prog = p
	c.Rule = p.Rule
	c.workflow = p.workflow
	c.pos = -1
	c.rejected = false
	return c
}

func releaseMatchContext(c *matchContext) {
	c.Tidy()
	c.prog = nil
	c.Rule = nil
	c.workflow = nil
	matchContextPool.Put(c)
}

func (p *matchProgram) Clone() *matchProgram {
	return p
}

func (p *matchProgram) Match(pk gopacket.Packet) (error, bool) {
	c := acquireMatchContext(p)
	defer releaseMatchContext(c)
	return c.evalPacket(pk, nil)
}

func (p *matchProgram) MatchPayload(pk gopacket.Packet, payload []byte) (bool, error) {
	matched, _, err := p.MatchPayloadEvidence(pk, payload)
	return matched, err
}

func (p *matchProgram) MatchPayloadEvidence(pk gopacket.Packet, payload []byte) (bool, int, error) {
	return p.matchPayloadEvidenceWithShared(pk, payload, nil, nil, nil, nil, "")
}

func (p *matchProgram) matchPayloadEvidenceWithShared(pk gopacket.Packet, payload []byte, sharedHTTP *httpProvider, sharedTLS *tlsProvider, sharedDNS *DNSBufferProvider, dcerpcBindings map[uint16]DCERPCBinding, flowAppProto string) (bool, int, error) {
	return p.matchPayloadEvidenceWithOptions(pk, payload, StreamEvalOptions{
		DCERPCBindings: dcerpcBindings,
		FlowAppProto:   flowAppProto,
	}, sharedHTTP, sharedTLS, sharedDNS)
}

func (p *matchProgram) matchPayloadEvidenceWithOptions(pk gopacket.Packet, payload []byte, opts StreamEvalOptions, rawProviders ...any) (bool, int, error) {
	c := acquireMatchContext(p)
	defer releaseMatchContext(c)
	return c.evalPayloadEvidenceWithOptions(pk, payload, opts, rawProviders...)
}

func (c *matchContext) Clone() *matchContext {
	return &matchContext{
		pos:      -1,
		Rule:     c.Rule,
		prog:     c.prog,
		workflow: c.workflow,
	}
}

func (c *matchContext) Reject() {
	c.rejected = true
}

func (c *matchContext) Recover() {
	c.rejected = false
}

func (c *matchContext) IsRejected() bool {
	return c.rejected
}

func (c *matchContext) Attach(handler ...matchHandler) {
	c.workflow = append(c.workflow, handler...)
}

func (c *matchContext) Insert(handler ...matchHandler) {
	if c.prog != nil && len(c.workflow) > 0 && len(c.prog.workflow) > 0 && &c.workflow[0] == &c.prog.workflow[0] {
		cloned := make([]matchHandler, len(c.workflow)+len(handler))
		if c.pos+1 < len(c.workflow) {
			copy(cloned, c.workflow[:c.pos+1])
			copy(cloned[c.pos+1:], handler)
			copy(cloned[c.pos+1+len(handler):], c.workflow[c.pos+1:])
		} else {
			copy(cloned, c.workflow)
			copy(cloned[len(c.workflow):], handler)
		}
		c.workflow = cloned
		return
	}
	if c.pos+1 < len(c.workflow) {
		c.workflow = append(c.workflow[:c.pos+1], append(handler, c.workflow[c.pos+1:]...)...)
	} else {
		c.workflow = append(c.workflow, handler...)
	}
}

func (c *matchContext) Next() error {
	c.pos++
	defer func() {
		c.pos--
	}()
	if c.rejected || c.pos >= len(c.workflow) {
		return nil
	}
	if err := c.workflow[c.pos](c); err != nil {
		return err
	}
	return c.Next()
}

func (c *matchContext) Must(ok bool) bool {
	if !ok {
		c.Reject()
	}
	return ok
}

const maxPooledMatchedCap = 65536

var matchedSlicePool = sync.Pool{
	New: func() any {
		s := make([]data.Matched, 0, 64)
		return &s
	},
}

func sameMatchedBacking(a, b []data.Matched) bool {
	if cap(a) == 0 || cap(b) == 0 {
		return false
	}
	return &a[:cap(a)][0] == &b[:cap(b)][0]
}

func (c *matchContext) acquireHitScratch() (*[]data.Matched, []data.Matched) {
	slotIdx := 0
	if c.scratchSlots[0] != nil && sameMatchedBacking(*c.scratchSlots[0], c.prevMatched) {
		slotIdx = 1
	}
	slot := c.scratchSlots[slotIdx]
	if slot == nil {
		slot = matchedSlicePool.Get().(*[]data.Matched)
		c.scratchSlots[slotIdx] = slot
	}
	return slot, (*slot)[:0]
}

func (c *matchContext) releaseScratch() {
	c.prevMatched = nil
	for i, slot := range c.scratchSlots {
		if slot == nil {
			continue
		}
		if cap(*slot) <= maxPooledMatchedCap {
			*slot = (*slot)[:0]
			matchedSlicePool.Put(slot)
		}
		c.scratchSlots[i] = nil
	}
}

func (c *matchContext) Tidy() {
	c.releaseScratch()
	if c.Value == nil {
		c.Value = make(map[string]any, 4)
	} else {
		clear(c.Value)
	}
	c.PK = nil
	c.overridePayload = nil
	c.sharedHTTP = nil
	c.sharedTLS = nil
	c.sharedDNS = nil
	c.dns = nil
	c.dcerpcBindings = nil
	c.dcerpcCallOpnums = nil
	c.flowAppProto = ""
	c.statefulFileMode = false
	c.hasExplicitFile = false
	c.explicitFileData = nil
	c.explicitFileDir = 0
	c.protocolEvidenceEnd = 0
	c.fileDataOffset = 0
	c.provider = nil
	c.dirProvider = nil
	if c.buffer == nil {
		c.buffer = make(map[modifier.Modifier][]byte, 4)
	} else {
		clear(c.buffer)
	}
	c.pos = -1
	c.rejected = false
	c.prevMatched = nil
	c.prevModifier = modifier.Default
	c.prevEvidence = nil
	if c.jumpCursor != nil {
		clear(c.jumpCursor)
	}
	if c.variables != nil {
		clear(c.variables)
	}
}

func compile(r *rule.Rule) (*matchProgram, error) {
	prog := &matchProgram{
		Rule: r,
	}
	if r != nil && r.ContentRuleConfig != nil {
		for _, cr := range r.ContentRuleConfig.ContentRules {
			if cr != nil && cr.Modifier == modifier.DCERPCStubData {
				prog.dcerpcUsesStub = true
				break
			}
		}
		prog.dcerpcSkipBindOnly = (r.Protocol == protocol.SMB || r.Protocol == protocol.DCERPC) && len(r.ContentRuleConfig.ContentRules) == 0
	}
	c := &matchContext{
		Rule:     r,
		prog:     prog,
		pos:      -1,
		workflow: make([]matchHandler, 0, 8),
	}

	if err := matchMutex(c); err != nil {
		return prog, fmt.Errorf("match mutex failed: %s", err.Error())
	}
	if len(c.workflow) > 0 {
		prog.workflow = make([]matchHandler, len(c.workflow))
		copy(prog.workflow, c.workflow)
	}

	return prog, nil
}

func (c *matchContext) match() (err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("match flow failed: %v", e)
		}
	}()
	err = c.Next()
	if err != nil {
		return err
	}
	return nil
}
func (c *matchContext) Match(pk gopacket.Packet) (error, bool) {
	return c.matchPacket(pk, nil)
}

func (c *matchContext) MatchPayload(pk gopacket.Packet, payload []byte) (bool, error) {
	matched, _, err := c.MatchPayloadEvidence(pk, payload)
	return matched, err
}

func (c *matchContext) MatchPayloadEvidence(pk gopacket.Packet, payload []byte) (bool, int, error) {
	return c.matchPayloadEvidenceWithShared(pk, payload, nil, nil, nil, nil, "")
}

func (c *matchContext) matchPayloadEvidenceWithShared(pk gopacket.Packet, payload []byte, sharedHTTP *httpProvider, sharedTLS *tlsProvider, sharedDNS *DNSBufferProvider, dcerpcBindings map[uint16]DCERPCBinding, flowAppProto string) (bool, int, error) {
	return c.matchPayloadEvidenceWithOptions(pk, payload, StreamEvalOptions{
		DCERPCBindings: dcerpcBindings,
		FlowAppProto:   flowAppProto,
	}, sharedHTTP, sharedTLS, sharedDNS)
}

func (c *matchContext) matchPayloadEvidenceWithOptions(pk gopacket.Packet, payload []byte, opts StreamEvalOptions, rawProviders ...any) (bool, int, error) {
	c.lock.Lock()
	c.Tidy()
	defer c.lock.Unlock()
	defer c.releaseScratch()
	return c.evalPayloadEvidenceWithOptions(pk, payload, opts, rawProviders...)
}

func (c *matchContext) evalPayloadEvidenceWithOptions(pk gopacket.Packet, payload []byte, opts StreamEvalOptions, rawProviders ...any) (bool, int, error) {
	c.PK = pk
	c.overridePayload = payload
	if len(rawProviders) == 3 {
		c.sharedHTTP, _ = rawProviders[0].(*httpProvider)
		c.sharedTLS, _ = rawProviders[1].(*tlsProvider)
		c.sharedDNS, _ = rawProviders[2].(*DNSBufferProvider)
	} else {
		if opts.SharedHTTP != nil {
			c.sharedHTTP = opts.SharedHTTP.inner
		}
		if opts.SharedTLS != nil {
			c.sharedTLS = opts.SharedTLS.inner
		}
		c.sharedDNS = opts.SharedDNS
	}
	c.dcerpcBindings = opts.DCERPCBindings
	c.dcerpcCallOpnums = opts.DCERPCCallOpnums
	c.flowAppProto = opts.FlowAppProto
	c.statefulFileMode = opts.StatefulFileMode
	c.hasExplicitFile = opts.HasExplicitFile
	c.explicitFileData = opts.ExplicitFileData
	c.explicitFileDir = opts.ExplicitFileDir
	if err := c.match(); err != nil {
		return false, 0, fmt.Errorf("match failed: %w", err)
	}
	if c.rejected {
		return false, 0, nil
	}
	end := c.protocolEvidenceEnd
	baseOffset := 0
	if c.prevModifier == modifier.FileData || c.prevModifier == modifier.FileMagic {
		baseOffset = c.fileDataOffset
	}
	for _, evidence := range c.prevMatched {
		end = max(end, baseOffset+matchEvidenceEnd(evidence, c.prevEvidence))
	}
	return true, end, nil
}

func (c *matchContext) matchPacket(pk gopacket.Packet, overridePayload []byte) (error, bool) {
	c.lock.Lock()
	c.Tidy()
	defer c.lock.Unlock()
	defer c.releaseScratch()
	return c.evalPacket(pk, overridePayload)
}

func (c *matchContext) evalPacket(pk gopacket.Packet, overridePayload []byte) (error, bool) {
	c.PK = pk
	c.overridePayload = overridePayload
	err := c.match()
	if err != nil {
		return fmt.Errorf("match failed: %w", err), false
	}
	return nil, !c.rejected
}

func matchMutex(c *matchContext) error {
	switch c.Rule.Protocol {
	case protocol.IP, protocol.IPv4, protocol.IPv6:
		c.Attach(ipMatcher, ipCfgMatch, ipParser)
		if c.Rule.SourcePort != nil && !c.Rule.SourcePort.Any ||
			c.Rule.DestinationPort != nil && !c.Rule.DestinationPort.Any {
			c.Attach(portMatcher)
		}
		if err := attachFastPattern(c); err != nil {
			return err
		}
		return attachPayloadMatcher(c)
	case protocol.DNS:
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, dnsParser)
		if err := attachFastPattern(c); err != nil {
			return err
		}
		c.Attach(dnsMatcher)
		return attachPayloadMatcher(c)
	case protocol.HTTP, protocol.HTTP1:
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, httpParser)
		if c.Rule.ContentRuleConfig != nil && c.Rule.ContentRuleConfig.HTTP2Config != nil {
			c.Attach(http2Matcher)
		}
		if err := attachFastPattern(c); err != nil {
			return err
		}
		attachHTTPMatcher(c)
		return attachPayloadMatcher(c)
	case protocol.HTTP2:
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, tcpParser, http2Matcher)
		if err := attachFastPattern(c); err != nil {
			return err
		}
		c.Attach(tcpCfgMatch)
		return attachPayloadMatcher(c)
	case protocol.TCP, protocol.TCPPacket:
		if rule.UsesSSHBuffers(c.Rule) {
			c.Attach(ipMatcher, ipCfgMatch, portMatcher, sshProtoParser)
			if err := attachFastPattern(c); err != nil {
				return err
			}
			c.Attach(tcpCfgMatch)
			return attachPayloadMatcher(c)
		}
		if rule.UsesHTTPBuffers(c.Rule) {
			// A tcp rule that selects HTTP sticky buffers carries HTTP even
			// when the header protocol is not literally "http".
			c.Attach(ipMatcher, ipCfgMatch, portMatcher, httpParser)
			c.Attach(tcpCfgMatch)
			if err := attachFastPattern(c); err != nil {
				return err
			}
			attachHTTPMatcher(c)
			return attachPayloadMatcher(c)
		}
		if rule.UsesTLSBuffers(c.Rule) {
			c.Attach(ipMatcher, ipCfgMatch, portMatcher, tlsParser)
			if c.Rule.ContentRuleConfig != nil && c.Rule.ContentRuleConfig.TLSConfig != nil {
				c.Attach(tlsMatcher)
			}
			c.Attach(tcpCfgMatch)
			if err := attachFastPattern(c); err != nil {
				return err
			}
			return attachPayloadMatcher(c)
		}
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, tcpParser)
		if rule.UsesDCERPC(c.Rule) {
			c.Attach(dcerpcMatcher)
		}
		if c.Rule.ContentRuleConfig != nil && c.Rule.ContentRuleConfig.HTTP2Config != nil {
			c.Attach(http2Matcher)
		}
		if c.Rule.ContentRuleConfig != nil && c.Rule.ContentRuleConfig.SNMPConfig != nil {
			c.Attach(snmpMatcher)
		}
		if err := attachFastPattern(c); err != nil {
			return err
		}
		c.Attach(tcpCfgMatch)
		return attachPayloadMatcher(c)
	case protocol.SMTP:
		parser := tcpParser
		if rule.UsesFileData(c.Rule) {
			parser = smtpParser
		}
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, parser)
		if err := attachFastPattern(c); err != nil {
			return err
		}
		c.Attach(tcpCfgMatch)
		return attachPayloadMatcher(c)
	case protocol.FTP, protocol.FTPData, protocol.SMB,
		protocol.SSH, protocol.RDP, protocol.DCERPC, protocol.Telnet, protocol.TCPStream:
		// Application protocols that ride on TCP share the TCP header/payload
		// pipeline. SSH additionally exposes its version banner as a buffer.
		parser := tcpParser
		if protocol.SSH == c.Rule.Protocol && rule.UsesSSHBuffers(c.Rule) {
			parser = sshProtoParser
		}
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, parser)
		if rule.UsesDCERPC(c.Rule) {
			c.Attach(dcerpcMatcher)
		}
		if err := attachFastPattern(c); err != nil {
			return err
		}
		c.Attach(tcpCfgMatch)
		return attachPayloadMatcher(c)
	case protocol.SNMP:
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, snmpParser, snmpMatcher)
		if err := attachFastPattern(c); err != nil {
			return err
		}
		return attachPayloadMatcher(c)
	case protocol.SIP:
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, tcpOrUDPParser)
		if err := attachFastPattern(c); err != nil {
			return err
		}
		return attachPayloadMatcher(c)
	case protocol.UDP, protocol.IKE, protocol.BitTorrentDHT:
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, udpParser)
		if rule.UsesDCERPC(c.Rule) {
			c.Attach(dcerpcMatcher)
		}
		if c.Rule.ContentRuleConfig != nil && c.Rule.ContentRuleConfig.SNMPConfig != nil {
			c.Attach(snmpMatcher)
		}
		if err := attachFastPattern(c); err != nil {
			return err
		}
		return attachPayloadMatcher(c)
	case protocol.ICMP:
		c.Attach(ipMatcher, ipCfgMatch, icmpParser)
		if err := attachFastPattern(c); err != nil {
			return err
		}
		c.Attach(icmpCfgMatch)
		return attachPayloadMatcher(c)
	case protocol.ICMPv6:
		c.Attach(ipMatcher, ipCfgMatch, icmpv6Parser)
		if err := attachFastPattern(c); err != nil {
			return err
		}
		c.Attach(icmpv6CfgMatch)
		return attachPayloadMatcher(c)
	case protocol.TLS:
		c.Attach(ipMatcher, ipCfgMatch, portMatcher, tlsParser)
		if c.Rule.ContentRuleConfig.TLSConfig != nil {
			c.Attach(tlsMatcher)
		}
		if err := attachFastPattern(c); err != nil {
			return err
		}
		return attachPayloadMatcher(c)
	default:
		return fmt.Errorf("unsupported protocol: %s", c.Rule.Protocol)
	}
}

func (c *matchContext) SetBufferProvider(p func(modifier modifier.Modifier) []byte) {
	c.provider = p
}

func (c *matchContext) SetDirectedBufferProvider(p func(modifier modifier.Modifier, subDir uint8) []byte) {
	c.dirProvider = p
}

func (c *matchContext) GetBufferDirected(mdf modifier.Modifier, subDir uint8) []byte {
	if subDir != rule.SubDirAny && c.dirProvider != nil {
		return c.dirProvider(mdf, subDir)
	}
	if mdf == modifier.FileData && c.hasExplicitFile {
		return c.explicitFileData
	}
	return c.GetBuffer(mdf)
}

func (c *matchContext) GetBuffer(modifier modifier.Modifier) []byte {
	if _, ok := c.buffer[modifier]; !ok {
		c.buffer[modifier] = c.provider(modifier)
	}
	return c.buffer[modifier]
}

func (c *matchContext) SetBuffer(modifier modifier.Modifier, buf []byte) {
	c.buffer[modifier] = buf
}

func (c *matchContext) takeJumpCursor(mdf modifier.Modifier) (int, bool) {
	state, ok := c.jumpCursor[mdf]
	if !ok || !state.active {
		return 0, false
	}
	delete(c.jumpCursor, mdf)
	return state.position, true
}

// GetPrevMatched return true if the previous match for current modifier existed.
func (c *matchContext) GetPrevMatched(mdf modifier.Modifier) ([]data.Matched, bool) {
	if c.prevModifier == mdf && len(c.prevMatched) > 0 {
		return c.prevMatched, true
	}
	return nil, false
}

func (c *matchContext) SetPrevMatched(mdf modifier.Modifier, matched []data.Matched) {
	c.setPrevMatchedWithEvidence(mdf, matched, nil)
}

func (c *matchContext) setPrevMatchedWithEvidence(mdf modifier.Modifier, matched []data.Matched, evidence map[data.Matched]int) {
	c.prevModifier = mdf
	c.prevMatched = matched
	c.prevEvidence = evidence
}

func matchEvidenceEnd(hit data.Matched, evidence map[data.Matched]int) int {
	return max(hit.End(), evidence[hit])
}

// recordMatchEvidence stores the farthest byte needed by a surviving chain
// when a relative operation moved the inspection cursor backward.
func recordMatchEvidence(evidence map[data.Matched]int, hit data.Matched, end int) map[data.Matched]int {
	if end <= hit.End() || end <= evidence[hit] {
		return evidence
	}
	if evidence == nil {
		evidence = make(map[data.Matched]int)
	}
	evidence[hit] = end
	return evidence
}
