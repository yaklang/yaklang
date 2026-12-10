package secvectag_test

import (
	"strings"
	"testing"

	"github.com/yaklang/secvec"
	"github.com/yaklang/yaklang/common/secvectag"
)

// benchTagger replaces per-benchmark construction cost with one shared tagger.
var benchTagger *secvectag.Tagger

// benchRespDocTagger is the EnableRespLongDocScan=true variant, used only by the
// opt-in response document scan benchmark.
var benchRespDocTagger *secvectag.Tagger

func benchTaggerInstance(b *testing.B) *secvectag.Tagger {
	b.Helper()
	if benchTagger != nil {
		return benchTagger
	}
	tagger, err := secvectag.DefaultTagger()
	if err != nil {
		b.Fatalf("DefaultTagger: %v", err)
	}
	benchTagger = tagger
	return tagger
}

func benchRespDocTaggerInstance(b *testing.B) *secvectag.Tagger {
	b.Helper()
	if benchRespDocTagger != nil {
		return benchRespDocTagger
	}
	cfg := secvectag.DefaultConfig()
	cfg.EnableRespLongDocScan = true
	tagger, err := secvectag.NewTagger(cfg)
	if err != nil {
		b.Fatalf("NewTagger: %v", err)
	}
	benchRespDocTagger = tagger
	return tagger
}

func benchmarkFlow(b *testing.B, req, resp []byte) {
	benchmarkFlowWith(b, benchTaggerInstance(b), req, resp)
}

