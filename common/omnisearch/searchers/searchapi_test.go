package searchers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/omnisearch/ostype"
)

const searchApiTestKey = "sa_test_123"

func searchApiTestServer(t *testing.T, status int, body string, gotReq **http.Request) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotReq != nil {
			*gotReq = r
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func searchApiTestSearch(baseURL string, options ...ostype.SearchOption) ([]*ostype.OmniSearchResult, error) {
	options = append([]ostype.SearchOption{
		ostype.WithApiKey(searchApiTestKey),
		ostype.WithBaseURL(baseURL),
	}, options...)
	return NewOmniSearchApiSearchClient().Search("go security", ostype.NewSearchConfig(options...))
}

const searchApiTwoResults = `{
  "search_metadata": {"status": "Success"},
  "organic_results": [
    {
      "position": 1,
      "title": "Go Security Guide",
      "link": "https://example.com/go-sec",
      "domain": "example.com",
      "snippet": "Practical Go security guidance.",
      "date": "Nov 1, 2026",
      "favicon": "data:image/png;base64,iVBORw0KGgo=",
      "thumbnail": "data:image/jpeg;base64,/9j/4AAQ",
      "video": {"thumbnail": "data:image/jpeg;base64,/9j/4AAQ"}
    },
    {
      "position": 2,
      "title": "Redirected",
      "link": "https://www.google.com/goto?url=abc",
      "link_token": "token",
      "domain": "real-site.example",
      "snippet": "Second."
    }
  ]
}`

func TestSearchApi_Validation(t *testing.T) {
	client := NewSearchApiClient(nil)
	if _, err := client.Search("golang", 1); err == nil {
		t.Fatal("expected error when api key is missing")
	}
	client.Config.APIKey = searchApiTestKey
	if _, err := client.Search("   ", 1); err == nil {
		t.Fatal("expected error when query is empty")
	}
}

func TestSearchApi_RequestAndMapping(t *testing.T) {
	var req *http.Request
	srv := searchApiTestServer(t, http.StatusOK, searchApiTwoResults, &req)

	results, err := searchApiTestSearch(srv.URL, ostype.WithPage(3))
	if err != nil {
		t.Fatalf("expected search to succeed: %v", err)
	}

	if got := req.Header.Get("Authorization"); got != "Bearer "+searchApiTestKey {
		t.Fatalf("unexpected Authorization header: %q", got)
	}
	q := req.URL.Query()
	if q.Get("engine") != "google" || q.Get("q") != "go security" || q.Get("page") != "3" {
		t.Fatalf("unexpected query: %s", req.URL.RawQuery)
	}
	if strings.Contains(req.URL.RawQuery, searchApiTestKey) {
		t.Fatal("api key must not be sent in the URL")
	}

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	want := ostype.OmniSearchResult{
		Title:   "Go Security Guide",
		URL:     "https://example.com/go-sec",
		Content: "Practical Go security guidance.",
		Age:     "Nov 1, 2026",
		Source:  "searchapi",
	}
	if *results[0] != want {
		t.Fatalf("unexpected result mapping: %+v", *results[0])
	}
	if results[1].Title != "Redirected (real-site.example)" {
		t.Fatalf("redirect result should name its site, got %q", results[1].Title)
	}
}

func TestSearchApi_NoBase64Images(t *testing.T) {
	srv := searchApiTestServer(t, http.StatusOK, searchApiTwoResults, nil)
	results, err := searchApiTestSearch(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "data:image") || strings.Contains(string(out), "base64") {
		t.Fatalf("base64 image leaked into the results: %s", out)
	}
	if !strings.Contains(string(out), "https://example.com/go-sec") {
		t.Fatalf("useful fields were lost: %s", out)
	}
}

func TestSearchApi_PageSizeShortensPage(t *testing.T) {
	srv := searchApiTestServer(t, http.StatusOK, searchApiTwoResults, nil)
	results, err := searchApiTestSearch(srv.URL, ostype.WithPageSize(1))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Title != "Go Security Guide" {
		t.Fatalf("expected only the first result, got %d", len(results))
	}
}

func TestSearchApi_EmptyPage(t *testing.T) {
	for name, body := range map[string]string{
		"no results message": `{"search_metadata":{"status":"Success"},"error":"Google didn't return any results."}`,
		"missing list":       `{"search_metadata":{"status":"Success"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := searchApiTestServer(t, http.StatusOK, body, nil)
			results, err := searchApiTestSearch(srv.URL)
			if err != nil {
				t.Fatalf("an empty page is not an error: %v", err)
			}
			if len(results) != 0 {
				t.Fatalf("expected 0 results, got %d", len(results))
			}
		})
	}
}

func TestSearchApi_Errors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"invalid key", http.StatusUnauthorized, `{"error":"Invalid API key."}`, "401: Invalid API key."},
		{"rate limit", http.StatusTooManyRequests, `{"error":"Slow down."}`, "429: Slow down."},
		{"non-json error page", http.StatusBadGateway, `<html>bad gateway</html>`, "502"},
		{"error with 200", http.StatusOK, `{"search_metadata":{"status":"Failure"},"error":"Search failed."}`, "Search failed."},
		{"unfinished search", http.StatusOK, `{"search_metadata":{"status":"Processing"}}`, "Processing"},
		{"invalid json", http.StatusOK, `not json`, "failed to parse"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := searchApiTestServer(t, tc.status, tc.body, nil)
			_, err := searchApiTestSearch(srv.URL)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q in error, got %q", tc.want, err)
			}
			if strings.Contains(err.Error(), searchApiTestKey) {
				t.Fatal("api key leaked into the error")
			}
		})
	}
}

func TestSearchApi_Timeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	config := NewDefaultSearchApiConfig()
	config.APIKey = searchApiTestKey
	config.BaseURL = srv.URL
	config.Timeout = 0.3

	start := time.Now()
	if _, err := NewSearchApiClient(config).Search("go security", 1); err == nil {
		t.Fatal("expected a timeout error")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("timeout was not applied, took %s", elapsed)
	}
}

func TestSearchApi_AdapterTimeoutUnits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(4 * time.Second):
			_, _ = w.Write([]byte(`{}`))
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	tests := []struct {
		name    string
		timeout time.Duration
	}{
		{"yak bare seconds", time.Duration(1)},
		{"go duration", time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			_, err := searchApiTestSearch(srv.URL, ostype.WithTimeout(tc.timeout))
			if err == nil {
				t.Fatal("expected a timeout error")
			}
			elapsed := time.Since(start)
			if elapsed < 500*time.Millisecond {
				t.Fatalf("timeout was applied as %s, expected about 1s", elapsed)
			}
			if elapsed > 3*time.Second {
				t.Fatalf("timeout was not applied, took %s", elapsed)
			}
		})
	}
}
