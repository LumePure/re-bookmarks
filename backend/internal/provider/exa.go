package provider

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

type ExaProvider struct {
	client  *http.Client
	baseURL string
	apiKey  string
}

type exaResult struct {
	Title      string   `json:"title"`
	URL        string   `json:"url"`
	Text       string   `json:"text"`
	Highlights []string `json:"highlights"`
}

func NewExaProvider(client *http.Client, baseURL, apiKey string) *ExaProvider {
	if client == nil {
		client = http.DefaultClient
	}
	return &ExaProvider{client: client, baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey}
}

func (p *ExaProvider) Name() domain.ProviderName { return domain.ProviderExa }

func (p *ExaProvider) Resolve(ctx context.Context, bookmark domain.Bookmark) domain.ProviderOutcome {
	query := searchQuery(bookmark.URL)
	searchAttempt := newAttempt(domain.ProviderExa, "search")
	var searchResponse struct {
		RequestID string      `json:"requestId"`
		Results   []exaResult `json:"results"`
	}
	err := postJSON(ctx, p.client, p.baseURL+"/search", p.headers(), map[string]any{
		"query":      query,
		"type":       "auto",
		"numResults": 3,
	}, &searchResponse)
	if err != nil {
		searchAttempt = failAttempt(searchAttempt, err)
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt}, Err: err}
	}
	searchAttempt.Status = "success"
	searchAttempt.RequestID = searchResponse.RequestID
	if len(searchResponse.Results) == 0 {
		err = errors.New("Exa search returned no results")
		searchAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt}, Err: err}
	}

	best, found := firstRelatedExaResult(bookmark, searchResponse.Results)
	if !found {
		err = errors.New("Exa search returned no related results")
		searchAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt}, Err: err}
	}
	contentsAttempt := newAttempt(domain.ProviderExa, "contents")
	var contentsResponse struct {
		RequestID string      `json:"requestId"`
		Results   []exaResult `json:"results"`
	}
	err = postJSON(ctx, p.client, p.baseURL+"/contents", p.headers(), map[string]any{
		"ids": []string{best.URL},
		"highlights": map[string]any{
			"query": "identify the page topic and primary use for bookmark classification: " + query,
		},
	}, &contentsResponse)
	if err != nil {
		contentsAttempt = failAttempt(contentsAttempt, err)
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt, contentsAttempt}, Err: err}
	}
	contentsAttempt.Status = "success"
	contentsAttempt.RequestID = contentsResponse.RequestID
	if len(contentsResponse.Results) == 0 {
		err = errors.New("Exa contents returned no results")
		contentsAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt, contentsAttempt}, Err: err}
	}

	content := contentsResponse.Results[0]
	excerpt := strings.Join(content.Highlights, " ")
	if excerpt == "" {
		excerpt = content.Text
	}
	searchDescription := best.Text
	if searchDescription == "" {
		searchDescription = strings.Join(best.Highlights, " ")
	}
	evidenceURL := firstNonEmpty(content.URL, best.URL)
	if !relatedSearchResult(bookmark.URL, evidenceURL) {
		err = errors.New("Exa contents returned an unrelated URL")
		contentsAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt, contentsAttempt}, Err: err}
	}
	evidence := domain.Evidence{
		Title:             compactText(firstNonEmpty(content.Title, best.Title), 240),
		SearchDescription: compactText(searchDescription, 500),
		Excerpt:           compactText(excerpt, 1500),
		FinalURL:          evidenceURL,
		EvidenceURL:       evidenceURL,
		Provider:          domain.ProviderExa,
		StatusCode:        http.StatusOK,
		FetchedAt:         time.Now().UTC(),
	}
	setEvidenceContent(&evidence, firstNonEmpty(content.Text, excerpt), false)
	if !evidence.Usable() {
		err = errors.New("Exa returned no usable evidence")
		contentsAttempt.Status = "insufficient"
		return domain.ProviderOutcome{Attempts: []domain.Attempt{searchAttempt, contentsAttempt}, Err: err}
	}
	return domain.ProviderOutcome{Evidence: evidence, Attempts: []domain.Attempt{searchAttempt, contentsAttempt}}
}

func (p *ExaProvider) headers() map[string]string {
	return map[string]string{"x-api-key": p.apiKey}
}

func firstRelatedExaResult(bookmark domain.Bookmark, results []exaResult) (exaResult, bool) {
	for _, result := range results {
		if relatedSearchResult(bookmark.URL, result.URL) {
			return result, true
		}
	}
	return exaResult{}, false
}
