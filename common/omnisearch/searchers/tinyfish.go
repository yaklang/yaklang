package searchers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/utils/lowhttp"
)

const DefaultTinyfishBaseURL = "https://api.search.tinyfish.ai/"

// TinySearch takes queries of up to 2000 characters and pages 0 to 10.
const (
	tinyfishMaxQueryRunes = 2000
	tinyfishMaxPage       = 10
)

// TinyfishSearchRequest holds the optional TinySearch query parameters.
type TinyfishSearchRequest struct {
	Query          string
	Page           int
	Location       string
	Language       string
	IncludeDomains []string
	ExcludeDomains []string
	DomainType     string
}

// TinyfishResult represents a single result item returned by TinySearch.
type TinyfishResult struct {
	Position int    `json:"position"`
	SiteName string `json:"site_name"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Snippet  string `json:"snippet"`
	Date     string `json:"date,omitempty"`
}

// TinyfishSearchResponse represents the response payload from TinySearch.
type TinyfishSearchResponse struct {
	Query        string           `json:"query"`
	Results      []TinyfishResult `json:"results"`
	TotalResults int              `json:"total_results"`
	Page         int              `json:"page"`
}

// TinyfishSearchConfig holds configuration for the TinySearch client.
type TinyfishSearchConfig struct {
	APIKey  string
	BaseURL string
	Timeout float64
	Proxy   string
}

// TinyfishSearchClient is the client for TinySearch, TinyFish's web search API.
type TinyfishSearchClient struct {
	Config *TinyfishSearchConfig
}

// NewDefaultTinyfishConfig returns a default configuration for TinySearch.
func NewDefaultTinyfishConfig() *TinyfishSearchConfig {
	return &TinyfishSearchConfig{
		BaseURL: DefaultTinyfishBaseURL,
		Timeout: 15,
	}
}

// NewTinyfishSearchClient creates a new TinySearch client with the given config.
func NewTinyfishSearchClient(config *TinyfishSearchConfig) *TinyfishSearchClient {
	if config == nil {
		config = NewDefaultTinyfishConfig()
	}
	return &TinyfishSearchClient{Config: config}
}

// Search performs a search query using TinySearch.
func (c *TinyfishSearchClient) Search(query string) (*TinyfishSearchResponse, error) {
	return c.SearchWithCustomParams(query, nil)
}

// SearchWithCustomParams performs a search with optional custom parameters.
func (c *TinyfishSearchClient) SearchWithCustomParams(query string, customParams *TinyfishSearchRequest) (*TinyfishSearchResponse, error) {
	return c.searchWithTimeout(context.Background(), c.Config.Timeout, query, customParams)
}

// searchWithTimeout performs one request using the given context and timeout in
// seconds. Adapters use it to share a single deadline across several pages
// without mutating the client's config.
func (c *TinyfishSearchClient) searchWithTimeout(ctx context.Context, timeout float64, query string, customParams *TinyfishSearchRequest) (*TinyfishSearchResponse, error) {
	if c.Config.APIKey == "" {
		return nil, errors.New("tinyfish search api key is required")
	}
	if customParams != nil && customParams.Query != "" {
		query = customParams.Query
	}
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("search query is required")
	}
	if utf8.RuneCountInString(query) > tinyfishMaxQueryRunes {
		return nil, fmt.Errorf("search query exceeds %d characters", tinyfishMaxQueryRunes)
	}

	params := map[string]string{"query": query}
	if customParams != nil {
		if customParams.Page < 0 || customParams.Page > tinyfishMaxPage {
			return nil, fmt.Errorf("page must be between 0 and %d", tinyfishMaxPage)
		}
		if customParams.Page > 0 {
			params["page"] = strconv.Itoa(customParams.Page)
		}
		if customParams.Location != "" {
			params["location"] = customParams.Location
		}
		if customParams.Language != "" {
			params["language"] = customParams.Language
		}
		if len(customParams.IncludeDomains) > 0 {
			params["include_domains"] = strings.Join(customParams.IncludeDomains, ",")
		}
		if len(customParams.ExcludeDomains) > 0 {
			params["exclude_domains"] = strings.Join(customParams.ExcludeDomains, ",")
		}
		if customParams.DomainType != "" {
			params["domain_type"] = customParams.DomainType
		}
	}

	baseURL := c.Config.BaseURL
	if baseURL == "" {
		baseURL = DefaultTinyfishBaseURL
	}
	isHttps := strings.HasPrefix(baseURL, "https://")

	opts := []lowhttp.LowhttpOpt{
		lowhttp.WithHttps(isHttps),
		lowhttp.WithTimeoutFloat(timeout),
		lowhttp.WithConnectTimeoutFloat(timeout),
		// The API key travels in a custom header, which lowhttp does not carry
		// across redirects. Do not silently follow redirects and lose auth.
		lowhttp.WithRedirectTimes(0),
	}
	if ctx != nil {
		opts = append(opts, lowhttp.WithContext(ctx))
	}
	if c.Config.Proxy != "" {
		opts = append(opts, lowhttp.WithProxy(c.Config.Proxy))
	}

	raw, err := Request("GET", baseURL, map[string]string{
		"Accept":     "application/json",
		"X-API-Key":  c.Config.APIKey,
		"User-Agent": "Yaklang-TinyfishSearch/1.0",
	}, params, nil, opts...)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}

	body := lowhttp.GetHTTPPacketBody(raw)
	statusCode := lowhttp.GetStatusCodeFromResponse(raw)
	if statusCode < 200 || statusCode >= 300 {
		return nil, fmt.Errorf("tinyfish search request returned status code %d: %s", statusCode, tinyfishErrorBody(body))
	}

	var result TinyfishSearchResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse tinyfish search results: %w", err)
	}
	return &result, nil
}

// tinyfishErrorBody limits how much of an error response is copied into errors
// and logs.
func tinyfishErrorBody(body []byte) string {
	const maxBytes = 512
	if len(body) <= maxBytes {
		return string(body)
	}
	return strings.ToValidUTF8(string(body[:maxBytes]), "") + "... (truncated)"
}
