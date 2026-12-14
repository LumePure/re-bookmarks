package main

import (
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestSelectSampleIsDeterministicAndUnique(t *testing.T) {
	inputs := []benchmarkInput{
		{ID: "a", URL: "https://a.example"},
		{ID: "b", URL: "https://b.example"},
		{ID: "c", URL: "https://c.example"},
	}
	first := selectSample(inputs, 2, "seed")
	second := selectSample(inputs, 2, "seed")
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("sample lengths = %d, %d", len(first), len(second))
	}
	for index := range first {
		if first[index].URL != second[index].URL {
			t.Fatalf("sample is not deterministic: %#v vs %#v", first, second)
		}
	}
}

func TestSafeName(t *testing.T) {
	if got := safeName("model/a:b"); got != "model_a_b" {
		t.Fatalf("safeName = %q", got)
	}
}

func TestInputWithCachedEvidenceHydratesBodyFromLegacyCache(t *testing.T) {
	input := inputWithCachedEvidence(classifier.Input{ID: "one", Title: "Saved manually", Metadata: &classifier.InputMetadata{Available: true, Reason: "stale cache error"}}, domain.Evidence{
		Content: "Full extracted body from a legacy cache",
	}, "https://example.com/")
	if input.Metadata == nil || input.Metadata.Excerpt != "Full extracted body from a legacy cache" || !input.Metadata.Available || input.Metadata.Reason != "" {
		t.Fatalf("cached content did not reach classification: %#v", input.Metadata)
	}
}

func TestInputWithCachedEvidenceRejectsWrongSearchResult(t *testing.T) {
	input := inputWithCachedEvidence(classifier.Input{ID: "one", Metadata: &classifier.InputMetadata{Title: "Old cached heading"}}, domain.Evidence{
		EvidenceURL: "https://github.com/another/repository", SearchDescription: "Wrong repository", Content: "Wrong repository body",
	}, "https://github.com/owner/target")
	if input.Metadata == nil || input.Metadata.Available || input.Metadata.Excerpt != "" || input.Metadata.Description != "" || input.Metadata.Title != "" {
		t.Fatalf("wrong search result was exposed to classifier: %#v", input.Metadata)
	}
}
