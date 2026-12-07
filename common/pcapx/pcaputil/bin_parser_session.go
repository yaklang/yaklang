package pcaputil

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"github.com/yaklang/yaklang/common/bin-parser/parser/stream_parser"
	"sort"
	"strconv"
	"strings"
)

const binH2Preface = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"

func (f *binFlow) detectDirection(dir int, wire []byte) {
	w := wire[:min(len(wire), f.a.config.ProbeBytes)]
	// Explicit user bindings retain precedence. RFC1006 has no application
	// identity until its data TPDU arrives; keep its bounded prefix away from
	// weak length-prefixed DNS detection. An actual RDP negotiation is decisive.
	if f.detectBinding(wire) {
		return
	}
	if p := probeSMB1FileCommand(wire, 65582); p.Verdict == ProbeAccept {
		client := dir
		if wire[13]&0x80 != 0 {
			client = 1 - dir
		}
		f.protocol, f.smb2 = "smb", &binSMB2{client: client}
		return
	} else if p.Verdict == ProbeNeedMore {
		if len(wire) >= 39 {
			fixed := 39 + 2*int(wire[36])
			if len(wire) >= fixed && (smb2DirectLength(wire)+4 > f.a.budget.MaxFrameBytes || smb2DirectLength(wire)+4 > f.a.config.MaxMessageBytes) {
				client := dir
				if wire[13]&0x80 != 0 {
					client = 1 - dir
				}
				f.protocol, f.smb2 = "smb", &binSMB2{client: client}
			}
		}
		return
	}
	if p := probeSMB1SessionSetupExtended(wire, 65598); p.Verdict == ProbeAccept {
		client := dir
		if wire[13]&0x80 != 0 {
			client = 1 - dir
		}
		f.protocol, f.smb2 = "smb", &binSMB2{client: client}
		return
	} else if p.Verdict == ProbeNeedMore {
		fixed := 63
		if len(wire) > 13 && wire[13]&0x80 != 0 {
			fixed = 47
		}
		if len(wire) >= fixed && (smb2DirectLength(wire)+4 > f.a.budget.MaxFrameBytes || smb2DirectLength(wire)+4 > f.a.config.MaxMessageBytes) {
			client := dir
			if wire[13]&0x80 != 0 {
				client = 1 - dir
			}
			f.protocol, f.smb2 = "smb", &binSMB2{client: client}
		}
		return
	}
	// A complete SMB1 multi-protocol offer can exceed ProbeBytes. Preserve its
	// validated boundary so this direction can continue with the following SMB2
	// request instead of being permanently stopped as an unknown prefix.
	if p := probeSMB1Negotiate(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
		f.protocol, f.smb2 = "smb", &binSMB2{client: dir}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	// Response identity is checked against its hard format bound. Configured
	// parser budgets still refuse it with a typed error before Node allocation;
	// an otherwise valid over-budget response is not an unknown protocol.
	if p := probeSMB1NegotiateExtendedResponse(wire, 65608); p.Verdict == ProbeAccept {
		f.protocol, f.smb2 = "smb", &binSMB2{client: 1 - dir}
		return
	} else if p.Verdict == ProbeNeedMore {
		// Complete fixed words and ByteCount can prove this finite prefix
		// exceeds the caller's byte budget. Route it to a private resource
		// refusal without buffering or decoding its unavailable payload.
		if len(wire) >= 73 && (smb2DirectLength(wire)+4 > f.a.budget.MaxFrameBytes || smb2DirectLength(wire)+4 > f.a.config.MaxMessageBytes) {
			f.protocol, f.smb2 = "smb", &binSMB2{client: 1 - dir}
		}
		return
	}
	// SMB2's fixed header is 68 bytes including Direct TCP, four more than
	// the default generic probe window. Check that bounded header before
	// clipping; a signature alone cannot establish this protocol.
	if len(wire) >= 8 {
		if p := probeSMB2(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept {
			f.protocol, f.smb2 = "smb2", &binSMB2{client: dir}
			return
		} else if p.Verdict == ProbeNeedMore {
			return
		}
	}
	if f.port(4739) {
		if p := probeIPFIX(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
			f.protocol = "ipfix"
			return
		} else if p.Verdict == ProbeNeedMore {
			return
		}
	}
	if f.port(646) {
		if p := probeLDP(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
			f.protocol, f.ldp = "ldp", &binLDP{}
			return
		} else if p.Verdict == ProbeNeedMore {
			return
		}
	}
	if p := probeRTMP(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
		f.protocol, f.rtmp = "rtmp", newBinRTMP()
		return
	} else if p.Verdict == ProbeNeedMore && f.port(1935) {
		return
	}
	if p := probeAJP(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
		f.protocol, f.ajp = "ajp", &binAJP{}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	if p := probeBGP(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
		f.protocol, f.bgp = "bgp", &binBGP{}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	for _, port := range f.a.config.MMSISOPorts {
		if f.port(port) {
			f.protocol, f.mms = "mms", newBinMMS()
			f.mms.values = f.a.config.DecodeMMSServiceValues
			f.mms.validateDescriptions = f.a.config.ValidateMMSDescriptions
			return
		}
	}
	if f.port(5094) && len(wire) > 0 && wire[0] == 1 {
		f.protocol = "hart-ip"
		f.hart = f.newHARTIP()
		return
	}
	if len(wire) > 0 && len(wire) < 4 && bytes.HasPrefix([]byte("FINS"), wire) {
		return
	}
	if len(wire) >= 4 && bytes.Equal(wire[:4], []byte("FINS")) {
		f.protocol, f.fins = "fins", &binFINS{clientKnown: f.tcpClientKnown, clientDir: f.tcpClientDir}
		return
	}
	if len(wire) >= 4 && wire[0] == 0x81 {
		if _, err := stream_parser.DecodeNetworkControl(wire, "nbss"); err == nil {
			f.protocol, f.nbss = "nbss", true
			return
		}
	}
	if telnetNegotiationStart(wire) && (f.port(23) || telnetInitialEvidence(wire) || telnetMatchingNegotiation(wire, f.directions[1-dir].buffer)) {
		f.protocol = "telnet"
		return
	}
	// Complete MySQL protocol-41 evidence takes precedence over SLMP's weak
	// 0x50 0x00 prefix. Otherwise a greeting of length 0x50 can be held as a
	// huge SLMP candidate while the peer is misidentified as PostgreSQL.
	if probeMySQL(wire, f.a.budget.MaxFrameBytes).Verdict == ProbeAccept {
		f.protocol, f.mysql = "mysql", &binMySQL{server: dir, phase: "greeting"}
		return
	}
	if p := probeSLMPTCP(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes), f.port(5000)); p.Verdict == ProbeAccept {
		client := dir
		if f.tcpClientKnown {
			client = f.tcpClientDir
		}
		f.protocol, f.slmpTCP = "slmp", &binSLMPTCP{clientDir: client}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	if len(wire) > 0 && wire[0] == 1 {
		if p := probeATG(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept {
			f.protocol, f.atg = "atg", &binATG{clientDir: f.tcpClientDir, clientKnown: f.tcpClientKnown, maxElements: f.a.budget.MaxCollectionElements}
			return
		} else if p.Verdict == ProbeNeedMore {
			return
		}
	}
	if wrapperPortStart(wire, f.ports) || f.a.probeWrapper(wire).Verdict == ProbeAccept {
		f.protocol, f.wrapper = "dlms-wrapper", &binDLMSWrapper{}
		return
	} else if wrapperIncompletePrefix(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)) {
		return
	}
	if probeRDP(wire, f.a.budget.MaxFrameBytes).Verdict == ProbeAccept {
		f.protocol, f.rdp = "rdp", &binRDP{client: dir}
		return
	}
	if p := probeS7(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept {
		f.protocol, f.s7 = "s7comm", &binS7{}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	if p := probeDLMSStream(wire, f.a.budget.MaxFrameBytes, f.a.config.ProbeBytes); p.Verdict == ProbeAccept {
		f.protocol, f.dlms = "dlms", &binDLMS{clientDir: f.tcpClientDir, clientKnown: f.tcpClientKnown}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	if p := probeGenisys(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept {
		f.protocol, f.genisys = "genisys", newBinGenisys(dir, wire)
		return
	}
	if p := probeROCPlus(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept {
		f.protocol, f.rocplus = "roc-plus", &binROCPlus{clientDir: f.tcpClientDir, clientKnown: f.tcpClientKnown}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	if p := probeDoIP(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept {
		f.protocol, f.doip = "doip", &binDoIP{clientDir: dir, maxPending: f.a.budget.MaxCollectionElements, reserveMemory: f.reserveSession}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	if p := probeWCF(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
		clientDir, clientKnown := f.tcpClientDir, f.tcpClientKnown
		midstream := p.Version == "midstream"
		if !midstream {
			clientDir, clientKnown = dir, true
		}
		f.protocol, f.wcf = "wcf", newBinWCF(clientDir, clientKnown, midstream)
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	// A long MySQL greeting can begin with 'P\x00\x00\x00\x0a', which
	// resembles a tiny PostgreSQL Parse frame. Check the numeric version,
	// salt/filler and protocol-41 capabilities before weak typed messages.
	if p := probeMySQL(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept || p.Verdict == ProbeNeedMore {
		f.protocol, f.mysql = "mysql", &binMySQL{server: dir, phase: "greeting"}
		return
	}
	f.detect(wire)
	if f.protocol == "mqtt" && f.mqtt == nil {
		f.mqtt = &binMQTT{client: dir, level: f.level, pending: [2]map[uint16]mqttPending{{}, {}}, aliases: [2]map[uint16]string{{}, {}}}
	}
	if f.binding != nil || f.protocol != "" {
		// The legacy detector recognizes MQTT 3.1.1 before generic native
		// probing. Give that validated CONNECT the same bounded session path
		// while preserving explicit bindings and the legacy MQTT 3.1 profile.
		if f.binding == nil && f.protocol == "mqtt" && f.level == 4 {
			f.mqtt = &binMQTT{client: dir, level: 4, pending: [2]map[uint16]mqttPending{{}, {}}, aliases: [2]map[uint16]string{{}, {}}}
		}
		return
	}
	if f.captureTCP && probeDNSTCP(wire, f.a.budget.MaxFrameBytes).Verdict == ProbeAccept {
		f.protocol, f.dot = "dot", &binDoT{pending: map[uint16]string{}}
		return
	}
	if p := probeOpenWire(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept {
		f.protocol = "openwire"
		return
	}
	if p := probeS7(wire, f.a.budget.MaxFrameBytes); p.Verdict == ProbeAccept {
		f.protocol, f.s7 = "s7comm", &binS7{}
		return
	}
	if probeSSH(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)).Verdict == ProbeAccept {
		f.protocol, f.ssh = "ssh", &binSSH{client: f.tcpClientDir, clientKnown: f.tcpClientKnown}
		return
	}
	if f.tcpClientKnown && dir != f.tcpClientDir && probeSSHServerPreamble(wire, f.a.budget.MaxFrameBytes).Verdict == ProbeAccept {
		f.protocol, f.ssh = "ssh", &binSSH{client: f.tcpClientDir, clientKnown: true}
		return
	}
	// A QUIC-shaped prefix cannot select a UDP-only native protocol on a
	// captured TCP stream. Selecting it here made an unconfirmed candidate
	// sticky and published a QUIC context diagnostic for arbitrary TCP bytes.
	if f.captureTCP {
		if s := f.probeTextInternet(dir, w); s != nil {
			f.protocol, f.textInternet = s.protocol, s
			return
		}
	}
	if verdict := f.probeBoundedText(wire); verdict.Verdict == ProbeAccept {
		switch verdict.Protocol {
		case "memcached":
			client := dir
			if bytes.HasPrefix(wire, []byte("VALUE ")) {
				client = 1 - dir
			}
			f.protocol, f.memcached = "memcached", newBinMemcached(client, verdict.Version, f.a.budget.MaxCollectionElements, f.reserveSession)
		case "nats":
			f.protocol = "nats"
		case "stomp":
			f.protocol, f.stomp = "stomp", &binSTOMP{clientDir: dir}
		case "imap":
			f.protocol, f.imap = "imap", &binIMAP{pending: map[string]string{}, maxPending: f.a.budget.MaxCollectionElements}
		case "ftp":
			f.protocol, f.ftp = "ftp", &binFTP{}
		case "sip":
			f.protocol, f.sip = "sip", &binSIP{pending: map[sipTxnKey]string{}, seen: map[sipTxnKey]int{}}
		}
		return
	}
	if p := probeRTSP(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
		f.protocol, f.rtsp = "rtsp", &binRTSP{}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	if isHTTPStartLineCandidate(wire) {
		// The generic detector only sees ProbeBytes. Re-run the dedicated HTTP
		// start-line probe over the full bounded input so a valid long URL is not
		// held forever merely because its CRLF falls outside the generic window.
		if p := f.probeHTTPStartLine(wire); p.Verdict == ProbeAccept {
			f.protocol = "http"
			return
		} else if p.Verdict == ProbeNeedMore {
			return
		}
	}
	if f.captureTCP && f.port(11300) && probeBeanstalk(w, f.a.config.ProbeBytes).Verdict == ProbeAccept {
		f.protocol, f.beanstalk = "beanstalkd", &binBeanstalk{client: dir}
		return
	}
	if probeHARTIP(wire).Verdict == ProbeAccept {
		f.protocol = "hart-ip"
		f.hart = f.newHARTIP()
		return
	}
	if probeENIP(w).Verdict == ProbeAccept {
		f.protocol = "enip"
		f.enip = &binENIP{clientDir: dir, maxPending: f.a.budget.MaxCollectionElements, reserveMemory: f.reserveSession}
		return
	}
	if f.captureTCP && f.port(4000) && probeSCGIRequest(wire) {
		f.protocol = "scgi"
		f.scgi = &binSCGI{clientDir: dir, maxPending: f.a.budget.MaxCollectionElements}
		return
	}
	if f.captureTCP && f.port(19850) && probeMessagePackRPC(wire) {
		f.protocol = "msgpack-rpc"
		f.msgpackRPC = &binMsgpackRPC{clientDir: dir, pending: make(map[uint32]string), maxPending: f.a.budget.MaxCollectionElements}
		return
	}
	if p := probeFastCGI(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes), f.port(9000)); p.Verdict == ProbeAccept {
		f.protocol = "fastcgi"
		f.fastcgi = &binFastCGI{clientDir: dir, requests: make(map[uint16]*fcgiRequestState), maxPending: f.a.budget.MaxCollectionElements}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	if p := probeSOCKS4(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes), f.port(1080) || f.port(1081) || f.port(9050) || f.port(9150)); p.Verdict == ProbeAccept {
		f.protocol = "socks4"
		f.socks4 = &binSOCKS4{client: dir, phase: socks4Request}
		return
	} else if p.Verdict == ProbeNeedMore {
		return
	}
	// ISO 8583 is a weak length-prefixed candidate: a TLS record or HTTP/2
	// frame can open with bytes that look like a declared message length. Only
	// claim the flow after every strong signature above has declined, and only
	// when the declared length matches a complete, fully decodable message.
	if p, bigEndian := probeISO8583(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)); p.Verdict == ProbeAccept {
		client := dir
		if f.tcpClientKnown {
			client = f.tcpClientDir
		}
		f.protocol = "iso8583"
		f.iso8583 = &iso8583Session{bigEndian: bigEndian, clientDir: client, clientKnown: f.tcpClientKnown}
		return
	}
	var p ProbeResult
	if f.probeFTPControlExchange(dir, wire) {
		p = probeAccept("ftp", "rfc959", 99)
	} else {
		p = probeWireTransport(w, f.a.config.ProbeBytes, f.captureTCP)
	}
	if p.Verdict == ProbeReject && !f.captureTCP {
		p = probeRADIUSAccountingByte(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes))
	}
	if p.Verdict != ProbeAccept {
		return
	}
	if f.captureTCP {
		switch p.Protocol {
		case "radius", "dhcp", "ntp", "coap", "websocket", "rtp":
			// These profiles describe UDP datagrams, not their distinct TCP
			// variants. Raw RTP has no standalone TCP message delimiter; callers
			// must select RFC4571 or RTSP interleaving as the carrier instead.
			return
		}
	}
	switch p.Protocol {
	case "memcached":
		client := dir
		if w[0] == 0x81 || bytes.HasPrefix(w, []byte("VALUE ")) {
			client = 1 - dir
		}
		f.protocol, f.memcached = "memcached", newBinMemcached(client, p.Version, f.a.budget.MaxCollectionElements, f.reserveSession)
	case "dlms":
		f.protocol, f.dlms = "dlms", &binDLMS{clientDir: f.tcpClientDir, clientKnown: f.tcpClientKnown}
	case "genisys":
		f.protocol, f.genisys = "genisys", newBinGenisys(dir, wire)
	case "roc-plus":
		f.protocol, f.rocplus = "roc-plus", &binROCPlus{clientDir: f.tcpClientDir, clientKnown: f.tcpClientKnown}
	case "doip":
		f.protocol, f.doip = "doip", &binDoIP{clientDir: dir, maxPending: f.a.budget.MaxCollectionElements, reserveMemory: f.reserveSession}
	case "enip":
		f.protocol, f.enip = "enip", &binENIP{clientDir: dir, maxPending: f.a.budget.MaxCollectionElements, reserveMemory: f.reserveSession}
	case "zookeeper":
		clientDir := dir
		if p.Version == "jute-connect-v0/ConnectResponse" {
			clientDir = 1 - dir
		}
		f.protocol, f.zookeeper = "zookeeper", &binZooKeeper{clientDir: clientDir}
	case "clickhouse":
		clientDir := dir
		if p.Version == "native-23.8-r54401/server-hello" {
			clientDir = 1 - dir
		}
		f.protocol, f.clickhouse = "clickhouse", &binClickHouse{clientDir: clientDir}
	case "stomp":
		f.protocol, f.stomp = "stomp", &binSTOMP{clientDir: dir}
	case "wcf":
		clientDir, clientKnown := f.tcpClientDir, f.tcpClientKnown
		midstream := p.Version == "midstream"
		if !midstream {
			clientDir, clientKnown = dir, true
		}
		f.protocol, f.wcf = "wcf", newBinWCF(clientDir, clientKnown, midstream)
	case "socks5":
		f.protocol, f.socks5 = "socks5", &binSOCKS5{client: dir, phase: socks5Greeting}
	case "stratum":
		f.protocol, f.stratum = "stratum", &binStratum{client: dir, pending: map[string]string{}}
	case "gearman":
		f.protocol, f.gearman = "gearman", &binGearman{}
	case "vnc":
		f.protocol, f.rfb = "vnc", &binRFB{server: dir, phase: "server-version"}
	case "diameter":
		f.protocol, f.diameter = "diameter", &binDiameter{}
	case "iec104":
		f.protocol, f.iec104 = "iec104", &binIEC104{}
	case "s7comm":
		f.protocol, f.s7 = "s7comm", &binS7{}
	case "opcua":
		f.protocol, f.opcua = "opcua", &binOPCUA{read: f.a.config.DecodeOPCUARead, browse: f.a.config.DecodeOPCUABrowse, write: f.a.config.DecodeOPCUAWrite, next: f.a.config.DecodeOPCUABrowseNext, call: f.a.config.DecodeOPCUACall, arrays: f.a.config.DecodeOPCUAVariantArrays || f.a.config.DecodeOPCUAStructuredValues, structured: f.a.config.DecodeOPCUAStructuredValues}
	case "rtsp":
		f.protocol, f.rtsp = "rtsp", &binRTSP{}
	case "stun":
		f.protocol, f.stun = "stun", &binSTUN{}
	case "http2":
		f.protocol, f.h2 = "http2", newBinHTTP2(dir)
	case "mysql":
		f.protocol, f.mysql = "mysql", &binMySQL{server: dir, phase: "greeting"}
	case "postgresql":
		f.protocol, f.pg = "postgresql", &binPostgres{frontend: -1}
	case "ldap":
		f.protocol, f.ldap = "ldap", &binLDAP{pending: map[ldapPendingKey]ldapRequest{}}
	case "redis":
		if f.transportFlow != nil && len(wire) > 0 && strings.ContainsRune("+-:_#,(", rune(wire[0])) {
			// A standalone scalar (notably POP3's exact "+OK\r\n") cannot
			// establish Redis on a midstream native capture. Once a structured
			// RESP exchange admits the flow, normal framing accepts these replies.
			return
		}
		f.protocol, f.redis = "redis", &binRedis{client: -1}
	case "websocket":
		client := dir
		if w[1]&128 == 0 {
			client = 1 - dir
		}
		f.protocol, f.ws = "websocket", &binWebSocket{client: client, phase: wsPhaseFromProbe(w)}
	case "mqtt":
		level := byte(5)
		if probeMQTT(w, f.a.config.ProbeBytes).Version == "3.1.1" {
			level = 4
		}
		f.protocol, f.mqtt = "mqtt", &binMQTT{client: dir, level: level, pending: [2]map[uint16]mqttPending{{}, {}}, aliases: [2]map[uint16]string{{}, {}}}
	case "mongodb":
		f.protocol, f.mongo = "mongodb", &binMongo{pending: map[uint32]string{}}
	case "kafka":
		f.protocol, f.kafka = "kafka", &binKafka{client: -1, pending: map[int32]kafkaPending{}}
	case "tds":
		f.protocol, f.tds = "tds", &binTDS{client: -1, encrypt: tdsEncryptUnknown}
	case "amqp":
		f.protocol, f.amqp = "amqp", &binAMQP{client: -1, pending: map[uint16][]string{}, delivers: map[uint64]uint16{}, chans: map[uint16]*amqpChan{}}
	case "smb", "smb2":
		f.protocol, f.smb2 = p.Protocol, &binSMB2{client: dir, pending: map[smb2PendingKey]smb2Pending{}, async: map[smb2AsyncKey]smb2PendingKey{}, files: map[smb2FileKey]string{}}
	case "dcerpc":
		f.protocol, f.dcerpc = "dcerpc", &binDCERPC{
			client: dir, ctx: map[uint16]string{}, uuid: map[uint16][]byte{}, ctxVersion: map[uint16]uint32{},
			pending: map[uint32]string{}, pendingDir: map[uint32]int{}, pendingContext: map[uint32]uint16{},
			proposals: map[uint32][]dcerpcProposal{}, frags: map[dcerpcFragmentKey]dcerpcFragment{},
		}
	case "ssh":
		f.protocol, f.ssh = "ssh", &binSSH{client: f.tcpClientDir, clientKnown: f.tcpClientKnown}
	case "nfs":
		f.protocol, f.nfs = "nfs", &binNFS{client: dir, pending: map[uint32]string{}}
	case "snmp":
		f.protocol, f.snmp = "snmp", &binSNMP{pending: map[snmpPendingKey]snmpPendingRequest{}}
	case "rdp":
		f.protocol, f.rdp = "rdp", &binRDP{client: dir}
	case "dot":
		f.protocol, f.dot = "dot", &binDoT{pending: map[uint16]string{}}
	case "sip":
		f.protocol, f.sip = "sip", &binSIP{pending: map[sipTxnKey]string{}, seen: map[sipTxnKey]int{}}
	case "rtp":
		f.protocol, f.rtp = "rtp", &binRTP{sources: map[uint32]*rtpSource{}}
	case "quic":
		f.protocol, f.quic = "quic", &binQUIC{streams: map[uint64]*quicStream{}, keys: cloneQUICKeyring(f.a.quicKeys), decryptedSource: f.a.decryptedQUICSource}
	case "smtp":
		client := dir
		if smtpReplyPrefix(w) {
			client = 1 - dir
		}
		f.protocol, f.smtp = "smtp", &binSMTP{client: client, maxPending: f.a.budget.MaxCollectionElements}
	case "imap":
		f.protocol, f.imap = "imap", &binIMAP{pending: map[string]string{}, maxPending: f.a.budget.MaxCollectionElements}
	case "pop3":
		f.protocol, f.pop3 = "pop3", &binPOP3{}
	case "ftp":
		f.protocol, f.ftp = "ftp", &binFTP{}
	case "tns":
		f.protocol, f.tns = "tns", &binTNS{}
	case "radius":
		f.protocol, f.radius = "radius", &binRADIUS{}
	case "dhcp":
		f.protocol, f.dhcp = "dhcp", &binDHCP{pending: map[uint32]string{}}
	case "ntp":
		f.protocol, f.ntp = "ntp", &binNTP{}
	case "coap":
		f.protocol, f.coap = "coap", &binCoAP{maxPending: f.a.budget.MaxCollectionElements}
	case "modbus":
		f.protocol, f.modbus = "modbus", &binModbus{pending: map[uint16]modbusRequest{}, maxPending: f.a.budget.MaxCollectionElements}
	case "dnp3":
		cfg := f.a.config
		events := cfg.DecodeDNP3CounterEvents || cfg.DecodeDNP3EventCountReads || cfg.DecodeDNP3BinaryEvents || cfg.DecodeDNP3AnalogEvents
		counters := cfg.DecodeDNP3CounterPoints || events
		typed := cfg.DecodeDNP3TypedStaticReads || counters || cfg.DecodeDNP3StaticStatusPoints
		direct := cfg.DecodeDNP3DirectStaticReads || typed
		f.protocol, f.dnp3 = "dnp3", &binDNP3{
			pending: map[dnp3RequestKey]dnp3Request{}, maxPending: f.a.budget.MaxCollectionElements,
			reserve: f.reserveSession, maxDepth: f.a.budget.MaxRecursionDepth,
			readPoints: cfg.DecodeDNP3ReadPoints || direct, directReads: direct, typedReads: typed,
			counterPoints: counters, counterEvents: events, eventCountReads: cfg.DecodeDNP3EventCountReads || cfg.DecodeDNP3BinaryEvents || cfg.DecodeDNP3AnalogEvents, binaryEvents: cfg.DecodeDNP3BinaryEvents || cfg.DecodeDNP3AnalogEvents, analogEvents: cfg.DecodeDNP3AnalogEvents, statusPoints: cfg.DecodeDNP3StaticStatusPoints,
			transportFragments: cfg.DecodeDNP3TransportFragments, maxApplication: cfg.MaxMessageBytes,
		}
	case "c37118":
		f.protocol, f.c37118 = "c37118", &binC37118{}
	case "syslog":
		f.protocol, f.syslog = "syslog", &binSyslog{}
	case "goose":
		f.protocol, f.goose = "goose", &binGOOSE{}
	}
}

// Text handshakes and SIP request URIs routinely exceed the generic signature
// window. Inspect only each protocol's bounded prefix, with the same admission
// path for public Probe and streaming Feed.
func (f *binFlow) probeBoundedText(wire []byte) ProbeResult {
	budget := f.a.budget
	budget.MaxMessageBytes = min(budget.MaxMessageBytes, budget.MaxFrameBytes)
	if len(wire) > 0 && wire[0] != 0x80 && wire[0] != 0x81 {
		if p := probeMemcached(wire[:min(len(wire), mailLineMax)], min(budget.MaxMessageBytes, mailLineMax)); p.Verdict != ProbeReject {
			return p
		}
	}
	if p, _ := natsAdmissionWithBudget(wire, budget); p.Verdict != ProbeReject {
		return p
	}
	if p := probeSTOMP(wire, min(budget.MaxMessageBytes, stompMaxHeaderBytes+stompMaxLineBytes+4)); p.Verdict != ProbeReject {
		return p
	}
	if p := probeIMAP(wire[:min(len(wire), mailLineMax)], mailLineMax); p.Verdict != ProbeReject {
		return p
	}
	if p := probeFTP(wire[:min(len(wire), mailLineMax)], mailLineMax); p.Verdict != ProbeReject {
		return p
	}
	return probeSIP(wire, min(budget.MaxMessageBytes, sipMaxHeaderBytes))
}

func (f *binFlow) needsMoreBoundedText(wire []byte) bool {
	return f.probeBoundedText(wire).Verdict == ProbeNeedMore
}

func (f *binFlow) needsMorePortProtocolPrefix(wire []byte) bool {
	if f.port(4739) && probeIPFIX(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)).Verdict == ProbeNeedMore {
		return true
	}
	// A service hint may extend bounded lookahead, never establish protocol
	// identity. First LDP PDUs can exceed the generic 64-byte probe window;
	// admission still waits for every message and mandatory TLV to validate.
	if f.port(646) && probeLDP(wire, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes)).Verdict == ProbeNeedMore {
		return true
	}
	if !f.captureTCP {
		return false
	}
	if f.port(4000) && scgiRequestNeedsMore(wire) {
		return true
	}
	return f.port(19850) && messagePackRPCRequestNeedsMore(wire)
}

func (f *binFlow) needsMoreOpenWire(wire []byte) bool {
	p := probeOpenWire(wire, f.a.budget.MaxFrameBytes)
	return p.Protocol == "openwire" && p.Verdict == ProbeNeedMore && openWireInfoHeader(wire)
}

func (f *binFlow) consumeSession(dir int, e *ProtocolEvent, result map[string]any) error {
	if e.Entry == "NBSSControl" {
		e.Protocol = "nbss"
		fields, err := stream_parser.DecodeNetworkControl(e.Raw, "nbss")
		e.Session = fields
		return err
	}
	var err error
	switch f.protocol {
	case "ipfix":
		err = f.consumeIPFIX(dir, e)
	case "ldp":
		err = f.consumeLDP(dir, e)
	case "bgp":
		err = f.consumeBGP(dir, e)
	case "rtmp":
		err = f.consumeRTMP(dir, e)
	case "ajp":
		err = f.consumeAJP(dir, e)
	case "mms":
		e.Session, err = f.consumeMMSISO(dir, e)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.semanticSession = cloneSession(e.Session)
		}
	case "fins":
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		e.Profile, e.Completeness = finsProfile, "message"
		e.Session, e.ResponseTo, err = f.fins.consumeTCP(e.Raw, dir, e.ID, e.Timestamp, f.a.budget)
		if err == nil {
			e.semanticFields, e.semanticSession = cloneSession(e.Session), cloneSession(e.Session)
			e.TransactionID = e.ResponseTo
			if e.TransactionID == 0 {
				if inner, ok := e.Session["fins"].(map[string]any); ok {
					e.TransactionID, _ = inner["observed_request_id"].(uint64)
				}
			}
		}
	case "slmp":
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		e.Profile, e.Completeness = slmpTCPProfile, "message"
		e.Session, e.ResponseTo, err = f.slmpTCP.consume(e.Raw, dir, e.ID, f.a.budget.MaxCollectionElements, f.a.budget.MaxRecursionDepth)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			if e.ResponseTo != 0 {
				e.TransactionID = e.ResponseTo
			} else {
				e.TransactionID = f.slmpTCP.requestID(e.Raw, e.ID)
			}
		}
	case "iso8583":
		var fields map[string]any
		fields, err = decodeISO8583Message(e.Raw[2:], f.a.budget)
		if err == nil {
			e.Session = fields
			e.semanticFields = cloneSession(fields)
			e.Profile, e.Completeness = iso8583Profile, "message"
			e.Summary = fmt.Sprintf("ISO 8583 %v %v", fields["MTI"], fields["MTI Function"])
		}
	case "vnc":
		e.Session, err = f.rfb.consume(dir, e.Raw, f.a.budget.MaxCollectionElements, f.a.budget.MaxMessageBytes)
	case "diameter":
		e.Session, err = f.diameter.consume(dir, e.Raw, f.a.budget.MaxCollectionElements, f.a.budget.MaxRecursionDepth)
	case "iec104":
		e.Session, err = f.iec104.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
	case "s7comm":
		e.Session, err = f.s7.consume(dir, e.Raw, f.a.budget.MaxCollectionElements, f.a.budget.MaxMessageBytes)
	case "opcua":
		e.nativeOPCUAObservation = f.opcua.selected()
		if f.opcua.selected() && e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		e.Session, err = f.opcua.consumeEvent(dir, e, f.a.budget.MaxCollectionElements, f.a.budget.MaxMessageBytes)
		if f.opcua.selected() {
			e.Profile = f.opcua.observationProfile()
			if e.Session["Read"] != nil {
				e.Profile = "opcua-read-scalar"
			} else if e.Session["Browse"] != nil {
				e.Profile = "opcua-browse"
			} else if e.Session["Write"] != nil {
				e.Profile = "opcua-write"
			} else if e.Session["BrowseNext"] != nil {
				e.Profile = "opcua-browsenext"
			} else if e.Session["Call"] != nil {
				e.Profile = "opcua-call"
			}
			if f.opcua.structured {
				switch e.Profile {
				case "opcua-read-scalar":
					e.Profile = "opcua-read-values"
				case "opcua-write":
					e.Profile = "opcua-write-values"
				case "opcua-call":
					e.Profile = "opcua-call-values"
				case "opcua-browse":
					e.Profile = "opcua-browse-values"
				case "opcua-browsenext":
					e.Profile = "opcua-browsenext-values"
				}
			} else if f.opcua.arrays {
				switch e.Profile {
				case "opcua-read-scalar":
					e.Profile = "opcua-read-variants"
				case "opcua-write":
					e.Profile = "opcua-write-variants"
				case "opcua-call":
					e.Profile = "opcua-call-variants"
				}
			}
			if err == nil {
				e.semanticFields = cloneSession(e.Session)
				if result != nil {
					result["fields"] = e.semanticFields
				}
			}
		}
	case "rtsp":
		e.Session, err = f.rtsp.consume(dir, e.Raw, e.Timestamp, f.a.budget.MaxCollectionElements)
		if err != nil {
			e.nativeSessionMessage = true
			if e.Session["Profile"] == "extension-semantics-unsupported" {
				e.Profile = "rtsp-extension-semantics-unsupported"
			}
			status, typed := classifySessionError(err)
			if typed == nil {
				kind := ErrMalformedMessage
				if status == "context-required" {
					kind = ErrContextRequired
				}
				err = protocolError(kind, "%s", err)
			}
			e.semanticSession = cloneSession(e.Session)
		}
		if err == nil && e.Session["Profile"] == "extension-envelope" {
			e.nativeSessionMessage = true
			e.Profile, e.Completeness = "rtsp-extension-envelope", "message"
			e.semanticSession = cloneSession(e.Session)
		}
		if err == nil && e.Session["Profile"] == "apple-control" {
			e.Profile = "rtsp-apple-control"
			e.Completeness = "message"
			if e.Session["CSeq Observed"] == false {
				e.ExpertCode = "RTSPSequenceNotObserved"
				e.Summary = fmt.Sprintf("RTSP Apple control %v (CSeq absent; transaction association unavailable)", e.Session["Packet Name"])
			}
		}
	case "stun":
		e.Session, err = f.stun.consume(dir, e.Timestamp, e.Raw, f.a.budget.MaxCollectionElements, true)
		if e.Session != nil && e.Session["TURN"] == true {
			e.Protocol = "turn"
		}
	case "http":
		if e.ipp {
			e.Session, err = f.consumeIPPHTTP(dir, e.Raw)
			e.Protocol = "ipp"
		} else {
			e.Session, err = f.consumeDoHHTTP1(e)
		}
	case "http2":
		var previous *binH2Stream
		f.h2.peerCaptureGap = f.plaintextGap[1-dir]
		if tf := f.transportFlow; tf != nil {
			peer := tf.ServerConn
			if dir == 1 {
				peer = tf.ClientConn
			}
			f.h2.peerCaptureGap = f.h2.peerCaptureGap || tf.reassemblyIncomplete || peer.pendingBytes > 0
		}
		if len(e.Raw) >= 9 && !bytes.HasPrefix(e.Raw, []byte(binH2Preface)) {
			previous = f.h2.streams[binary.BigEndian.Uint32(e.Raw[5:9])&0x7fffffff]
		}
		e.Session, err = f.h2.consume(dir, e.Raw)
		if err == nil {
			stream := previous
			if stream == nil {
				if id, ok := e.Session["Stream ID"].(uint32); ok {
					stream = f.h2.streams[id]
				}
			}
			err = f.validateH2Body(dir, e, stream)
			if err == nil {
				err = f.consumeGRPC(dir, e, previous)
			}
			if err != nil && e.Session != nil {
				e.Session["Error Scope"] = "stream"
				if id, ok := e.Session["Stream ID"].(uint32); ok {
					f.failDoHH2Stream(stream, id)
				}
				if previous != nil {
					for d := range previous.grpc {
						f.h2.grpcBuffered -= int64(cap(previous.grpc[d]))
						previous.grpc[d] = nil
					}
				}
				if id, ok := e.Session["Stream ID"].(uint32); ok {
					if stream := f.h2.streams[id]; stream != nil {
						stream.grpcFailed = true
					}
				}
			}
		}
		if err == nil {
			err = f.consumeDoHH2(dir, e, previous)
		}
	case "mysql":
		if e.Entry == "MySQLPreparedFields" {
			e.Session, err = f.consumeMySQLPrepared(dir, e)
			// Columns/row names can reference retained statement metadata.
			// The event is caller-owned and must not expose that live state.
			e.Session = cloneSession(e.Session)
		} else {
			e.Session, err = f.mysql.consume(dir, e.Raw, e.Entry, result)
		}
		if err == nil && f.mysql.phase == "tls" {
			f.protocol = "tls"
		}
	case "postgresql":
		e.Session, err = f.consumePostgres(dir, e, result)
		if err == nil && e.Session["Encrypted"] == true {
			f.protocol = "tls"
			e.Session["Protocol Transition"] = "postgresql->tls"
		}
	case "ldap":
		if e.Entry == "LDAPProtectedRecord" {
			e.Session, err = f.ldap.consumeProtected(dir, e.Raw)
			e.semanticFields = cloneSession(e.Session)
		} else {
			e.Session, err = f.ldap.consume(dir, e.Raw, e.Entry, f.a.budget.MaxCollectionElements)
			if err == nil {
				if fields, ok := result["fields"].(map[string]any); ok {
					e.semanticFields, _ = ldapRedactedProjection(fields).(map[string]any)
				}
			}
		}
		if err == nil && e.Session["StartTLS"] == true && e.Session["Message Name"] == "ExtendedResponse" {
			f.protocol, f.ldap = "tls", nil
			e.Session["Protocol Transition"] = "ldap->tls"
		}
	case "redis":
		e.Session, err = f.consumeRedis(dir, e)
	case "websocket":
		if e.Entry == "WebSocket" {
			if f.ws.evidenceLimit == 0 {
				f.ws.evidenceLimit = f.a.budget.MaxCollectionElements
			}
			f.ws.observeMessageSource(dir, e.Raw, e)
			e.Session, err = f.ws.consume(dir, e.Raw)
			if err == nil && websocketCompleteApplicationMessage(e.Session) {
				e.applicationMessagePacketRefs = f.ws.takeMessageSource(dir)
			}
			if err == nil {
				err = f.consumeOCPP(dir, e)
			}
			if err == nil && e.Session["OCPP"] != nil {
				if fields, ok := result["fields"].(map[string]any); ok {
					fields["OCPP"] = cloneSessionValue(e.Session["OCPP"])
				}
			}
		} else {
			e.Session = map[string]any{
				"Protocol Transition": "http->websocket",
				"Reason":              "101 Switching Protocols",
			}
		}
	case "mqtt":
		e.Session, err = f.mqtt.consume(dir, e.Raw, result, f.a.budget.MaxCollectionElements, f.a.budget.MaxRecursionDepth, f.reserveSession)
		if err == nil && e.Session["Sparkplug"] != nil {
			// Preserve every native MQTT field and its wire span. The carried
			// application observation is additive and owns its query projection.
			if fields, ok := result["fields"].(map[string]any); ok {
				fields["Sparkplug"] = cloneSessionValue(e.Session["Sparkplug"])
			}
		}
	case "nats":
		err = f.consumeNATS(e, dir)
	case "mongodb":
		e.Session, err = f.mongo.consume(e.Raw, result)
	case "kafka":
		e.Session, err = f.consumeKafka(dir, e, result)
	case "tds":
		e.Session, err = f.tds.consume(dir, e.Raw, result, f.a.budget.MaxCollectionElements)
		if err == nil && e.Session["Encrypted"] == true {
			f.protocol, f.tds = "tls", nil
		}
	case "amqp":
		e.Session, err = f.amqp.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
	case "smb":
		if e.Entry == "SMB1UnselectedCommand" {
			err = f.consumeSMB1UnselectedCommand(dir, e)
		} else if isSMB1FileEntry(e.Entry) {
			err = f.consumeSMB1FileCommand(dir, e)
		} else if isSMB1SetupEntry(e.Entry) {
			err = f.consumeSMB1Setup(dir, e)
		} else {
			err = f.consumeSMB1Negotiate(dir, e)
		}
	case "smb2":
		err = f.consumeSMB2(dir, e)
		if err == nil && f.smb2 != nil {
			// A successfully accepted modern carrier makes any old legacy
			// offer ineligible. Do not reuse its MID or infer an SMB2 dialect.
			f.smb2.smb1Modern, f.smb2.smb1, f.smb2.smb1Setup, f.smb2.smb1Legacy = true, nil, nil, nil
			err = f.smb2.reserveState(0)
		}
		if err == nil && f.nbss {
			e.Session["Carrier"] = "NetBIOS Session Service"
		}
	case "dcerpc":
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		err = f.dcerpc.consumeEvent(dir, e, f.a.budget.MaxCollectionElements)
		e.nativeDCERPCObservation = true
		e.semanticSession = cloneSession(e.Session)
		if err != nil || dcerpcHasSecurityTrailer(e.Raw) {
			e.nativeSessionMessage = true
			e.semanticSession = cloneSession(e.Session)
			if err == nil {
				e.Profile, e.Completeness = "dcerpc-security-envelope", "envelope"
				e.semanticFields = cloneSession(e.Session)
			} else {
				status, typed := classifySessionError(err)
				if typed == nil {
					kind := ErrMalformedMessage
					if status == "context-required" {
						kind = ErrContextRequired
					}
					err = protocolError(kind, "%s", err)
				}
			}
		}
	case "ssh":
		e.nativeSSHObservation = true
		e.Session, err = f.ssh.consume(dir, e.Raw)
		if err != nil && e.Session["Error Scope"] == "message" {
			// Only the SSH codec can establish this complete cleartext boundary.
			// Keep its role diagnostic privately; the refused method publishes
			// no successful fields and cannot retire the next complete message.
			e.nativeSessionMessage = true
			e.semanticSession = cloneSession(e.Session)
		}
	case "telnet":
		e.Session, err = stream_parser.DecodeNetworkControl(e.Raw, "telnet")
	case "nfs":
		e.Session, err = f.nfs.consume(e.Raw, f.a.budget.MaxCollectionElements)
	case "snmp":
		e.Session, err = f.snmp.consumeAt(e.Raw, f.a.budget.MaxCollectionElements, dir, e.Timestamp)
	case "rdp":
		e.Session, err = f.rdp.consume(e.Raw)
		if err == nil && e.Session["TLS Expected"] == true {
			f.protocol = "tls"
		}
	case "dot":
		e.Session, err = f.dot.consume(e.Raw, f.a.budget.MaxCollectionElements)
	case "sip":
		e.Session, err = f.sip.consumeAt(e.Raw, f.a.budget.MaxCollectionElements, e.Timestamp, dir)
		if e.Session != nil {
			// SIP's session parser is the authoritative bounded parser. Keep its
			// normalized result so legal header whitespace is not reinterpreted by
			// the older field grammar during deferred/full event decoding.
			e.semanticFields = cloneSession(e.Session)
		}
		if err == nil {
			e.Profile, e.Completeness = "sip-transaction-observed", "message"
		}
	case "rtp":
		e.Session, err = f.rtp.consume(e.Raw, f.directions[dir].ts, f.a.budget.MaxCollectionElements)
	case "quic":
		e.Session, err = f.quic.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
	case "smtp":
		e.Session, err = f.smtp.consume(dir, e.Raw)
	case "imap":
		err = f.consumeIMAP(dir, e)
	case "pop3":
		e.Session, err = f.pop3.consume(e.Raw)
	case "ftp":
		e.Session, err = f.ftp.consume(e.Raw)
		if err == nil {
			f.observeFTPDataControl(dir, e)
		}
	case "finger", "whois", "gopher", "dict":
		if f.textInternet == nil {
			err = sessionContext("text protocol state was not initialized")
			break
		}
		e.Session, err = f.textInternet.consume(dir, e.Raw)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = e.Protocol+"-bounded", "message"
			e.Admission = "wire-and-port-hint"
		}
	case "socks5":
		e.Session, err = f.socks5.consume(dir, e.Raw, e.Entry, result)
		if err == nil {
			e.Profile, e.Completeness = "socks5-negotiated", "message"
			if e.Entry == "Replies" && f.socks5.connectAccepted {
				// After a successful CONNECT reply, subsequent bytes are the
				// carried application protocol and return to normal detection.
				f.socks5 = nil
				f.protocol = ""
			}
		}
	case "tns":
		e.Session, err = f.tns.consume(e.Raw)
	case "radius":
		err = f.consumeRADIUS(dir, e, e.Raw, result)
	case "dhcp":
		e.Session, err = f.dhcp.consume(e.Raw)
	case "ntp":
		e.Session, err = f.ntp.consume(e.Raw)
	case "coap":
		e.Session, err = f.coap.consume(dir, e.Raw)
	case "modbus":
		e.Session, err = f.modbus.consume(dir, e.Raw)
	case "dnp3":
		if f.dnp3.readPoints {
			e.Profile = "dnp3-read-points"
		}
		e.Session, err = f.dnp3.consume(dir, e.Raw)
		if f.dnp3.transportFragments {
			e.Profile = "dnp3-transport"
			if f.dnp3.readPoints {
				e.Profile = "dnp3-read-points-transport"
			}
		}
		if f.dnp3.directReads {
			e.Profile = "dnp3-direct-static-read"
			if f.dnp3.transportFragments {
				e.Profile += "-transport"
			}
		}
		if f.dnp3.typedReads {
			e.Profile = "dnp3-typed-static-read"
			if f.dnp3.transportFragments {
				e.Profile += "-transport"
			}
		}
		if f.dnp3.counterPoints {
			e.Profile = "dnp3-counter-points"
			if f.dnp3.transportFragments {
				e.Profile += "-transport"
			}
		}
		if f.dnp3.counterEvents {
			e.Profile = "dnp3-counter-events"
			if f.dnp3.transportFragments {
				e.Profile += "-transport"
			}
		}
		if f.dnp3.eventCountReads {
			e.Profile = "dnp3-event-count-read"
			if f.dnp3.transportFragments {
				e.Profile += "-transport"
			}
		}
		if f.dnp3.statusPoints {
			e.Profile = "dnp3-static-status"
			if f.dnp3.transportFragments {
				e.Profile += "-transport"
			}
		}
		if f.dnp3.binaryEvents {
			e.Profile = "dnp3-binary-events"
			if f.dnp3.transportFragments {
				e.Profile += "-transport"
			}
		}
		if f.dnp3.analogEvents {
			e.Profile = "dnp3-analog-events"
			if f.dnp3.transportFragments {
				e.Profile += "-transport"
			}
		}
		if err == nil && (f.dnp3.readPoints || f.dnp3.transportFragments) {
			fields := cloneSession(protocolFields(result))
			for _, key := range []string{"Objects", "Class Selectors", "Class Context", "Read Selectors", "Read Context", "Read Coverage", "Transport State", "Transport Sequence", "Transport FIR", "Transport FIN", "Transport Segments", "Transport Bytes", "Application Data"} {
				if v, ok := e.Session[key]; ok {
					fields[key] = cloneSessionValue(v)
				}
			}
			result["fields"] = fields
		}

	case "c37118":
		f.advanceC37118ContinuationClock(dir)
		e.Profile = f.c37118Profile(dir, e.Raw)
		var collected bool
		e.Session, err, collected = f.consumeC37118Continuation(dir, e.Raw)
		if collected {
			if !f.c37118EngineeringEnabled() {
				e.Profile = "c37118-v2-cfg3-continuation-data"
			}
		} else {
			e.Session, err = f.consumeC37118(dir, e.Raw)
		}
	case "goose":
		e.Session, err = f.goose.consume(e.Raw)
	case "memcached":
		if f.memcached != nil {
			e.Session, err = f.memcached.consume(dir, e.Raw)
			if err == nil {
				e.semanticFields = cloneSession(e.Session)
				e.Profile, e.Completeness = "memcached-get-set", "message"
			}
		}
	case "atg":
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		e.nativeATGObservation = true
		e.Profile = "atg-tls450-i201"
		if len(e.Raw) >= 5 && string(e.Raw[1:5]) == "i202" {
			e.Profile = "atg-tls450-i202"
		}
		e.Session, err = f.atg.consume(dir, e.Raw, e.ID)
		if err == nil {
			if id, ok := e.Session["Observed Request ID"].(uint64); ok {
				e.TransactionID = id
				if e.Session["Role"] == "response" {
					e.ResponseTo = id
				}
			}
		}
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "atg-tls450-i201", "message"
			deliveryCandidates := false
			if candidates, ok := e.Session["Candidate Requests"].([]map[string]any); ok && len(candidates) > 0 {
				deliveryCandidates = true
				for _, c := range candidates {
					if c["Function"] != "i202" {
						deliveryCandidates = false
					}
				}
			}
			if deliveryCandidates || e.Session["Function"] == "i202" || e.Session["In Reply To"] == "In-Tank Delivery Request" {
				e.Profile = "atg-tls450-i202"
			}
		}
	case "dlms-wrapper":
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		e.Profile, e.Completeness = wrapperProfile(e.Raw), "message"
		err = f.consumeWrapper(dir, e.Raw, e)
	case "dlms":
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		operationSegment := f.dlmsOperationSegmentObservation(e.Raw)
		actionDownloadRequestSegment := f.dlmsActionDownloadRequestSegmentObservation(e.Raw, dir)
		actionDownloadResponseSegment := f.dlmsActionDownloadResponseSegmentObservation(e.Raw, dir)
		actionResponseSegment := f.dlmsActionResponseSegmentObservation(e.Raw, dir)
		actionRequestSegment := f.dlmsActionRequestSegmentObservation(e.Raw, dir)
		setRequestSegment := f.dlmsSetRequestSegmentObservation(e.Raw, dir)
		setResponseSegment := f.dlmsSetResponseSegmentObservation(e.Raw, dir)
		setListBlockProfile := f.dlmsSetListBlockContext(e.Raw, dir)
		e.Profile, e.Completeness = dlmsProfile(e.Raw), "message"
		e.Session, e.ResponseTo, err = f.consumeDLMS(dir, e.Raw, e.ID)
		if err == nil {
			e.Profile = dlmsObservedProfile(e.Raw, e.Session)
			if f.dlms != nil && f.dlms.operationProfile != "" {
				e.Profile = f.dlms.operationProfile
			}
			e.semanticFields = cloneSession(e.Session)
		}
		if operationSegment != "" && (err != nil || operationSegment != "dlms-hdlc-sn-gbt-information-segmented") {
			e.Profile = operationSegment
		}
		if setListBlockProfile {
			e.Profile = "dlms-hdlc-set-list-block"
		}
		if setRequestSegment != "" {
			e.Profile = setRequestSegment
		}
		if actionRequestSegment != "" {
			e.Profile = actionRequestSegment
		}
		if actionResponseSegment != "" {
			e.Profile = actionResponseSegment
		}
		if actionDownloadResponseSegment != "" {
			e.Profile = actionDownloadResponseSegment
		}
		if actionDownloadRequestSegment != "" {
			e.Profile = actionDownloadRequestSegment
		}
		if setResponseSegment != "" {
			e.Profile = setResponseSegment
		}
	case "genisys":
		e.Session, err = f.genisys.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "genisys-tcp-observed-wire", "message"
		}
	case "roc-plus":
		// Allocate the stable event identity before retaining its request slot.
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		e.Session, e.ResponseTo, err = f.rocplus.consume(dir, e.Raw, e.ID, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "roc-plus-tcp-clock-2022", "message"
		}
	case "doip":
		e.Profile = "doip-routing-dsc"
		e.nativeDoIPObservation = true
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		e.Session, err = f.doip.consumeEvent(dir, e.Raw, e.ID)
		e.doipAssociationRefusal = f.doip.associationRefusal
		if err == nil {
			e.ResponseTo = f.doip.replyTo
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "doip-routing-dsc", "message"
		}
	case "hart-ip":
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		e.Session, e.ResponseTo, e.TransactionID, err = f.hart.consume(dir, e.Raw, e.ID, e.Timestamp, f.a.budget)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = hartIPProfile, "message"
		}
	case "enip":
		if e.ID == 0 {
			e.ID = f.a.ids.Add(1)
		}
		if f.a.budget.MaxCollectionElements < 32 || f.a.budget.MaxRecursionDepth < 3 {
			return protocolError(ErrResourceExceeded, "EtherNet/IP shared projection budget")
		}
		e.Session, e.ResponseTo, e.TransactionID, err = f.enip.consumeEvent(dir, e.Raw, e.ID, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "ethernet-ip-cip-explicit", "message"
		}
	case "stratum":
		e.Session, err = f.stratum.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "mining-json-rpc-observed", "message"
		}
	case "gearman":
		e.Session, err = f.gearman.consume(e.Raw, f.a.config.MaxMessageBytes)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "gearman-binary-message", "message"
		}
	case "beanstalkd":
		e.Session, err = f.beanstalk.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "beanstalkd-observed", "message"
		}
	case "scgi":
		e.Session, err = f.scgi.consume(dir, e.Raw, f.a.config.MaxMessageBytes, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "scgi-netstring-bounded", "message"
			e.Admission = "wire-and-port-hint"
		}
	case "fastcgi":
		if f.fastcgi == nil {
			err = sessionContext("FastCGI session state was not initialized")
			break
		}
		var summary string
		e.Session, summary, err = f.fastcgi.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.semanticSession = cloneSession(e.Session)
			e.nativeSessionMessage = true
			e.Profile, e.Completeness = "fastcgi-v1-bounded", "message"
			e.Admission = "wire-signature"
			e.Summary = summary
		}
	case "socks4":
		if f.socks4 == nil {
			err = sessionContext("SOCKS4 session state was not initialized")
			break
		}
		var summary string
		e.Session, summary, err = f.socks4.consume(dir, e.Raw)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.semanticSession = cloneSession(e.Session)
			e.nativeSessionMessage = true
			e.Profile, e.Completeness = "socks4-negotiated", "message"
			e.Admission = "wire-signature"
			e.Summary = summary
			if f.socks4.connectAccepted {
				// After a successful CONNECT reply, subsequent bytes carry the
				// tunneled application protocol and return to normal detection.
				f.socks4 = nil
				f.protocol = ""
			}
		}
	case "msgpack-rpc":
		e.Session, err = f.msgpackRPC.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "msgpack-rpc-array-bounded", "message"
			e.Admission = "wire-and-port-hint"
		}
	case "zookeeper":
		f.zookeeper.reserveMemory = f.reserveSession
		e.Session, err = f.zookeeper.consume(dir, e.Raw, f.a.budget.MaxCollectionElements)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "zookeeper-jute-v0-bounded", "message"
		}
	case "clickhouse":
		e.Session, err = f.clickhouse.consume(dir, e.Raw)
		if err == nil {
			e.semanticFields = cloneSession(e.Session)
			e.Profile, e.Completeness = "clickhouse-native-23-8-r54401-hello-ping", "message"
		}
	case "stomp":
		err = f.consumeSTOMP(dir, e)
		if err == nil {
			e.Profile, e.Completeness = "stomp-bounded-frame", "message"
		}
	case "wcf":
		err = f.consumeWCF(dir, e)
	case "syslog":
		framing := syslogStreamFraming(e.Raw)
		e.Session, err = f.syslog.consume(e.Raw, framing, f.a.config.MaxMessageBytes, f.a.budget.MaxCollectionElements)
		if e.Session != nil {
			e.semanticFields = cloneSession(e.Session)
		}
		if err == nil {
			e.Completeness = "message"
			if e.Session["Version"] == nil {
				e.Profile = "syslog-rfc3164-bounded"
			} else {
				e.Profile = "syslog-rfc5424-v1"
			}
		}
	}
	if err == nil && f.transportFlow != nil && e.Session != nil && e.Session["Encrypted"] == true {
		switch e.Protocol {
		case "smtp", "imap", "pop3", "ftp":
			// The successful upgrade reply is observed wire evidence. Continue
			// through TLS framing, including missing-key/negotiation metadata,
			// instead of stopping the entire connection at the first ciphertext.
			f.protocol = "tls"
		}
	}
	if e.Session != nil {
		// Carried HTTP/2 and MySQL messages inherit the actual byte source.
		// Their protocol decoders cannot decide whether TLS decrypted the bytes.
		if _, present := e.Session["Payload Decrypted"]; present {
			e.Session["Payload Decrypted"] = f.byteSource == "decrypted"
		}
		switch e.Protocol {
		case "enip":
			if service, ok := e.Session["CIP Service"].(string); ok {
				e.Summary = fmt.Sprintf("EtherNet/IP %s %s", service, e.Session["Tag"])
			} else {
				e.Summary = fmt.Sprintf("EtherNet/IP %s", e.Session["Role"])
			}
		case "stratum":
			e.Summary = fmt.Sprintf("Stratum %s", e.Session["Packet Name"])
		case "gearman":
			e.Summary = fmt.Sprintf("Gearman %s", e.Session["Packet Name"])
		case "beanstalkd":
			e.Summary = fmt.Sprintf("Beanstalkd %s", e.Session["Packet Name"])
		case "scgi":
			if e.Session["Role"] == "request" {
				e.Summary = fmt.Sprintf("SCGI %s %s", e.Session["Request Method"], e.Session["Request URI"])
			} else {
				e.Summary = fmt.Sprintf("SCGI response %v", e.Session["Status Code"])
			}
		case "msgpack-rpc":
			e.Summary = fmt.Sprintf("MessagePack-RPC %s", e.Session["Message Type"])
			if method, ok := e.Session["Method"].(string); ok {
				e.Summary += " " + method
			}
		case "zookeeper":
			e.Summary = fmt.Sprintf("ZooKeeper %s", e.Session["Packet Name"])
		case "clickhouse":
			e.Summary = fmt.Sprintf("ClickHouse %s", e.Session["Packet Name"])
		case "http2":
			e.Summary = fmt.Sprintf("HTTP/2 stream %v frame %v", e.Session["Stream ID"], e.Session["Frame Type"])
			if kind, ok := e.Session["Header Kind"].(string); ok {
				e.Summary = fmt.Sprintf("HTTP/2 stream %v %s", e.Session["Stream ID"], kind)
			}
			if e.Session["GRPC"] == true {
				e.Protocol = "grpc"
				e.Summary = fmt.Sprintf("gRPC stream %v", e.Session["Stream ID"])
			}
		case "mysql":
			e.Summary = fmt.Sprintf("MySQL transaction %v %v", e.Session["Transaction ID"], e.Session["Phase"])
		case "postgresql":
			e.Summary = fmt.Sprintf("PostgreSQL %v", e.Session["Message Name"])
		case "ldap":
			e.Summary = ldapSessionSummary(e.Session, e.semanticFields)
		case "redis":
			e.Summary = fmt.Sprintf("Redis %v", e.Session["RESP Type"])
		case "websocket":
			e.Summary = fmt.Sprintf("WebSocket %v", e.Session["Opcode Name"])
		case "mqtt":
			e.Summary = fmt.Sprintf("MQTT %v", e.Session["Packet Name"])
		case "mongodb":
			e.Summary = fmt.Sprintf("MongoDB %v id %v", e.Session["Opcode Name"], e.Session["Request ID"])
		case "kafka":
			e.Summary = fmt.Sprintf("Kafka %v corr %v", e.Session["API Name"], e.Session["Correlation ID"])
		case "tds":
			e.Summary = fmt.Sprintf("TDS %v", e.Session["Packet Name"])
		case "amqp":
			e.Summary = fmt.Sprintf("AMQP ch %v %v", e.Session["Channel"], e.Session["Packet Name"])
		case "smb":
			if isSMB1FileEntry(e.Entry) {
				role := "request"
				if e.Session["Response"] == true {
					role = "response"
				}
				e.Summary = fmt.Sprintf("SMB1 %v %s", e.Session["Packet Name"], role)
				body, _ := e.Session["Body"].(map[string]any)
				for _, key := range []string{"Path", "File Name", "Service", "Native File System", "Setup Name"} {
					if value, ok := body[key].(string); ok && value != "" {
						e.Summary += " · " + value
					}
				}
				if fid, ok := body["FID"].(uint16); ok {
					e.Summary += fmt.Sprintf(" · fid=%d", fid)
				}
				if header, ok := e.Session["Header"].(map[string]any); ok {
					if status, ok := header["Status"].(uint32); ok && status != 0 {
						e.Summary += fmt.Sprintf(" · status=0x%08x", status)
					}
				}
			} else if isSMB1SetupEntry(e.Entry) {
				body, _ := e.Session["Body"].(map[string]any)
				blob, _ := body["Security Blob"].([]byte)
				e.Summary = fmt.Sprintf("SMB1 SESSION_SETUP_ANDX · %v · opaque security blob %d B", e.Session["Setup Phase"], len(blob))
			} else if e.Session["Response"] == true {
				body, _ := e.Session["Body"].(map[string]any)
				blob, _ := body["Security Blob"].([]byte)
				e.Summary = "SMB1 NEGOTIATE response"
				if name, ok := e.Session["Selected Dialect Name"].(string); ok {
					e.Summary += " · " + name
				}
				e.Summary += fmt.Sprintf(" · opaque security blob %d B · dialect index %v", len(blob), body["Dialect Index"])
				if _, matched := e.Session["Selected Dialect Name"]; !matched {
					if reason, ok := e.Session["Selection Status"].(string); ok {
						e.Summary += " · " + reason
					}
				}
			} else {
				e.Summary = "SMB1 SMB_COM_NEGOTIATE · dialect offers"
				if e.Session["SMB2 Upgrade Offered"] == true {
					e.Summary += " · SMB2 upgrade offered"
				}
			}
		case "smb2":
			e.Summary = smb2SessionSummary(e.Session)
		case "dcerpc":
			e.Summary = fmt.Sprintf("DCE/RPC %v call %v", e.Session["Packet Name"], e.Session["Call ID"])
			if e.Profile == "dcerpc-security-envelope" {
				e.Summary += " · security envelope · authentication unverified"
			}
		case "ssh":
			e.Summary = fmt.Sprintf("SSH %v", e.Session["Packet Name"])
		case "nfs":
			e.Summary = fmt.Sprintf("NFS %v xid %v", e.Session["Packet Name"], e.Session["XID"])
		case "snmp":
			e.Summary = fmt.Sprintf("SNMPv%v %v id %v", e.Session["Version Name"], e.Session["Packet Name"], e.Session["Request ID"])
		case "rdp":
			e.Summary = fmt.Sprintf("RDP %v", e.Session["Packet Name"])
		case "dot":
			e.Summary = fmt.Sprintf("DoT %v id %v %v", e.Session["Packet Name"], e.Session["Transaction ID"], e.Session["QNAME"])
		case "sip":
			e.Summary = fmt.Sprintf("SIP %v %v", e.Session["Packet Name"], e.Session["Call-ID"])
		case "rtp":
			e.Summary = fmt.Sprintf("RTP %v ssrc %v", e.Session["Packet Name"], e.Session["SSRC"])
		case "quic":
			e.Summary = fmt.Sprintf("QUIC %v", e.Session["Packet Name"])
			if e.Session["HTTP3"] == true {
				e.Protocol = "http3"
				e.Summary = fmt.Sprintf("HTTP/3 stream %v %v", e.Session["HTTP3 Stream ID"], e.Session["HTTP3 Stream Kind"])
			}
			if e.Session["DoQ"] == true {
				e.Protocol = "doq"
				e.Summary = fmt.Sprintf("DoQ stream %v %v %v", e.Session["DoQ Stream ID"], e.Session["Packet Name"], e.Session["QNAME"])
			}
		case "smtp":
			e.Summary = fmt.Sprintf("SMTP %v", e.Session["Packet Name"])
		case "imap":
			e.Summary = fmt.Sprintf("IMAP %v %v", e.Session["Packet Name"], e.Session["Tag"])
		case "pop3":
			e.Summary = fmt.Sprintf("POP3 %v", e.Session["Packet Name"])
		case "ftp":
			e.Summary = fmt.Sprintf("FTP %v", e.Session["Packet Name"])
		case "tns":
			e.Summary = fmt.Sprintf("TNS %v", e.Session["Packet Name"])
		case "socks5":
			e.Summary = fmt.Sprintf("SOCKS5 %v", e.Session["Stage"])
		case "radius":
			e.Summary = fmt.Sprintf("RADIUS %v id %v", e.Session["Packet Name"], e.Session["Identifier"])
		case "dhcp":
			e.Summary = fmt.Sprintf("DHCP %v xid %v", e.Session["Packet Name"], e.Session["Xid"])
		case "ntp":
			e.Summary = fmt.Sprintf("NTP %v stratum %v", e.Session["Packet Name"], e.Session["Stratum"])
		case "coap":
			e.Summary = fmt.Sprintf("CoAP %v %v mid %v", e.Session["Packet Name"], e.Session["Code"], e.Session["Message ID"])
		case "modbus":
			e.Summary = fmt.Sprintf("Modbus %v tid %v", e.Session["Packet Name"], e.Session["Transaction ID"])
		case "iec104":
			e.Summary = fmt.Sprintf("IEC104 %v", e.Session["Packet Name"])
		case "dnp3":
			e.Summary = fmt.Sprintf("DNP3 %v %v->%v", e.Session["Packet Name"], e.Session["Source"], e.Session["Destination"])
		case "c37118":
			e.Summary = fmt.Sprintf("C37.118 %v id %v", e.Session["Packet Name"], e.Session["ID Code"])
		case "goose":
			e.Summary = fmt.Sprintf("GOOSE st %v sq %v", e.Session["State Number"], e.Session["Sequence Number"])
		case "syslog":
			e.Summary = fmt.Sprintf("Syslog facility %v severity %v", e.Session["Facility"], e.Session["Severity"])
		}
		if e.Session["DoH"] == true {
			e.Protocol = "doh"
			e.Summary = dohSummary(e.Session)
		}
	}
	return err
}

