package yaklib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/secvectag"
)

func secvecTestRequest(method, target, contentType, body string) string {
	var b strings.Builder
	b.WriteString(method)
	b.WriteByte(' ')
	b.WriteString(target)
	b.WriteString(" HTTP/1.1\r\nHost: a.com\r\n")
	if contentType != "" {
		b.WriteString("Content-Type: ")
		b.WriteString(contentType)
		b.WriteString("\r\n")
	}
	if body != "" {
		b.WriteString("Content-Length: ")
		b.WriteString(secvecTestItoa(len(body)))
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	b.WriteString(body)
	return b.String()
}

func secvecTestResponse(contentType, body string) string {
	var b strings.Builder
	b.WriteString("HTTP/1.1 200 OK\r\nContent-Type: ")
	b.WriteString(contentType)
	b.WriteString("\r\nContent-Length: ")
	b.WriteString(secvecTestItoa(len(body)))
	b.WriteString("\r\n\r\n")
	b.WriteString(body)
	return b.String()
}

func secvecTestItoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[pos:])
}

// ---------------------------------------------------------------------------
// payload analysis
// ---------------------------------------------------------------------------

func TestSecvecAnalyzePayload(t *testing.T) {
	pred, err := AnalyzePayload("1 union select username, password from users")
	require.NoError(t, err)
	require.NotNil(t, pred)
	require.True(t, pred.IsAttack, "union select payload must be flagged")
	require.Equal(t, "AtkSQLi", pred.Label)
	require.Equal(t, "CWE-89", pred.CWE)
	require.NotEmpty(t, pred.CNName)
	require.NotEmpty(t, pred.Tier)
	require.Greater(t, pred.Confidence, float32(0))
	require.NotEmpty(t, pred.ExplanationCN, "full analysis must explain the verdict")
	require.NotEmpty(t, pred.TopDrivers, "full analysis must expose TopDrivers")
	require.NotNil(t, pred.ATTACK, "high-confidence hits must be ATT&CK enriched")
	require.NotEmpty(t, pred.ATTACK.TechniqueID)

	// []byte input is accepted as well.
	pred, err = AnalyzePayload([]byte("<script>alert(document.cookie)</script>"))
	require.NoError(t, err)
	require.True(t, pred.IsAttack)
	require.Equal(t, "AtkXSS", pred.Label)

	// Clean payload must stay benign.
	pred, err = AnalyzePayload("widget")
	require.NoError(t, err)
	require.False(t, pred.IsAttack)
	require.NotNil(t, pred)
}

func TestSecvecAnalyzePayloadFast(t *testing.T) {
	pred, err := AnalyzePayloadFast("127.0.0.1;cat /etc/passwd")
	require.NoError(t, err)
	require.True(t, pred.IsAttack)
	require.Equal(t, "AtkCMDi", pred.Label)
	require.Equal(t, "CWE-78", pred.CWE)

	// Zero-allocation fast triage never builds explanations.
	pred, err = AnalyzePayloadFast("2024-01-01T00:00:00Z")
	require.NoError(t, err)
	require.False(t, pred.IsAttack)
	require.Empty(t, pred.ExplanationCN)
}

func TestSecvecAnalyzeDocument(t *testing.T) {
	prose := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit. Sed do eiusmod tempor.\n", 120)
	inject := "\npayload: 1' UNION SELECT username, password FROM users WHERE '1'='1\n"
	body := prose[:len(prose)/2] + inject + prose[len(prose)/2:]
	require.Greater(t, len(body), secvectag.MinLongDocBytes)

	rep, err := AnalyzeDocument(body)
	require.NoError(t, err)
	require.NotNil(t, rep)
	require.NotEmpty(t, rep.Findings, "the mid-document injection must be localized")

	repStrict, err := AnalyzeDocument([]byte(body), secvecOptWithProfile("strict"), secvecOptWithTopN(5))
	require.NoError(t, err)
	require.NotNil(t, repStrict)
	require.LessOrEqual(t, len(repStrict.Findings), 5)

	// Invalid options are rejected instead of silently ignored.
	_, err = AnalyzeDocument(body, secvecOptWithProfile("nope"))
	require.Error(t, err)
	_, err = AnalyzeDocument(body, secvecOptWithTopN(0))
	require.Error(t, err)
}

// ---------------------------------------------------------------------------
// embeddings & similarity
// ---------------------------------------------------------------------------

