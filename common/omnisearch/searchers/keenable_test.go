package searchers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yaklang/yaklang/common/omnisearch/ostype"
)

func TestKeenableSearchClient_Validation(t *testing.T) {
	client := NewKeenableSearchClient(NewDefaultKeenableConfig())
	if _, err := client.Search("golang"); err == nil {
		t.Fatal("expected error when api key is missing")
	}

	cfg := NewDefaultKeenableConfig()
	cfg.APIKey = "test-key"
	client = NewKeenableSearchClient(cfg)
	if _, err := client.Search("   "); err == nil {
		t.Fatal("expected error when query is empty")
	}
}

func TestKeenableSearchClient_Success(t *testing.T) {
	var gotAuth string
	var gotReq KeenableSearchRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			t.Errorf("failed to decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(KeenableSearchResponse{
			Query: gotReq.Query,
			Mode:  "pro",
			Results: []KeenableResult{
				{
					Title:       "Go Security Guide",
					URL:         "https://example.com/go-sec",
					Snippet:     "Practical Go security guidance.",
					PublishedAt: "2026-11-01T00:00:00Z",
				},
			},
		})
	}))
	defer srv.Close()

	cfg := NewDefaultKeenableConfig()
	cfg.APIKey = "kn_test_123"
	cfg.BaseURL = srv.URL
	cfg.MaxResults = 5

	omni := NewOmniKeenableSearchClient()
	if omni.GetType() != ostype.SearcherTypeKeenable {
		t.Fatalf("expected SearcherTypeKeenable, got %s", omni.GetType())
	}

	results, err := omni.Search("go security", ostype.NewSearchConfig(
		ostype.WithApiKey("kn_test_123"),
		ostype.WithBaseURL(srv.URL),
		ostype.WithPageSize(5),
		ostype.WithPage(1),
	))
	if err != nil {
		t.Fatalf("expected search to succeed: %v", err)
	}
	if gotAuth != "Bearer kn_test_123" {
		t.Fatalf("unexpected Authorization header: %q", gotAuth)
	}
	if gotReq.Query != "go security" || gotReq.MaxResults != 5 {
		t.Fatalf("unexpected request payload: %+v", gotReq)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Title != "Go Security Guide" || results[0].Content != "Practical Go security guidance." || results[0].Source != "keenable" {
		t.Fatalf("unexpected result mapping: %+v", results[0])
	}
}

func TestKeenableSearchClient_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	defer srv.Close()

	cfg := NewDefaultKeenableConfig()
	cfg.APIKey = "bad-key"
	cfg.BaseURL = srv.URL
	client := NewKeenableSearchClient(cfg)

	if _, err := client.Search("test"); err == nil {
		t.Fatal("expected error on 401 response")
	}
}
