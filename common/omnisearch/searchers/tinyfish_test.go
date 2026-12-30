package searchers

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/omnisearch/ostype"
)

func TestTinyfishSearchClient_Validation(t *testing.T) {
	client := NewTinyfishSearchClient(NewDefaultTinyfishConfig())
	if _, err := client.Search("golang"); err == nil {
		t.Fatal("expected error when api key is missing")
	}

	cfg := NewDefaultTinyfishConfig()
	cfg.APIKey = "test-key"
	client = NewTinyfishSearchClient(cfg)
	if _, err := client.Search("   "); err == nil {
		t.Fatal("expected error when query is empty")
	}
}

// tinyfishServer answers like TinySearch: 10 numbered results per page, up to total.
func tinyfishServer(t *testing.T, total int) (*httptest.Server, *[]*http.Request) {
	var mu sync.Mutex
	var seen []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r)
		mu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var results []TinyfishResult
		for i := page * 10; i < page*10+10 && i < total; i++ {
			results = append(results, TinyfishResult{
				Position: i%10 + 1,
				SiteName: "example.com",
				Title:    fmt.Sprintf("Result %d", i),
				URL:      fmt.Sprintf("https://example.com/%d", i),
				Snippet:  fmt.Sprintf("Snippet %d", i),
				Date:     "Jul 17, 2026",
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(TinyfishSearchResponse{Query: r.URL.Query().Get("query"), Results: results, TotalResults: total, Page: page})
	}))
	return srv, &seen
}

func TestTinyfishSearchClient_Success(t *testing.T) {
	srv, seen := tinyfishServer(t, 25)
	defer srv.Close()

	omni := NewOmniTinyfishSearchClient()
	if omni.GetType() != ostype.SearcherTypeTinyfish {
		t.Fatalf("expected SearcherTypeTinyfish, got %s", omni.GetType())
	}

	results, err := omni.Search("go security", ostype.NewSearchConfig(
		ostype.WithApiKey("tf_test_123"),
		ostype.WithBaseURL(srv.URL+"/"),
		ostype.WithPageSize(5),
		ostype.WithPage(1),
	))
	if err != nil {
		t.Fatalf("expected search to succeed: %v", err)
	}
	if len(*seen) != 1 {
		t.Fatalf("expected one request, got %d", len(*seen))
	}
	req := (*seen)[0]
	if req.Header.Get("X-API-Key") != "tf_test_123" {
		t.Fatalf("unexpected X-API-Key header: %q", req.Header.Get("X-API-Key"))
	}
	if q := req.URL.Query(); q.Get("query") != "go security" || q.Has("page") {
		t.Fatalf("unexpected query: %v", q)
	}
	if len(results) != 5 {
		t.Fatalf("expected 5 results, got %d", len(results))
	}
	first := results[0]
	if first.Title != "Result 0" || first.URL != "https://example.com/0" || first.Content != "Snippet 0" || first.Age != "Jul 17, 2026" || first.Source != "tinyfish" {
		t.Fatalf("unexpected result mapping: %+v", first)
	}
}

func TestTinyfishSearchClient_PageWindowSpansTwoPages(t *testing.T) {
	srv, seen := tinyfishServer(t, 25)
	defer srv.Close()

	results, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
		ostype.WithPageSize(8),
		ostype.WithPage(2),
	))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*seen) != 2 || (*seen)[0].URL.Query().Has("page") || (*seen)[1].URL.Query().Get("page") != "1" {
		t.Fatalf("expected pages 0 and 1, got %d requests", len(*seen))
	}
	if len(results) != 8 || results[0].Title != "Result 8" || results[7].Title != "Result 15" {
		t.Fatalf("unexpected window: %d results, first %+v", len(results), results[0])
	}
}

func TestTinyfishSearchClient_RejectsPagesPastTheLast(t *testing.T) {
	srv, seen := tinyfishServer(t, 1000)
	defer srv.Close()

	results, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
		ostype.WithPageSize(10),
		ostype.WithPage(12),
	))
	if err == nil || len(results) != 0 || len(*seen) != 0 {
		t.Fatalf("expected an error and no request past page 10, got %d results, %d requests, err %v", len(results), len(*seen), err)
	}

	results, err = NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
		ostype.WithPageSize(math.MaxInt),
		ostype.WithPage(3),
	))
	if err == nil || len(results) != 0 {
		t.Fatalf("expected an out-of-range error for a huge page size, got %d results, err %v", len(results), err)
	}
}

func TestTinyfishSearchClient_ShortPageEndsWindow(t *testing.T) {
	srv, seen := tinyfishServer(t, 12)
	defer srv.Close()

	results, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
		ostype.WithPageSize(20),
		ostype.WithPage(1),
	))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 12 || len(*seen) != 2 {
		t.Fatalf("expected 12 results from 2 requests, got %d and %d", len(results), len(*seen))
	}
}

func TestTinyfishSearchClient_QueryAndPageLimits(t *testing.T) {
	srv, seen := tinyfishServer(t, 1)
	defer srv.Close()

	cfg := NewDefaultTinyfishConfig()
	cfg.APIKey = "k"
	cfg.BaseURL = srv.URL + "/"
	client := NewTinyfishSearchClient(cfg)
	if _, err := client.Search(strings.Repeat("é", 2000)); err != nil {
		t.Fatalf("2000 characters should be accepted: %v", err)
	}
	if n := utf8.RuneCountInString((*seen)[0].URL.Query().Get("query")); n != 2000 {
		t.Fatalf("expected 2000 runes, got %d", n)
	}
	if _, err := client.Search(strings.Repeat("é", 2001)); err == nil {
		t.Fatal("expected error for a query over 2000 characters")
	}
	if _, err := client.SearchWithCustomParams("go", &TinyfishSearchRequest{Page: 11}); err == nil {
		t.Fatal("expected error for page 11")
	}
	if len(*seen) != 1 {
		t.Fatalf("rejected calls must not reach the server, got %d requests", len(*seen))
	}
}