func smb2SessionSummary(session map[string]any) string {
	name := sanitizeSummaryText(fmt.Sprint(session["Packet Name"]), 48)
	if session["Encrypted"] == true || name == "transform" {
		summary := "SMB2 transform ciphertext=opaque decrypt=no"
		if size, ok := summaryUnsigned(session["Original Size"]); ok {
			summary += fmt.Sprintf(" len=%d", size)
		}
		return limitSummary(summary, protocolSummaryLimit)
	}
	role := "request"
	if session["Response"] == true {
		role = "response"
	}
	summary := "SMB2 " + name + " " + role
	if count, ok := summaryUnsigned(session["Compound Count"]); ok && count > 1 {
		summary += fmt.Sprintf(" compound=%d", count)
	}
	if target := smb2SummaryTarget(session); target != "" {
		summary += " target=" + target
	}
	if value, ok := smb2SummaryQuantity(session); ok {
		summary += " " + value
	}
	var tail string
	if status, ok := session["Status"].(uint32); ok {
		tail += fmt.Sprintf(" status=0x%08x", status)
	}
	if session["Response"] == true {
		if status, ok := session["Status"].(uint32); ok && status == 0x00000103 {
			tail += " result=pending"
		} else {
			tail += " result=response-status-observed"
		}
	} else {
		tail += " result=request-pending"
	}
	if session["Association Status"] == "matched" {
		tail += " matched"
	} else if session["Unmatched"] == true {
		tail += " unmatched"
	}
	tail += fmt.Sprintf(" mid=%v", session["Message ID"])
	summary = limitSummary(summary, protocolSummaryLimit-len([]rune(tail)))
	return summary + tail
}

