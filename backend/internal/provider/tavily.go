package provider

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

type TavilyProvider struct {
	client  *http.Client
	baseURL string
	apiKey  string
}

type tavilySearchResult struct {
	Title   string  `json:"title"`
	URL     string  `json:"url"`
	Content string  `json:"content"`
	Score   float64 `json:"score"`
}

func NewTavilyProvider(client *http.Client, baseURL, apiKey string) *TavilyProvider {
	if client == nil {
		client = http.DefaultClient
	}
	return &TavilyProvider{client: client, baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey}
}

func (p *TavilyProvider) Name() domain.ProviderName { return domain.ProviderTavily }

func (p *TavilyProvider) Resolve(ctx context.Context, bookmark domain.Bookmark) domain.ProviderOutcome {
	searchAttempt := newAttempt(domain.ProviderTavily, "search")
	var searchResponse struct {
		RequestID string               `json:"request_id"`
		Results   []tavilySearchResult `json:"results"`
	}
	err := postJSON(ctx, p.client, p.baseURL+"/search", p.headers(), map[string]any{
		"query":          searchQuery(bookmark.URL),
		"search_depth":   "basic",
		"max_results":    3,
		"include_answer": false,
	}, &searchResponse)
	if err != nil {
		searchAttempt = failAttempt(searchAttempt, err)
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt}, Err: err}
	}
	searchAttempt.Status = "success"
	searchAttempt.RequestID = searchResponse.RequestID
	if len(searchResponse.Results) == 0 {
		err = errors.New("Tavily search returned no results")
		searchAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt}, Err: err}
	}

	best, found := firstRelatedTavilyResult(bookmark, searchResponse.Results)
	if !found {
		err = errors.New("Tavily search returned no related results")
		searchAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt}, Err: err}
	}
	extractAttempt := newAttempt(domain.ProviderTavily, "extract")
	var extractResponse struct {
		RequestID string `json:"request_id"`
		Results   []struct {
			URL        string `json:"url"`
			RawContent string `json:"raw_content"`
		} `json:"results"`
	}
	err = postJSON(ctx, p.client, p.baseURL+"/extract", p.headers(), map[string]any{
		"urls":          []string{best.URL},
		"extract_depth": "basic",
		"format":        "markdown",
	}, &extractResponse)
	if err != nil {
		extractAttempt = failAttempt(extractAttempt, err)
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt, extractAttempt}, Err: err}
	}
	extractAttempt.Status = "success"
	extractAttempt.RequestID = extractResponse.RequestID
	if len(extractResponse.Results) == 0 {
		err = errors.New("Tavily extract returned no results")
		extractAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt, extractAttempt}, Err: err}
	}

	extracted := extractResponse.Results[0]
	evidenceURL := firstNonEmpty(extracted.URL, best.URL)
	if !relatedSearchResult(bookmark.URL, evidenceURL) {
		err = errors.New("Tavily extract returned an unrelated URL")
		extractAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt, extractAttempt}, Err: err}
	}
	evidence := domain.Evidence{
		Title:             compactText(best.Title, 240),
		Description:       compactText(best.Content, 500),
		SearchDescription: compactText(best.Content, 500),
		Excerpt:           compactText(extracted.RawContent, 1500),
		FinalURL:          evidenceURL,
		EvidenceURL:       evidenceURL,
		Provider:          domain.ProviderTavily,
		StatusCode:        http.StatusOK,
		FetchedAt:         time.Now().UTC(),
	}
	setEvidenceContent(&evidence, extracted.RawContent, false)
	if !evidence.Usable() {
		err = errors.New("Tavily returned no usable evidence")
		extractAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt, extractAttempt}, Err: err}
	}
	return domain.ProviderOutcome{Evidence: evidence, Attempts: []domain.Attempt{searchAttempt, extractAttempt}}
}

func (p *TavilyProvider) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + p.apiKey}
}

func firstRelatedTavilyResult(bookmark domain.Bookmark, results []tavilySearchResult) (tavilySearchResult, bool) {
	for _, result := range results {
		if relatedSearchResult(bookmark.URL, result.URL) {
			return result, true
		}
	}
	return tavilySearchResult{}, false
}
