package provider

import (
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestSearchResultRelevanceUsesURLInsteadOfSavedTitle(t *testing.T) {
	bookmark := domain.Bookmark{
		URL: "https://example.com/original",
	}
	tests := []struct {
		name      string
		resultURL string
		want      bool
	}{
		{name: "same host", resultURL: "https://example.com/recovered", want: true},
		{name: "different host", resultURL: "https://docs.example.net", want: false},
		{name: "unrelated result", resultURL: "https://unrelated.example.net", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := relatedSearchResult(bookmark.URL, test.resultURL); got != test.want {
				t.Fatalf("relatedSearchResult() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestGitHubSearchResultMustMatchRepository(t *testing.T) {
	bookmark := domain.Bookmark{
		URL: "https://github.com/acme/alpha/blob/main/README.md?tab=readme#usage",
	}
	tests := []struct {
		name      string
		resultURL string
		want      bool
	}{
		{name: "same repository root", resultURL: "https://github.com/acme/alpha", want: true},
		{name: "same repository content", resultURL: "https://www.github.com/acme/alpha/issues/1", want: true},
		{name: "different repository", resultURL: "https://github.com/acme/beta", want: false},
		{name: "different owner", resultURL: "https://github.com/other/alpha", want: false},
		{name: "missing repository", resultURL: "https://github.com/acme", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := relatedSearchResult(bookmark.URL, test.resultURL); got != test.want {
				t.Fatalf("relatedSearchResult() = %v, want %v", got, test.want)
			}
		})
	}
}
