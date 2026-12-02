package differential

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math/big"
	"net"
	"time"

	"github.com/gopacket/gopacket"
	"github.com/gopacket/gopacket/layers"
	"golang.org/x/net/http2/hpack"
)

type Traffic interface {
	Frames() ([][]byte, error)
}

type Case struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Rules       string   `json:"rules"`
	Engines     []Engine `json:"engines"`
	Traffic     Traffic  `json:"-"`
}

func BuiltinCases() []Case {
	const common = "rev:1;"
	cases := []Case{
		{
			Name:        "content-case-sensitive",
			Description: "content without nocase must not match different ASCII case",
			Rules:       `alert tcp any any -> any any (msg:"case sensitive"; content:"Attack"; sid:9901001; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata, EngineSnort},
			Traffic:     NewTCPFlow(40001, 80, []byte("attack")),
		},
		{
			Name:        "content-nocase",
			Description: "nocase content must match different ASCII case",
			Rules:       `alert tcp any any -> any any (msg:"case insensitive"; content:"Attack"; nocase; sid:9901002; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     NewTCPFlow(40002, 80, []byte("attack")),
		},
		{
			Name:        "bidirectional-reverse",
			Description: "a bidirectional rule must match traffic whose service port is on the source side",
			Rules:       `alert tcp any any <> any 8080 (msg:"bidirectional reverse"; content:"reply-marker"; sid:9901003; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     reversePayloadFlow(40003, 8080, []byte("reply-marker")),
		},
		{
			Name:        "external-net-excludes-home",
			Description: "$EXTERNAL_NET must not match a source inside $HOME_NET",
			Rules:       `alert tcp $EXTERNAL_NET any -> any any (msg:"external net"; content:"marker"; sid:9901004; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     homeNetFlow(40004, 80, []byte("marker")),
		},
		{
			Name:        "http-port-variable-negative",
			Description: "$HTTP_PORTS must not match an unconfigured destination port",
			Rules:       `alert tcp any any -> any $HTTP_PORTS (msg:"http ports"; content:"marker"; sid:9901005; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     NewTCPFlow(40005, 81, []byte("marker")),
		},
		{
			Name:        "tcp-flags-negative",
			Description: "flags:S must not match an ACK payload packet",
			Rules:       `alert tcp any any -> any any (msg:"syn only"; flags:S; content:"marker"; sid:9901006; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata, EngineSnort},
			Traffic:     NewTCPFlow(40006, 80, []byte("marker")),
		},
		{
			Name:        "dsize-negative",
			Description: "dsize:>16 must not match a shorter payload",
			Rules:       `alert tcp any any -> any any (msg:"large payload"; dsize:>16; content:"marker"; sid:9901007; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata, EngineSnort},
			Traffic:     NewTCPFlow(40007, 80, []byte("marker")),
		},
		{
			Name:        "stream-split-content",
			Description: "only_stream content must match across two in-order TCP segments",
			Rules:       `alert tcp any any -> any any (msg:"split stream"; flow:to_server,established,only_stream; content:"split-marker"; sid:9901008; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     NewTCPFlow(40008, 80, []byte("split-"), []byte("marker")),
		},
		{
			Name:        "stream-out-of-order",
			Description: "only_stream content must match after out-of-order TCP segments are reassembled",
			Rules:       `alert tcp any any -> any any (msg:"out of order"; flow:to_server,established,only_stream; content:"order-marker"; sid:9901009; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     outOfOrderFlow(40009, 80, []byte("order-"), []byte("marker")),
		},
		{
			Name:        "noalert-flowbit",
			Description: "a noalert setter must suppress its own alert while enabling a dependent rule",
			Rules: `alert tcp any any -> any any (msg:"setter"; flow:to_server,established,only_stream; content:"set-marker"; flowbits:set,diff_seen; noalert; sid:9901010; rev:1;)
alert tcp any any -> any any (msg:"checker"; flow:to_server,established,only_stream; content:"check-marker"; flowbits:isset,diff_seen; sid:9901011; rev:1;)`,
			Engines: []Engine{EngineYaklang, EngineSuricata},
			Traffic: NewTCPFlow(40010, 80, []byte("set-marker"), []byte("check-marker")),
		},
		{
			Name:        "midstream-established",
			Description: "flow:established behavior when capture starts after the TCP handshake",
			Rules:       `alert tcp any any -> any any (msg:"midstream established"; flow:to_server,established,only_stream; content:"midstream-marker"; sid:9901012; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     midstreamFlow(40012, 80, []byte("midstream-marker")),
		},
		{
			Name:        "stream-retransmit-count",
			Description: "an exact TCP retransmission must not create a second stream alert",
			Rules:       `alert tcp any any -> any any (msg:"retransmit count"; flow:to_server,established,only_stream; content:"repeat-marker"; sid:9901013; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     retransmitFlow(40013, 80, []byte("repeat-marker")),
		},
		{
			Name:        "dns-response-first-direction",
			Description: "a response-only DNS capture must not be classified as flow:to_server",
			Rules:       `alert dns any any -> any any (msg:"response first"; flow:to_server; dns.query; content:"response-first.test"; sid:9901014; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     DNSResponseFirstFlow(),
		},
		{
			Name:        "dns-query-buffer-on-response",
			Description: "dns.query is a request-direction sticky buffer and must not match a DNS response",
			Rules:       `alert dns any any -> any any (msg:"query buffer on response"; dns.query; content:"response-first.test"; sid:9901016; ` + common + `)`,
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     DNSResponseFirstFlow(),
		},
		dnsQuestionBuffersCase(),
		httpRequestHeaderBuffersCase(),
		httpURINormalizationAndProxyCase(),
		httpHeaderOrderAndCookieCase(),
		tlsJA3GreaseAndConnectCase(),
		http2HPACKStickyBuffersCase(),
		tlsCertValidityAndChainLenCase(),
		flowMetricsPktsBytesAgeCase(),
		thresholdBackoffAndIPv46AndSMTPCase(),
		auditSyntaxAndProtocolSemanticsCase(),
		auditPrecisionRound2Case(),
		byteOrientedRulesCase(),
		backwardStreamWindowCase(),
	}
	return append(cases, relativeContentCases()...)
}

func byteOrientedRulesCase() Case {
	return Case{
		Name:        "byte-oriented-rules",
		Description: "packet regex and nocase matching follow byte and cursor semantics",
		Rules: `alert tcp-pkt any any -> any any (msg:"multiline anchor"; pcre:"/^line-marker/m"; sid:9907090; rev:1;)
alert tcp-pkt any any -> any any (msg:"unanchored alternative"; pcre:"/^prefix|line-marker/"; sid:9907091; rev:1;)
alert tcp-pkt any any -> any any (msg:"two octets"; pcre:"/yes ..q/"; sid:9907092; rev:1;)
alert tcp-pkt any any -> any any (msg:"unicode case mismatch"; content:"|c3 84|tag"; nocase; sid:9907093; rev:1;)
alert tcp-pkt any any -> any any (msg:"ascii case around high bytes"; content:"|c3 a4|TAG"; nocase; sid:9907094; rev:1;)
alert tcp-pkt any any -> any any (msg:"relative regex later anchor"; content:"cand:"; pcre:"/^yes/R"; sid:9907095; rev:1;)
alert tcp-pkt any any -> any any (msg:"relative negative regex"; content:"cand:"; pcre:!"/^no/R"; content:"yes"; distance:0; within:3; sid:9907096; rev:1;)
alert tcp-pkt any any -> any any (msg:"vertical tab whitespace"; pcre:"/A\sB/"; sid:9907097; rev:1;)
alert tcp-pkt any any -> any any (msg:"explicit start anchor"; pcre:"/line-marker/A"; sid:9907098; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: NewTCPFlow(40109, 44080, []byte("lead\nline-marker cand:no cand:yes \xc3\xa9q \xc3\xa4tag A\vB"), []byte("lead\nline-marker A\vB")),
	}
}

func backwardStreamWindowCase() Case {
	return Case{
		Name:        "relative-window-backward-stream",
		Description: "a later TCP segment can complete a rule whose final cursor points into earlier data",
		Rules: `alert tcp any any -> any any (msg:"backward stream window"; flow:to_server,established,only_stream; content:"A"; content:"B"; distance:-2; within:2; sid:9907100; rev:1;)
alert tcp any any -> any any (msg:"backward then forward window"; flow:to_server,established,only_stream; content:"C"; content:"B"; distance:-3; within:1; content:"A"; distance:0; within:1; sid:9907101; rev:1;)
alert tcp any any -> any any (msg:"backward then relative PCRE"; flow:to_server,established,only_stream; content:"C"; content:"B"; distance:-3; within:1; pcre:"/^A/R"; sid:9907102; rev:1;)
alert tcp any any -> any any (msg:"relative data length"; flow:to_server,established,only_stream; content:"B"; isdataat:2,relative; sid:9907110; rev:1;)
alert tcp any any -> any any (msg:"absolute data length"; flow:to_server,established,only_stream; isdataat:2; sid:9907111; rev:1;)
alert tcp any any -> any any (msg:"anchored content and relative data length"; flow:to_server,established,only_stream; content:"B"; startswith; isdataat:2,relative; sid:9907112; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: NewTCPFlow(40110, 44080, []byte("B"), []byte("A"), []byte("C"), []byte("padding")),
	}
}

func dnsQuestionBuffersCase() Case {
	return Case{
		Name:        "dns-question-buffers",
		Description: "each DNS query buffer matches one question, with independent explicit selections",
		Rules: `alert dns any any -> any any (msg:"second question"; dns.query.name; content:"second.test"; sid:9907070; rev:1;)
alert dns any any -> any any (msg:"single question required"; dns.query; content:"first"; content:"second"; sid:9907071; rev:1;)
alert dns any any -> any any (msg:"separate questions"; dns.query; content:"first"; dns.query; content:"second"; fast_pattern; sid:9907072; rev:1;)
alert dns any any -> any any (msg:"relative question suffix"; dns.query; content:"second"; fast_pattern; content:".test"; distance:0; within:5; sid:9907073; rev:1;)
alert dns any any -> any any (msg:"positive and negative on one question"; dns.query; content:!"first"; content:"second"; sid:9907074; rev:1;)
alert dns any any -> any any (msg:"one alert per DNS transaction"; dns.query; content:".test"; sid:9907075; rev:1;)
alert dns any any -> any any (msg:"question must exist"; dns.query; content:!"missing"; sid:9907076; rev:1;)
alert dns any any -> any any (msg:"packet and question buffers"; content:"|05|first"; dns.query; content:"second.test"; sid:9907077; rev:1;)
alert dns any any -> any any (msg:"response question"; flow:to_client; dns.queries.rrname; content:"second.test"; sid:9907078; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: dnsQuestionBuffersFlow(),
	}
}

func httpRequestHeaderBuffersCase() Case {
	return Case{
		Name:        "http-request-header-buffers",
		Description: "a request header selection keeps its contents on one line",
		Rules: `alert http any any -> any any (msg:"two header selections"; flow:established,to_server; http.request_header; content:"first-marker"; http.request_header; content:"second-marker"; fast_pattern; sid:9907080; rev:1;)
alert http any any -> any any (msg:"single header required"; flow:established,to_server; http.request_header; content:"first-marker"; content:"second-marker"; sid:9907081; rev:1;)
alert http any any -> any any (msg:"second header with fast pattern"; flow:established,to_server; http.request_header; content:"second-marker"; fast_pattern; content:"tail"; distance:1; within:4; sid:9907082; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: NewTCPFlow(40108, 80, []byte("GET / HTTP/1.1\r\nHost: example.test\r\nX-First: first-marker\r\nX-Second: second-marker tail\r\n\r\n")),
	}
}

func relativeContentCases() []Case {
	const gap = `content:"A"; content:"B"; distance:3; within:4; fast_pattern;`
	tests := []struct {
		name, description, options, payload string
	}{
		{"relative-window-end", "within measures the search window after the distance", gap, "A------B"},
		{"relative-window-past-end", "content must end inside the relative window", gap, "A-------B"},
		{"relative-window-same-anchor", "one anchor must satisfy both distance and within", gap, "A----------AB"},
		{"relative-window-later-anchor", "a later occurrence can supply the matching window", gap, "A----------A---B"},
		{"relative-window-overlap", "negative distance can place content before the anchor end", `content:"A"; content:"B"; distance:-2; within:2;`, "BA"},
		{"relative-window-negation", "negated content keeps anchors whose own window is clear", `content:"A"; content:!"B"; distance:0; within:2; content:"C"; distance:2; within:1;`, "AB----A--C"},
	}
	cases := make([]Case, 0, len(tests))
	for i, test := range tests {
		cases = append(cases, Case{
			Name:        test.name,
			Description: test.description,
			Rules:       fmt.Sprintf(`alert tcp-pkt any any -> any any (msg:%q; %s sid:%d; rev:1;)`, test.name, test.options, 9901020+i),
			Engines:     []Engine{EngineYaklang, EngineSuricata},
			Traffic:     NewTCPFlow(uint16(40100+i), 44080, []byte(test.payload)),
		})
	}
	return append(cases, Case{
		Name:        "relative-window-reassembled",
		Description: "a stream rule uses the same relative window across TCP segments",
		Rules:       `alert tcp any any -> any any (msg:"relative-window-reassembled"; flow:to_server,established,only_stream; content:"A"; content:"B"; distance:3; within:4; sid:9901026; rev:1;)`,
		Engines:     []Engine{EngineYaklang, EngineSuricata},
		Traffic:     NewTCPFlow(40106, 44080, []byte("A---"), []byte("---B")),
	})
}

func reversePayloadFlow(clientPort, serverPort uint16, payload []byte) TCPFlow {
	flow := NewTCPFlow(clientPort, serverPort)
	const clientSeq = 1001
	const serverSeq = 9001
	flow.Packets = append(flow.Packets[:3],
		TCPPacket{ToServer: false, Seq: serverSeq, Ack: clientSeq, ACK: true, PSH: true, Payload: payload},
		TCPPacket{ToServer: false, Seq: serverSeq + uint32(len(payload)), Ack: clientSeq, ACK: true, FIN: true},
	)
	return flow
}

func homeNetFlow(clientPort, serverPort uint16, payload []byte) TCPFlow {
	flow := NewTCPFlow(clientPort, serverPort, payload)
	flow.ClientIP = net.IPv4(192, 168, 10, 10)
	flow.ServerIP = net.IPv4(198, 51, 100, 20)
	return flow
}

func outOfOrderFlow(clientPort, serverPort uint16, first, second []byte) TCPFlow {
	flow := NewTCPFlow(clientPort, serverPort, first, second)
	if len(flow.Packets) < 6 {
		panic(fmt.Sprintf("unexpected TCP flow packet count %d", len(flow.Packets)))
	}
	flow.Packets[3], flow.Packets[4] = flow.Packets[4], flow.Packets[3]
	return flow
}

func midstreamFlow(clientPort, serverPort uint16, payload []byte) TCPFlow {
	return TCPFlow{
		ClientIP:   net.IPv4(192, 0, 2, 10),
		ServerIP:   net.IPv4(198, 51, 100, 20),
		ClientPort: layers.TCPPort(clientPort),
		ServerPort: layers.TCPPort(serverPort),
		Packets: []TCPPacket{
			{ToServer: true, Seq: 5000, Ack: 7000, ACK: true, PSH: true, Payload: payload},
			{ToServer: true, Seq: 5000 + uint32(len(payload)), Ack: 7000, ACK: true, FIN: true},
		},
	}
}

func retransmitFlow(clientPort, serverPort uint16, payload []byte) TCPFlow {
	flow := NewTCPFlow(clientPort, serverPort, payload)
	if len(flow.Packets) < 5 {
		panic(fmt.Sprintf("unexpected TCP flow packet count %d", len(flow.Packets)))
	}
	retransmit := flow.Packets[3]
	flow.Packets = append(flow.Packets[:4], append([]TCPPacket{retransmit}, flow.Packets[4:]...)...)
	return flow
}

type multiTraffic []Traffic

func (m multiTraffic) Frames() ([][]byte, error) {
	var all [][]byte
	for _, traffic := range m {
		frames, err := traffic.Frames()
		if err != nil {
			return nil, err
		}
		all = append(all, frames...)
	}
	return all, nil
}

type tcpDirectionSegment struct {
	toServer bool
	payload  []byte
}

func bidirectionalTCPFlow(clientPort, serverPort uint16, segments ...tcpDirectionSegment) TCPFlow {
	const clientSeq = uint32(1000)
	const serverSeq = uint32(9000)

	flow := TCPFlow{
		ClientIP:   net.IPv4(192, 0, 2, 10),
		ServerIP:   net.IPv4(198, 51, 100, 20),
		ClientPort: layers.TCPPort(clientPort),
		ServerPort: layers.TCPPort(serverPort),
		Packets: []TCPPacket{
			{ToServer: true, Seq: clientSeq, SYN: true},
			{ToServer: false, Seq: serverSeq, Ack: clientSeq + 1, SYN: true, ACK: true},
			{ToServer: true, Seq: clientSeq + 1, Ack: serverSeq + 1, ACK: true},
		},
	}

	cSeq := clientSeq + 1
	sSeq := serverSeq + 1
	for _, seg := range segments {
		if seg.toServer {
			flow.Packets = append(flow.Packets, TCPPacket{
				ToServer: true,
				Seq:      cSeq,
				Ack:      sSeq,
				ACK:      true,
				PSH:      true,
				Payload:  seg.payload,
			})
			cSeq += uint32(len(seg.payload))
		} else {
			flow.Packets = append(flow.Packets, TCPPacket{
				ToServer: false,
				Seq:      sSeq,
				Ack:      cSeq,
				ACK:      true,
				PSH:      true,
				Payload:  seg.payload,
			})
			sSeq += uint32(len(seg.payload))
		}
	}
	flow.Packets = append(flow.Packets,
		TCPPacket{ToServer: true, Seq: cSeq, Ack: sSeq, ACK: true, FIN: true},
		TCPPacket{ToServer: false, Seq: sSeq, Ack: cSeq + 1, ACK: true, FIN: true},
	)
	return flow
}

func httpURINormalizationAndProxyCase() Case {
	return Case{
		Name:        "http-uri-normalization-and-proxy",
		Description: "http.uri normalizes percent escapes, dot segments, backslashes, and proxy absolute-form URIs, while CONNECT omits http.uri",
		Rules: `alert http any any -> any any (msg:"normalized path and query"; flow:established,to_server; http.uri; content:"/a/admin/panel?x=A+B"; bsize:20; sid:9907120; rev:1;)
alert http any any -> any any (msg:"raw uri preserved"; flow:established,to_server; http.uri.raw; content:"/a/b/../%61dmin//panel?x=%41%2bB"; bsize:32; sid:9907121; rev:1;)
alert http any any -> any any (msg:"raw escape absent from normalized uri"; flow:established,to_server; http.uri; content:"%61dmin"; sid:9907122; rev:1;)
alert http any any -> any any (msg:"proxy absolute uri stripped"; flow:established,to_server; http.uri; content:"/proxy/path?k=1"; bsize:15; sid:9907123; rev:1;)
alert http any any -> any any (msg:"proxy raw uri preserved"; flow:established,to_server; http.uri.raw; content:"http://example.test:8080/proxy/%70ath?k=1"; bsize:41; sid:9907124; rev:1;)
alert http any any -> any any (msg:"connect raw uri present"; flow:established,to_server; http.uri.raw; content:"tunnel.example.test:443"; bsize:23; sid:9907125; rev:1;)
alert http any any -> any any (msg:"connect normalized uri absent"; flow:established,to_server; http.uri; content:"tunnel.example.test:443"; sid:9907126; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: multiTraffic{
			NewTCPFlow(40111, 80, []byte("GET /a/b/../%61dmin//panel?x=%41%2bB HTTP/1.1\r\nHost: example.test\r\n\r\n")),
			NewTCPFlow(40112, 8080, []byte("GET http://example.test:8080/proxy/%70ath?k=1 HTTP/1.1\r\nHost: example.test:8080\r\n\r\n")),
			NewTCPFlow(40113, 8080, []byte("CONNECT tunnel.example.test:443 HTTP/1.1\r\nHost: tunnel.example.test:443\r\n\r\n")),
		},
	}
}

func httpHeaderOrderAndCookieCase() Case {
	return Case{
		Name:        "http-header-order-and-cookie-exclusion",
		Description: "http.header_names and http.header preserve wire order, merge duplicates, unfold obs-fold, and exclude Cookie/Set-Cookie from http.header",
		Rules: `alert http any any -> any any (msg:"req header_names wire order"; flow:established,to_server; http.header_names; content:"|0d 0a|z-Custom|0d 0a|Cookie|0d 0a|A-Hdr|0d 0a 0d 0a|"; bsize:29; sid:9907130; rev:1;)
alert http any any -> any any (msg:"req header normalized without cookie"; flow:established,to_server; http.header; content:"z-Custom: first, third|0d 0a|A-Hdr: val1 cont|0d 0a|"; bsize:42; sid:9907131; rev:1;)
alert http any any -> any any (msg:"req cookie excluded from http.header"; flow:established,to_server; http.header; content:"Cookie:"; sid:9907132; rev:1;)
alert http any any -> any any (msg:"req cookie buffer matches"; flow:established,to_server; http.cookie; content:"sid=123"; bsize:7; sid:9907133; rev:1;)
alert http any any -> any any (msg:"resp header_names wire order"; flow:established,to_client; http.header_names; content:"|0d 0a|z-Resp|0d 0a|Set-Cookie|0d 0a|A-Resp|0d 0a|Content-Length|0d 0a 0d 0a|"; sid:9907134; rev:1;)
alert http any any -> any any (msg:"resp set-cookie excluded from http.header"; flow:established,to_client; http.header; content:"Set-Cookie:"; sid:9907135; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: bidirectionalTCPFlow(40114, 80,
			tcpDirectionSegment{toServer: true, payload: []byte("GET / HTTP/1.1\r\nz-Custom: first\r\nCookie: sid=123\r\nA-Hdr:  val1\r\n cont\r\nZ-Custom: third\r\n\r\n")},
			tcpDirectionSegment{toServer: false, payload: []byte("HTTP/1.1 200 OK\r\nz-Resp: r1\r\nSet-Cookie: a=1\r\nA-Resp: r2\r\nContent-Length: 2\r\n\r\nok")},
		),
	}
}

func tlsJA3GreaseAndConnectCase() Case {
	sniHost := []byte("tunneled.example.test")
	sniExt := make([]byte, 9+len(sniHost))
	binary.BigEndian.PutUint16(sniExt[0:2], 0)
	binary.BigEndian.PutUint16(sniExt[2:4], uint16(5+len(sniHost)))
	binary.BigEndian.PutUint16(sniExt[4:6], uint16(3+len(sniHost)))
	sniExt[6] = 0
	binary.BigEndian.PutUint16(sniExt[7:9], uint16(len(sniHost)))
	copy(sniExt[9:], sniHost)

	greaseExt := []byte{0x1a, 0x1a, 0x00, 0x00}
	groupsExt := []byte{0x00, 0x0a, 0x00, 0x06, 0x00, 0x04, 0x2a, 0x2a, 0x00, 0x1d}
	pfExt := []byte{0x00, 0x0b, 0x00, 0x02, 0x01, 0x00}
	exts := append(append(append(append([]byte(nil), greaseExt...), sniExt...), groupsExt...), pfExt...)

	chBody := make([]byte, 2+32+1+2+4+2+2+len(exts))
	binary.BigEndian.PutUint16(chBody[0:2], 0x0303)
	for i := 2; i < 34; i++ {
		chBody[i] = 0x11
	}
	chBody[34] = 0
	binary.BigEndian.PutUint16(chBody[35:37], 4)
	binary.BigEndian.PutUint16(chBody[37:39], 0x0a0a)
	binary.BigEndian.PutUint16(chBody[39:41], 0x1301)
	chBody[41] = 1
	chBody[42] = 0
	binary.BigEndian.PutUint16(chBody[43:45], uint16(len(exts)))
	copy(chBody[45:], exts)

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

	return Case{
		Name:        "tls-ja3-grease-and-connect-tunnel",
		Description: "TLS ClientHello inside HTTP CONNECT 200 tunnel exposes SNI and strips RFC 8701 GREASE values from ja3.string and ja3.hash",
		Rules: `alert tls any any -> any any (msg:"tunneled sni"; flow:established,to_server; tls.sni; content:"tunneled.example.test"; bsize:21; sid:9907140; rev:1;)
alert tls any any -> any any (msg:"ja3 grease stripped string"; flow:established,to_server; ja3.string; content:"771,4865,0-10-11,29,0"; bsize:21; sid:9907141; rev:1;)
alert tls any any -> any any (msg:"ja3 grease stripped hash"; flow:established,to_server; ja3.hash; content:"0a7c04e829b4df23863cb5b4875156ed"; bsize:32; sid:9907142; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: bidirectionalTCPFlow(40115, 8080,
			tcpDirectionSegment{toServer: true, payload: []byte("CONNECT tunneled.example.test:443 HTTP/1.1\r\nHost: tunneled.example.test:443\r\n\r\n")},
			tcpDirectionSegment{toServer: false, payload: []byte("HTTP/1.1 200 Connection established\r\n\r\n")},
			tcpDirectionSegment{toServer: true, payload: rec},
		),
	}
}

func makeH2Frame(ftype, flags byte, streamID uint32, payload []byte) []byte {
	l := len(payload)
	out := make([]byte, 9+l)
	out[0], out[1], out[2] = byte(l>>16), byte(l>>8), byte(l)
	out[3] = ftype
	out[4] = flags
	binary.BigEndian.PutUint32(out[5:9], streamID&0x7fffffff)
	copy(out[9:], payload)
	return out
}

func encodeHPACKHeaders(fields ...[2]string) []byte {
	var buf bytes.Buffer
	enc := hpack.NewEncoder(&buf)
	for _, kv := range fields {
		_ = enc.WriteField(hpack.HeaderField{Name: kv[0], Value: kv[1]})
	}
	return buf.Bytes()
}

func http2HPACKStickyBuffersCase() Case {
	reqHdr := encodeHPACKHeaders(
		[2]string{":method", "POST"},
		[2]string{":scheme", "http"},
		[2]string{":authority", "api.example.test:8080"},
		[2]string{":path", "/v2/%69tems?a=1"},
		[2]string{"user-agent", "h2probe/1.0"},
		[2]string{"x-custom", "val1"},
	)
	respHdr := encodeHPACKHeaders(
		[2]string{":status", "201"},
		[2]string{"content-type", "text/plain"},
		[2]string{"x-resp", "rval"},
	)
	var cli bytes.Buffer
	cli.WriteString("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n")
	cli.Write(makeH2Frame(4, 0, 0, nil))
	cli.Write(makeH2Frame(1, 0x04, 1, reqHdr))
	cli.Write(makeH2Frame(0, 0x01, 1, []byte("reqbody")))

	var srv bytes.Buffer
	srv.Write(makeH2Frame(4, 0, 0, nil))
	srv.Write(makeH2Frame(1, 0x04, 1, respHdr))
	srv.Write(makeH2Frame(0, 0x01, 1, []byte("respbody")))

	return Case{
		Name:        "http2-hpack-sticky-buffers",
		Description: "Plaintext HTTP/2 (h2c) decodes HPACK request/response headers and DATA into http.* sticky buffers matching Suricata 8",
		Rules: `alert http any any -> any any (msg:"h2 method"; flow:established,to_server; http.method; content:"POST"; bsize:4; sid:9907150; rev:1;)
alert http any any -> any any (msg:"h2 uri"; flow:established,to_server; http.uri; content:"/v2/%69tems?a=1"; bsize:15; sid:9907151; rev:1;)
alert http any any -> any any (msg:"h2 host"; flow:established,to_server; http.host; content:"api.example.test"; bsize:16; sid:9907152; rev:1;)
alert http any any -> any any (msg:"h2 host raw"; flow:established,to_server; http.host.raw; content:"api.example.test:8080"; bsize:21; sid:9907153; rev:1;)
alert http any any -> any any (msg:"h2 ua"; flow:established,to_server; http.user_agent; content:"h2probe/1.0"; bsize:11; sid:9907154; rev:1;)
alert http any any -> any any (msg:"h2 proto"; flow:established,to_server; http.protocol; content:"HTTP/2"; bsize:6; sid:9907155; rev:1;)
alert http any any -> any any (msg:"h2 header"; flow:established,to_server; http.header; content:"x-custom: val1"; sid:9907156; rev:1;)
alert http any any -> any any (msg:"h2 header_names"; flow:established,to_server; http.header_names; content:"|0d 0a|:method|0d 0a|:scheme|0d 0a|:authority|0d 0a|:path|0d 0a|user-agent|0d 0a|x-custom|0d 0a 0d 0a|"; bsize:63; sid:9907157; rev:1;)
alert http any any -> any any (msg:"h2 req body"; flow:established,to_server; http.request_body; content:"reqbody"; bsize:7; sid:9907158; rev:1;)
alert http any any -> any any (msg:"h2 stat code"; flow:established,to_client; http.stat_code; content:"201"; bsize:3; sid:9907159; rev:1;)
alert http any any -> any any (msg:"h2 resp body"; flow:established,to_client; http.response_body; content:"respbody"; bsize:8; sid:9907160; rev:1;)
alert http any any -> any any (msg:"h2 file data"; flow:established,to_client; file.data; content:"respbody"; bsize:8; sid:9907161; rev:1;)
alert http any any -> any any (msg:"h2 negative"; flow:established,to_server; http.uri; content:"/missing"; sid:9907162; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: bidirectionalTCPFlow(40116, 8080,
			tcpDirectionSegment{toServer: true, payload: cli.Bytes()},
			tcpDirectionSegment{toServer: false, payload: srv.Bytes()},
		),
	}
}

func makeSelfSignedCertDER(cn string, notBefore, notAfter time.Time) []byte {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn},
		Issuer:       pkix.Name{CommonName: cn},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	return der
}

func makeTLSHelloAndCertFlow(clientPort uint16, certs ...[]byte) TCPFlow {
	chBody := []byte{
		0x03, 0x03,
		1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1,
		0x00,
		0x00, 0x02, 0x00, 0x2f,
		0x01, 0x00,
		0x00, 0x00,
	}
	chHS := append([]byte{1, byte(len(chBody) >> 16), byte(len(chBody) >> 8), byte(len(chBody))}, chBody...)
	chRec := append([]byte{22, 0x03, 0x03, byte(len(chHS) >> 8), byte(len(chHS))}, chHS...)

	shBody := []byte{
		0x03, 0x03,
		2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2,
		0x00,
		0x00, 0x2f,
		0x00,
	}
	shHS := append([]byte{2, byte(len(shBody) >> 16), byte(len(shBody) >> 8), byte(len(shBody))}, shBody...)

	var certEntries bytes.Buffer
	for _, der := range certs {
		certEntries.Write([]byte{byte(len(der) >> 16), byte(len(der) >> 8), byte(len(der))})
		certEntries.Write(der)
	}
	certBody := make([]byte, 3+certEntries.Len())
	el := certEntries.Len()
	certBody[0], certBody[1], certBody[2] = byte(el>>16), byte(el>>8), byte(el)
	copy(certBody[3:], certEntries.Bytes())
	certHS := append([]byte{11, byte(len(certBody) >> 16), byte(len(certBody) >> 8), byte(len(certBody))}, certBody...)

	shRecPayload := append(shHS, certHS...)
	shDone := []byte{14, 0, 0, 0}
	shRecPayload = append(shRecPayload, shDone...)
	shRec := append([]byte{22, 0x03, 0x03, byte(len(shRecPayload) >> 8), byte(len(shRecPayload))}, shRecPayload...)

	return bidirectionalTCPFlow(clientPort, 443,
		tcpDirectionSegment{toServer: true, payload: chRec},
		tcpDirectionSegment{toServer: false, payload: shRec},
	)
}

func tlsCertValidityAndChainLenCase() Case {
	// WritePCAP writes packet timestamps starting at 2026-11-10T00:00:00Z.
	expCert := makeSelfSignedCertDER("expired.example.test",
		time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.November, 5, 0, 0, 0, 0, time.UTC))
	valLeaf := makeSelfSignedCertDER("valid.example.test",
		time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC))
	valCA := makeSelfSignedCertDER("ca.example.test",
		time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC))

	return Case{
		Name:        "tls-cert-validity-and-chain-len",
		Description: "tls_cert_expired, tls_cert_valid, and tls.cert_chain_len match certificate timestamps and chain length",
		Rules: `alert tls any any -> any any (msg:"expired cert chain 1"; flow:established,to_client; tls_cert_expired; tls.cert_chain_len:1; sid:9907170; rev:1;)
alert tls any any -> any any (msg:"valid cert chain 2"; flow:established,to_client; tls_cert_valid; tls.cert_chain_len:2; sid:9907171; rev:1;)
alert tls any any -> any any (msg:"chain >2 absent"; flow:established,to_client; tls.cert_chain_len:>2; sid:9907172; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: multiTraffic{
			makeTLSHelloAndCertFlow(40117, expCert),
			makeTLSHelloAndCertFlow(40118, valLeaf, valCA),
		},
	}
}

func flowMetricsPktsBytesAgeCase() Case {
	return Case{
		Name:        "flow-metrics-pkts-bytes-age",
		Description: "flow.pkts, flow.bytes, and flow.age evaluate per-direction packet/wire-byte counters and flow duration",
		Rules: `alert tcp any any -> any 8081 (msg:"exact toserver pkts and bytes at PSH"; flow:established,to_server; content:"HELLO"; flow.pkts:toserver,3; flow.bytes:toserver,180; flow.age:0; sid:9907180; rev:1;)
alert tcp any any -> any 8081 (msg:"toserver pkts wrong"; flow:established,to_server; content:"HELLO"; flow.pkts:toserver,4; sid:9907181; rev:1;)
alert tcp any any -> any 8081 (msg:"flow age too high"; flow:established,to_server; content:"HELLO"; flow.age:>5; sid:9907182; rev:1;)
alert tcp any any -> any 8081 (msg:"toserver unpadded bytes wrong"; flow:established,to_server; content:"HELLO"; flow.bytes:toserver,167; sid:9907183; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: NewTCPFlow(40119, 8081, []byte("HELLO")),
	}
}

func ipv6TCPFrame(srcPort, dstPort uint16, payload []byte) ([]byte, error) {
	eth := &layers.Ethernet{
		SrcMAC:       net.HardwareAddr{0x02, 0, 0, 0, 0, 1},
		DstMAC:       net.HardwareAddr{0x02, 0, 0, 0, 0, 2},
		EthernetType: layers.EthernetTypeIPv6,
	}
	ip6 := &layers.IPv6{
		Version:    6,
		HopLimit:   64,
		NextHeader: layers.IPProtocolTCP,
		SrcIP:      net.ParseIP("2001:db8::1"),
		DstIP:      net.ParseIP("2001:db8::2"),
	}
	tcp := &layers.TCP{
		SrcPort: layers.TCPPort(srcPort),
		DstPort: layers.TCPPort(dstPort),
		Seq:     1001,
		Ack:     9001,
		ACK:     true,
		PSH:     true,
		Window:  64240,
	}
	if err := tcp.SetNetworkLayerForChecksum(ip6); err != nil {
		return nil, err
	}
	buf := gopacket.NewSerializeBuffer()
	opts := gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}
	if err := gopacket.SerializeLayers(buf, opts, eth, ip6, tcp, gopacket.Payload(payload)); err != nil {
		return nil, err
	}
	return append([]byte(nil), buf.Bytes()...), nil
}

type rawFramesTraffic [][]byte

func (r rawFramesTraffic) Frames() ([][]byte, error) {
	return r, nil
}

func thresholdBackoffAndIPv46AndSMTPCase() Case {
	// 1. 10 packets triggering threshold: type backoff, track by_flow, count 1, multiplier 2 -> packets 1,2,4,8 (4 alerts).
	backoffPayloads := make([][]byte, 10)
	for i := range backoffPayloads {
		backoffPayloads[i] = []byte("BACKOFF-PKT")
	}

	// 2. SMTP session with multipart base64 attachment containing "MIME-SECRET-PAYLOAD".
	b64 := base64.StdEncoding.EncodeToString([]byte("header-info: MIME-SECRET-PAYLOAD\n"))
	mimeMsg := "From: <a@test>\r\nTo: <b@test>\r\nSubject: test\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"bnd42\"\r\n\r\n" +
		"--bnd42\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"secret.bin\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		b64 + "\r\n--bnd42--\r\n.\r\n"
	smtpFlow := bidirectionalTCPFlow(40121, 25,
		tcpDirectionSegment{toServer: false, payload: []byte("220 mail.test ESMTP\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("EHLO client.test\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("250 mail.test\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("MAIL FROM:<a@test>\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("250 OK\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("RCPT TO:<b@test>\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("250 OK\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("DATA\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("354 End data with <CR><LF>.<CR><LF>\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte(mimeMsg)},
		tcpDirectionSegment{toServer: false, payload: []byte("250 Queued\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("QUIT\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("221 Bye\r\n")},
	)

	// 3. One IPv4 packet and one IPv6 packet carrying "IPVER-MARKER".
	ip6Frame, _ := ipv6TCPFrame(40122, 8099, []byte("IPVER-MARKER"))
	ip4Flow := NewTCPFlow(40123, 8099, []byte("IPVER-MARKER"))

	return Case{
		Name:        "backoff-ipv4-ipv6-smtp-mime",
		Description: "threshold type backoff by_flow, ipv4/ipv6 protocol gates, and SMTP MIME base64 file.data",
		Rules: `alert tcp-pkt any any -> any 8082 (msg:"backoff flow"; flow:established,to_server; content:"BACKOFF-PKT"; threshold:type backoff, track by_flow, count 1, multiplier 2; sid:9907190; rev:1;)
alert smtp any any -> any 25 (msg:"smtp mime b64"; flow:established,to_server; file.data; content:"MIME-SECRET-PAYLOAD"; sid:9907195; rev:1;)
alert ipv6 any any -> any any (msg:"ipv6 marker"; content:"IPVER-MARKER"; sid:9907200; rev:1;)
alert ipv4 any any -> any any (msg:"ipv4 marker"; content:"IPVER-MARKER"; sid:9907201; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: multiTraffic{
			NewTCPFlow(40120, 8082, backoffPayloads...),
			smtpFlow,
			rawFramesTraffic{ip6Frame},
			ip4Flow,
		},
	}
}

func auditSyntaxAndProtocolSemanticsCase() Case {
	return Case{
		Name:        "audit-sv-syntax-and-semantics",
		Description: "no-flow HTTP spaces/negated empty User-Agent, multi app-layer-protocol negation, compact pipe hex, ORed flowbits, endswith distance/within, and base64_data initial within",
		Rules: `alert http any any -> any any (msg:"raw uri spaces"; http.uri; content:"/raw space"; sid:9907210; rev:1;)
alert http any any -> any any (msg:"space neg empty ua"; http.user_agent; content: !"u"; sid:9907211; rev:1;)
alert tcp any any -> any 8083 (msg:"multi app neg + compact hex"; flow:to_server; app-layer-protocol:!http; app-layer-protocol:!tls; content:"|43555354|"; sid:9907212; rev:1;)
alert tcp any any -> any 8084 (msg:"ored isnotset clear"; content:"ZERO"; flowbits:isnotset,fb_a|fb_b; sid:9907215; rev:1;)
alert tcp any any -> any 8084 (msg:"set fb_a"; content:"ONE"; flowbits:set,fb_a; noalert; sid:9907213; rev:1;)
alert tcp any any -> any 8084 (msg:"ored isset"; content:"TWO"; flowbits:isset,fb_b|fb_a; sid:9907214; rev:1;)
alert tcp any any -> any 8084 (msg:"ored isnotset partial"; content:"TWO"; flowbits:isnotset,fb_a|fb_b; sid:9907216; rev:1;)
alert tcp any any -> any 8084 (msg:"set fb_b"; content:"THREE"; flowbits:set,fb_b; noalert; sid:9907217; rev:1;)
alert tcp any any -> any 8085 (msg:"endswith distance within"; content:"yYYYYYYYYYYYYYYYY"; distance:9; within:29; endswith; sid:9907218; rev:1;)
alert http any any -> any any (msg:"base64 initial within"; flow:established,to_server; http.request_body; base64_decode:bytes 16; base64_data; content:"|ff 01|"; within:2; sid:9907219; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: multiTraffic{
			NewTCPFlow(40124, 80, []byte("POST /raw space/path HTTP/1.1\r\nHost: ex.test\r\nUser-Agent:\r\nContent-Length: 4\r\n\r\n/wEA")),
			NewTCPFlow(40125, 80, []byte("POST /ok HTTP/1.1\r\nHost: ex.test\r\nContent-Length: 8\r\n\r\nAAA//wEA")),
			NewTCPFlow(40126, 8083, []byte("SSH-2.0-OpenSSH_9.0_CUST\r\n")),
			NewTCPFlow(40130, 8083, []byte("GET /CUST HTTP/1.1\r\nHost: ex.test\r\n\r\n")),
			bidirectionalTCPFlow(40127, 8084,
				tcpDirectionSegment{toServer: true, payload: []byte("ZERO")},
				tcpDirectionSegment{toServer: false, payload: []byte("Z-ACK")},
				tcpDirectionSegment{toServer: true, payload: []byte("ONE")},
				tcpDirectionSegment{toServer: false, payload: []byte("O-ACK")},
				tcpDirectionSegment{toServer: true, payload: []byte("TWO")},
				tcpDirectionSegment{toServer: false, payload: []byte("T-ACK")},
				tcpDirectionSegment{toServer: true, payload: []byte("THREE")},
			),
			NewTCPFlow(40128, 8085, []byte("xxxxxxxxxxxxxxxxxyYYYYYYYYYYYYYYYY")),
			NewTCPFlow(40129, 8085, []byte("xxxxxxxxxxxxxxxxxXXXXXyYYYYYYYYYYYYYYYY")),
		},
	}
}

func auditPrecisionRound2Case() Case {
	extPay := make([]byte, 32)
	copy(extPay[0:8], []byte{60, 0, 1, 4, 0, 0, 0, 0})
	copy(extPay[8:16], []byte{43, 0, 1, 4, 0, 0, 0, 0})
	copy(extPay[16:24], []byte{17, 0, 0, 0, 0, 0, 0, 0})
	binary.BigEndian.PutUint16(extPay[24:26], 5353)
	binary.BigEndian.PutUint16(extPay[26:28], 5354)
	binary.BigEndian.PutUint16(extPay[28:30], 8)
	eth := &layers.Ethernet{
		SrcMAC:       net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x01},
		DstMAC:       net.HardwareAddr{0x02, 0x00, 0x00, 0x00, 0x00, 0x02},
		EthernetType: layers.EthernetTypeIPv6,
	}
	ip6 := &layers.IPv6{
		Version:    6,
		NextHeader: layers.IPProtocolIPv6HopByHop,
		HopLimit:   64,
		Length:     uint16(len(extPay)),
		SrcIP:      net.ParseIP("2001:db8::10"),
		DstIP:      net.ParseIP("2001:db8::20"),
	}
	sbuf := gopacket.NewSerializeBuffer()
	_ = gopacket.SerializeLayers(sbuf, gopacket.SerializeOptions{}, eth, ip6, gopacket.Payload(extPay))
	ip6Frame := append([]byte(nil), sbuf.Bytes()...)

	zipHdr := append([]byte{0x50, 0x4b, 0x03, 0x04, 0x14, 0x00, 0x00, 0x00}, []byte("Instructions.pdf.exe")...)
	b64Attach := base64.StdEncoding.EncodeToString(zipHdr)
	mimeMsg := "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"bnd99\"\r\n\r\n" +
		"--bnd99\r\nContent-Type: text/plain\r\nContent-Disposition: inline\r\n\r\nInline email body.\r\n\r\n" +
		"--bnd99\r\nContent-Disposition: attachment; filename=\"Instructions.zip\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		b64Attach + "\r\n--bnd99--\r\n.\r\n"
	smtpFlow := bidirectionalTCPFlow(40135, 25,
		tcpDirectionSegment{toServer: false, payload: []byte("220 mail.test ESMTP\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("EHLO client.test\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("250 mail.test\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("MAIL FROM:<a@test>\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("250 OK\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("RCPT TO:<b@test>\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("250 OK\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte("DATA\r\n")},
		tcpDirectionSegment{toServer: false, payload: []byte("354 End data with <CR><LF>.<CR><LF>\r\n")},
		tcpDirectionSegment{toServer: true, payload: []byte(mimeMsg)},
		tcpDirectionSegment{toServer: false, payload: []byte("250 Queued\r\n")},
	)

	return Case{
		Name:        "audit-precision-round2",
		Description: "NTLM HTTP auth unrecognized, IPv6 extension header chain in ipv6.hdr, and SMTP multipart attachment file_data on alert tcp",
		Rules: `alert http any any -> any any (msg:"ntlm auth unrecognized"; flow:established,to_server; app-layer-event:http.request_auth_unrecognized; sid:9907220; rev:1;)
alert ip any any -> any any (msg:"ipv6 ext hdr"; ipv6.hdr; content:"|11 00 00 00 00 00 00 00|"; offset:40; endswith; sid:9907221; rev:1;)
alert tcp any any -> any 25 (msg:"smtp tcp file_data"; flow:established,to_server; content:"Content-Disposition|3a| attachment|3b|"; nocase; content:".zip|22|"; nocase; within:128; file_data; content:".pdf.exe"; within:64; sid:9907222; rev:1;)`,
		Engines: []Engine{EngineYaklang, EngineSuricata},
		Traffic: multiTraffic{
			NewTCPFlow(40133, 80, []byte("PROPFIND /webdav HTTP/1.1\r\nHost: ex.test\r\nAuthorization: NTLM TlRMTVNT\r\n\r\n")),
			NewTCPFlow(40134, 80, []byte("GET /ok HTTP/1.1\r\nHost: ex.test\r\nAuthorization: Bearer tok\r\n\r\n")),
			rawFramesTraffic{ip6Frame},
			smtpFlow,
		},
	}
}
