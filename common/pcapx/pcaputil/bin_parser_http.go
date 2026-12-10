package pcaputil

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var errBinContext = errors.New("protocol context required")

type binHTTPState struct {
	awaitRequest                                                   bool
	awaitCharge                                                    int64
	ws                                                             *binWebSocket
	requestID                                                      uint64
	declared                                                       int64
	bodyLength                                                     int64
	omitted                                                        bool
	skipPrefix                                                     int
	skipRemaining                                                  int64
	skipPhase                                                      string
	trailerBytes                                                   int
	rawHeader                                                      []byte
	headerFields                                                   map[string]any
	wsKey, wsOffer, wsProtocols                                    string
	wsIssue                                                        string
	header, total, cursor, next, search                            int
	chunked, trailers, closeDelimited, response, tunnel, websocket bool
	method, summary                                                string
	status                                                         int
	doh, ipp                                                       bool
	responseComplete                                               bool
	requestContextMissing                                          bool
}

func (h *binHTTPState) config(bodyLimit int) map[string]any {
	// Field decoding must use the same limit as the framer, including deferred
	// events and close-delimited responses emitted during connection teardown.
	config := map[string]any{"httpBodyLimit": bodyLimit}
	if h.response {
		config["httpResponseToMethod"] = h.method
		config["httpCloseDelimited"] = h.closeDelimited
	}
	return config
}