func smb2SummaryTarget(session map[string]any) string {
	for _, key := range []string{"Path", "Request Path", "File Name", "Request File Name", "File Context"} {
		value, ok := session[key].(string)
		if ok && value != "" {
			return sanitizeSummaryText(value, 96)
		}
	}
	return ""
}

func smb2SummaryQuantity(session map[string]any) (string, bool) {
	if length, ok := session["Length"].(uint32); ok {
		return fmt.Sprintf("len=%d", length), true
	}
	if count, ok := session["Count"].(uint32); ok {
		return fmt.Sprintf("count=%d", count), true
	}
	return "", false
}

func sanitizeSummaryText(value string, maxRunes int) string {
	var b strings.Builder
	runes := 0
	for _, r := range value {
		if runes == maxRunes {
			b.WriteString("...")
			break
		}
		switch {
		case r < 0x20 || r == 0x7f:
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
		runes++
	}
	return b.String()
}

func limitSummary(value string, maxRunes int) string {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes-3]) + "..."
}

func (f *binFlow) invalidateSession(dir int) {
	d := &f.directions[dir]
	if d.stopped {
		return
	}
	if len(d.buffer) > 0 {
		f.stop(dir, d.buffer, "context-required", "peer failure invalidated connection state")
	} else {
		d.stopped = true
		f.release(d)
	}
}

