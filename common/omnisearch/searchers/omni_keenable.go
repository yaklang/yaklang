package searchers

import "github.com/yaklang/yaklang/common/omnisearch/ostype"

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

	client := NewKeenableSearchClient(keenableConfig)
	maxResult := config.PageSize * config.Page
	if maxResult < 1 {
		maxResult = keenableConfig.MaxResults
	}

	response, err := client.SearchWithCustomParams(query, &KeenableSearchRequest{
		Query:      query,
		MaxResults: maxResult,
	})
	if err != nil {
		return nil, err
	}

	searchResult := response.Results
	if config.Page > 1 && len(searchResult) > (config.Page-1)*config.PageSize {
		searchResult = searchResult[(config.Page-1)*config.PageSize:]
	}

	var res []*ostype.OmniSearchResult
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
