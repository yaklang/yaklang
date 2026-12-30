package searchers

import (
	"fmt"
	"time"

	"github.com/yaklang/yaklang/common/omnisearch/ostype"
)

type OmniSearchApiSearchClient struct{}

func NewOmniSearchApiSearchClient() *OmniSearchApiSearchClient {
	return &OmniSearchApiSearchClient{}
}

func (c *OmniSearchApiSearchClient) GetType() ostype.SearcherType {
	return ostype.SearcherTypeSearchApi
}

// Search maps config.Page straight to a Google page, which holds about 10
// results. The API has no page size parameter, so config.PageSize can only
// shorten a page: asking for more than 10 still returns one Google page.
func (c *OmniSearchApiSearchClient) Search(query string, config *ostype.SearchConfig) ([]*ostype.OmniSearchResult, error) {
	searchApiConfig := NewDefaultSearchApiConfig()
	if config.ApiKey != "" {
		searchApiConfig.APIKey = config.ApiKey
	}
	if config.Timeout < 0 {
		return nil, fmt.Errorf("searchapi search timeout must not be negative")
	}
	if config.Timeout > 0 {
		searchApiConfig.Timeout = searchApiTimeoutSeconds(config.Timeout)
	}
	if config.BaseURL != "" {
		searchApiConfig.BaseURL = config.BaseURL
	}
	if config.Proxy != "" {
		searchApiConfig.Proxy = config.Proxy
	}

	response, err := NewSearchApiClient(searchApiConfig).Search(query, config.Page)
	if err != nil {
		return nil, err
	}

	res := make([]*ostype.OmniSearchResult, 0, len(response.OrganicResults))
	for _, result := range response.OrganicResults {
		if config.PageSize > 0 && len(res) >= config.PageSize {
			break
		}
		if result.Link == "" {
			continue
		}
		title := result.Title
		// A link_token means Link is a Google redirect, so name the real site.
		if result.LinkToken != "" && result.Domain != "" {
			title = fmt.Sprintf("%s (%s)", title, result.Domain)
		}
		res = append(res, &ostype.OmniSearchResult{
			Title:   title,
			URL:     result.Link,
			Content: result.Snippet,
			Age:     result.Date,
			Source:  c.GetType().String(),
		})
	}
	return res, nil
}

// Yak's omnisearch.timeout(10) arrives as Duration(10), meaning seconds, while
// Go callers pass real durations such as 10*time.Second. Values below 1ms are
// treated as the raw Yak-style second count.
func searchApiTimeoutSeconds(d time.Duration) float64 {
	if d < time.Millisecond {
		return float64(d)
	}
	return d.Seconds()
}