func (f *binFlow) closeSession() {
	f.ipfixTCP = nil
	f.ldp = nil
	f.bgp = nil
	f.rtmp = nil
	f.ajp = nil
	f.routing = nil
	f.mms = nil
	f.a.forgetFTPControl(f.id)
	f.ftpData = nil
	f.releaseDoH()
	if f.protocol == "dns" || f.protocol == "dot" {
		f.a.closeDNSFlow(f.id)
	}
	f.httpMethods, f.httpWSKeys, f.httpWSExtensions = nil, nil, nil
	f.httpWSProtocols = nil
	f.httpIDs, f.httpTimes = nil, nil
	f.httpUpgrades, f.httpDoH, f.httpIPP = nil, nil, nil
	f.httpUpgradeIssues = nil
	f.httpRequestDirections = 0
	for dir := range f.directions {
		f.releaseHTTPAwait(f.directions[dir].http)
		f.directions[dir].http = nil
	}
	if f.tls != nil && f.tls.child != nil {
		f.tls.child.close(TrafficFlowCloseReason("TLS carrier closed"))
	}
	f.tls = nil
	f.dtls = nil
	f.stun, f.tftp, f.rtsp, f.ipp = nil, nil, nil, nil
	f.diameter, f.iec104, f.s7, f.opcua = nil, nil, nil, nil
	f.rfb = nil
	f.enip = nil
	f.hart = nil
	f.atg = nil
	f.doip = nil
	f.genisys = nil
	f.rocplus = nil
	f.bsap = nil
	f.pfcp = nil
	f.semtech = nil
	f.bacnetRead = nil
	f.slmp = nil
	f.slmpTCP = nil
	f.fins = nil
	f.dlms = nil
	f.wrapper = nil
	if f.memcached != nil {
		f.memcached.close()
		f.memcached = nil
	}
	f.iso8583 = nil
	f.wcf = nil
	f.wcfTLS = nil
	f.stratum = nil
	f.gearman = nil
	f.beanstalk = nil
	f.scgi, f.fastcgi, f.msgpackRPC = nil, nil, nil
	f.textInternet = nil
	f.dnp3, f.c37118, f.goose, f.syslog = nil, nil, nil, nil
	f.h2, f.mysql, f.pg, f.ws, f.ldap, f.redis, f.mqtt, f.mongo, f.kafka, f.tds, f.amqp, f.smb2, f.dcerpc, f.ssh, f.nfs, f.snmp, f.rdp, f.dot, f.doh, f.sip, f.rtp, f.quic, f.smtp, f.imap, f.pop3, f.ftp, f.tns, f.radius, f.dhcp, f.ntp, f.coap, f.modbus = nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil
	f.nats = nil
	f.stomp = nil
	f.zookeeper, f.clickhouse, f.socks5, f.socks4 = nil, nil, nil, nil
	f.a.buffered.Add(-f.sessionBytes)
	f.sessionBytes = 0
}

