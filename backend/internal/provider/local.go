package provider

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

var (
	titlePattern     = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)
	metaPattern      = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	attrPattern      = regexp.MustCompile(`(?is)([a-z_:][-a-z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	tagPattern       = regexp.MustCompile(`(?is)<[^>]+>`)
	scriptPattern    = regexp.MustCompile(`(?is)<(?:script|style|noscript)\b[^>]*>.*?</(?:script|style|noscript)>`)
	bodyStartPattern = regexp.MustCompile(`(?is)<body\b[^>]*>`)
)

type LocalProvider struct {
	client   *http.Client
	maxBytes int64
}

func NewLocalProvider(client *http.Client, maxBytes int64) *LocalProvider {
	if client == nil {
		client = http.DefaultClient
	}
	if maxBytes <= 0 {
		maxBytes = maxEvidenceContentBytes
	}
	return &LocalProvider{client: client, maxBytes: maxBytes}
}

func (p *LocalProvider) Name() domain.ProviderName { return domain.ProviderLocal }

func (p *LocalProvider) Resolve(ctx context.Context, bookmark domain.Bookmark) domain.ProviderOutcome {
	attempt := domain.Attempt{
		Provider:    domain.ProviderLocal,
		Operation:   "scrape",
		AttemptedAt: time.Now().UTC(),
	}
	outcome := domain.ProviderOutcome{Attempts: []domain.Attempt{attempt}}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, bookmark.URL, nil)
	if err != nil {
		return localFailure(outcome, err, false)
	}
	request.Header.Set("Accept", "text/html,application/xhtml+xml")

	response, err := p.client.Do(request)
	if err != nil {
		return localFailure(outcome, err, true)
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return localFailure(outcome, fmt.Errorf("HTTP %d", response.StatusCode), response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500)
	}
	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	if contentType != "" && !strings.Contains(contentType, "text/html") && !strings.Contains(contentType, "application/xhtml+xml") {
		return localFailure(outcome, errors.New("response is not HTML"), false)
	}

	readLimit := p.maxBytes
	if readLimit > maxEvidenceContentBytes {
		readLimit = maxEvidenceContentBytes
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, readLimit+1))
	if err != nil {
		return localFailure(outcome, err, true)
	}
	transportTruncated := int64(len(body)) > readLimit
	if transportTruncated {
		body = body[:readLimit]
	}
	source := string(body)
	metadata := extractHTMLMetadata(source)
	setEvidenceContent(&metadata, extractHTMLBody(source), transportTruncated)
	metadata.Excerpt = compactText(metadata.Content, 1500)
	metadata.Provider = domain.ProviderLocal
	metadata.StatusCode = response.StatusCode
	metadata.EvidenceURL = bookmark.URL
	metadata.FetchedAt = time.Now().UTC()
	if response.Request != nil && response.Request.URL != nil {
		metadata.FinalURL = response.Request.URL.String()
	}
	if !metadata.Usable() {
		return localFailure(outcome, errors.New("HTML contains no usable metadata"), false)
	}

	outcome.Evidence = metadata
	outcome.Attempts[0].Status = "success"
	return outcome
}

func localFailure(outcome domain.ProviderOutcome, err error, retryable bool) domain.ProviderOutcome {
	outcome.Err = err
	outcome.Attempts[0].Status = "failed"
	outcome.Attempts[0].Retryable = retryable
	outcome.Attempts[0].Error = err.Error()
	return outcome
}

func extractHTMLMetadata(source string) domain.Evidence {
	var evidence domain.Evidence
	if match := titlePattern.FindStringSubmatch(source); len(match) > 1 {
		evidence.Title = cleanHTMLText(match[1], 240)
	}
	for _, tag := range metaPattern.FindAllString(source, -1) {
		attributes := parseAttributes(tag)
		content := cleanHTMLText(attributes["content"], 500)
		switch strings.ToLower(attributes["name"]) {
		case "description":
			if evidence.Description == "" {
				evidence.Description = content
			}
		}
		switch strings.ToLower(attributes["property"]) {
		case "og:title":
			if evidence.Title == "" {
				evidence.Title = content
			}
		case "og:description":
			if evidence.Description == "" {
				evidence.Description = content
			}
		case "og:site_name":
			evidence.SiteName = content
		}
	}
	return evidence
}

func extractHTMLBody(source string) string {
	source = scriptPattern.ReplaceAllString(source, " ")
	if location := bodyStartPattern.FindStringIndex(source); location != nil {
		source = source[location[1]:]
	}
	return cleanHTMLText(source, 0)
}

func parseAttributes(tag string) map[string]string {
	attributes := make(map[string]string)
	for _, match := range attrPattern.FindAllStringSubmatch(tag, -1) {
		value := match[2]
		if value == "" {
			value = match[3]
		}
		if value == "" {
			value = match[4]
		}
		attributes[strings.ToLower(match[1])] = html.UnescapeString(value)
	}
	return attributes
}

func cleanHTMLText(value string, limit int) string {
	value = html.UnescapeString(tagPattern.ReplaceAllString(value, ""))
	value = strings.Join(strings.Fields(value), " ")
	if limit > 0 && len([]rune(value)) > limit {
		value = string([]rune(value)[:limit])
	}
	return value
}
