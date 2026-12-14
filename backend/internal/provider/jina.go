package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

type JinaProvider struct {
	client  *http.Client
	baseURL string
	apiKey  string
}

type jinaDocument struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Content     string `json:"content"`
}

func NewJinaProvider(client *http.Client, baseURL, apiKey string) *JinaProvider {
	if client == nil {
		client = http.DefaultClient
	}
	return &JinaProvider{client: client, baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey}
}

func (p *JinaProvider) Name() domain.ProviderName { return domain.ProviderJina }

func (p *JinaProvider) Resolve(ctx context.Context, bookmark domain.Bookmark) domain.ProviderOutcome {
	attempt := newAttempt(domain.ProviderJina, "scrape")
	outcome := domain.ProviderOutcome{Attempts: []domain.Attempt{attempt}}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/"+bookmark.URL, nil)
	if err != nil {
		return jinaFailure(outcome, err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Token-Budget", "2000")
	request.Header.Set("X-Retain-Images", "none")
	if p.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+p.apiKey)
	}

	response, err := p.client.Do(request)
	if err != nil {
		return jinaFailure(outcome, fmt.Errorf("call Jina Reader: %w", err))
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 32*1024))
		return jinaFailure(outcome, providerHTTPError{StatusCode: response.StatusCode})
	}

	var payload struct {
		Data jinaDocument `json:"data"`
		jinaDocument
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxProviderResponseBytes)).Decode(&payload); err != nil {
		return jinaFailure(outcome, fmt.Errorf("decode Jina Reader response: %w", err))
	}
	document := payload.Data
	if document.Title == "" && document.Content == "" {
		document = payload.jinaDocument
	}
	evidenceURL := firstNonEmpty(document.URL, bookmark.URL)
	outcome.Evidence = domain.Evidence{
		Title:       compactText(document.Title, 240),
		Description: compactText(document.Description, 500),
		Excerpt:     compactText(document.Content, 1500),
		FinalURL:    evidenceURL,
		EvidenceURL: evidenceURL,
		Provider:    domain.ProviderJina,
		StatusCode:  response.StatusCode,
		FetchedAt:   time.Now().UTC(),
	}
	setEvidenceContent(&outcome.Evidence, document.Content, false)
	if !outcome.Evidence.Usable() {
		return jinaFailure(outcome, fmt.Errorf("Jina Reader returned no usable evidence"))
	}
	outcome.Attempts[0].Status = "success"
	return outcome
}

func jinaFailure(outcome domain.ProviderOutcome, err error) domain.ProviderOutcome {
	outcome.Err = err
	outcome.Attempts[0] = failAttempt(outcome.Attempts[0], err)
	return outcome
}