func (f *binFlow) finishSession(reason TrafficFlowCloseReason) {
	f.finishRTMP(reason)
	if s := f.ajp; s != nil && (s.active || s.expectBody || s.ping != 0) {
		e := f.event(s.proxy, nil, "incomplete", string(reason)+": AJP observed request/body/ping unfinished")
		e.Completeness = "incomplete"
		e.Session = map[string]any{"Request Active": s.active, "Body Expected": s.expectBody, "Ping Pending": s.ping != 0}
		e.semanticSession = cloneSession(e.Session)
		e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
		e.Error = e.sessionError.Error()
		f.a.incomplete.Add(1)
		f.a.emit(e)
	}
	f.finishDNP3Transport(reason)
	if p := f.hart; p != nil && len(p.pending) > 0 {
		e := f.event(max(p.client, 0), nil, "incomplete", string(reason)+": HART-IP outstanding observed requests")
		e.Session = map[string]any{"Outstanding": len(p.pending)}
		e.semanticSession = cloneSession(e.Session)
		e.sessionError = hartIPErr(ErrNeedMore, e.Summary).(*ProtocolError)
		e.Error, e.Completeness = e.sessionError.Error(), "incomplete"
		f.a.incomplete.Add(1)
		f.a.emit(e)
	}
	if p := f.enip; p != nil {
		n := len(p.pending)
		if p.registerRequestSeen && !p.registered {
			n++
		}
		if n > 0 {
			e := f.event(p.clientDir, nil, "incomplete", string(reason)+": EtherNet/IP outstanding observed requests at close")
			e.Completeness = "incomplete"
			e.Session = map[string]any{"Outstanding": n}
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			f.a.incomplete.Add(1)
			f.a.emit(e)
		}
	}
	if m := f.mms; m != nil && (len(m.pending[0])+len(m.pending[1])+len(m.fragment[0].events)+len(m.fragment[1].events) > 0) {
		e := f.event(0, nil, "incomplete", string(reason)+": MMS outstanding requests/TSDU at close")
		e.Completeness = "incomplete"
		e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
		e.Session = map[string]any{"Observed Context": m.snapshot()}
		e.semanticSession = cloneSession(e.Session)
		f.a.incomplete.Add(1)
		f.a.emit(e)
	}

	emit := func(dir int, session map[string]any, why string) {
		e := f.event(dir, nil, "incomplete", string(reason)+": "+why)
		e.Session = session
		f.a.incomplete.Add(1)
		f.a.emit(e)
	}
	if u := f.opcua; u != nil && u.selected() && (len(u.appPending) > 0 || len(u.chunks) > 0) {
		e := f.event(0, nil, "incomplete", string(reason)+": OPC UA selected observation ended with outstanding requests/chunks")
		e.Profile = u.observationProfile()
		e.nativeOPCUAObservation = true
		e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
		e.Session = map[string]any{"Buffered Secure Messages": len(u.chunks)}
		reads, browses, writes, nexts, calls := 0, 0, 0, 0, 0
		for _, p := range u.appPending {
			if p.service == 631 {
				reads++
			} else if p.service == 527 {
				browses++
			} else if p.service == 673 {
				writes++
			} else if p.service == 533 {
				nexts++
			} else if p.service == 712 {
				calls++
			}
		}
		if u.read {
			e.Session["Outstanding Read Requests"] = reads
		}
		if u.browse {
			e.Session["Outstanding Browse Requests"] = browses
		}
		if u.write {
			e.Session["Outstanding Write Requests"] = writes
		}
		if u.next {
			e.Session["Outstanding BrowseNext Requests"] = nexts
		}
		if u.call {
			e.Session["Outstanding Call Requests"] = calls
		}
		f.a.incomplete.Add(1)
		f.a.emit(e)
	}
	if c := f.c37118; c != nil {
		for dir, p := range c.continuation {
			if p != nil {
				emit(dir, map[string]any{"Configuration Fragments": p.count, "Configuration Image Bytes": len(p.image), "Cumulative CRC Validated": false}, "C37.118 CFG-3 ended before final continuation")
				c.continuation[dir] = nil
			}
		}
	}
	if z := f.zookeeper; z != nil && (len(z.pending) > 0 || z.pingOutstanding) {
		outstanding := len(z.pending)
		if z.pingOutstanding {
			outstanding++
		}
		emit(z.clientDir, map[string]any{"Outstanding": outstanding}, "ZooKeeper exchange ended with unmatched requests")
	}
	if tls := f.tls; tls != nil {
		for dir, pending := range tls.alertPending {
			if !pending {
				continue
			}
			e := f.event(dir, nil, "incomplete", string(reason)+": TLS alert ended before its second byte")
			e.Completeness = "incomplete"
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Session = map[string]any{"Alert Buffered Bytes": 1}
			e.semanticSession = cloneSession(e.Session)
			f.a.incomplete.Add(1)
			f.a.emit(e)
		}
		for dir, b := range tls.handshake {
			if len(b) != 0 {
				emit(dir, map[string]any{"Handshake Buffered Bytes": len(b)}, "TLS handshake ended before its declared length")
			}
		}
	}
	if h := f.h2; h != nil && f.protocol == "http2" {
		ids := make([]int, 0, len(h.streams))
		for id := range h.streams {
			ids = append(ids, int(id))
		}
		sort.Ints(ids)
		for _, id := range ids {
			emit(h.client, map[string]any{"Stream ID": uint32(id)}, "HTTP/2 exchange did not reach END_STREAM in both directions")
		}
	}
	if m := f.mysql; m != nil && f.protocol == "mysql" && m.phase != "command" && m.phase != "closed" {
		emit(m.server, map[string]any{"Phase": m.phase, "Transaction ID": m.transaction}, "MySQL exchange ended before its expected response")
	}
	if ws := f.ws; ws != nil {
		for dir, op := range ws.opcode {
			if op != 0 {
				emit(dir, map[string]any{"Opcode": uint64(op)}, "WebSocket message ended before its final continuation")
			}
		}
	}
	if p := f.pg; p != nil && p.pending > 0 {
		emit(max(p.frontend, 0), map[string]any{"Outstanding": p.pending}, "PostgreSQL exchange ended with unmatched extended-query messages")
	}
	if l := f.ldap; l != nil && len(l.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(l.pending)}, "LDAP exchange ended with unmatched MessageIDs")
	}
	if q := f.mqtt; q != nil {
		n := len(q.pending[0]) + len(q.pending[1])
		if n > 0 {
			emit(q.client, map[string]any{"Outstanding": n}, "MQTT exchange ended with unmatched packet identifiers")
		}
	}
	if g := f.mongo; g != nil && len(g.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(g.pending)}, "MongoDB exchange ended with unmatched request IDs")
	}
	if k := f.kafka; k != nil && len(k.pending) > 0 {
		emit(max(k.client, 0), map[string]any{"Outstanding": len(k.pending)}, "Kafka exchange ended with unmatched correlation IDs")
	}
	if d := f.tds; d != nil && len(d.pending) > 0 {
		emit(max(d.client, 0), map[string]any{"Outstanding": len(d.pending)}, "TDS exchange ended with unmatched requests")
	}
	if q := f.amqp; q != nil {
		n := len(q.delivers)
		for _, list := range q.pending {
			n += len(list)
		}
		if n > 0 {
			emit(max(q.client, 0), map[string]any{"Outstanding": n}, "AMQP exchange ended with unmatched methods or deliveries")
		}
	}
	if s := f.smb2; s != nil && len(s.pending) > 0 {
		emit(max(s.client, 0), map[string]any{"Outstanding": len(s.pending)}, "SMB2 exchange ended with unmatched MessageIds")
	}
	if d := f.dcerpc; d != nil && (len(d.pending) > 0 || len(d.frags) > 0) {
		emit(max(d.client, 0), map[string]any{"Outstanding": len(d.pending) + len(d.frags)}, "DCE/RPC exchange ended with unmatched calls or fragments")
	}
	if sh := f.ssh; sh != nil && !sh.encrypted {
		if !sh.banner[0] || !sh.banner[1] || !sh.haveKEX[0] || !sh.haveKEX[1] || !sh.newkeys[0] || !sh.newkeys[1] {
			emit(max(sh.client, 0), map[string]any{"Identification": sh.ident}, "SSH handshake ended before NEWKEYS")
		}
	}
	if n := f.nfs; n != nil && len(n.pending) > 0 {
		emit(max(n.client, 0), map[string]any{"Outstanding": len(n.pending)}, "NFS exchange ended with unmatched XIDs")
	}
	if q := f.snmp; q != nil && len(q.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(q.pending)}, "SNMPv3 exchange ended with unmatched request-ids")
	}
	if r := f.rdp; r != nil && r.sawCR && !r.sawCC {
		emit(max(r.client, 0), map[string]any{"Cookie": r.cookie}, "RDP exchange ended before X.224 Connection Confirm")
	}
	if d := f.dot; d != nil && len(d.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(d.pending)}, "DoT exchange ended with unmatched DNS transaction IDs")
	}
	if h := f.doh; h != nil && len(h.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(h.pending)}, "DoH exchange ended with unmatched HTTP exchanges")
	}
	if p := f.sip; p != nil && len(p.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(p.pending)}, "SIP exchange ended with unmatched transactions")
	}
	if s := f.smtp; s != nil && s.pendingCount() > 0 && !s.encrypted {
		emit(0, map[string]any{"Outstanding": s.pending[s.pendingHead:]}, "SMTP exchange ended with unmatched command")
	}
	if im := f.imap; im != nil && len(im.pending) > 0 && !im.encrypted {
		emit(0, map[string]any{"Outstanding": len(im.pending)}, "IMAP exchange ended with unmatched tags")
	}
	if p := f.pop3; p != nil && p.pending != "" && !p.encrypted {
		emit(0, map[string]any{"Outstanding": p.pending}, "POP3 exchange ended with unmatched command")
	}
	if t := f.ftp; t != nil && t.pending != "" && !t.encrypted {
		emit(0, map[string]any{"Outstanding": t.pending}, "FTP exchange ended with unmatched command")
	}
	if n := f.tns; n != nil && n.pending > 0 {
		emit(0, map[string]any{"Outstanding": n.pending}, "TNS exchange ended with unmatched Connect")
	}
	if r := f.radius; r != nil {
		groups, buffered := r.tlsRounds.unfinished()
		if r.outstanding() > 0 || groups > 0 {
			detail := string(reason) + ": RADIUS unmatched observed Identifiers"
			if groups > 0 {
				detail += " or observed TLS fragments"
			}
			e := f.event(0, nil, "incomplete", detail)
			e.nativeRADIUSObservation, e.Profile, e.Completeness = true, r.profile(), "incomplete"
			e.Session = map[string]any{"Outstanding": r.outstanding()}
			if groups > 0 {
				e.Session["TLS Fragment Groups"] = groups
				e.Session["TLS Fragment Buffered Bytes"] = buffered
			}
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.Summary
			f.a.incomplete.Add(1)
			f.a.emit(e)
		}
	}
	if d := f.dhcp; d != nil && len(d.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(d.pending)}, "DHCP exchange ended with unmatched xids")
	}
	if c := f.coap; c != nil && len(c.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(c.pending)}, "CoAP exchange ended with unmatched Message IDs")
	}
	if m := f.memcached; m != nil && m.outstanding() > 0 {
		emit(m.clientDir, map[string]any{"Outstanding": m.outstanding()}, "Memcached exchange ended with unmatched requests")
	}
	if a := f.atg; a != nil && a.outstanding() > 0 {
		e := f.event(a.clientDir, nil, "incomplete", string(reason)+": ATG exchange ended with unmatched requests")
		e.Session = map[string]any{"Outstanding": a.outstanding()}
		e.semanticSession = cloneSession(e.Session)
		e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
		e.Error, e.Completeness = e.sessionError.Error(), "incomplete"
		e.ExpertCode = string(ErrNeedMore)
		e.Profile = "atg-tls450-i201"
		if a.pending[0].function == '2' {
			e.Profile = "atg-tls450-i202"
		}
		f.a.incomplete.Add(1)
		f.a.emit(e)
	}
	if s := f.fins; s != nil {
		for dir, count := range s.counts() {
			if count > 0 {
				e := f.event(dir, nil, "incomplete", string(reason)+": FINS unmatched observed requests")
				e.Session = map[string]any{"Outstanding": count}
				e.semanticSession = cloneSession(e.Session)
				e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
				e.Error, e.Completeness = e.Summary, "incomplete"
				f.a.incomplete.Add(1)
				f.a.emit(e)
			}
		}
	}
	if s := f.slmpTCP; s != nil && s.outstanding() > 0 {
		emit(s.clientDir, map[string]any{"Outstanding": s.outstanding()}, "SLMP TCP exchange ended with unmatched observed requests")
	}
	if w := f.wrapper; w != nil && w.outstanding() > 0 {
		n := 0
		for key, p := range w.associations {
			if p.pending && p.lowAuthentication {
				e := f.event(key.dir, nil, "incomplete", string(reason)+": DLMS Wrapper LOW association ended with an unmatched request")
				e.Profile = "dlms-wrapper-v1-acse"
				e.Session = map[string]any{"Outstanding": 1, "source_wport": key.source, "destination_wport": key.destination}
				e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
				e.Error = e.Summary
				f.a.incomplete.Add(1)
				f.a.emit(e)
				n++
			}
			if p.releasePending {
				e := f.event(key.dir, nil, "incomplete", string(reason)+": DLMS Wrapper release ended with an unmatched request")
				e.Profile = "dlms-wrapper-v1-acse-lifecycle"
				e.Session = map[string]any{"Outstanding": 1, "source_wport": key.source, "destination_wport": key.destination}
				e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
				e.Error = e.Summary
				f.a.incomplete.Add(1)
				f.a.emit(e)
				n++
			}
		}
		for _, key := range w.pendingOperations() {
			command := w.seen[key].command
			e := f.event(key.dir, nil, "incomplete", string(reason)+": DLMS Wrapper "+wrapperOperationName(command, w.seen[key].choice)+" ended with an unmatched request")
			e.Profile = wrapperOperationProfile(command, w.seen[key].choice)
			e.nativeDLMSOrSLMPObservation = true
			e.Session = wrapperOperationCloseFields(key, command, w.seen[key].choice, w.seen[key].count)
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.sessionError.Error()
			e.Completeness = "incomplete"
			f.a.incomplete.Add(1)
			f.a.emit(e)
			n++
		}
		for dir, choices := range w.unfinishedGetCounts() {
			for choice, count := range choices {
				if count == 0 {
					continue
				}
				e := f.event(dir, nil, "incomplete", string(reason)+": DLMS Wrapper exchange ended with unmatched observed requests")
				e.Profile, e.Completeness = wrapperPendingGetProfile(byte(choice+1)), "incomplete"
				e.Session = map[string]any{"Outstanding": count}
				e.semanticSession = cloneSession(e.Session)
				e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
				e.Error = e.sessionError.Error()
				f.a.incomplete.Add(1)
				f.a.emit(e)
				n += count
			}
		}
		for dir, count := range w.unfinishedGBTCounts() {
			if count == 0 {
				continue
			}
			e := f.event(dir, nil, "incomplete", string(reason)+": DLMS Wrapper exchange ended with unmatched observed requests")
			e.Profile, e.Completeness = "dlms-wrapper-v1-gbt", "incomplete"
			e.Session = map[string]any{"Outstanding": count}
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.sessionError.Error()
			f.a.incomplete.Add(1)
			f.a.emit(e)
			n += count
		}
		for _, key := range w.unfinishedSNBlockKeys() {
			p := w.snGroups[key]
			e := f.event(key.dir, nil, "incomplete", string(reason)+": "+wrapperSNGroupCloseSummary(key))
			e.Profile, e.Completeness = wrapperSNGroupProfile(key), "incomplete"
			e.nativeDLMSOrSLMPObservation = true
			e.Session = wrapperSNGroupCloseFields(key, p)
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.sessionError.Error()
			f.a.incomplete.Add(1)
			f.a.emit(e)
			n++
		}
		if left := w.outstanding() - n; left > 0 {
			emit(0, map[string]any{"Outstanding": left}, "DLMS Wrapper exchange ended with unmatched observed requests")
		}
	}
	if d := f.dlms; d != nil {
		for _, key := range d.unfinishedSNGBTKeys() {
			e := f.event(key.dir, nil, "incomplete", string(reason)+": DLMS HDLC SN GBT observation ended before complete APDU")
			e.Profile, e.Completeness = "dlms-hdlc-sn-gbt", "incomplete"
			e.nativeDLMSOrSLMPObservation = true
			e.Session = d.snGBTCloseFields(key)
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.sessionError.Error()
			f.a.incomplete.Add(1)
			f.a.emit(e)
		}
		for _, key := range d.unfinishedSNBlockKeys() {
			e := f.event(key.dir, nil, "incomplete", string(reason)+": "+dlmsSNBlockCloseSummary(key))
			e.Profile, e.Completeness = dlmsSNBlockProfile(key), "incomplete"
			e.nativeDLMSOrSLMPObservation = true
			e.Session = d.snBlockCloseFields(key)
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.sessionError.Error()
			f.a.incomplete.Add(1)
			f.a.emit(e)
		}
	}
	if d := f.dlms; d != nil {
		if d.fragments != nil {
			if d.fragments.operation != "" {
				e := f.event(d.fragmentCloseDirection(), nil, "incomplete", string(reason)+": "+d.fragments.operationCloseSummary())
				e.Profile = d.fragments.operationSegmentProfile()
				e.nativeDLMSOrSLMPObservation = true
				e.Session = d.fragmentCloseFields()
				e.semanticSession = cloneSession(e.Session)
				e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
				e.Error = e.Summary
				f.a.incomplete.Add(1)
				f.a.emit(e)
			} else if d.fragments.acseCommand != 0 {
				e := f.event(d.fragmentCloseDirection(), nil, "incomplete", string(reason)+": DLMS HDLC exchange ended with incomplete ACSE information")
				e.Profile = "dlms-hdlc-acse-segmented"
				e.Session = d.fragmentCloseFields()
				e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
				e.Error = e.Summary
				f.a.incomplete.Add(1)
				f.a.emit(e)
			} else {
				emit(d.fragmentCloseDirection(), d.fragmentCloseFields(), "DLMS HDLC exchange ended with incomplete segmented information")
			}
		} else if d.transfer != nil && d.transfer.initial.kind == "ACTION" {
			p := &d.transfer.initial
			e := f.event(p.dir, nil, "incomplete", string(reason)+": DLMS HDLC Action-download ended with an unmatched request")
			e.Profile = "dlms-hdlc-action-download"
			e.nativeDLMSOrSLMPObservation = true
			e.Session = dlmsOperationCloseFields(p)
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.Summary
			f.a.incomplete.Add(1)
			f.a.emit(e)
		} else if d.transfer != nil {
			emit(d.transfer.initial.dir, map[string]any{"Outstanding": 1, "ObservedBlocks": d.transfer.blocks, "EncodedBytes": len(d.transfer.data)}, "DLMS HDLC exchange ended with an incomplete data-block transfer")
		} else if d.setTransfer != nil {
			e := f.event(d.setTransfer.initial.dir, nil, "incomplete", string(reason)+": DLMS HDLC "+d.setTransfer.closeName()+" ended with an unmatched request")
			e.Profile = d.setTransfer.profile()
			e.nativeDLMSOrSLMPObservation = true
			e.Session = d.setTransfer.closeFields()
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.Summary
			f.a.incomplete.Add(1)
			f.a.emit(e)
		} else if d.actionTransfer != nil {
			e := f.event(d.actionTransfer.initial.dir, nil, "incomplete", string(reason)+": DLMS HDLC Action-with-pblock ended with an unmatched request")
			e.Profile = "dlms-hdlc-action-upload"
			e.nativeDLMSOrSLMPObservation = true
			e.Session = d.actionTransfer.closeFields()
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.Summary
			f.a.incomplete.Add(1)
			f.a.emit(e)
		} else if d.pending != nil && d.pending.kind == "ACSE" {
			e := f.event(d.pending.dir, nil, "incomplete", string(reason)+": DLMS HDLC association ended with an unmatched request")
			e.Profile = "dlms-hdlc-acse"
			if d.pending.acseCommand == 0x62 {
				e.Profile = "dlms-hdlc-acse-lifecycle"
			}
			e.Session = map[string]any{"Outstanding": 1}
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.Summary
			f.a.incomplete.Add(1)
			f.a.emit(e)
		} else if d.pending != nil && dlmsOperationKind(d.pending.kind) {
			e := f.event(d.pending.dir, nil, "incomplete", string(reason)+": DLMS HDLC "+dlmsOperationCloseName(d.pending)+" ended with an unmatched request")
			e.Profile = "dlms-hdlc-ln-operations"
			e.nativeDLMSOrSLMPObservation = true
			e.Session = dlmsOperationCloseFields(d.pending)
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.Summary
			f.a.incomplete.Add(1)
			f.a.emit(e)
		} else if d.pending != nil && d.pending.kind == "GET" && (d.pending.choice == 1 || d.pending.choice == 3) {
			// A complete request still awaiting its response must keep the same
			// typed, owned diagnostic contract as the other HDLC services.
			e := f.event(d.pending.dir, nil, "incomplete", string(reason)+": DLMS HDLC exchange ended with an unmatched request")
			e.Profile = "dlms-hdlc-get-normal"
			if d.pending.choice == 3 {
				e.Profile = "dlms-hdlc-get-list"
			}
			e.nativeDLMSOrSLMPObservation = true
			e.Session = map[string]any{"Outstanding": 1}
			e.semanticSession = cloneSession(e.Session)
			e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
			e.Error = e.Summary
			f.a.incomplete.Add(1)
			f.a.emit(e)
		} else if d.pending != nil {
			emit(d.pending.dir, map[string]any{"Outstanding": 1}, "DLMS HDLC exchange ended with an unmatched request")
		}
	}
	if r := f.rocplus; r != nil && r.pending != nil {
		emit(r.clientDir, map[string]any{"Outstanding": 1}, "ROC Plus clock exchange ended with an unmatched request")
	}
	if d := f.doip; d != nil && d.outstanding() > 0 {
		e := f.event(d.clientDir, nil, "incomplete", string(reason)+": DoIP exchange ended with unmatched requests")
		e.Profile, e.Completeness = "doip-routing-dsc", "incomplete"
		e.Session = map[string]any{"Outstanding": d.outstanding()}
		e.sessionError = &ProtocolError{Kind: ErrNeedMore, Message: e.Summary}
		e.Error = e.sessionError.Error()
		f.a.incomplete.Add(1)
		f.a.emit(e)
	}
	if m := f.modbus; m != nil && len(m.pending) > 0 {
		emit(0, map[string]any{"Outstanding": len(m.pending)}, "Modbus exchange ended with unmatched Transaction IDs")
	}
}

