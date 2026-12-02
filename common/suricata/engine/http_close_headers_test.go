package engine

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/pcapx/pcaputil"
	"github.com/yaklang/yaklang/common/suricata/rule"
	"github.com/yaklang/yaklang/common/suricata/state"
)

func TestStatefulEngineHTTPCloseTruncatedHeaders(t *testing.T) {
	rules, err := rule.ParseStrictRule(`alert http any any -> any any (msg:"'ng1nx' Server header found"; flow: established, from_server; content: "ng1nx"; nocase; http_header; classtype: attempted-admin; sid: 1; rev: 1; )`)
	require.NoError(t, err)

	var mu sync.Mutex
	var alerts []Alert
	eng, err := NewStatefulEngine(rules, Config{
		State: state.DefaultConfig(),
		OnAlert: func(alert Alert) {
			mu.Lock()
			alerts = append(alerts, alert)
			mu.Unlock()
		},
	})
	require.NoError(t, err)
	defer eng.Close()

	adapter, err := NewPcapAdapter(128, func(event InspectionEvent) { eng.Handle(event) })
	require.NoError(t, err)
	analyzer, err := pcaputil.NewPacketAnalyzer(adapter.Options()...)
	require.NoError(t, err)

	base := time.Unix(1700200000, 0)
	cSeq, sSeq := uint32(1000), uint32(2000)
	feedTCP(t, analyzer, base, 52398, 80, cSeq, 0, "syn", nil)
	feedTCP(t, analyzer, base.Add(time.Millisecond), 80, 52398, sSeq, cSeq+1, "syn,ack", nil)
	cSeq++
	sSeq++
	feedTCP(t, analyzer, base.Add(2*time.Millisecond), 52398, 80, cSeq, sSeq, "ack", nil)

	req := []byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	feedTCP(t, analyzer, base.Add(3*time.Millisecond), 52398, 80, cSeq, sSeq, "ack,psh", req)
	cSeq += uint32(len(req))
	feedTCP(t, analyzer, base.Add(4*time.Millisecond), 80, 52398, sSeq, cSeq, "ack", nil)

	resp := []byte("HTTP/1.0 200 OK\r\nServer:ng1nx\r\n")
	feedTCP(t, analyzer, base.Add(5*time.Millisecond), 80, 52398, sSeq, cSeq, "ack,psh", resp)
	sSeq += uint32(len(resp))
	feedTCP(t, analyzer, base.Add(6*time.Millisecond), 80, 52398, sSeq, cSeq, "fin,ack", nil)
	sSeq++
	feedTCP(t, analyzer, base.Add(7*time.Millisecond), 52398, 80, cSeq, sSeq, "ack", nil)
	feedTCP(t, analyzer, base.Add(8*time.Millisecond), 52398, 80, cSeq, sSeq, "fin,ack", nil)
	cSeq++
	feedTCP(t, analyzer, base.Add(9*time.Millisecond), 80, 52398, sSeq, cSeq, "ack", nil)

	require.NoError(t, analyzer.Close())

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, alerts, 1)
	require.Equal(t, 1, alerts[0].Rule.Sid)
}
