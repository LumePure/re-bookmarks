package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestLocalProviderExtractsBoundedHTMLMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head>
			<title> Example &amp; Docs </title>
			<meta name="description" content="A useful reference page">
			<meta property="og:site_name" content="Example Site">
		</head><body>Local body <strong>content</strong></body></html>`))
	}))
	defer server.Close()

	provider := NewLocalProvider(server.Client(), 128*1024)
	outcome := provider.Resolve(context.Background(), domain.Bookmark{
		ID:    "bookmark-1",
		Title: "Old title",
		URL:   server.URL + "/docs",
	})

	if outcome.Err != nil {
		t.Fatalf("Resolve() error = %v, want nil", outcome.Err)
	}
	if outcome.Evidence.Title != "Example & Docs" {
		t.Fatalf("title = %q, want %q", outcome.Evidence.Title, "Example & Docs")
	}
	if outcome.Evidence.Description != "A useful reference page" {
		t.Fatalf("description = %q", outcome.Evidence.Description)
	}
	if outcome.Evidence.SiteName != "Example Site" {
		t.Fatalf("siteName = %q", outcome.Evidence.SiteName)
	}
	if outcome.Evidence.Provider != domain.ProviderLocal {
		t.Fatalf("provider = %q, want local", outcome.Evidence.Provider)
	}
	if outcome.Evidence.Content != "Local body content" {
		t.Fatalf("content = %q, want cleaned HTML body", outcome.Evidence.Content)
	}
	if outcome.Evidence.ContentHash == "" {
		t.Fatal("content hash is empty")
	}
	if outcome.Evidence.Truncated {
		t.Fatal("short local response marked truncated")
	}
	if len(outcome.Attempts) != 1 || outcome.Attempts[0].Operation != "scrape" {
		t.Fatalf("attempts = %#v, want one scrape attempt", outcome.Attempts)
	}
}

func TestLocalProviderStoresAtMost256KiBAndMarksTruncated(t *testing.T) {
	largeBody := strings.Repeat("x ", 200*1024)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><head><title>Large</title></head><body>"+largeBody+"</body></html>")
	}))
	defer server.Close()

	outcome := NewLocalProvider(server.Client(), 1024*1024).Resolve(context.Background(), domain.Bookmark{URL: server.URL})
	if outcome.Err != nil {
		t.Fatalf("Resolve() error = %v", outcome.Err)
	}
	if len([]byte(outcome.Evidence.Content)) > maxEvidenceContentBytes {
		t.Fatalf("content bytes = %d, want <= %d", len([]byte(outcome.Evidence.Content)), maxEvidenceContentBytes)
	}
	if !outcome.Evidence.Truncated {
		t.Fatal("large local response not marked truncated")
	}
	if outcome.Evidence.ContentHash == "" {
		t.Fatal("truncated content hash is empty")
	}
}

func TestLocalProviderRejectsNonHTMLResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("binary"))
	}))
	defer server.Close()

	outcome := NewLocalProvider(server.Client(), 1024).Resolve(context.Background(), domain.Bookmark{URL: server.URL})
	if outcome.Err == nil {
		t.Fatal("Resolve() error = nil, want non-HTML rejection")
	}
	if outcome.Attempts[0].Retryable {
		t.Fatal("non-HTML attempt marked retryable, want permanent failure")
	}
}