// Conservative capacity accounting includes dictionaries and map/queue slots.
// Reservations are released on close; repeated streams reuse the high-water budget.
func (f *binFlow) reserveSession(target int64) error {
	if f.wcfTLS != nil {
		// The private carrier witness outlives the clear preamble. Charge it
		// in addition to whichever TLS/framing parser currently owns bytes.
		target += 256
	}
	if target <= f.sessionBytes {
		return nil
	}
	delta := target - f.sessionBytes
	for {
		current := f.a.buffered.Load()
		if current+delta > int64(f.a.config.MaxBufferedBytes) {
			return fmt.Errorf("%w: %w", errBinContext, protocolError(ErrResourceExceeded, "connection state exceeds capture memory budget"))
		}
		if f.a.buffered.CompareAndSwap(current, current+delta) {
			f.sessionBytes = target
			for peak := f.a.peak.Load(); current+delta > peak; peak = f.a.peak.Load() {
				if f.a.peak.CompareAndSwap(peak, current+delta) {
					break
				}
			}
			return nil
		}
	}
}

func sessionCollectionLimit(limit int) int {
	if limit <= 0 {
		return DefaultParserBudget().MaxCollectionElements
	}
	return limit
}

func sessionContext(why string) error { return fmt.Errorf("%w: %s", errBinContext, why) }

