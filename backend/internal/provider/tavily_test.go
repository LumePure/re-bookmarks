package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestTavilySearchesThenExtractsBestResult(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		paths = append(paths, request.URL.Path)
		if got := request.Header.Get("Authorization"); got != "Bearer tavily-key" {
			t.Errorf("Authorization = %q", got)
		}
		switch request.URL.Path {
		case "/search":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode search body: %v", err)
			}
			if body["query"] != "example.com https://example.com/original" {
				t.Errorf("query = %#v", body["query"])
			}
			writeJSON(t, w, map[string]any{
				"request_id": "search-request",
				"results": []any{map[string]any{
					"title":   "Tavily result",
					"url":     "https://example.com/recovered",
					"content": "Search description",
					"score":   0.91,
				}},
			})
		case "/extract":
			var body struct {
				URLs []string `json:"urls"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode extract body: %v", err)
			}
			if !reflect.DeepEqual(body.URLs, []string{"https://example.com/recovered"}) {
				t.Errorf("urls = %v", body.URLs)
			}
			writeJSON(t, w, map[string]any{
				"request_id": "extract-request",
				"results": []any{map[string]any{
					"url":         "https://example.com/recovered",
					"raw_content": "Extracted Tavily content",
				}},
			})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()

	outcome := NewTavilyProvider(server.Client(), server.URL, "tavily-key").Resolve(
		context.Background(),
		domain.Bookmark{Title: "Saved title", URL: "https://example.com/original?auth=private#section"},
	)

	if outcome.Err != nil {
		t.Fatalf("Resolve() error = %v", outcome.Err)
	}
	if !reflect.DeepEqual(paths, []string{"/search", "/extract"}) {
		t.Fatalf("paths = %v", paths)
	}
	if outcome.Evidence.Title != "Tavily result" || outcome.Evidence.Excerpt != "Extracted Tavily content" {
		t.Fatalf("evidence = %#v", outcome.Evidence)
	}
	if outcome.Evidence.SearchDescription != "Search description" {
		t.Fatalf("search description = %q", outcome.Evidence.SearchDescription)
	}
	if outcome.Evidence.Content != "Extracted Tavily content" {
		t.Fatalf("content = %q, want full Tavily extract", outcome.Evidence.Content)
	}
	if outcome.Evidence.ContentHash != "219b04849e972879b84b987f821340e714a5c32932ffc0662b28173a23e912d4" {
		t.Fatalf("content hash = %q", outcome.Evidence.ContentHash)
	}
	if len(outcome.Attempts) != 2 || outcome.Attempts[0].Operation != "search" || outcome.Attempts[1].Operation != "extract" {
		t.Fatalf("attempts = %#v", outcome.Attempts)
	}
}

func TestTavilyRejectsUnrelatedExtractedURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/search":
			writeJSON(t, w, map[string]any{"results": []any{map[string]any{
				"url": "https://github.com/acme/alpha", "title": "Project docs",
			}}})
		case "/extract":
			writeJSON(t, w, map[string]any{"results": []any{map[string]any{
				"url": "https://github.com/acme/beta", "raw_content": "Other repository content",
			}}})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()

	outcome := NewTavilyProvider(server.Client(), server.URL, "tavily-key").Resolve(
		context.Background(), domain.Bookmark{URL: "https://github.com/acme/alpha"},
	)
	if outcome.Err == nil || outcome.Evidence.Usable() {
		t.Fatalf("Resolve() returned unrelated extract: %#v", outcome)
	}
}