func TestTinyfishTimeoutSeconds(t *testing.T) {
	if got := tinyfishTimeoutSeconds(10); got != 10 {
		t.Fatalf("yak-style timeout(10) should be 10s, got %v", got)
	}
	if got := tinyfishTimeoutSeconds(10 * time.Second); got != 10 {
		t.Fatalf("10*time.Second should be 10s, got %v", got)
	}
	if got := tinyfishTimeoutSeconds(1500 * time.Millisecond); got != 1.5 {
		t.Fatalf("1500ms should be 1.5s, got %v", got)
	}

	srv, _ := tinyfishServer(t, 3)
	defer srv.Close()
	results, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
		ostype.WithTimeout(5),
	))
	if err != nil || len(results) != 3 {
		t.Fatalf("yak-style timeout(5) should not fail the request: %d results, err %v", len(results), err)
	}
}

func TestTinyfishSearchClient_LaterPageFailureKeepsFetchedResults(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("page") == "1" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var results []TinyfishResult
		for i := 0; i < 10; i++ {
			results = append(results, TinyfishResult{Title: fmt.Sprintf("Result %d", i), URL: fmt.Sprintf("https://example.com/%d", i)})
		}
		_ = json.NewEncoder(w).Encode(TinyfishSearchResponse{Results: results})
	}))
	defer srv.Close()

	opts := []ostype.SearchOption{ostype.WithApiKey("k"), ostype.WithBaseURL(srv.URL + "/"), ostype.WithPageSize(20)}
	results, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(append(opts, ostype.WithPage(1))...))
	if err != nil || len(results) != 10 || calls.Load() != 2 {
		t.Fatalf("expected 10 kept results from 2 calls, got %d results, %d calls, err %v", len(results), calls.Load(), err)
	}
	if _, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(append(opts[:2], ostype.WithPageSize(10), ostype.WithPage(2))...)); err == nil {
		t.Fatal("expected error when the only requested page fails")
	}
}

func TestTinyfishSearchClient_ErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"INVALID_API_KEY","message":"Invalid or expired API key"},"request_id":"r1"}`))
	}))
	defer srv.Close()

	_, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("tf_secret_key"),
		ostype.WithBaseURL(srv.URL+"/"),
	))
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "INVALID_API_KEY") {
		t.Fatalf("expected a 401 error, got %v", err)
	}
	if strings.Contains(err.Error(), "tf_secret_key") {
		t.Fatal("error must not contain the api key")
	}
}

// tinyfishStallServer answers full pages immediately except for stallPage,
// which blocks until the client cancels the request, and counts calls.
func tinyfishStallServer(stallPage int) (*httptest.Server, func() int32) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page == stallPage {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		var results []TinyfishResult
		for i := 0; i < 10; i++ {
			results = append(results, TinyfishResult{Title: fmt.Sprintf("Result %d", i), URL: fmt.Sprintf("https://example.com/%d", i)})
		}
		_ = json.NewEncoder(w).Encode(TinyfishSearchResponse{Results: results})
	}))
	return srv, calls.Load
}

func TestTinyfishSearchClient_TimeoutCoversAllPages(t *testing.T) {
	// The first page is fast. A page size of 30 needs two more pages; the
	// second one stalls, so it must be cut off by the shared deadline.
	srv, calls := tinyfishStallServer(1)
	defer srv.Close()

	start := time.Now()
	results, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
		ostype.WithTimeout(400*time.Millisecond),
		ostype.WithPageSize(30),
	))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("expected the first page to be kept, got err %v", err)
	}
	if len(results) != 10 {
		t.Fatalf("expected only the page that finished in time (10 results), got %d", len(results))
	}
	if elapsed > 2*time.Second {
		t.Fatalf("search should end near its 400ms timeout, took %v", elapsed)
	}
	if n := calls(); n != 2 {
		t.Fatalf("expected the stalled page to be attempted once, got %d calls", n)
	}
}

func TestTinyfishSearchClient_TimeoutWithNoResultsIsAnError(t *testing.T) {
	srv, calls := tinyfishStallServer(0)
	defer srv.Close()

	start := time.Now()
	_, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
		ostype.WithTimeout(300*time.Millisecond),
		ostype.WithPageSize(20),
	))
	if err == nil {
		t.Fatal("expected an error when the first page misses the timeout")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("search should end near its 300ms timeout, took %v", elapsed)
	}
	if n := calls(); n > 1 {
		t.Fatalf("expected at most one call, got %d", n)
	}
}

func TestTinyfishSearchClient_DoesNotFollowRedirect(t *testing.T) {
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetCalls.Add(1)
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/", http.StatusFound)
	}))
	defer srv.Close()

	_, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
	))
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("expected a 302 error, got %v", err)
	}
	if n := targetCalls.Load(); n != 0 {
		t.Fatalf("redirect target must not be called, got %d calls", n)
	}
}

func TestTinyfishSearchClient_ErrorBodyIsTruncated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(strings.Repeat("x", 10*1024)))
	}))
	defer srv.Close()

	_, err := NewOmniTinyfishSearchClient().Search("go", ostype.NewSearchConfig(
		ostype.WithApiKey("k"),
		ostype.WithBaseURL(srv.URL+"/"),
	))
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected a 502 error, got %v", err)
	}
	if len(err.Error()) > 1024 {
		t.Fatalf("expected the error body to be truncated, got %d bytes", len(err.Error()))
	}
}
