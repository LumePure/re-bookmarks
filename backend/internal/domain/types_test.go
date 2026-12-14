package domain

import (
	"strings"
	"testing"
)

func TestEvidenceUsableWithoutPageTitleWhenBodyExists(t *testing.T) {
	if !(Evidence{Content: "Extracted article text"}).Usable() {
		t.Fatal("extracted body should be usable even without a page title")
	}
	if !(Evidence{SearchDescription: "Search excerpt"}).Usable() {
		t.Fatal("search description should be usable when the page title is unavailable")
	}
	if (Evidence{Title: "Only a heading"}).Usable() {
		t.Fatal("a title without content or description is insufficient evidence")
	}
}

func TestEvidenceClassificationExcerptPrefersBodyPreviewAndBoundsFallback(t *testing.T) {
	if got := (Evidence{Excerpt: "正文摘录", Content: "另一段完整正文"}).ClassificationExcerpt(); got != "正文摘录" {
		t.Fatalf("preview = %q", got)
	}
	if got := (Evidence{Content: strings.Repeat("甲", 2300)}).ClassificationExcerpt(); len([]rune(got)) != 2200 {
		t.Fatalf("fallback rune length = %d", len([]rune(got)))
	}
}

func TestEvidenceClassificationExcerptSkipsGitHubNavigation(t *testing.T) {
	evidence := Evidence{
		EvidenceURL: "https://github.com/acme/project",
		Excerpt:     "Skip to content Sign in File list README.md",
		Content:     "Skip to content Sign in File list README.md ## About A reusable SDK for building task agents across applications. ### Topics agent sdk",
	}
	if got := evidence.ClassificationExcerpt(); got != "A reusable SDK for building task agents across applications." {
		t.Fatalf("classifier preview = %q", got)
	}
}

func TestSearchEvidenceMustPointToRequestedSiteAndRepository(t *testing.T) {
	mismatchedRepo := Evidence{SearchDescription: "AI SSH tools", EvidenceURL: "https://github.com/other/ssh-agent"}
	if mismatchedRepo.MatchesRequestedURL("https://github.com/example/my-agent") {
		t.Fatal("search fallback must not substitute another GitHub repository")
	}
	if !(Evidence{SearchDescription: "repo", EvidenceURL: "https://github.com/Example/My-Agent/blob/main/README.md"}).MatchesRequestedURL("https://github.com/example/my-agent") {
		t.Fatal("a file under the requested GitHub repository should be accepted")
	}
	if (Evidence{SearchDescription: "search snippet", EvidenceURL: "https://unrelated.example.org/article"}).MatchesRequestedURL("https://target.example.com/") {
		t.Fatal("cross-domain search evidence should not pass")
	}
	if !(Evidence{FinalURL: "https://github.com/example/my-agent"}).MatchesRequestedURL("https://project.example.org/") {
		t.Fatal("a direct scrape may follow a legitimate redirect")
	}
}
