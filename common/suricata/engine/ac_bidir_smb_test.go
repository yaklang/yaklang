package engine

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/gopacket/gopacket/layers"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/suricata/rule"
	"github.com/yaklang/yaklang/common/suricata/state"
)

func TestRawByteACHybridDenseCSRAndDictFail(t *testing.T) {
	// Include enough distinct patterns branching at state 0 and at state 1
	// ("a*") to exercise both dense state encoding (>= denseFanoutMin) and
	// sparse CSR edges + nested dictFail outputs.
	b := newRawByteACBuilder()
	b.add([]byte("ab"), false, 0)
	b.add([]byte("abcd"), false, 1)
	b.add([]byte("bc"), false, 2)
	b.add([]byte("CaSe"), true, 3)
	b.add([]byte{0xff, 0x00, 0xfe, 0x01}, false, 4)
	planN := 5
	for i := byte('d'); i < byte('d'+16); i++ {
		b.add([]byte{'a', i, 'z'}, false, planN)
		planN++
		b.add([]byte{i, 'x', 'y'}, false, planN)
		planN++
	}
	ac := b.build()
	require.NotNil(t, ac)

	collector := &candidateCollector{seen: make([]uint32, planN)}
	collector.reset(planN)
	hay := append([]byte("zzabcd__cAsE__axz__dyZ__jxy__"), []byte{0xff, 0x00, 0xfe, 0x01, 'a', 'b'}...)
	ac.scan(hay, collector)
	hits := collector.sorted()
	require.Contains(t, hits, 0) // ab
	require.Contains(t, hits, 1) // abcd
	require.Contains(t, hits, 2) // bc via dictFail
	require.Contains(t, hits, 3) // CaSe caseless
	require.Contains(t, hits, 4) // binary sequence
	countOf0 := 0
	for _, h := range hits {
		if h == 0 {
			countOf0++
		}
	}
	require.Equal(t, 1, countOf0, "rawByteAC scan must emit each pattern id at most once per scan")
}

func TestTCPMissingLiteralDeltaGate(t *testing.T) {
	ruleText := `alert tcp any any -> any any (msg:"Two-part large stream"; flow:established,to_server; content:"ALPHA_HEAD"; content:"OMEGA_TAIL"; sid:950001; rev:1;)`
	rules, err := rule.ParseStrictRule(ruleText)
	require.NoError(t, err)

	for _, disablePrefilter := range []bool{false, true} {
		eng, err := NewStatefulEngine(rules, Config{
			Epoch:            101,
			State:            state.DefaultConfig(),
			DisablePrefilter: disablePrefilter,
		})
		require.NoError(t, err)

		fc := FlowSnapshot{
			Key:        FlowKey{Generation: 500},
			First:      Endpoint{Address: netip.MustParseAddr("192.0.2.10"), Port: 41111},
			Second:     Endpoint{Address: netip.MustParseAddr("198.51.100.20"), Port: 9000},
			IPv4:       true,
			IPProtocol: uint8(layers.IPProtocolTCP),
		}
		now := time.Unix(1700060000, 0)
		eng.Handle(InspectionEvent{View: ViewFlowCreated, Timestamp: now, Flow: fc})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fc, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "192.0.2.10", "198.51.100.20", 41111, 9000, 1, 0, true, false, false, nil)})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fc, Direction: 1, Packet: buildPrefilterTestTCPPacket(t, "198.51.100.20", "192.0.2.10", 9000, 41111, 10, 2, true, true, false, nil)})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fc, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "192.0.2.10", "198.51.100.20", 41111, 9000, 2, 11, false, true, false, nil)})

		// Chunk 1 (>=64 KiB): matches ALPHA_HEAD at start, missing OMEGA_TAIL.
		chunk1 := bytes.Repeat([]byte("A"), 65<<10)
		copy(chunk1, "ALPHA_HEAD")
		pkt := buildPrefilterTestTCPPacket(t, "192.0.2.10", "198.51.100.20", 41111, 9000, 2, 11, false, true, true, []byte("ALPHA_HEAD"))
		res1 := eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 0, Packet: pkt, Payload: chunk1})
		require.Empty(t, res1.Alerts)

		// Chunk 2: filler that still misses OMEGA_TAIL; should be skipped by O(delta) gate.
		chunk2 := append(bytes.Repeat([]byte("B"), 8192), []byte("OMEGA_")...)
		res2 := eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 0, Packet: pkt, Payload: chunk2})
		require.Empty(t, res2.Alerts)

		// Chunk 3: completes OMEGA_TAIL across the chunk boundary.
		chunk3 := []byte("TAIL_END")
		res3 := eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 0, Packet: pkt, Payload: chunk3})
		require.Len(t, res3.Alerts, 1)
		require.Equal(t, 950001, res3.Alerts[0].Rule.Sid)

		_ = eng.Close()
	}
}

