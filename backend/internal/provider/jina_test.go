package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestJinaReaderRequestsJSONAndNormalizesContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/https://example.com/article" {
			t.Errorf("path = %q", request.URL.Path)
		}
		if got := request.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer jina-key" {
			t.Errorf("Authorization = %q", got)
		}
		if got := request.Header.Get("X-Token-Budget"); got != "2000" {
			t.Errorf("X-Token-Budget = %q", got)
		}
		writeJSON(t, w, map[string]any{
			"data": map[string]any{
				"title":       "Jina title",
				"description": "Jina description",
				"url":         "https://example.com/article",
				"content":     "Long reader content for classification",
			},
		})
	}))
	defer server.Close()

	outcome := NewJinaProvider(server.Client(), server.URL, "jina-key").Resolve(
		context.Background(),
		domain.Bookmark{URL: "https://example.com/article"},
	)

	if outcome.Err != nil {
		t.Fatalf("Resolve() error = %v", outcome.Err)
	}
	if outcome.Evidence.Title != "Jina title" || outcome.Evidence.Excerpt != "Long reader content for classification" {
		t.Fatalf("evidence = %#v", outcome.Evidence)
	}
	if outcome.Evidence.Content != "Long reader content for classification" {
		t.Fatalf("content = %q, want full Jina content", outcome.Evidence.Content)
	}
	if outcome.Evidence.ContentHash != "b8dcbd617a07dee2dec3858c4b350c47558d93cbd163aa1b02cebf0425504c1a" {
		t.Fatalf("content hash = %q", outcome.Evidence.ContentHash)
	}
	if outcome.Evidence.Provider != domain.ProviderJina {
		t.Fatalf("provider = %q", outcome.Evidence.Provider)
	}
	if len(outcome.Attempts) != 1 || outcome.Attempts[0].Operation != "scrape" {
		t.Fatalf("attempts = %#v", outcome.Attempts)
	}
}
