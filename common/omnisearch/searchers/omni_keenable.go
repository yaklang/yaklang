package searchers

import "github.com/yaklang/yaklang/common/omnisearch/ostype"

const maxKeenableResults = 50

type OmniKeenableSearchClient struct{}

func NewOmniKeenableSearchClient() *OmniKeenableSearchClient {
	return &OmniKeenableSearchClient{}
}

func (c *OmniKeenableSearchClient) GetType() ostype.SearcherType {
	return ostype.SearcherTypeKeenable
}

func (c *OmniKeenableSearchClient) Search(query string, config *ostype.SearchConfig) ([]*ostype.OmniSearchResult, error) {
	keenableConfig := NewDefaultKeenableConfig()
	if config.ApiKey != "" {
		keenableConfig.APIKey = config.ApiKey
	}
	if config.Timeout != 0 {
		keenableConfig.Timeout = float64(config.Timeout)
	}
	if config.BaseURL != "" {
		keenableConfig.BaseURL = config.BaseURL
	}
	if config.Proxy != "" {
		keenableConfig.Proxy = config.Proxy
	}

	page := config.Page
	if page < 1 {
		page = 1
	}
	pageSize := config.PageSize
	if pageSize < 1 {
		pageSize = keenableConfig.MaxResults
	}

	offset := (page - 1) * pageSize
	if offset >= maxKeenableResults {
		return []*ostype.OmniSearchResult{}, nil
	}

	prefixLen := offset + pageSize
	if prefixLen > maxKeenableResults {
		prefixLen = maxKeenableResults
	}

	client := NewKeenableSearchClient(keenableConfig)
	response, err := client.SearchWithCustomParams(query, &KeenableSearchRequest{
		Query:      query,
		MaxResults: prefixLen,
	})
	if err != nil {
		return nil, err
	}

	if offset >= len(response.Results) {
		return []*ostype.OmniSearchResult{}, nil
	}
	end := offset + pageSize
	if end > len(response.Results) {
		end = len(response.Results)
	}
	searchResult := response.Results[offset:end]

	res := make([]*ostype.OmniSearchResult, 0, len(searchResult))
	for _, result := range searchResult {
		res = append(res, &ostype.OmniSearchResult{
			Title:   result.Title,
			URL:     result.URL,
			Content: result.Snippet,
			Age:     result.PublishedAt,
			Source:  c.GetType().String(),
		})
	}
	return res, nil
}