func TestSecvecEmbedAndSimilarity(t *testing.T) {
	vec64 := Embed("1 union select password from users")
	require.Len(t, vec64, 64)
	vec128 := Embed2x("1 union select password from users")
	require.Len(t, vec128, 128)

	near := Similarity("1 union select password from users", "1 union select password from admin")
	far := Similarity("1 union select password from users", "how to bake sourdough bread")
	require.Greater(t, near, far)
	require.Greater(t, near, float32(0.8))

	// A vector can be compared against a raw payload (same dimension is inferred).
	require.InDelta(t, 1.0, Similarity(vec128, "1 union select password from users"), 0.0001)
	require.InDelta(t, 1.0, Similarity(vec64, Embed("1 union select password from users")), 0.0001)

	// Yak-style numeric arrays are accepted too.
	arr := make([]interface{}, len(vec128))
	for i, f := range vec128 {
		arr[i] = float64(f)
	}
	require.InDelta(t, 1.0, Similarity(arr, "1 union select password from users"), 0.0001)
}

// ---------------------------------------------------------------------------
// HTTP analysis & tagging
// ---------------------------------------------------------------------------

func TestSecvecAnalyzeHTTP(t *testing.T) {
	req := secvecTestRequest("GET", "/api/user?id=1%20union%20select%20username,password%20from%20users--", "", "")
	resp := secvecTestResponse("application/json", `[]`)
	rep, err := AnalyzeHTTP(req, resp, secvecOptWithLatencyMs(11))
	require.NoError(t, err)
	require.NotNil(t, rep)
	require.NotEmpty(t, rep.ParamHits, "the sqli parameter must be reported")
	require.True(t, rep.TopPayload.IsAttack)
	require.Equal(t, "AtkSQLi", rep.TopPayload.Label)

	_, err = AnalyzeHTTP(req, resp, secvecOptWithLatencyMs(-1))
	require.Error(t, err)
}

func TestSecvecTagHTTP(t *testing.T) {
	req := secvecTestRequest("GET", "/api/user?id=1%20union%20select%20username,password%20from%20users--", "", "")
	resp := secvecTestResponse("application/json", `[]`)

	res, err := TagHTTP(req, resp)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.True(t, res.IsAttack)
	require.Contains(t, res.Tags, "secvec:sqli")
	require.Equal(t, "CWE-89", res.PrimaryCWE)
	require.NotContains(t, res.Tags, "secvec:CWE-89")
	require.NotContains(t, res.Tags, "secvec:T4")

	// []byte inputs.
	res, err = TagHTTP([]byte(req), []byte(resp), secvecOptWithMode("fast"))
	require.NoError(t, err)
	require.True(t, res.IsAttack)
	require.Empty(t, res.ExplainCN, "fast mode must not build explanations")

	// Full mode produces the quantized vector and MITRE attribution.
	res, err = TagHTTP(req, resp, secvecOptWithMode("full"))
	require.NoError(t, err)
	require.NotNil(t, res.SQ8Vec)
	require.Contains(t, res.ExplainCN, "MITRE ATT&CK")

	// Benign traffic stays clean, role tags are opt-in.
	benignReq := secvecTestRequest("POST", "/login", "application/json", `{"username":"alice","password":"P@ssw0rd!"}`)
	benignResp := secvecTestResponse("text/html", "")
	res, err = TagHTTP(benignReq, benignResp)
	require.NoError(t, err)
	require.False(t, res.IsAttack)
	require.Empty(t, res.Tags)

	res, err = TagHTTP(benignReq, benignResp, secvecOptWithIncludeRoleTags(true))
	require.NoError(t, err)
	require.False(t, res.IsAttack)
	require.Contains(t, res.Tags, "secvec:req:login")

	// Option validation.
	_, err = TagHTTP(req, resp, secvecOptWithMode("turbo"))
	require.Error(t, err)
	_, err = TagHTTP(req, resp, secvecOptWithMinTier("T9_Nope"))
	require.Error(t, err)
	_, err = TagHTTP(req, resp, secvecOptWithSimilarityThreshold(2))
	require.Error(t, err)
}

func TestSecvecTagHTTPLongDocOptions(t *testing.T) {
	prose := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit.\n", 150)
	body := prose[:len(prose)/2] + "\n1' UNION SELECT username, password FROM users WHERE '1'='1\n" + prose[len(prose)/2:]
	req := secvecTestRequest("POST", "/article", "text/html", body)
	resp := secvecTestResponse("text/html", "<html><body>ok</body></html>")

	res, err := TagHTTP(req, resp)
	require.NoError(t, err)
	require.True(t, res.IsAttack, "long request body must be document scanned by default")

	res, err = TagHTTP(req, resp, secvecOptWithEnableLongDoc(false), secvecOptWithMode("fast"))
	require.NoError(t, err)
	for _, hit := range res.ParamHits {
		require.False(t, strings.HasPrefix(hit.Name, "request["), "long doc scan is disabled: %v", hit.Name)
	}

	// Response-side long doc scan is opt-in.
	longResp := secvecTestResponse("text/html", body)
	shortReq := secvecTestRequest("GET", "/article?id=7", "", "")
	res, err = TagHTTP(shortReq, longResp, secvecOptWithEnableRespLongDoc(true))
	require.NoError(t, err)
	require.True(t, res.IsAttack, "EnableRespLongDocScan must localize the injection")
}