func benchmarkFlowWith(b *testing.B, tagger *secvectag.Tagger, req, resp []byte) {
	b.Helper()
	b.ReportAllocs()
	b.SetBytes(int64(len(req) + len(resp)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = tagger.TagRawHTTP(req, resp, "10.0.0.1", 12)
	}
}

func BenchmarkTagRawHTTP_BenignJSONAPI(b *testing.B) {
	req := rawRequest("GET", "/api/v1/products?page=2&size=20&sort=price_asc", "shop.example.com",
		map[string]string{"Accept": "application/json", "Cookie": "session=abc123def4567890"}, "")
	resp := rawResponse(200, "application/json",
		`{"items":[{"id":1,"name":"widget","price":9.99},{"id":2,"name":"gadget","price":19.99}],"total":42,"page":2}`)
	benchmarkFlow(b, req, resp)
}

func BenchmarkTagRawHTTP_AttackSQLi(b *testing.B) {
	req := rawRequest("GET", "/api/user?id=1%20union%20select%20username,password%20from%20users--", "a.com", nil, "")
	resp := rawResponse(200, "application/json", `[]`)
	benchmarkFlow(b, req, resp)
}

func BenchmarkTagRawHTTP_ResponseCmdEcho(b *testing.B) {
	req := rawRequest("POST", "/ping", "a.com",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		"host=127.0.0.1;cat+/etc/passwd")
	resp := rawResponse(200, "text/plain", "root:x:0:0:root:/root:/bin/bash\nuid=0(root) gid=0(root)")
	benchmarkFlow(b, req, resp)
}

func BenchmarkTagRawHTTP_StaticAssetSkip(b *testing.B) {
	req := rawRequest("GET", "/assets/app.min.js", "cdn.example.com", nil, "")
	resp := rawResponse(200, "application/javascript", strings.Repeat("var a=1;", 512))
	benchmarkFlow(b, req, resp)
}

func BenchmarkTagRawHTTP_MultiParamBenign(b *testing.B) {
	// Exercises the parameter loop with the parameter mix real APIs have:
	// numeric scalars (FastScalarGate fast pass), a UUID, and short clean
	// identifiers. None of them may reach PredictFast2x.
	req := rawRequest("GET",
		"/api/v2/orders?page=3&size=50&sort=created_at&desc=true&price_min=19.99&price_max=249.5&"+
			"cursor=550e8400-e29b-41d4-a716-446655440000&request_id=6f1d2a3b-9c8d-4e5f-a0b1-c2d3e4f50617&"+
			"locale=en-US&currency=USD&include=items,shipping&status=shipped&warehouse=eu-central-1",
		"shop.example.com",
		map[string]string{"Accept": "application/json", "Authorization": "Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiI0MiJ9.x"}, "")
	resp := rawResponse(200, "application/json",
		`{"items":[{"id":1,"sku":"A-1","qty":2}],"total":42,"page":3,"next":null}`)
	benchmarkFlow(b, req, resp)
}

func BenchmarkTagRawHTTP_LongRequestDocument30K(b *testing.B) {
	prose := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit. Sed do eiusmod tempor.\n", 400)
	body := prose[:len(prose)/2] + "\n1' UNION SELECT username, password FROM users WHERE '1'='1\n" + prose[len(prose)/2:]
	if len(body) < secvectag.MinLongDocBytes {
		b.Fatalf("fixture too small: %d", len(body))
	}
	req := rawRequest("POST", "/article", "blog.example.com",
		map[string]string{"Content-Type": "text/html"}, body)
	resp := rawResponse(200, "text/html", "<html><body>ok</body></html>")
	benchmarkFlow(b, req, resp)
}

func BenchmarkTagRawHTTP_LongResponseDocument30K_OptIn(b *testing.B) {
	prose := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit. Sed do eiusmod tempor.\n", 400)
	body := prose[:len(prose)/2] + "\n1' UNION SELECT username, password FROM users WHERE '1'='1\n" + prose[len(prose)/2:]
	if len(body) < secvectag.MinLongDocBytes {
		b.Fatalf("fixture too small: %d", len(body))
	}
	req := rawRequest("GET", "/article?id=7", "blog.example.com", nil, "")
	resp := rawResponse(200, "text/html", body)
	benchmarkFlowWith(b, benchRespDocTaggerInstance(b), req, resp)
}

func BenchmarkTagRawHTTP_Body64KTruncated(b *testing.B) {
	// 256 KB response: only the first 64 KB is inspected.
	body := strings.Repeat(`{"id":1,"name":"widget","price":9.99},`, 7000)
	req := rawRequest("GET", "/api/v1/bulk", "api.example.com", nil, "")
	resp := rawResponse(200, "application/json", body)
	benchmarkFlow(b, req, resp)
}

func BenchmarkTagRawHTTP_Parallel(b *testing.B) {
	req := rawRequest("GET", "/api/v1/products?page=2&size=20", "shop.example.com", nil, "")
	resp := rawResponse(200, "application/json", `{"items":[],"total":0}`)
	tagger := benchTaggerInstance(b)
	b.ReportAllocs()
	b.SetBytes(int64(len(req) + len(resp)))
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = tagger.TagRawHTTP(req, resp, "10.0.0.1", 5)
		}
	})
}

// BenchmarkPayloadPredictFast2x documents the cost of the underlying
// zero-allocation secvec fast prediction used on the parameter hot path.
func BenchmarkPayloadPredictFast2x(b *testing.B) {
	model, err := secvec.DefaultPayloadModel()
	if err != nil {
		b.Fatalf("DefaultPayloadModel: %v", err)
	}
	vec := secvec.EmbedPayload2x([]byte("1 union select username, password from users"))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pred := model.PredictFast2x(vec)
		if !pred.IsAttack {
			b.Fatal("expected attack verdict")
		}
	}
}

// BenchmarkDissectHTTP documents the single-pass HTTP dissection cost that
// dominates TagRawHTTP.
func BenchmarkDissectHTTP(b *testing.B) {
	req := rawRequest("GET", "/api/v1/products?page=2&size=20&sort=price_asc", "shop.example.com",
		map[string]string{"Accept": "application/json"}, "")
	resp := rawResponse(200, "application/json", `{"items":[{"id":1},{"id":2}],"total":42}`)
	b.ReportAllocs()
	b.SetBytes(int64(len(req) + len(resp)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = secvec.DissectHTTP(req, resp, secvec.FlowMeta{LatencyMs: 12})
	}
}
