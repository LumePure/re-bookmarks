package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/bookmarkhtml"
	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestSelectFromEndReturnsTheRequestedEndWindow(t *testing.T) {
	records := make([]bookmarkhtml.Record, 7330)
	for index := range records {
		records[index].Title = "bookmark-" + string(rune(index))
	}
	selected, err := selectFromEnd(records, 100, 100)
	if err != nil {
		t.Fatalf("selectFromEnd() error = %v", err)
	}
	if len(selected) != 100 {
		t.Fatalf("selected count = %d, want 100", len(selected))
	}
	if !reflect.DeepEqual(selected, records[7130:7230]) {
		t.Fatalf("selected range does not match records[7130:7230]")
	}
}

func TestSelectFromEndRejectsWindowOutsideInput(t *testing.T) {
	if _, err := selectFromEnd(make([]bookmarkhtml.Record, 10), 100, 100); err == nil {
		t.Fatal("selectFromEnd() error = nil, want bounds error")
	}
}

func TestClassificationInputUsesBodyWhenEvidenceHasNoPageTitle(t *testing.T) {
	input := classificationInput(domain.Bookmark{ID: "one", Title: "Private handwritten bookmark", URL: "https://example.com/page"}, domain.Evidence{
		Content: "Extracted article body on a useful topic",
	}, nil)
	if input.Title != "" || input.Path != "" {
		t.Fatalf("classification input retained saved-title context: %#v", input)
	}
	if input.Metadata == nil || !input.Metadata.Available || input.Metadata.Excerpt != "Extracted article body on a useful topic" {
		t.Fatalf("body-only evidence was discarded: %#v", input.Metadata)
	}
}

func TestReadResolvedCacheDoesNotReuseAnotherPageAsEvidence(t *testing.T) {
	file := filepath.Join(t.TempDir(), "cache.json")
	data, err := json.Marshal([]resolvedCacheItem{{
		SchemaVersion: 2,
		Record:        bookmarkhtml.Record{Title: "Saved manual heading", URL: "https://github.com/owner/target"},
		Input:         classifier.Input{ID: "one", Title: "Saved manual heading"},
		Evidence:      domain.Evidence{EvidenceURL: "https://github.com/other/ssh-project", SearchDescription: "Other project", Content: "Other project body"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	resolved, err := readResolvedCache(file, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 1 || resolved[0].evidence.Content != "" || resolved[0].input.Title != "" || resolved[0].input.Metadata.Available {
		t.Fatalf("unrelated cached page survived: %#v", resolved)
	}
}