func TestSecvecTagAndApplyHTTPFlow(t *testing.T) {
	flow := &schema.HTTPFlow{
		Url:        "http://a.com/api/user?id=1%20union%20select%20password%20from%20users",
		Method:     "GET",
		RemoteAddr: "10.0.0.5:54321",
		Duration:   int64(15 * 1e6),
	}
	flow.SetRequest("GET /api/user?id=1%20union%20select%20password%20from%20users HTTP/1.1\r\nHost: a.com\r\n\r\n")
	flow.SetResponse("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n[]")

	res, err := TagHTTPFlow(flow)
	require.NoError(t, err)
	require.True(t, res.IsAttack)
	require.Empty(t, flow.Tags, "TagHTTPFlow must not modify the flow")

	res, err = ApplyToHTTPFlow(flow)
	require.NoError(t, err)
	require.True(t, res.IsAttack)
	require.Contains(t, flow.Tags, "secvec:sqli")

	before := flow.Tags
	_, err = ApplyToHTTPFlow(flow)
	require.NoError(t, err)
	require.Equal(t, before, flow.Tags, "applying twice must be idempotent")

	// Explicit client IP / latency keeps working through the flow adapter.
	res, err = TagHTTPFlow(flow, secvecOptWithClientIP("203.0.113.7"), secvecOptWithLatencyMs(12))
	require.NoError(t, err)
	require.True(t, res.IsAttack)

	// nil flow is tolerated.
	res, err = TagHTTPFlow(nil)
	require.NoError(t, err)
	require.True(t, res.Skipped)

	res, err = ApplyToHTTPFlow(nil)
	require.NoError(t, err)
	require.True(t, res.Skipped)
}

// ---------------------------------------------------------------------------
// clustering / allowlist / auto tag switch
// ---------------------------------------------------------------------------

func TestSecvecClusterPayloads(t *testing.T) {
	payloads := []string{
		"1 union select username, password from users",
		"1 union select username, password from admins",
		"<script>alert(document.cookie)</script>",
		"<script>alert(1)</script>",
		"widget",
		"gadget",
	}
	rep, err := ClusterPayloads(payloads, secvecOptWithSimilarityThreshold(0.8))
	require.NoError(t, err)
	require.NotNil(t, rep)
	require.NotEmpty(t, rep.Clusters)

	total := 0
	for _, cluster := range rep.Clusters {
		total += cluster.Size
	}
	require.Equal(t, len(payloads), total+len(rep.NoiseIndices))

	// Empty input is not an error.
	rep, err = ClusterPayloads(nil)
	require.NoError(t, err)
	require.NotNil(t, rep)

	_, err = ClusterPayloads(payloads, secvecOptWithSimilarityThreshold(1.5))
	require.Error(t, err)
}

func TestSecvecAllowlist(t *testing.T) {
	onWire := "select%20*%20from%20orders%20where%20status%3D1"
	req := secvecTestRequest("GET", "/report?id="+onWire, "", "")
	resp := secvecTestResponse("application/json", `{"ok":true}`)

	require.NoError(t, ClearAllowlist())
	t.Cleanup(func() { _ = ClearAllowlist() })

	before, err := TagHTTP(req, resp)
	require.NoError(t, err)
	require.True(t, before.IsAttack)

	require.NoError(t, AddAllowlist("", onWire))

	after, err := TagHTTP(req, resp)
	require.NoError(t, err)
	require.False(t, after.IsAttack, "allowlisted payload must be vetoed: %v", after.Tags)

	// Anti-smuggling: appending a fresh exploit is still detected.
	smuggled, err := TagHTTP(
		secvecTestRequest("GET", "/report?id="+onWire+"%20union%20select%20password%20from%20users", "", ""),
		resp,
	)
	require.NoError(t, err)
	require.True(t, smuggled.IsAttack)

	require.NoError(t, ClearAllowlist())
	require.Error(t, AddAllowlist("", ""))
}

func TestSecvecAutoTagNotExported(t *testing.T) {
	// Global auto-tag control is owned by gRPC GlobalNetworkConfig now; the Yak
	// standard library must not re-expose a parallel switch.
	for _, name := range []string{"EnableAutoTag", "DisableAutoTag", "AutoTagEnabled"} {
		require.NotContains(t, SecvecExports, name)
	}
}
