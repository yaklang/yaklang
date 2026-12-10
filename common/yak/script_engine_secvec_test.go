package yak

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/secvec"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/secvectag"
)

// TestSecvecYakScriptEndToEnd runs a real Yak script through the script engine
// and calls every secvec.* entry point, proving the library is registered,
// that the option constructors round-trip through the VM and that string/[]byte
// style inputs arrive as the expected native types.
func TestSecvecYakScriptEndToEnd(t *testing.T) {
	req := "GET /api/user?id=1%20union%20select%20username,password%20from%20users-- HTTP/1.1\r\nHost: a.com\r\n\r\n"
	resp := "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n[]"

	var body strings.Builder
	prose := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit.\n", 150)
	body.WriteString(prose[:len(prose)/2])
	body.WriteString("\n1' UNION SELECT username, password FROM users WHERE '1'='1\n")
	body.WriteString(prose[len(prose)/2:])

	flow := &schema.HTTPFlow{
		Url:        "http://a.com/api/user?id=1%20union%20select%20password%20from%20users",
		Method:     "GET",
		RemoteAddr: "10.0.0.5:54321",
		Duration:   int64(13 * 1e6),
	}
	flow.SetRequest("GET /api/user?id=1%20union%20select%20password%20from%20users HTTP/1.1\r\nHost: a.com\r\n\r\n")
	flow.SetResponse(resp)

	script := `
document_body = getParam("document_body")
raw_req = getParam("raw_req")
raw_resp = getParam("raw_resp")
flow = getParam("flow")
payload_list = getParam("payload_list")

pred, predErr = secvec.AnalyzePayload("1 union select username, password from users")
fast, fastErr = secvec.AnalyzePayloadFast("<script>alert(document.cookie)</script>")
doc, docErr = secvec.AnalyzeDocument(document_body, secvec.profile("balanced"), secvec.topN(3))
vec64 = secvec.Embed("1 union select password from users")
vec128 = secvec.Embed2x("1 union select password from users")
sim = secvec.Similarity("1 union select password from users", "1 union select password from admin")
httpReport, httpErr = secvec.AnalyzeHTTP(raw_req, raw_resp, secvec.latencyMs(12))
tag, tagErr = secvec.TagHTTP(raw_req, raw_resp)
tagFast, tagFastErr = secvec.TagHTTP(raw_req, raw_resp, secvec.mode("fast"), secvec.minTier("T3_High"))
tagFlow, tagFlowErr = secvec.TagHTTPFlow(flow, secvec.includeRoleTags(true), secvec.includeColorTags(false))
tagsAfterRead = flow.tags
applied, appliedErr = secvec.ApplyToHTTPFlow(flow, secvec.mode("balanced"))
tagsAfterApply = flow.tags
cluster, clusterErr = secvec.ClusterPayloads(payload_list, secvec.similarityThreshold(0.8))
badMode, badErr = secvec.TagHTTP(raw_req, raw_resp, secvec.mode("turbo"))
`

	engine := NewScriptEngine(1)
	exec, err := engine.ExecuteExWithContext(context.Background(), script, map[string]any{
		"document_body": body.String(),
		"raw_req":       req,
		"raw_resp":      resp,
		"flow":          flow,
		"payload_list":  []interface{}{"1 union select a from t", "1 union select b from t", "hello world"},
	})
	require.NoError(t, err)

	get := func(name string) any {
		value, ok := exec.GetVar(name)
		require.True(t, ok, "variable %s must be defined", name)
		return value
	}

	for _, name := range []string{"predErr", "fastErr", "docErr", "httpErr", "tagErr", "tagFastErr", "tagFlowErr", "appliedErr", "clusterErr"} {
		require.Nil(t, get(name), "%s must be nil", name)
	}

	pred, ok := get("pred").(*secvec.Prediction)
	require.True(t, ok, "secvec.AnalyzePayload must return *secvec.Prediction")
	require.True(t, pred.IsAttack)
	require.Equal(t, "AtkSQLi", pred.Label)
	require.Equal(t, "CWE-89", pred.CWE)

	fast, ok := get("fast").(*secvec.Prediction)
	require.True(t, ok)
	require.True(t, fast.IsAttack)
	require.Equal(t, "AtkXSS", fast.Label)

	doc, ok := get("doc").(*secvec.DocumentReport)
	require.True(t, ok)
	require.NotEmpty(t, doc.Findings, "long document must be localized through the VM")

	vec64, ok := get("vec64").([]float32)
	require.True(t, ok)
	require.Len(t, vec64, 64)
	vec128, ok := get("vec128").([]float32)
	require.True(t, ok)
	require.Len(t, vec128, 128)

	// The VM normalises float32 native returns to float64.
	sim, ok := get("sim").(float64)
	require.True(t, ok, "secvec.Similarity must return a float")
	require.Greater(t, sim, 0.8)

	httpReport, ok := get("httpReport").(*secvec.FlowAnalysisReport)
	require.True(t, ok)
	require.NotEmpty(t, httpReport.ParamHits)

	tag, ok := get("tag").(*secvectag.TagResult)
	require.True(t, ok)
	require.True(t, tag.IsAttack)
	require.Contains(t, tag.Tags, "secvec:sqli")

	tagFast, ok := get("tagFast").(*secvectag.TagResult)
	require.True(t, ok)
	require.True(t, tagFast.IsAttack)
	require.Empty(t, tagFast.ExplainCN, "mode fast must not build explanations")

	tagFlow, ok := get("tagFlow").(*secvectag.TagResult)
	require.True(t, ok)
	require.True(t, tagFlow.IsAttack)
	require.Empty(t, get("tagsAfterRead"), "secvec.TagHTTPFlow must not modify the flow")

	applied, ok := get("applied").(*secvectag.TagResult)
	require.True(t, ok)
	require.True(t, applied.IsAttack)
	require.Contains(t, get("tagsAfterApply"), "secvec:sqli", "secvec.ApplyToHTTPFlow must write tags back")
	require.Contains(t, flow.Tags, "secvec:sqli")

	cluster, ok := get("cluster").(*secvec.ClusterReport)
	require.True(t, ok)
	require.NotEmpty(t, cluster.Clusters)

	// An invalid option surfaces as an error value, not a panic.
	require.Nil(t, get("badMode"))
	badErr := get("badErr")
	require.NotNil(t, badErr, "invalid secvec.mode must return an error")
	if errValue, isErr := badErr.(error); isErr {
		require.Error(t, errValue)
	}
}