// Context snapshots contain only these value types. No live decoder, pooled
// connection or mutable dictionary is retained by an event or inspector.
func cloneSessionValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if x == nil {
			return map[string]any(nil)
		}
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = cloneSessionValue(v)
		}
		return out
	case []map[string]any:
		if x == nil {
			return []map[string]any(nil)
		}
		out := make([]map[string]any, len(x))
		for i, v := range x {
			out[i] = cloneSessionValue(v).(map[string]any)
		}
		return out
	case []any:
		if x == nil {
			return []any(nil)
		}
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = cloneSessionValue(v)
		}
		return out
	case []bool:
		return cloneScalarValues(x)
	case []int:
		return cloneScalarValues(x)
	case []int32:
		return cloneScalarValues(x)
	case []uint16:
		return cloneScalarValues(x)
	case []uint32:
		return cloneScalarValues(x)
	case []PacketReference:
		return cloneScalarValues(x)
	case []uint64:
		return cloneScalarValues(x)
	case []string:
		return cloneScalarValues(x)
	case []byte:
		return bytes.Clone(x)
	case [][]byte:
		if x == nil {
			return [][]byte(nil)
		}
		out := make([][]byte, len(x))
		for i, v := range x {
			out[i] = cloneScalarValues(v)
		}
		return out
	default:
		return v
	}
}

