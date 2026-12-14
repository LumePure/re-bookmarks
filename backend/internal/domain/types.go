package domain

import (
	"net/url"
	"strings"
	"time"
)

type ProviderName string

const (
	ProviderFirecrawl ProviderName = "firecrawl"
	ProviderJina      ProviderName = "jina"
	ProviderTavily    ProviderName = "tavily"
	ProviderExa       ProviderName = "exa"
	ProviderLocal     ProviderName = "local"
)

type Bookmark struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	URL   string   `json:"url"`
	Path  []string `json:"path,omitempty"`
}

type Evidence struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// SearchDescription preserves the short description returned by a search
	// provider. It is kept separate from Description so downstream generation
	// can distinguish page metadata from search evidence.
	SearchDescription string `json:"searchDescription,omitempty"`
	SiteName          string `json:"siteName,omitempty"`
	// Content contains the cleaned, persisted page body (bounded by the
	// provider layer). Excerpt remains the short classifier-facing preview.
	Content     string       `json:"content,omitempty"`
	Excerpt     string       `json:"excerpt,omitempty"`
	ContentHash string       `json:"contentHash,omitempty"`
	Truncated   bool         `json:"truncated,omitempty"`
	FinalURL    string       `json:"finalUrl,omitempty"`
	EvidenceURL string       `json:"evidenceUrl,omitempty"`
	Provider    ProviderName `json:"provider"`
	StatusCode  int          `json:"statusCode,omitempty"`
	FetchedAt   time.Time    `json:"fetchedAt"`
}

// ClassificationExcerpt returns a bounded body preview. Stored full content stays
// available for the knowledge record, but AI classification sees only this excerpt.
func (e Evidence) ClassificationExcerpt() string {
	text := e.githubAboutExcerpt()
	if text == "" {
		text = e.Excerpt
	}
	if strings.TrimSpace(text) == "" {
		text = e.Content
	}
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > 2200 {
		return string(runes[:2200])
	}
	return text
}

// GitHub page previews often start with navigation and file tables; the saved
// page body also contains the repository's own About section near its end.
func (e Evidence) githubAboutExcerpt() string {
	source := e.EvidenceURL
	if source == "" {
		source = e.FinalURL
	}
	parsed, err := url.Parse(source)
	if err != nil || strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.") != "github.com" {
		return ""
	}
	start := strings.LastIndex(e.Content, "## About ")
	if start < 0 {
		return ""
	}
	about := e.Content[start+len("## About "):]
	for _, marker := range []string{" ### ", " ## "} {
		if end := strings.Index(about, marker); end >= 0 {
			about = about[:end]
		}
	}
	about = strings.TrimSpace(about)
	if len([]rune(about)) < 30 {
		return ""
	}
	return about
}

// MatchesRequestedURL rejects a search fallback that found another website or
// another GitHub repository. Direct scrapes may follow legitimate redirects.
func (e Evidence) MatchesRequestedURL(rawURL string) bool {
	if strings.TrimSpace(e.SearchDescription) == "" {
		return true
	}
	requested, requestErr := url.Parse(rawURL)
	evidenceURL := e.EvidenceURL
	if evidenceURL == "" {
		evidenceURL = e.FinalURL
	}
	found, foundErr := url.Parse(evidenceURL)
	if requestErr != nil || foundErr != nil || requested.Hostname() == "" || found.Hostname() == "" {
		return false
	}
	requestedHost := strings.TrimPrefix(strings.ToLower(requested.Hostname()), "www.")
	foundHost := strings.TrimPrefix(strings.ToLower(found.Hostname()), "www.")
	if requestedHost != foundHost {
		return false
	}
	if requestedHost != "github.com" {
		return true
	}
	originalParts := strings.Split(strings.Trim(requested.EscapedPath(), "/"), "/")
	foundParts := strings.Split(strings.Trim(found.EscapedPath(), "/"), "/")
	return len(originalParts) >= 2 && len(foundParts) >= 2 &&
		strings.EqualFold(originalParts[0], foundParts[0]) && strings.EqualFold(originalParts[1], foundParts[1])
}
func (e Evidence) Usable() bool {
	return strings.TrimSpace(e.Content) != "" || strings.TrimSpace(e.Excerpt) != "" || strings.TrimSpace(e.Description) != "" || strings.TrimSpace(e.SearchDescription) != ""
}

type Attempt struct {
	Provider    ProviderName `json:"provider"`
	Operation   string       `json:"operation"`
	Status      string       `json:"status,omitempty"`
	Retryable   bool         `json:"retryable,omitempty"`
	RequestID   string       `json:"requestId,omitempty"`
	Error       string       `json:"error,omitempty"`
	AttemptedAt time.Time    `json:"attemptedAt,omitempty"`
}

type ProviderOutcome struct {
	Evidence Evidence
	Attempts []Attempt
	Err      error
}

type Resolution struct {
	Evidence Evidence  `json:"evidence"`
	Attempts []Attempt `json:"attempts"`
}
