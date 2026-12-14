package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/classifier"
	"github.com/waangzh/re-bookmarks/backend/internal/domain"
	"github.com/waangzh/re-bookmarks/backend/internal/jobs"
)

type testValidator struct{}

func (testValidator) Validate(_ context.Context, rawURL string) error {
	if strings.Contains(rawURL, "127.0.0.1") {
		return errors.New("private target")
	}
	return nil
}

type testResolver struct{}

func (testResolver) Resolve(_ context.Context, bookmark domain.Bookmark) (domain.Resolution, error) {
	return domain.Resolution{
		Evidence: domain.Evidence{
			Title:       "Resolved " + bookmark.Title,
			Description: "Resolved description",
			Provider:    domain.ProviderFirecrawl,
		},
		Attempts: []domain.Attempt{{Provider: domain.ProviderFirecrawl, Operation: "scrape", Status: "success"}},
	}, nil
}

type testClassificationStrategy struct{}

func (testClassificationStrategy) Classify(_ context.Context, inputs []classifier.Input, _ classifier.Options) ([]classifier.Result, error) {
	results := make([]classifier.Result, 0, len(inputs))
	for _, input := range inputs {
		results = append(results, classifier.Result{
			ID:           input.ID,
			Decision:     classifier.DecisionExistingFolder,
			CategoryPath: []string{"💻 技术开发"},
			Confidence:   0.9,
			Reason:       "matched existing strategy",
		})
	}
	return results, nil
}

func TestServerHealthDoesNotRequireToken(t *testing.T) {
	server, cleanup := newTestServer(t)
	defer cleanup()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
}

func TestServerRequiresTokenForV1Routes(t *testing.T) {
	server, cleanup := newTestServer(t)
	defer cleanup()
	request := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewBufferString(`{"bookmarks":[]}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
}

func TestServerRejectsUnsafeBookmarkBeforeEnqueue(t *testing.T) {
	server, cleanup := newTestServer(t)
	defer cleanup()
	response := performJSON(t, server.Handler(), http.MethodPost, "/v1/jobs", `{
		"bookmarks":[{"id":"one","title":"Private","url":"http://127.0.0.1/admin"}]
	}`)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
	}
}

func TestServerCreatesRunsAndReturnsJob(t *testing.T) {
	server, cleanup := newTestServer(t)
	defer cleanup()
	created := performJSON(t, server.Handler(), http.MethodPost, "/v1/jobs", `{
		"bookmarks":[{"id":"one","title":"Example","url":"https://example.com","path":["Inbox"]}]
	}`)
	if created.Code != http.StatusAccepted {
		t.Fatalf("create status = %d; body=%s", created.Code, created.Body.String())
	}
	var createBody struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(created.Body).Decode(&createBody); err != nil || createBody.ID == "" {
		t.Fatalf("create response = %#v, %v", createBody, err)
	}

	run := performJSON(t, server.Handler(), http.MethodPost, "/v1/jobs/"+createBody.ID+"/run", `{"limit":20}`)
	if run.Code != http.StatusOK {
		t.Fatalf("run status = %d; body=%s", run.Code, run.Body.String())
	}
	var runBody struct {
		Processed int `json:"processed"`
	}
	if err := json.NewDecoder(run.Body).Decode(&runBody); err != nil || runBody.Processed != 1 {
		t.Fatalf("run response = %#v, %v", runBody, err)
	}

	status := performJSON(t, server.Handler(), http.MethodGet, "/v1/jobs/"+createBody.ID, "")
	if status.Code != http.StatusOK {
		t.Fatalf("status request = %d; body=%s", status.Code, status.Body.String())
	}
	var snapshot jobs.Snapshot
	if err := json.NewDecoder(status.Body).Decode(&snapshot); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if snapshot.Completed != 1 || snapshot.Items[0].Evidence.Provider != domain.ProviderFirecrawl {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}

func TestServerReturnsNotFoundWhenRunningUnknownJob(t *testing.T) {
	server, cleanup := newTestServer(t)
	defer cleanup()

	response := performJSON(t, server.Handler(), http.MethodPost, "/v1/jobs/missing/run", `{"limit":20}`)

	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", response.Code, response.Body.String())
	}
}

func TestServerClassifiesWithReMarksStrategy(t *testing.T) {
	server, cleanup := newTestServer(t)
	defer cleanup()

	response := performJSON(t, server.Handler(), http.MethodPost, "/v1/classify", `{
		"inputs":[{"id":"one","title":"Example","domain":"example.com","path":"Inbox","sanitizedUrl":"https://example.com/"}],
		"options":{"allowNestedFolders":true,"maxTopLevelFolders":8,"maxSubfoldersPerFolder":4}
	}`)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Results []classifier.Result `json:"results"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Results) != 1 || body.Results[0].Decision != classifier.DecisionExistingFolder {
		t.Fatalf("results = %#v", body.Results)
	}
}

func newTestServer(t *testing.T) (*Server, func()) {
	t.Helper()
	store, err := jobs.NewSQLiteStore(filepath.Join(t.TempDir(), "remarks.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	runner := jobs.NewRunner(store, testResolver{})
	return NewServer(store, runner, testValidator{}, testClassificationStrategy{}, "test-token"), func() { _ = store.Close() }
}

func performJSON(t *testing.T, handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, target, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Remarks-Token", "test-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