func (f *binFlow) frameDirection(dir int, w []byte) (int, *binSpec, error) {
	if f.binding == nil {
		switch f.protocol {
		case "tls":
			if f.wcfTLS != nil {
				return f.frameWCFTLS(dir, w)
			}
		case "ipfix":
			return f.frameIPFIX(w)
		case "ldp":
			return f.frameLDP(w)
		case "bgp":
			return f.frameBGP(w)
		case "rtmp":
			return f.frameRTMP(dir, w)
		case "ajp":
			return f.frameAJP(dir, w)
		case "mms":
			return f.frameMMSISO(w)
		case "fins":
			return f.frameFINS(w)
		case "slmp":
			return f.frameSLMPTCP(w)
		case "vnc":
			return f.frameRFB(dir, w)
		case "diameter":
			return f.frameDiameter(w)
		case "openwire":
			return f.frameOpenWire(w)
		case "iec104":
			return f.frameIEC104(w)
		case "s7comm":
			return f.frameS7(w)
		case "opcua":
			return f.frameOPCUA(w)
		case "rtsp":
			return f.frameRTSP(w)
		case "stun":
			return f.frameSTUN(w)
		case "http2":
			return f.frameHTTP2(dir, w)
		case "mysql":
			return f.frameMySQL(dir, w)
		case "postgresql":
			return f.framePostgres(dir, w)
		case "ldap":
			return f.frameLDAP(w)
		case "redis":
			return f.frameRedis(w)
		case "websocket":
			return f.frameWebSocket(dir, w)
		case "mqtt":
			if f.mqtt != nil {
				return f.frameMQTT(w)
			}
		case "nats":
			return f.frameNATS(w)
		case "socks5":
			return f.frameSOCKS5(dir, w)
		case "finger", "whois", "gopher", "dict":
			return f.frameTextInternet(dir, w)
		case "mongodb":
			return f.frameMongo(w)
		case "kafka":
			return f.frameKafka(dir, w)
		case "tds":
			return f.frameTDS(w)
		case "amqp":
			return f.frameAMQP(w)
		case "smb", "smb2":
			return f.frameSMB2(w)
		case "dcerpc":
			return f.frameDCERPC(w)
		case "ssh":
			return f.frameSSH(dir, w)
		case "telnet":
			return f.frameTelnet(w)
		case "nbss":
			return f.frameNBSS(dir, w)
		case "nfs":
			return f.frameNFS(w)
		case "snmp":
			return f.frameSNMP(w)
		case "rdp":
			return f.frameRDP(w)
		case "dot":
			return f.frameDoT(w)
		case "sip":
			return f.frameSIP(dir, w)
		case "rtp":
			return f.frameRTP(w)
		case "quic":
			return f.frameQUIC(w)
		case "smtp":
			return f.frameSMTP(dir, w)
		case "imap":
			return f.frameIMAP(dir, w)
		case "pop3":
			return f.framePOP3(w)
		case "ftp":
			return f.frameFTP(w)
		case "tns":
			return f.frameTNS(w)
		case "radius":
			return f.frameRADIUS(w)
		case "dhcp":
			return f.frameDHCP(w)
		case "ntp":
			return f.frameNTP(w)
		case "coap":
			return f.frameCoAP(w)
		case "modbus":
			return f.frameModbus(w)
		case "iso8583":
			return f.frameISO8583(w)
		case "memcached":
			if f.memcached != nil {
				if err := f.reserveSession(f.memcached.sessionBytes()); err != nil {
					return 0, nil, err
				}
				n, err := memcachedFrameSize(w, f.a.budget.MaxFrameBytes, f.a.budget.MaxCollectionElements)
				return n, &binSpec{}, err
			}
		case "atg":
			if !f.atg.clientKnown {
				return 0, nil, protocolError(ErrContextRequired, "ATG inventory requires observed TCP initiator")
			}
			if err := f.reserveSession(f.atg.sessionBytes()); err != nil {
				return 0, nil, err
			}
			n, err := atgFrameSize(w, dir == f.atg.clientDir, f.a.budget.MaxFrameBytes)
			return n, &binSpec{}, err
		case "dlms-wrapper":
			n, err := wrapperFrameSize(w, min(f.a.budget.MaxFrameBytes, f.a.config.MaxMessageBytes))
			if err == nil && n > 0 {
				// Charge the complete owned event/projection before event() copies
				// raw bytes, in addition to any retained invoke context.
				err = f.reserveSession(f.wrapper.storage() + wrapperProjection(w, n) + 256)
				var typed *ProtocolError
				if errors.As(err, &typed) {
					err = typed
				}
			}
			return n, &binSpec{}, err
		case "dlms":
			if err := f.reserveSession(f.dlms.storage()); err != nil {
				return 0, nil, err
			}
			n, err := dlmsFrameSize(w, f.a.budget.MaxFrameBytes)
			return n, &binSpec{}, err
		case "genisys":
			if err := f.reserveSession(256); err != nil {
				return 0, nil, err
			}
			n, err := genisysFrameSize(w, f.a.budget.MaxFrameBytes)
			return n, &binSpec{}, err
		case "roc-plus":
			if !f.rocplus.clientKnown {
				return 0, nil, protocolError(ErrContextRequired, "ROC Plus clock requires an observed TCP initiator")
			}
			// Fixed state and one pending slot are charged before admitting a frame.
			if err := f.reserveSession(256); err != nil {
				return 0, nil, err
			}
			n, err := rocFrameSize(w, f.a.budget.MaxFrameBytes)
			return n, &binSpec{}, err
		case "doip":
			if err := f.reserveSession(f.doip.sessionBytes()); err != nil {
				f.doip.refusedWire(dir, w)
				return 0, nil, err
			}
			n, err := doipFrameSize(w, f.a.budget.MaxFrameBytes)
			if err != nil {
				f.doip.refusedWire(dir, w)
			}
			return n, &binSpec{}, err
		case "hart-ip":
			return f.frameHARTIP(w)
		case "enip":
			return f.frameENIP(w)
		case "stratum":
			return f.frameStratum(w)
		case "gearman":
			return f.frameGearman(w)
		case "beanstalkd":
			return f.frameBeanstalk(dir, w)
		case "scgi":
			return f.frameSCGI(dir, f.scgi.clientDir, w)
		case "fastcgi":
			return f.frameFastCGI(w)
		case "socks4":
			return f.frameSOCKS4(dir, w)
		case "msgpack-rpc":
			return f.frameMessagePackRPC(w)
		case "zookeeper":
			return f.frameZooKeeper(w)
		case "clickhouse":
			return f.frameClickHouse(dir, w)
		case "stomp":
			return f.frameSTOMP(dir, w)
		case "wcf":
			return f.frameWCF(dir, w)
		case "dnp3":
			return f.frameDNP3(w)
		case "c37118":
			return f.frameC37118(w)
		case "goose":
			return f.frameGOOSE(w)
		case "syslog":
			return f.frameSyslog(w)
		}
	}
	if f.protocol != "http" || f.binding != nil {
		return f.frame(w)
	}
	d := &f.directions[dir]
	h := d.http
	if h != nil && h.awaitRequest {
		if len(f.httpMethods) == 0 || !f.httpMayAwaitRequest(dir) {
			return 0, nil, nil
		}
		// Reparse the same owned bytes with the actually observed method.
		// Await state has no initialized body length or tunnel decision.
		defer f.releaseHTTPAwait(h)
		d.http, d.headerScan, h = nil, 0, nil
	}
	if h == nil {
		end := incrementalHTTPIndex(w, 0, &d.headerScan, "\r\n\r\n")
		if end < 0 {
			if len(w) > 32<<10 {
				return 0, nil, fmt.Errorf("HTTP header exceeds 32 KiB")
			}
			return 0, nil, nil
		}
		end += 4
		if end > 32<<10 {
			return 0, nil, fmt.Errorf("HTTP header exceeds 32 KiB")
		}
		lower := bytes.ToLower(w[:end])
		if bytes.Contains(lower, []byte("\r\ncontent-length:")) && bytes.Contains(lower, []byte("\r\ntransfer-encoding:")) {
			return 0, nil, fmt.Errorf("HTTP has conflicting length and transfer encoding")
		}
		h = &binHTTPState{header: end, cursor: end, summary: string(bytes.SplitN(w[:end], []byte("\r\n"), 2)[0])}
		// The complete bounded header is already available. Short messages do
		// not need the default 4 KiB buffer; long headers retain that capacity.
		r := bufio.NewReaderSize(bytes.NewReader(w[:end]), min(end, 4096))
		var length int64
		var transfer []string
		if bytes.HasPrefix(w, []byte("HTTP/")) {
			h.response = true
			if len(f.httpMethods) > 0 {
				h.method = f.httpMethods[0]
			}
			response, err := http.ReadResponse(r, &http.Request{Method: h.method})
			if err != nil {
				return 0, nil, err
			}
			if response.Proto != "HTTP/1.0" && response.Proto != "HTTP/1.1" {
				return 0, nil, fmt.Errorf("unsupported HTTP version")
			}
			h.status = response.StatusCode
			h.headerFields = map[string]any{"Protocol": response.Proto, "Status Code": response.StatusCode, "Status": response.Status, "Headers": httpHeaderFields(response.Header)}
			h.rawHeader = bytes.Clone(w[:end])
			d.http = h
			if len(f.httpMethods) == 0 {
				if f.a.config.HTTPResponseWithoutRequest {
					// The response remains independently framable when its status
					// and headers determine no-body, fixed, chunked or close-delimited
					// framing. Request-dependent semantics stay explicitly unknown.
					h.requestContextMissing = true
				} else if f.httpMayAwaitRequest(dir) {
					return 0, nil, f.awaitHTTPRequest(h)
				} else {
					return 0, nil, sessionContext("HTTP response header observed without request framing context (capture may have started midstream or lost request bytes)")
				}
			}
			// Interim responses do not complete the queued request and carry
			// no DNS message. Associate only this request's final response.
			h.ipp = h.status >= 200 && len(f.httpIPP) > 0 && f.httpIPP[0]
			h.doh = h.status >= 200 && len(f.httpDoH) > 0 && f.httpDoH[0]
			length, transfer = response.ContentLength, response.TransferEncoding
			h.websocket = h.status == 101 && httpHeaderHasToken(response.Header, "Upgrade", "websocket") && httpHeaderHasToken(response.Header, "Connection", "upgrade")
			if h.websocket {
				if len(f.httpUpgrades) == 0 || !f.httpUpgrades[0] {
					why := "observed request is not a valid WebSocket upgrade"
					if len(f.httpUpgradeIssues) > 0 {
						why += ": " + f.httpUpgradeIssues[0]
					}
					return 0, nil, sessionContext(why)
				}
				if len(f.httpWSKeys) == 0 {
					return 0, nil, sessionContext("WebSocket key missing")
				}
				sum := sha1.Sum([]byte(f.httpWSKeys[0] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
				if response.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
					return 0, nil, fmt.Errorf("WebSocket accept mismatch")
				}
				extension := response.Header.Get("Sec-WebSocket-Extensions")
				if err := validateWSDeflateOffer(f.httpWSExtensions[0], extension); err != nil {
					return 0, nil, err
				}
				h.ws, err = wsDeflate(extension, 1-dir)
				if err != nil {
					return 0, nil, err
				}
				selected, err := websocketSubprotocol(f.httpWSProtocols[0], response.Header.Values("Sec-WebSocket-Protocol"))
				if err != nil {
					return 0, nil, err
				}
				if selected == "ocpp1.6" || selected == "ocpp2.0.1" {
					h.ws.ocpp = &binOCPP{version: strings.TrimPrefix(selected, "ocpp")}
				}
			}
			h.tunnel = h.status == 101 || (h.method == "CONNECT" && h.status >= 200 && h.status < 300)
			if h.method == "HEAD" || h.status < 200 || h.status == 204 || h.status == 304 || h.tunnel {
				length, transfer = 0, nil
			}
		} else {
			request, err := http.ReadRequest(r)
			if err != nil {
				return 0, nil, err
			}
			if request.Proto != "HTTP/1.0" && request.Proto != "HTTP/1.1" {
				return 0, nil, fmt.Errorf("unsupported HTTP version")
			}
			h.method = request.Method
			h.headerFields = map[string]any{"Protocol": request.Proto, "Method": request.Method, "Request URI": request.RequestURI, "Host": request.Host, "Headers": httpHeaderFields(request.Header)}
			// Reuse the parsed header so ordinary deferred HTTP does not need
			// a second net/http parse or eager structured field decoding.
			h.ipp = ippMedia(request.Header.Get("Content-Type"))
			h.doh = dohHTTP1RequestEvidence(request.Method, request.URL.RequestURI(), request.Header.Get("Content-Type"))
			h.wsIssue = websocketRequestIssue(request)
			h.websocket = h.wsIssue == ""
			if h.websocket {
				h.wsKey = request.Header.Get("Sec-WebSocket-Key")
				key, err := base64.StdEncoding.DecodeString(h.wsKey)
				if err != nil || len(key) != 16 {
					h.websocket = false
				}
				h.wsOffer = request.Header.Get("Sec-WebSocket-Extensions")
				h.wsProtocols = strings.Join(request.Header.Values("Sec-WebSocket-Protocol"), ",")
				if !websocketProtocolOffer(h.wsProtocols) {
					h.websocket = false
					h.wsIssue = "invalid WebSocket subprotocol offer"
				}
			}
			length, transfer = request.ContentLength, request.TransferEncoding
			if len(f.httpMethods) >= 128 {
				return 0, nil, fmt.Errorf("%w: HTTP request pipeline exceeds 128 entries", errBinContext)
			}
		}
		h.chunked = len(transfer) == 1 && transfer[0] == "chunked"
		if len(transfer) > 0 && !h.chunked {
			return 0, nil, fmt.Errorf("unsupported HTTP transfer encoding")
		}
		h.closeDelimited = h.response && length < 0 && !h.chunked
		if length >= 0 && length <= int64(f.a.config.MaxMessageBytes-end) {
			h.total = end + int(length)
		}
		h.bodyLength = length
		h.declared = length
		if length >= 0 {
			if length > int64(^uint64(0)>>1)-int64(end) {
				h.declared = int64(^uint64(0) >> 1)
			} else {
				h.declared += int64(end)
			}
		}
		h.rawHeader = bytes.Clone(w[:end])
		d.http = h
		// Expect: 100-continue can produce a response before the request body.
		// Associate the method as soon as its complete header is validated.
		if !h.response {
			cost := int64(3*end + 128*(len(f.httpMethods)+1) + len(h.wsKey) + len(h.wsOffer) + len(h.wsProtocols) + len(h.method))
			for _, s := range f.httpWSKeys {
				cost += int64(len(s))
			}
			for _, s := range f.httpWSExtensions {
				cost += int64(len(s))
			}
			for _, s := range f.httpWSProtocols {
				cost += int64(len(s))
			}
			if err := f.reserveSession(cost); err != nil {
				return 0, nil, err
			}
			h.requestID = f.a.ids.Add(1)
			f.httpIDs = append(f.httpIDs, h.requestID)
			f.httpTimes = append(f.httpTimes, d.ts)
			f.httpMethods = append(f.httpMethods, h.method)
			f.httpUpgrades = append(f.httpUpgrades, h.websocket)
			f.httpUpgradeIssues = append(f.httpUpgradeIssues, h.wsIssue)
			f.httpWSKeys = append(f.httpWSKeys, h.wsKey)
			f.httpWSExtensions = append(f.httpWSExtensions, h.wsOffer)
			f.httpWSProtocols = append(f.httpWSProtocols, h.wsProtocols)
			f.httpDoH = append(f.httpDoH, h.doh)
			// Allocate the sparse IPP marker queue only after an IPP request.
			if h.ipp || len(f.httpIPP) > 0 {
				for len(f.httpIPP) < len(f.httpMethods)-1 {
					f.httpIPP = append(f.httpIPP, false)
				}
				f.httpIPP = append(f.httpIPP, h.ipp)
			}
			// Commit the observed role only after every request queue and its
			// reservation succeeded. Opposite request roles disable waiting.
			f.httpRequestDirections |= byte(1 << uint(dir))
		}
	}
	if h.declared > int64(f.a.config.MaxMessageBytes) {
		return f.a.config.MaxMessageBytes + 1, nil, nil
	}
	if h.closeDelimited {
		return 0, nil, nil
	} // A clean transport FIN or authenticated TLS sender EOF ends this body.
	if !h.chunked {
		return h.total, f.spec("http", "HTTPExact"), nil
	}
	for {
		if h.trailers {
			if len(w) < h.cursor+2 {
				return 0, nil, nil
			}
			if bytes.Equal(w[h.cursor:h.cursor+2], []byte("\r\n")) {
				return h.cursor + 2, f.spec("http", "HTTPExact"), nil
			}
			end := incrementalHTTPIndex(w, h.cursor, &h.search, "\r\n\r\n")
			if end < 0 {
				if len(w)-h.cursor > 32<<10 {
					return 0, nil, fmt.Errorf("HTTP trailers exceed limit")
				}
				return 0, nil, nil
			}
			return end + 4, f.spec("http", "HTTPExact"), nil
		}
		if h.next > 0 {
			if len(w) < h.next+2 {
				return 0, nil, nil
			}
			if !bytes.Equal(w[h.next:h.next+2], []byte("\r\n")) {
				return 0, nil, fmt.Errorf("HTTP chunk has no trailing CRLF")
			}
			h.cursor, h.next = h.next+2, 0
		}
		end := incrementalHTTPIndex(w, h.cursor, &h.search, "\r\n")
		if end < 0 {
			if len(w)-h.cursor > 4096 {
				return 0, nil, fmt.Errorf("HTTP chunk header exceeds limit")
			}
			return 0, nil, nil
		}
		line := string(w[h.cursor:end])
		sizeText, _, _ := strings.Cut(line, ";")
		size, err := strconv.ParseUint(sizeText, 16, 32)
		if err != nil {
			return 0, nil, fmt.Errorf("invalid HTTP chunk size")
		}
		h.cursor = end + 2
		if size == 0 {
			h.trailers = true
			continue
		}
		if size > uint64(max(0, f.a.config.MaxMessageBytes-h.cursor-2)) {
			h.skipRemaining = int64(size)
			return f.a.config.MaxMessageBytes + 1, nil, nil
		}
		h.next = h.cursor + int(size)
	}
}

func (f *binFlow) finishHTTP(dir int) {
	h := f.directions[dir].http
	if h.response {
		if h.status >= 200 || h.status == 101 {
			if request := f.directions[1-dir].http; request != nil && !request.response && len(f.httpIDs) > 0 && request.requestID == f.httpIDs[0] {
				request.responseComplete = true
			}
			if len(f.httpMethods) > 0 {
				f.httpMethods[0] = ""
				f.httpMethods = f.httpMethods[1:]
				f.httpIDs = f.httpIDs[1:]
				f.httpTimes = f.httpTimes[1:]
				if len(f.httpUpgrades) > 0 {
					f.httpUpgrades = f.httpUpgrades[1:]
					if len(f.httpUpgradeIssues) > 0 {
						f.httpUpgradeIssues = f.httpUpgradeIssues[1:]
					}
					f.httpWSKeys = f.httpWSKeys[1:]
					f.httpWSExtensions = f.httpWSExtensions[1:]
					f.httpWSProtocols = f.httpWSProtocols[1:]
				}
				if len(f.httpIPP) > 0 {
					f.httpIPP = f.httpIPP[1:]
				}
				if len(f.httpDoH) > 0 {
					f.httpDoH = f.httpDoH[1:]
				}
			}
		}
	}
	f.directions[dir].http = nil
	f.directions[dir].headerScan = 0
	if h.tunnel {
		f.httpRequestDirections = 0
		f.httpIDs, f.httpTimes = nil, nil
		f.httpWSKeys, f.httpWSExtensions = nil, nil
		f.httpWSProtocols = nil
	}
	if h.tunnel && h.status == 101 && h.websocket {
		client := 1 - dir
		f.protocol, f.ws = "websocket", h.ws
		if f.ws == nil {
			f.ws = &binWebSocket{client: client, phase: "frame"}
		}
		f.httpUpgrades, f.httpUpgradeIssues = nil, nil
		f.httpDoH, f.httpIPP = nil, nil
		f.binding, f.level, f.httpMethods = nil, 0, nil
		return
	}
	if h.tunnel {
		// A confirmed CONNECT/101 response is an explicit protocol boundary.
		// Re-probe the next ordered bytes once; keep the capture flow identity.
		f.protocol, f.binding, f.level = "", nil, 0
		f.httpMethods = nil
		f.httpUpgrades, f.httpUpgradeIssues = nil, nil
		f.httpDoH, f.httpIPP = nil, nil
	}
}

// Search only new bytes plus the separator overlap. Coordinates are relative to
// the current message, so buffer reallocation preserves them; finish/release
// resets the direction before a pipelined message or protocol re-probe.
func incrementalHTTPIndex(w []byte, start int, cursor *int, separator string) int {
	at := *cursor
	if at < start || at > len(w) {
		at = start
	}
	if end := bytes.Index(w[at:], []byte(separator)); end >= 0 {
		return at + end
	}
	*cursor = len(w) - len(separator) + 1
	if *cursor < start {
		*cursor = start
	}
	return -1
}

func httpHeaderHasToken(header http.Header, name, token string) bool {
	for _, value := range header.Values(name) {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

func (f *binFlow) httpEvidence(dir int, e *ProtocolEvent) {
	h := f.directions[dir].http
	if h == nil {
		return
	}
	if h.awaitRequest {
		e.Completeness = "headers"
		return // No guessed method, request ID, or message boundary.
	}
	e.Completeness = "message"
	if h.requestContextMissing {
		e.Admission = "validated-response-without-request-context"
		if e.Session == nil {
			e.Session = map[string]any{}
		}
		e.Session["Request Context Available"] = false
	}
	if !h.response {
		e.ID = h.requestID
		e.TransactionID = e.ID
		if h.doh {
			e.Session = map[string]any{"HTTP Exchange ID": h.requestID, "Exchange Complete": h.responseComplete}
		}
	} else if len(f.httpIDs) > 0 {
		e.TransactionID = f.httpIDs[0]
		e.ResponseTo = f.httpIDs[0]
		e.Session = map[string]any{"Response Latency": e.Timestamp.Sub(f.httpTimes[0]) / time.Microsecond}
		if h.doh {
			e.Session["HTTP Exchange ID"] = f.httpIDs[0]
		}
		if h.status >= 200 {
			e.Completeness = "transaction"
		}
	}
	// The framer has already admitted these headers. Keep their literal values
	// independently of connection context and the optional deferred rule tree.
	e.nativeHTTPMessage = &httpMessageEvidence{fields: cloneSession(h.headerFields), header: h.header, response: h.response, chunked: h.chunked, complete: !h.omitted, digest: sha256.Sum256(e.Raw)}
}

func websocketRequestIssue(request *http.Request) string {
	if request.Method != "GET" {
		return "request method is not GET"
	}
	if !httpHeaderHasToken(request.Header, "Upgrade", "websocket") {
		return "Upgrade header lacks websocket"
	}
	if !httpHeaderHasToken(request.Header, "Connection", "upgrade") {
		return "Connection header lacks upgrade"
	}
	if request.Header.Get("Sec-WebSocket-Version") != "13" {
		return "Sec-WebSocket-Version must be 13"
	}
	key, err := base64.StdEncoding.DecodeString(request.Header.Get("Sec-WebSocket-Key"))
	if err != nil || len(key) != 16 {
		return "Sec-WebSocket-Key must encode 16 bytes"
	}
	return ""
}
