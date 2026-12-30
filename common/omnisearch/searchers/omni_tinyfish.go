package searchers

import (
	"context"
	"fmt"
	"time"

	"github.com/yaklang/yaklang/common/log"

	"github.com/yaklang/yaklang/common/omnisearch/ostype"
)

// TinySearch answers 10 results per page, pages 0 to 10.
const tinyfishPageSize = 10

// Pages 0 to 10 give at most 110 results per query.
const tinyfishMaxResults = (tinyfishMaxPage + 1) * tinyfishPageSize

type OmniTinyfishSearchClient struct{}

func NewOmniTinyfishSearchClient() *OmniTinyfishSearchClient {
	return &OmniTinyfishSearchClient{}
}

func (c *OmniTinyfishSearchClient) GetType() ostype.SearcherType {
	return ostype.SearcherTypeTinyfish
}

func (c *OmniTinyfishSearchClient) Search(query string, config *ostype.SearchConfig) ([]*ostype.OmniSearchResult, error) {
	tinyfishConfig := NewDefaultTinyfishConfig()
	if config.ApiKey != "" {
		tinyfishConfig.APIKey = config.ApiKey
	}
	if config.Timeout < 0 {
		return nil, fmt.Errorf("tinyfish search timeout must not be negative")
	}
	if config.Timeout > 0 {
		tinyfishConfig.Timeout = tinyfishTimeoutSeconds(config.Timeout)
	}
	if config.BaseURL != "" {
		tinyfishConfig.BaseURL = config.BaseURL
	}
	if config.Proxy != "" {
		tinyfishConfig.Proxy = config.Proxy
	}

	page := config.Page
	if page < 1 {
		page = 1
	}
	pageSize := config.PageSize
	if pageSize < 1 {
		pageSize = tinyfishPageSize
	}
	if pageSize > tinyfishMaxResults {
		pageSize = tinyfishMaxResults
	}
	maxPage := 1 + (tinyfishMaxResults-1)/pageSize
	if page > maxPage {
		return nil, fmt.Errorf("tinyfish search returns at most %d results; page %d with page size %d is out of range", tinyfishMaxResults, page, pageSize)
	}

	offset := (page - 1) * pageSize
	firstPage := offset / tinyfishPageSize
	lastPage := (offset + pageSize - 1) / tinyfishPageSize
	if lastPage > tinyfishMaxPage {
		lastPage = tinyfishMaxPage
	}

	client := NewTinyfishSearchClient(tinyfishConfig)
	skip := offset - firstPage*tinyfishPageSize
	// The timeout covers the whole search; each page gets only what is left.
	deadline := time.Now().Add(time.Duration(tinyfishConfig.Timeout * float64(time.Second)))
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	var window []TinyfishResult
	for p := firstPage; p <= lastPage; p++ {
		haveResults := p > firstPage && len(window) > skip
		remaining := time.Until(deadline).Seconds()
		if remaining <= 0 {
			if haveResults {
				log.Warnf("tinyfish search timed out before page %d, returning earlier pages", p)
				break
			}
			return nil, fmt.Errorf("tinyfish search timed out after %gs", tinyfishConfig.Timeout)
		}
		response, err := client.searchWithTimeout(ctx, remaining, query, &TinyfishSearchRequest{Page: p})
		if err != nil {
			// Keep the pages already fetched when a later page fails.
			if haveResults {
				log.Warnf("tinyfish search page %d failed, returning earlier pages: %v", p, err)
				break
			}
			return nil, err
		}
		window = append(window, response.Results...)
		if len(response.Results) < tinyfishPageSize {
			break
		}
	}

	if skip >= len(window) {
		return []*ostype.OmniSearchResult{}, nil
	}
	window = window[skip:]
	if len(window) > pageSize {
		window = window[:pageSize]
	}

	res := make([]*ostype.OmniSearchResult, 0, len(window))
	for _, result := range window {
		res = append(res, &ostype.OmniSearchResult{
			Title:   result.Title,
			URL:     result.URL,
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
func tinyfishTimeoutSeconds(d time.Duration) float64 {
	if d < time.Millisecond {
		return float64(d)
	}
	return d.Seconds()
}
