package provider

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

type FirecrawlProvider struct {
	client  *http.Client
	baseURL string
	apiKey  string
}

type firecrawlMetadata struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	SourceURL   string `json:"sourceURL"`
	URL         string `json:"url"`
	StatusCode  int    `json:"statusCode"`
}

type firecrawlPage struct {
	Title       string            `json:"title"`
	Description string            `json:"description"`
	URL         string            `json:"url"`
	Markdown    string            `json:"markdown"`
	Metadata    firecrawlMetadata `json:"metadata"`
}

func NewFirecrawlProvider(client *http.Client, baseURL, apiKey string) *FirecrawlProvider {
	if client == nil {
		client = http.DefaultClient
	}
	return &FirecrawlProvider{
		client:  client,
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
	}
}

func (p *FirecrawlProvider) Name() domain.ProviderName { return domain.ProviderFirecrawl }

func (p *FirecrawlProvider) Resolve(ctx context.Context, bookmark domain.Bookmark) domain.ProviderOutcome {
	scraped, scrapeAttempt, scrapeErr := p.scrape(ctx, bookmark.URL)
	outcome := domain.ProviderOutcome{Attempts: []domain.Attempt{scrapeAttempt}}
	if scrapeErr == nil && scraped.Usable() {
		outcome.Evidence = scraped
		return outcome
	}

	searched, searchAttempt, searchErr := p.search(ctx, bookmark)
	outcome.Attempts = append(outcome.Attempts, searchAttempt)
	if searchErr == nil && searched.Usable() {
		outcome.Evidence = searched
		return outcome
	}
	if searchErr != nil {
		outcome.Err = searchErr
	} else if scrapeErr != nil {
		outcome.Err = scrapeErr
	} else {
		outcome.Err = errors.New("firecrawl returned no usable evidence")
	}
	return outcome
}

func (p *FirecrawlProvider) scrape(ctx context.Context, targetURL string) (domain.Evidence, domain.Attempt, error) {
	attempt := newAttempt(domain.ProviderFirecrawl, "scrape")
	var response struct {
		Success bool          `json:"success"`
		Data    firecrawlPage `json:"data"`
	}
	err := postJSON(ctx, p.client, p.baseURL+"/v2/scrape", p.headers(), map[string]any{
		"url":             targetURL,
		"formats":         []string{"markdown"},
		"onlyMainContent": true,
		"storeInCache":    true,
	}, &response)
	if err != nil {
		return domain.Evidence{}, failAttempt(attempt, err), err
	}
	evidence := firecrawlEvidence(response.Data, targetURL, false)
	if !evidence.Usable() {
		attempt.Status = "insufficient"
		return evidence, attempt, nil
	}
	attempt.Status = "success"
	return evidence, attempt, nil
}

func (p *FirecrawlProvider) search(ctx context.Context, bookmark domain.Bookmark) (domain.Evidence, domain.Attempt, error) {
	attempt := newAttempt(domain.ProviderFirecrawl, "search")
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Web []firecrawlPage `json:"web"`
		} `json:"data"`
	}
	err := postJSON(ctx, p.client, p.baseURL+"/v2/search", p.headers(), map[string]any{
		"query":   searchQuery(bookmark.URL),
		"limit":   3,
		"sources": []string{"web"},
		"safe":    true,
		"scrapeOptions": map[string]any{
			"formats":         []string{"markdown"},
			"onlyMainContent": true,
		},
	}, &response)
	if err != nil {
		return domain.Evidence{}, failAttempt(attempt, err), err
	}
	for _, page := range response.Data.Web {
		if !relatedSearchResult(bookmark.URL, firstNonEmpty(page.Metadata.SourceURL, page.Metadata.URL, page.URL)) {
			continue
		}
		evidence := firecrawlEvidence(page, page.URL, true)
		if evidence.Usable() {
			attempt.Status = "success"
			return evidence, attempt, nil
		}
	}
	attempt.Status = "insufficient"
	return domain.Evidence{}, attempt, nil
}

func (p *FirecrawlProvider) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + p.apiKey}
}

func firecrawlEvidence(page firecrawlPage, requestedURL string, fromSearch bool) domain.Evidence {
	title := firstNonEmpty(page.Metadata.Title, page.Title)
	description := firstNonEmpty(page.Metadata.Description, page.Description)
	evidenceURL := firstNonEmpty(page.Metadata.SourceURL, page.Metadata.URL, page.URL, requestedURL)
	evidence := domain.Evidence{
		Title:       compactText(title, 240),
		Description: compactText(description, 500),
		Excerpt:     compactText(page.Markdown, 1500),
		FinalURL:    evidenceURL,
		EvidenceURL: evidenceURL,
		Provider:    domain.ProviderFirecrawl,
		StatusCode:  page.Metadata.StatusCode,
		FetchedAt:   time.Now().UTC(),
	}
	if fromSearch {
		evidence.SearchDescription = compactText(description, 500)
	}
	setEvidenceContent(&evidence, page.Markdown, false)
	return evidence
}

func searchQuery(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return ""
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	parsed.RawFragment = ""
	return strings.ToLower(parsed.Hostname()) + " " + parsed.String()
}

func newAttempt(provider domain.ProviderName, operation string) domain.Attempt {
	return domain.Attempt{Provider: provider, Operation: operation, AttemptedAt: time.Now().UTC()}
}

func failAttempt(attempt domain.Attempt, err error) domain.Attempt {
	attempt.Status = "failed"
	attempt.Retryable = retryableProviderError(err)
	attempt.Error = err.Error()
	return attempt
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