func TestTransactionalHTTPAndTLSWithAsyncResponsesAndEvents(t *testing.T) {
	ruleText := `
alert http any any => any any (msg:"TX HTTP uri+stat+dir"; http.uri; content:"/download"; http.stat_code; content:"200"; http.connection: to_client; content:"eep"; file.data: to_client; content:"PayloadBody"; filesize: to_client, >10; sid:950101; rev:1;)
alert http any any => any any (msg:"TX HTTP wrong filesize"; http.uri; content:"/download"; filesize: to_client, <5; sid:950102; rev:1;)
alert http any any -> any any (msg:"Async People"; file.data; content:"People"; sid:950103; rev:1;)
alert tls any any => any any (msg:"TX TLS SNI+Random"; tls.sni; content:"tx.example.test"; tls.random; content:"DOWNGRD|00|"; offset:24; depth:8; sid:950104; rev:1;)
alert http any any -> any any (msg:"HTTP anomaly event"; app-layer-event:http.request_header_repetition; sid:950105; rev:1;)
`
	rules, err := rule.ParseStrictRule(ruleText)
	require.NoError(t, err)

	runAll := func(disablePrefilter bool) map[int]int {
		eng, err := NewStatefulEngine(rules, Config{
			Epoch:            102,
			State:            state.DefaultConfig(),
			DisablePrefilter: disablePrefilter,
		})
		require.NoError(t, err)
		defer eng.Close()

		counts := make(map[int]int)
		collect := func(res Result) {
			for _, a := range res.Alerts {
				if a.Rule != nil {
					counts[a.Rule.Sid]++
				}
			}
		}

		now := time.Unix(1700070000, 0)
		// 1. Transactional HTTP + HTTP-async leading LF between responses + duplicate Host header event.
		fcHTTP := FlowSnapshot{
			Key:        FlowKey{Generation: 601},
			First:      Endpoint{Address: netip.MustParseAddr("192.0.2.50"), Port: 51000},
			Second:     Endpoint{Address: netip.MustParseAddr("198.51.100.80"), Port: 80},
			IPv4:       true,
			IPProtocol: uint8(layers.IPProtocolTCP),
		}
		eng.Handle(InspectionEvent{View: ViewFlowCreated, Timestamp: now, Flow: fcHTTP})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fcHTTP, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "192.0.2.50", "198.51.100.80", 51000, 80, 1, 0, true, false, false, nil)})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fcHTTP, Direction: 1, Packet: buildPrefilterTestTCPPacket(t, "198.51.100.80", "192.0.2.50", 80, 51000, 10, 2, true, true, false, nil)})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fcHTTP, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "192.0.2.50", "198.51.100.80", 51000, 80, 2, 11, false, true, false, nil)})

		req1 := []byte("GET /download HTTP/1.1\r\nHost: a.example\r\nHost: b.example\r\nConnection: keep-alive\r\n\r\n")
		req2 := []byte("GET /two HTTP/1.1\r\nHost: a.example\r\n\r\n")
		pktReq := buildPrefilterTestTCPPacket(t, "192.0.2.50", "198.51.100.80", 51000, 80, 2, 11, false, true, true, req1)
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fcHTTP, Direction: 0, Packet: pktReq, Payload: append(append([]byte(nil), req1...), req2...)}))

		// Response 1 (has extra leading \n before Response 2, like http-async)
		resp1 := "HTTP/1.1 200 OK\r\nConnection: keep-alive\r\nContent-Length: 12\r\n\r\nPayloadBody!\n"
		resp2 := "HTTP/1.1 200 OK\r\nContent-Length: 6\r\n\r\nPeople"
		pktResp := buildPrefilterTestTCPPacket(t, "198.51.100.80", "192.0.2.50", 80, 51000, 11, 2+uint32(len(req1)+len(req2)), false, true, true, []byte(resp1))
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fcHTTP, Direction: 1, Packet: pktResp, Payload: []byte(resp1 + resp2)}))

		// 2. Transactional TLS pair (ClientHello + ServerHello/Cert)
		fcTLS := FlowSnapshot{
			Key:        FlowKey{Generation: 602},
			First:      Endpoint{Address: netip.MustParseAddr("192.0.2.51"), Port: 51001},
			Second:     Endpoint{Address: netip.MustParseAddr("198.51.100.44"), Port: 443},
			IPv4:       true,
			IPProtocol: uint8(layers.IPProtocolTCP),
		}
		eng.Handle(InspectionEvent{View: ViewFlowCreated, Timestamp: now, Flow: fcTLS})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fcTLS, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "192.0.2.51", "198.51.100.44", 51001, 443, 1, 0, true, false, false, nil)})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fcTLS, Direction: 1, Packet: buildPrefilterTestTCPPacket(t, "198.51.100.44", "192.0.2.51", 443, 51001, 10, 2, true, true, false, nil)})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fcTLS, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "192.0.2.51", "198.51.100.44", 51001, 443, 2, 11, false, true, false, nil)})

		ch := buildClientHello("tx.example.test")
		sh := buildPrefilterTestTLSServerHello(true)
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fcTLS, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "192.0.2.51", "198.51.100.44", 51001, 443, 2, 11, false, true, true, ch), Payload: ch}))
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fcTLS, Direction: 1, Packet: buildPrefilterTestTCPPacket(t, "198.51.100.44", "192.0.2.51", 443, 51001, 11, 2+uint32(len(ch)), false, true, true, sh), Payload: sh}))
		return counts
	}

	pref := runAll(false)
	lin := runAll(true)
	require.Equal(t, lin, pref)
	require.Equal(t, 1, pref[950101])
	require.Equal(t, 0, pref[950102])
	require.Equal(t, 1, pref[950103])
	require.Equal(t, 1, pref[950104])
	require.Equal(t, 1, pref[950105])
}

