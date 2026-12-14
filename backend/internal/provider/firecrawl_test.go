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

func TestFirecrawlStopsAfterUsableScrape(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		paths = append(paths, request.URL.Path)
		if got := request.Header.Get("Authorization"); got != "Bearer firecrawl-key" {
			t.Errorf("Authorization = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body["url"] != "https://example.com/article" {
			t.Errorf("url = %#v", body["url"])
		}
		writeJSON(t, w, map[string]any{
			"success": true,
			"data": map[string]any{
				"markdown": "A useful article body",
				"metadata": map[string]any{
					"title":       "Example article",
					"description": "Article description",
					"sourceURL":   "https://example.com/article",
					"statusCode":  200,
				},
			},
		})
	}))
	defer server.Close()

	provider := NewFirecrawlProvider(server.Client(), server.URL, "firecrawl-key")
	outcome := provider.Resolve(context.Background(), domain.Bookmark{
		Title: "Saved title",
		URL:   "https://example.com/article",
	})

	if outcome.Err != nil {
		t.Fatalf("Resolve() error = %v", outcome.Err)
	}
	if !reflect.DeepEqual(paths, []string{"/v2/scrape"}) {
		t.Fatalf("paths = %v, want scrape only", paths)
	}
	if outcome.Evidence.Provider != domain.ProviderFirecrawl || outcome.Evidence.Title != "Example article" {
		t.Fatalf("evidence = %#v", outcome.Evidence)
	}
	if outcome.Evidence.Content != "A useful article body" {
		t.Fatalf("content = %q, want saved Firecrawl markdown", outcome.Evidence.Content)
	}
	if outcome.Evidence.ContentHash != "559d3f5084d0930a732320635ab33c670332d596e6d0f4f98accff1ed02586b2" {
		t.Fatalf("content hash = %q", outcome.Evidence.ContentHash)
	}
	if outcome.Evidence.Truncated {
		t.Fatal("short Firecrawl content marked truncated")
	}
	if len(outcome.Attempts) != 1 || outcome.Attempts[0].Operation != "scrape" {
		t.Fatalf("attempts = %#v", outcome.Attempts)
	}
}

func TestFirecrawlSearchesWhenScrapeIsNotUsable(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		paths = append(paths, request.URL.Path)
		switch request.URL.Path {
		case "/v2/scrape":
			writeJSON(t, w, map[string]any{
				"success": true,
				"data":    map[string]any{"metadata": map[string]any{"statusCode": 200}},
			})
		case "/v2/search":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode search body: %v", err)
			}
			if body["query"] != "example.com https://example.com/original" {
				t.Errorf("query = %#v", body["query"])
			}
			writeJSON(t, w, map[string]any{
				"success": true,
				"data": map[string]any{
					"web": []any{map[string]any{
						"title":       "Recovered article",
						"description": "Recovered description",
						"url":         "https://example.com/recovered",
						"markdown":    "Recovered content",
						"metadata":    map[string]any{"statusCode": 200},
					}},
				},
			})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()

	outcome := NewFirecrawlProvider(server.Client(), server.URL, "firecrawl-key").Resolve(
		context.Background(),
		domain.Bookmark{Title: "Saved title", URL: "https://example.com/original?auth=private#section"},
	)

	if outcome.Err != nil {
		t.Fatalf("Resolve() error = %v", outcome.Err)
	}
	if !reflect.DeepEqual(paths, []string{"/v2/scrape", "/v2/search"}) {
		t.Fatalf("paths = %v", paths)
	}
	if outcome.Evidence.EvidenceURL != "https://example.com/recovered" {
		t.Fatalf("evidenceURL = %q", outcome.Evidence.EvidenceURL)
	}
	if outcome.Evidence.SearchDescription != "Recovered description" {
		t.Fatalf("search description = %q", outcome.Evidence.SearchDescription)
	}
	if outcome.Evidence.Content != "Recovered content" {
		t.Fatalf("content = %q, want saved search result markdown", outcome.Evidence.Content)
	}
	if len(outcome.Attempts) != 2 || outcome.Attempts[1].Operation != "search" {
		t.Fatalf("attempts = %#v", outcome.Attempts)
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Errorf("encode response: %v", err)
	}
}

func TestFirecrawlSearchUsesSourceURLToAssociateResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v2/scrape":
			writeJSON(t, w, map[string]any{"success": true, "data": map[string]any{}})
		case "/v2/search":
			writeJSON(t, w, map[string]any{
				"success": true,
				"data": map[string]any{"web": []any{
					map[string]any{
						"title": "Saved title", "url": "https://example.com/alias", "markdown": "Wrong site content",
						"metadata": map[string]any{"sourceURL": "https://other.example.net/article", "statusCode": 200},
					},
					map[string]any{"title": "Page title", "url": "https://example.com/recovered", "markdown": "Correct site content"},
				}},
			})
		default:
			http.NotFound(w, request)
		}
	}))
	defer server.Close()

	outcome := NewFirecrawlProvider(server.Client(), server.URL, "firecrawl-key").Resolve(
		context.Background(), domain.Bookmark{Title: "Saved title", URL: "https://example.com/original"},
	)
	if outcome.Err != nil {
		t.Fatalf("Resolve() error = %v", outcome.Err)
	}
	if outcome.Evidence.EvidenceURL != "https://example.com/recovered" || outcome.Evidence.Content != "Correct site content" {
		t.Fatalf("evidence = %#v, want same-host source", outcome.Evidence)
	}
}
