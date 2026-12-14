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

func TestExaSearchesThenLoadsContents(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		paths = append(paths, request.URL.Path)
		if got := request.Header.Get("x-api-key"); got != "exa-key" {
			t.Errorf("x-api-key = %q", got)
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
			if _, exists := body["contents"]; exists {
				t.Errorf("search request must omit contents when using the separate contents endpoint")
			}
			writeJSON(t, w, map[string]any{
				"requestId": "exa-search",
				"results": []any{map[string]any{
					"title": "Exa result",
					"url":   "https://example.com/recovered",
					"text":  "Exa search description",
				}},
			})
		case "/contents":
			var body struct {
				IDs        []string `json:"ids"`
				Highlights struct {
					Query string `json:"query"`
				} `json:"highlights"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode contents body: %v", err)
			}
			if !reflect.DeepEqual(body.IDs, []string{"https://example.com/recovered"}) {
				t.Errorf("ids = %v", body.IDs)
			}
			if want := "identify the page topic and primary use for bookmark classification: example.com https://example.com/original"; body.Highlights.Query != want {
				t.Errorf("highlights query = %q, want %q", body.Highlights.Query, want)
			}
			writeJSON(t, w, map[string]any{
				"requestId": "exa-contents",
				"results": []any{map[string]any{
					"title":      "Exa result",
					"url":        "https://example.com/recovered",
					"text":       "Full Exa content",
					"highlights": []string{"Relevant Exa content"},
				}},
			})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()

	outcome := NewExaProvider(server.Client(), server.URL, "exa-key").Resolve(
		context.Background(),
		domain.Bookmark{Title: "Saved title", URL: "https://example.com/original?auth=private#section"},
	)

	if outcome.Err != nil {
		t.Fatalf("Resolve() error = %v", outcome.Err)
	}
	if !reflect.DeepEqual(paths, []string{"/search", "/contents"}) {
		t.Fatalf("paths = %v", paths)
	}
	if outcome.Evidence.Title != "Exa result" || outcome.Evidence.Excerpt != "Relevant Exa content" {
		t.Fatalf("evidence = %#v", outcome.Evidence)
	}
	if outcome.Evidence.SearchDescription != "Exa search description" {
		t.Fatalf("search description = %q", outcome.Evidence.SearchDescription)
	}
	if outcome.Evidence.Content != "Full Exa content" {
		t.Fatalf("content = %q, want full Exa contents text", outcome.Evidence.Content)
	}
	if outcome.Evidence.ContentHash != "03e0b0350d2e0544858819265bf3c2dade6514964161bab0010fa10248d479c8" {
		t.Fatalf("content hash = %q", outcome.Evidence.ContentHash)
	}
	if len(outcome.Attempts) != 2 || outcome.Attempts[0].Operation != "search" || outcome.Attempts[1].Operation != "contents" {
		t.Fatalf("attempts = %#v", outcome.Attempts)
	}
}

func TestExaRejectsUnrelatedContentsURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/search":
			writeJSON(t, w, map[string]any{"results": []any{map[string]any{
				"url": "https://github.com/acme/alpha", "title": "Project docs",
			}}})
		case "/contents":
			writeJSON(t, w, map[string]any{"results": []any{map[string]any{
				"url": "https://github.com/other/alpha", "text": "Other repository content",
			}}})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()

	outcome := NewExaProvider(server.Client(), server.URL, "exa-key").Resolve(
		context.Background(), domain.Bookmark{URL: "https://github.com/acme/alpha"},
	)
	if outcome.Err == nil || outcome.Evidence.Usable() {
		t.Fatalf("Resolve() returned unrelated contents: %#v", outcome)
	}
}
