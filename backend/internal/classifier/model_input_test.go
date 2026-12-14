package classifier

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestModelBookmarkAllowlistKeepsBodyButNotSavedTitleOrOriginalPath(t *testing.T) {
	input := Input{
		ID: "one", Title: "PRIVATE_HANDWRITTEN_BOOKMARK_NAME", Path: "Private old folder",
		Domain: "example.com", SanitizedURL: "https://user:pw@example.com/page?token=private#fragment",
		Metadata: &InputMetadata{
			Available: true, Title: "Fetched page title", Description: "Web description",
			Excerpt:  "Extracted main page body with its actual function",
			FinalURL: "https://name:pwd@example.com/final?secret=private#anchor",
		},
	}
	encoded, err := json.Marshal(modelBookmarks([]Input{input}))
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded)
	for _, forbidden := range []string{input.Title, input.Path, "token=private", "secret=private", "user:pw", "name:pwd", "originalTitle"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("outbound AI payload contained %q: %s", forbidden, body)
		}
	}
	for _, wanted := range []string{"Extracted main page body", "Fetched page title", "Web description", "example.com"} {
		if !strings.Contains(body, wanted) {
			t.Fatalf("outbound AI payload missing %q: %s", wanted, body)
		}
	}
	if input.Title != "PRIVATE_HANDWRITTEN_BOOKMARK_NAME" || input.Path != "Private old folder" {
		t.Fatalf("outbound projection mutated local input: %#v", input)
	}
}

func TestModelBookmarkOmitsPageTitleWhenItIsOnlyTheSavedTitle(t *testing.T) {
	input := Input{Title: "User wrote this", Metadata: &InputMetadata{Title: "User wrote this", Excerpt: "Actual body"}}
	encoded, err := json.Marshal(modelBookmarkForAI(input))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), input.Title) || !strings.Contains(string(encoded), "Actual body") {
		t.Fatalf("model input = %s", encoded)
	}
}
