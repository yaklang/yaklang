package searchers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/utils/lowhttp"
)

const (
	DefaultSearchApiBaseURL = "https://www.searchapi.io/api/v1/search"

	// searchApiNoResults is the message sent with HTTP 200 when Google has no matches.
	searchApiNoResults = "Google didn't return any results."
)

// SearchApiResult lists the only fields read from an organic result. The API
// also returns favicons and thumbnails as base64 data URIs, which are left out
// so they never reach a script or an AI model.
type SearchApiResult struct {
	Title     string `json:"title"`
	Link      string `json:"link"`
	LinkToken string `json:"link_token,omitempty"`
	Domain    string `json:"domain,omitempty"`
	Snippet   string `json:"snippet,omitempty"`
	Date      string `json:"date,omitempty"`
}

// SearchApiResponse represents the parts of the SearchApi response in use.
type SearchApiResponse struct {
	SearchMetadata struct {
		Status string `json:"status"`
	} `json:"search_metadata"`
	OrganicResults []SearchApiResult `json:"organic_results"`
	Error          string            `json:"error,omitempty"`
}

// SearchApiConfig holds configuration for the SearchApi client.
type SearchApiConfig struct {
	APIKey  string
	BaseURL string
	Timeout float64
	Proxy   string
}

// SearchApiClient is the client for SearchApi (https://www.searchapi.io).
type SearchApiClient struct {
	Config *SearchApiConfig
}

// NewDefaultSearchApiConfig returns a default configuration for SearchApi.
func NewDefaultSearchApiConfig() *SearchApiConfig {
	return &SearchApiConfig{
		BaseURL: DefaultSearchApiBaseURL,
		Timeout: 30,
	}
}

// NewSearchApiClient creates a new SearchApi client with the given config.
func NewSearchApiClient(config *SearchApiConfig) *SearchApiClient {
	if config == nil {
		config = NewDefaultSearchApiConfig()
	}
	return &SearchApiClient{Config: config}
}

// Search returns one page of Google results. Pages start at 1.
func (c *SearchApiClient) Search(query string, page int) (*SearchApiResponse, error) {
	if c.Config.Timeout < 0 {
		return nil, errors.New("searchapi timeout must not be negative")
	}
	timeout := c.Config.Timeout
	if timeout == 0 {
		timeout = 30
	}
	// The timeout is the deadline for the whole search, covering connecting,
	// sending the request and reading the full response.
	deadline := time.Now().Add(time.Duration(timeout * float64(time.Second)))
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	return c.searchWithContext(ctx, timeout, query, page)
}

func (c *SearchApiClient) searchWithContext(ctx context.Context, timeout float64, query string, page int) (*SearchApiResponse, error) {
	if c.Config.APIKey == "" {
		return nil, errors.New("searchapi api key is required")
	}
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("search query is required")
	}
	if page < 1 {
		page = 1
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline).Seconds()
		if remaining <= 0 {
			return nil, errors.New("searchapi search timed out")
		}
		if remaining < timeout {
			timeout = remaining
		}
	}

	baseURL := c.Config.BaseURL
	if baseURL == "" {
		baseURL = DefaultSearchApiBaseURL
	}
	opts := []lowhttp.LowhttpOpt{
		lowhttp.WithContext(ctx),
		lowhttp.WithTimeoutFloat(timeout),
		lowhttp.WithConnectTimeoutFloat(timeout),
	}
	if c.Config.Proxy != "" {
		opts = append(opts, lowhttp.WithProxy(c.Config.Proxy))
	}

	raw, err := Request("GET", baseURL, map[string]string{
		"Accept":        "application/json",
		"Authorization": "Bearer " + c.Config.APIKey,
		"User-Agent":    "Yaklang-SearchApi/1.0",
	}, map[string]string{
		"engine": "google",
		"q":      query,
		"page":   strconv.Itoa(page),
	}, nil, opts...)
	if err != nil {
		return nil, fmt.Errorf("searchapi request failed: %w", err)
	}

	var result SearchApiResponse
	parseErr := json.Unmarshal(lowhttp.GetHTTPPacketBody(raw), &result)
	if statusCode := lowhttp.GetStatusCodeFromResponse(raw); statusCode != 200 {
		return nil, fmt.Errorf("searchapi request returned status code %d: %s", statusCode, result.Error)
	}
	if parseErr != nil {
		return nil, fmt.Errorf("failed to parse searchapi results: %w", parseErr)
	}
	if result.Error != "" && result.Error != searchApiNoResults {
		return nil, fmt.Errorf("searchapi returned an error: %s", result.Error)
	}
	if result.Error == "" && result.SearchMetadata.Status != "Success" {
		return nil, fmt.Errorf("searchapi search did not succeed, status: %q", result.SearchMetadata.Status)
	}
	return &result, nil
}