func cloneScalarValues[T any](values []T) []T {
	if values == nil {
		return nil
	}
	owned := make([]T, len(values))
	copy(owned, values)
	return owned
}

func cloneSession(v map[string]any) map[string]any {
	if v == nil {
		return nil
	}
	return cloneSessionValue(v).(map[string]any)
}

func sessionSnapshotBytes(v any) int { return sessionSnapshotSize(v, true) }

// History budgets count logical owned byte lengths, not spare input capacity.
// Both forms remain approximate budgets rather than exact Go heap sizes.
func sessionSnapshotSize(v any, byteCapacity bool) int {
	switch x := v.(type) {
	case map[string]any:
		if x == nil {
			return 0
		}
		n := 64
		for k, v := range x {
			n += len(k) + 32 + sessionSnapshotSize(v, byteCapacity)
		}
		return n
	case []map[string]any:
		n := 24 + len(x)*8
		for _, v := range x {
			n += sessionSnapshotSize(v, byteCapacity)
		}
		return n
	case []any:
		n := 24 + len(x)*16
		for _, v := range x {
			n += sessionSnapshotSize(v, byteCapacity)
		}
		return n
	case []bool:
		return 24 + len(x)
	case []int:
		return 24 + len(x)*(strconv.IntSize/8)
	case []int32:
		return 24 + len(x)*4
	case []uint16:
		return 24 + len(x)*2
	case []uint32:
		return 24 + len(x)*4
	case []PacketReference:
		n := 24 + len(x)*64
		for _, ref := range x {
			n += len(ref.Domain.Encapsulation)
		}
		return n
	case []uint64:
		return 24 + len(x)*8
	case []string:
		n := 24 + len(x)*16
		for _, v := range x {
			n += len(v)
		}
		return n
	case string:
		return len(x) + 16
	case []byte:
		if byteCapacity {
			return cap(x) + 24
		}
		return len(x) + 24
	case [][]byte:
		n := 24
		for _, v := range x {
			n += sessionSnapshotSize(v, byteCapacity)
		}
		return n
	case nil:
		return 0
	default:
		return 16
	}
}

func protocolHistoryBytes(e *ProtocolEvent) int {
	n := len(e.Raw) + len(e.nativeQUICWireBytes) + sessionSnapshotSize(e.Session, false) + sessionSnapshotSize(e.semanticFields, false) + sessionSnapshotSize(e.semanticSession, false) + sessionSnapshotSize(e.semanticMetadata, false) + len(e.SourceBytes.PacketRefs)*64 + len(e.SourceBytes.ParentPDUs)*8
	if e.nativeHTTPMessage != nil {
		n += 64 + sessionSnapshotSize(e.nativeHTTPMessage.fields, false)
	}
	n += sessionSnapshotSize(e.kerberosSummaryFacts, false)
	if e.nativeWCF != nil {
		n += 128 + len(e.nativeWCF.Status) + len(e.nativeWCF.Summary) + len(e.nativeWCF.Error)
	}
	if e.nativeWCFTLS != nil {
		n += 160 + len(e.nativeWCFTLS.Status) + len(e.nativeWCFTLS.Summary) + len(e.nativeWCFTLS.Error)
	}
	n += len(e.Domain.Encapsulation)
	for _, ref := range e.SourceBytes.PacketRefs {
		n += len(ref.Domain.Encapsulation)
	}
	if e.SourceBytes.CompletedIn != nil {
		n += 64 + len(e.SourceBytes.CompletedIn.Domain.Encapsulation)
	}
	for _, layer := range e.CarrierLayers {
		n += 16 + len(layer)
	}
	return n
}
