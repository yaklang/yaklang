package searchers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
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

func makeFakeKeenableResults(n int) []KeenableResult {
	out := make([]KeenableResult, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, KeenableResult{
			Title:   fmt.Sprintf("Result %d", i),
			URL:     fmt.Sprintf("https://example.com/%d", i),
			Snippet: fmt.Sprintf("Snippet %d", i),
		})
	}
	return out
}

func TestOmniKeenableSearch_Pagination(t *testing.T) {
	tests := []struct {
		name               string
		totalBackend       int
		pageSize           int
		page               int
		expectHTTPCall     bool
		expectMaxResults   int
		expectLen          int
		expectFirstTitle   string
		expectLastTitle    string
	}{
		{
			name:             "page 2 with fewer than 10 matches returns empty",
			totalBackend:     8,
			pageSize:         10,
			page:             2,
			expectHTTPCall:   true,
			expectMaxResults: 20,
			expectLen:        0,
		},
		{
			name:             "page 2 with exactly 10 matches returns empty",
			totalBackend:     10,
			pageSize:         10,
			page:             2,
			expectHTTPCall:   true,
			expectMaxResults: 20,
			expectLen:        0,
		},
		{
			name:             "page 2 with 15 matches returns slice 11..15",
			totalBackend:     15,
			pageSize:         10,
			page:             2,
			expectHTTPCall:   true,
			expectMaxResults: 20,
			expectLen:        5,
			expectFirstTitle: "Result 11",
			expectLastTitle:  "Result 15",
		},
		{
			name:           "page 6 at size 10 past 50-result cap returns empty without calling API",
			totalBackend:   50,
			pageSize:       10,
			page:           6,
			expectHTTPCall: false,
			expectLen:      0,
		},
		{
			name:             "page straddling 50-result cap clamps max_results to 50",
			totalBackend:     50,
			pageSize:         15,
			page:             4,
			expectHTTPCall:   true,
			expectMaxResults: 50,
			expectLen:        5,
			expectFirstTitle: "Result 46",
			expectLastTitle:  "Result 50",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			var gotReq KeenableSearchRequest

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
					t.Errorf("failed to decode request: %v", err)
				}
				n := tc.totalBackend
				if gotReq.MaxResults < n {
					n = gotReq.MaxResults
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(KeenableSearchResponse{
					Query:   gotReq.Query,
					Results: makeFakeKeenableResults(n),
				})
			}))
			defer srv.Close()

			omni := NewOmniKeenableSearchClient()
			results, err := omni.Search("test query", ostype.NewSearchConfig(
				ostype.WithApiKey("kn_test_123"),
				ostype.WithBaseURL(srv.URL),
				ostype.WithPageSize(tc.pageSize),
				ostype.WithPage(tc.page),
			))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tc.expectHTTPCall {
				if calls.Load() != 1 {
					t.Fatalf("expected 1 HTTP call, got %d", calls.Load())
				}
				if gotReq.MaxResults != tc.expectMaxResults {
					t.Fatalf("expected max_results=%d, got %d", tc.expectMaxResults, gotReq.MaxResults)
				}
			} else if calls.Load() != 0 {
				t.Fatalf("expected 0 HTTP calls past cap, got %d", calls.Load())
			}

			if len(results) != tc.expectLen {
				t.Fatalf("expected %d results, got %d", tc.expectLen, len(results))
			}
			if tc.expectLen > 0 {
				if results[0].Title != tc.expectFirstTitle || results[len(results)-1].Title != tc.expectLastTitle {
					t.Fatalf("unexpected slice bounds: first=%q last=%q", results[0].Title, results[len(results)-1].Title)
				}
			}
		})
	}
}
