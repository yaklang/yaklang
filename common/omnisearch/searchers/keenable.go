package searchers

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/utils/lowhttp"
)

const DefaultKeenableBaseURL = "https://api.keenable.ai/v1/search"

// KeenableSearchRequest represents the request body for the Keenable Search API.
type KeenableSearchRequest struct {
	Query           string   `json:"query"`
	MaxResults      int      `json:"max_results,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	Site            string   `json:"site,omitempty"`
	ExcludeDomains  []string `json:"exclude_domains,omitempty"`
	PublishedAfter  string   `json:"published_after,omitempty"`
	PublishedBefore string   `json:"published_before,omitempty"`
}

// KeenableResult represents a single result item returned by Keenable.
type KeenableResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Snippet     string `json:"snippet"`
	PublishedAt string `json:"published_at,omitempty"`
	AcquiredAt  string `json:"acquired_at,omitempty"`
}

// KeenableSearchResponse represents the response payload from the Keenable Search API.
type KeenableSearchResponse struct {
	Query   string           `json:"query"`
	Mode    string           `json:"mode"`
	Results []KeenableResult `json:"results"`
}

// KeenableSearchConfig holds configuration for the Keenable Search API client.
type KeenableSearchConfig struct {
	APIKey     string
	BaseURL    string
	Timeout    float64
	MaxResults int
	Mode       string
	Proxy      string
}

// KeenableSearchClient is the client for the Keenable Search API.
type KeenableSearchClient struct {
	Config *KeenableSearchConfig
}

// NewDefaultKeenableConfig returns a default configuration for Keenable search.
func NewDefaultKeenableConfig() *KeenableSearchConfig {
	return &KeenableSearchConfig{
		APIKey:     "",
		BaseURL:    DefaultKeenableBaseURL,
		Timeout:    15,
		MaxResults: 10,
	}
}

// NewKeenableSearchClient creates a new Keenable search client with the given config.
func NewKeenableSearchClient(config *KeenableSearchConfig) *KeenableSearchClient {
	if config == nil {
		config = NewDefaultKeenableConfig()
	}
	return &KeenableSearchClient{Config: config}
}

// Search performs a search query using the Keenable Search API.
func (c *KeenableSearchClient) Search(query string) (*KeenableSearchResponse, error) {
	return c.SearchWithCustomParams(query, nil)
}

// SearchWithCustomParams performs a search with optional custom parameters.
func (c *KeenableSearchClient) SearchWithCustomParams(query string, customParams *KeenableSearchRequest) (*KeenableSearchResponse, error) {
	if c.Config.APIKey == "" {
		return nil, errors.New("keenable search api key is required")
	}
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("search query is required")
	}

	reqBody := &KeenableSearchRequest{
		Query:      query,
		MaxResults: c.Config.MaxResults,
		Mode:       c.Config.Mode,
	}
	if customParams != nil {
		if customParams.Query != "" {
			reqBody.Query = customParams.Query
		}
		if customParams.MaxResults > 0 {
			reqBody.MaxResults = customParams.MaxResults
		}
		if customParams.Mode != "" {
			reqBody.Mode = customParams.Mode
		}
		if customParams.Site != "" {
			reqBody.Site = customParams.Site
		}
		if len(customParams.ExcludeDomains) > 0 {
			reqBody.ExcludeDomains = customParams.ExcludeDomains
		}
		if customParams.PublishedAfter != "" {
			reqBody.PublishedAfter = customParams.PublishedAfter
		}
		if customParams.PublishedBefore != "" {
			reqBody.PublishedBefore = customParams.PublishedBefore
		}
	}

	if reqBody.MaxResults < 1 {
		reqBody.MaxResults = 10
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}

	baseURL := c.Config.BaseURL
	if baseURL == "" {
		baseURL = DefaultKeenableBaseURL
	}
	isHttps := strings.HasPrefix(baseURL, "https://")

	opts := []lowhttp.LowhttpOpt{
		lowhttp.WithHttps(isHttps),
		lowhttp.WithTimeoutFloat(c.Config.Timeout),
	}
	if c.Config.Proxy != "" {
		opts = append(opts, lowhttp.WithProxy(c.Config.Proxy))
	}

	raw, err := Request("POST", baseURL, map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
		"Authorization": "Bearer " + c.Config.APIKey,
		"User-Agent":    "Yaklang-KeenableSearch/1.0",
	}, nil, bodyBytes, opts...)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}

	body := lowhttp.GetHTTPPacketBody(raw)
	statusCode := lowhttp.GetStatusCodeFromResponse(raw)
	if statusCode < 200 || statusCode >= 300 {
		return nil, fmt.Errorf("keenable search request returned status code %d: %s", statusCode, string(body))
	}

	var result KeenableSearchResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse keenable search results: %w", err)
	}
	return &result, nil
}