func nbssFrame(payload []byte) []byte {
	hdr := []byte{0x00, byte(len(payload) >> 16), byte(len(payload) >> 8), byte(len(payload))}
	return append(hdr, payload...)
}

func smb2Header(cmd uint16, flags, status, nextCmd uint32, msgID uint64, treeID uint32) []byte {
	h := make([]byte, 64)
	copy(h[:4], []byte{0xfe, 'S', 'M', 'B'})
	binary.LittleEndian.PutUint16(h[4:6], 64)
	binary.LittleEndian.PutUint32(h[8:12], status)
	binary.LittleEndian.PutUint16(h[12:14], cmd)
	binary.LittleEndian.PutUint32(h[16:20], flags)
	binary.LittleEndian.PutUint32(h[20:24], nextCmd)
	binary.LittleEndian.PutUint64(h[24:32], msgID)
	binary.LittleEndian.PutUint32(h[36:40], treeID)
	return h
}

func TestSMB2NamedPipeDCERPCAndFileExtraction(t *testing.T) {
	ruleText := `
alert smb any any -> any any (msg:"SMB DCERPC iface"; dcerpc.iface:12345678-1234-abcd-ef00-0123456789ab; sid:950201; rev:1;)
alert smb any any -> any any (msg:"SMB DCERPC opnum 10"; dcerpc.opnum:10; sid:950202; rev:1;)
alert smb any any -> any any (msg:"SMB File Data"; flow:established; file_data; content:"EICAR-PAYLOAD-TEST"; sid:950203; rev:1;)
alert tcp any any -> any any (msg:"SMB File Size <100"; filesize:<100; sid:950204; rev:1;)
alert tcp any any -> any any (msg:"SMB File Size >500"; filesize:>500; sid:950205; rev:1;)
`
	rules, err := rule.ParseStrictRule(ruleText)
	require.NoError(t, err)

	run := func(disablePrefilter bool) map[int]int {
		eng, err := NewStatefulEngine(rules, Config{
			Epoch:            103,
			State:            state.DefaultConfig(),
			DisablePrefilter: disablePrefilter,
		})
		require.NoError(t, err)
		defer eng.Close()

		counts := make(map[int]int)
		collect := func(res Result) {
			for _, a := range res.Alerts {
				if a.Rule != nil {
					counts[a.Rule.Sid]++
				}
			}
		}

		now := time.Unix(1700080000, 0)
		fc := FlowSnapshot{
			Key:        FlowKey{Generation: 700},
			First:      Endpoint{Address: netip.MustParseAddr("10.0.0.5"), Port: 52000},
			Second:     Endpoint{Address: netip.MustParseAddr("10.0.0.6"), Port: 445},
			IPv4:       true,
			IPProtocol: uint8(layers.IPProtocolTCP),
		}
		eng.Handle(InspectionEvent{View: ViewFlowCreated, Timestamp: now, Flow: fc})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fc, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "10.0.0.5", "10.0.0.6", 52000, 445, 1, 0, true, false, false, nil)})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fc, Direction: 1, Packet: buildPrefilterTestTCPPacket(t, "10.0.0.6", "10.0.0.5", 445, 52000, 10, 2, true, true, false, nil)})
		eng.Handle(InspectionEvent{View: ViewNormalizedPacket, Timestamp: now, Flow: fc, Direction: 0, Packet: buildPrefilterTestTCPPacket(t, "10.0.0.5", "10.0.0.6", 52000, 445, 2, 11, false, true, false, nil)})

		pktC := buildPrefilterTestTCPPacket(t, "10.0.0.5", "10.0.0.6", 52000, 445, 2, 11, false, true, true, []byte{0})
		pktS := buildPrefilterTestTCPPacket(t, "10.0.0.6", "10.0.0.5", 445, 52000, 11, 2, false, true, true, []byte{0})

		// 1. Regular file CREATE -> WRITE -> CLOSE
		fileID := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
		crResp := append(smb2Header(0x0005, 1, 0, 0, 1, 1), make([]byte, 80)...)
		copy(crResp[64+64:64+80], fileID)
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 1, Packet: pktS, Payload: nbssFrame(crResp)}))

		fileBody := []byte("HELLO-EICAR-PAYLOAD-TEST-BODY")
		wrBody := make([]byte, 48+len(fileBody))
		binary.LittleEndian.PutUint16(wrBody[2:4], uint16(64+48))
		binary.LittleEndian.PutUint32(wrBody[4:8], uint32(len(fileBody)))
		copy(wrBody[16:32], fileID)
		copy(wrBody[48:], fileBody)
		wrReq := append(smb2Header(0x0009, 0, 0, 0, 2, 1), wrBody...)
		// Feed in tiny chunks (1-byte + remainder) to test segmentation tolerance too.
		nbWr := nbssFrame(wrReq)
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 0, Packet: pktC, Payload: nbWr[:1]}))
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 0, Packet: pktC, Payload: nbWr[1:]}))

		clBody := make([]byte, 24)
		copy(clBody[8:24], fileID)
		clReq := append(smb2Header(0x0006, 0, 0, 0, 3, 1), clBody...)
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 0, Packet: pktC, Payload: nbssFrame(clReq)}))

		// 2. Named pipe IPC$ TREE_CONNECT + CREATE(\pipe\spoolss) + IOCTL Bind + IOCTL Request(opnum 10) + IOCTL Response(callID 99)
		tcResp := append(smb2Header(0x0003, 1, 0, 0, 4, 9), []byte{0x10, 0x00, 0x02, 0x00}...)
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 1, Packet: pktS, Payload: nbssFrame(tcResp)}))

		// DCERPC Bind (12345678-1234-abcd-ef00-0123456789ab, ctxID 0)
		bindPDU := make([]byte, 72)
		bindPDU[0], bindPDU[1], bindPDU[2], bindPDU[3], bindPDU[4] = 5, 0, 11, 0x03, 0x10
		binary.LittleEndian.PutUint16(bindPDU[8:10], uint16(len(bindPDU)))
		binary.LittleEndian.PutUint32(bindPDU[12:16], 99)
		bindPDU[24] = 1
		binary.LittleEndian.PutUint16(bindPDU[28:30], 0)
		bindPDU[30] = 1
		// LE UUID: 12345678-1234-abcd-ef00-0123456789ab
		copy(bindPDU[32:48], []byte{0x78, 0x56, 0x34, 0x12, 0x34, 0x12, 0xcd, 0xab, 0xef, 0x00, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab})
		binary.LittleEndian.PutUint16(bindPDU[48:50], 1)

		// DCERPC Request (ctxID 0, callID 99, opnum 10)
		reqPDU := make([]byte, 28)
		reqPDU[0], reqPDU[1], reqPDU[2], reqPDU[3], reqPDU[4] = 5, 0, 0, 0x03, 0x10
		binary.LittleEndian.PutUint16(reqPDU[8:10], uint16(len(reqPDU)))
		binary.LittleEndian.PutUint32(reqPDU[12:16], 99)
		binary.LittleEndian.PutUint16(reqPDU[20:22], 0)
		binary.LittleEndian.PutUint16(reqPDU[22:24], 10)

		pipeReq := append(append([]byte(nil), bindPDU...), reqPDU...)
		ioctlReqBody := make([]byte, 56+len(pipeReq))
		binary.LittleEndian.PutUint32(ioctlReqBody[4:8], 0x0011c017)
		binary.LittleEndian.PutUint32(ioctlReqBody[24:28], uint32(64+56))
		binary.LittleEndian.PutUint32(ioctlReqBody[28:32], uint32(len(pipeReq)))
		copy(ioctlReqBody[56:], pipeReq)
		ioctlReq := append(smb2Header(0x000B, 0, 0, 0, 5, 9), ioctlReqBody...)
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 0, Packet: pktC, Payload: nbssFrame(ioctlReq)}))

		// DCERPC Response (callID 99 -> correlates opnum 10!)
		respPDU := make([]byte, 28)
		respPDU[0], respPDU[1], respPDU[2], respPDU[3], respPDU[4] = 5, 0, 2, 0x03, 0x10
		binary.LittleEndian.PutUint16(respPDU[8:10], uint16(len(respPDU)))
		binary.LittleEndian.PutUint32(respPDU[12:16], 99)
		ioctlRespBody := make([]byte, 48+len(respPDU))
		binary.LittleEndian.PutUint32(ioctlRespBody[4:8], 0x0011c017)
		binary.LittleEndian.PutUint32(ioctlRespBody[32:36], uint32(64+48))
		binary.LittleEndian.PutUint32(ioctlRespBody[36:40], uint32(len(respPDU)))
		copy(ioctlRespBody[48:], respPDU)
		ioctlResp := append(smb2Header(0x000B, 1, 0, 0, 5, 9), ioctlRespBody...)
		collect(eng.Handle(InspectionEvent{View: ViewStream, Timestamp: now, Flow: fc, Direction: 1, Packet: pktS, Payload: nbssFrame(ioctlResp)}))

		collect(eng.Handle(InspectionEvent{View: ViewFlowClosed, Timestamp: now, Flow: fc}))
		return counts
	}

	pref := run(false)
	lin := run(true)
	require.Equal(t, lin, pref)
	require.Equal(t, 2, pref[950201]) // Request + Response
	require.Equal(t, 2, pref[950202]) // Request + Response (via callID->opnum correlation)
	require.Equal(t, 1, pref[950203]) // Once per completed file
	require.Equal(t, 1, pref[950204]) // filesize:<100 once per completed file
	require.Equal(t, 0, pref[950205])
}
