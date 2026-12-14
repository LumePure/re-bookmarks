package enrichment

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOpenAIClientUsesDeepSeekAndIncludesBoundedEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body.Model != "deepseek-v4.1-flash" {
			t.Errorf("model = %q", body.Model)
		}
		if len(body.Messages) != 2 || !strings.Contains(body.Messages[0].Content, "正式名称 - 标签1,标签2 - 核心用途") || !strings.Contains(body.Messages[0].Content, "AI漫剧") {
			t.Fatalf("messages = %#v", body.Messages)
		}
		if !strings.Contains(body.Messages[1].Content, "正文证据") {
			t.Fatalf("user prompt did not include evidence: %s", body.Messages[1].Content)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": `{"results":[{"id":"one","name":"imgview","visibleTags":["媒体处理","免费"],"summary":"轻量本地图片查看器","description":{"function":"本地看图","scenario":"浏览图片","platform":["Windows"]},"tags":["图片查看器","Windows","免费"],"evidenceSummary":"正文证据明确"}]}`},
		}}})
	}))
	defer server.Close()

	client := NewOpenAIClient(server.Client(), server.URL, "key", "deepseek-v4.1-flash")
	drafts, err := client.GenerateDrafts(context.Background(), []Input{{ID: "one", EvidenceContent: "正文证据"}})
	if err != nil {
		t.Fatalf("GenerateDrafts() error = %v", err)
	}
	if len(drafts) != 1 || drafts[0].Name != "imgview" {
		t.Fatalf("drafts = %#v", drafts)
	}
}

func TestOpenAIClientRetriesMalformedResponseWithSameTwoMessages(t *testing.T) {
	calls := 0
	var firstMessages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		calls++
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if calls == 1 {
			firstMessages = body.Messages
		} else if len(body.Messages) != 2 || len(firstMessages) != 2 || body.Messages[0].Content != firstMessages[0].Content || body.Messages[1].Content != firstMessages[1].Content {
			t.Fatalf("retry messages changed or leaked response: %#v", body.Messages)
		}
		w.Header().Set("Content-Type", "application/json")
		content := ""
		if calls == 2 {
			content = "The request could not be completed. Please retry later, or reduce the request parameters/content."
		}
		if calls == 3 {
			content = `{"results":[{"id":"one","name":"imgview","visibleTags":["媒体处理","免费"],"summary":"轻量本地图片查看器","description":{"function":"本地看图","scenario":"浏览图片","platform":["Windows"]},"tags":["图片查看器","Windows","免费"],"evidenceSummary":"证据明确"}]}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	defer server.Close()

	client := NewOpenAIClient(server.Client(), server.URL, "key", "deepseek-v4.1-flash")
	client.retryDelays = []time.Duration{0, 0, 0, 0, 0}
	drafts, err := client.GenerateDrafts(context.Background(), []Input{{ID: "one", EvidenceContent: "evidence"}})
	if err != nil {
		t.Fatalf("GenerateDrafts() error = %v", err)
	}
	if calls != 3 || len(drafts) != 1 {
		t.Fatalf("calls=%d drafts=%#v", calls, drafts)
	}
}

func TestOpenAIClientDoesNotSendManualBookmarkTitle(t *testing.T) {
	const manualTitle = "MANUAL-TITLE-DO-NOT-SEND-X9"
	const pageBody = "ACTUAL-PAGE-BODY-XQV9"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
		}
		for _, sensitive := range []string{manualTitle, "originalTitle", "PRIVATE-USER-X9", "PRIVATE-PASSWORD-X9", "PRIVATE-QUERY-X9", "PRIVATE-FRAGMENT-X9"} {
			if strings.Contains(string(body), sensitive) {
				t.Errorf("request leaked %q", sensitive)
			}
		}
		for _, evidence := range []string{pageBody, "PAGE-EXTRACTED-TITLE", "PAGE-EXTRACTED-DESCRIPTION", "SEARCH-DESCRIPTION", "https://example.test/page", "Category-Leaf"} {
			if !strings.Contains(string(body), evidence) {
				t.Errorf("request missing %q", evidence)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": `{"results":[{"id":"one","name":"","summary":"Page summary"}]}`},
		}}})
	}))
	defer server.Close()

	client := NewOpenAIClient(server.Client(), server.URL, "test-key", "test-model")
	generator := NewGenerator(client)
	results, err := generator.Generate(context.Background(), []Input{{
		ID: "one", OriginalTitle: manualTitle, URL: "https://PRIVATE-USER-X9:PRIVATE-PASSWORD-X9@example.test/page?manual=" + manualTitle + "&token=PRIVATE-QUERY-X9#PRIVATE-FRAGMENT-X9",
		CategoryPath:  []string{"Category-Root", "Category-Leaf"},
		EvidenceTitle: "PAGE-EXTRACTED-TITLE", EvidenceDescription: "PAGE-EXTRACTED-DESCRIPTION",
		SearchDescription: "SEARCH-DESCRIPTION", EvidenceContent: pageBody,
	}})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if len(results) != 1 || results[0].Name != manualTitle {
		t.Fatalf("local fallback name = %#v", results)
	}
}

func TestOpenAIClientSkipsItemsWithoutPageOrSearchEvidence(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if len(payload.Messages) != 2 {
			t.Errorf("messages = %#v", payload.Messages)
		} else {
			_, encoded, ok := strings.Cut(payload.Messages[1].Content, "\n")
			if !ok {
				t.Errorf("user message missing input JSON")
			} else {
				var sent []struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal([]byte(encoded), &sent); err != nil {
					t.Errorf("decode prompt inputs: %v", err)
				}
				if len(sent) != 3 || sent[0].ID != "body" || sent[1].ID != "description" || sent[2].ID != "search" {
					t.Errorf("outbound inputs = %#v", sent)
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": `{"results":[{"id":"body","name":"Body name"},{"id":"description","name":"Description name"},{"id":"search","name":"Search name"}]}`},
		}}})
	}))
	defer server.Close()

	client := NewOpenAIClient(server.Client(), server.URL, "test-key", "test-model")
	generator := NewGenerator(client)
	results, err := generator.Generate(context.Background(), []Input{
		{ID: "missing", OriginalTitle: "Manual fallback", URL: "https://example.test/missing", EvidenceTitle: "TITLE-ONLY", EvidenceContent: " \n "},
		{ID: "body", EvidenceContent: "Actual page body"},
		{ID: "description", EvidenceDescription: "Extracted page description"},
		{ID: "search", SearchDescription: "Search result excerpt"},
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if len(results) != 4 || results[0].BookmarkTitle != "Manual fallback - 待分类" || results[1].Name != "Body name" || results[2].Name != "Description name" || results[3].Name != "Search name" {
		t.Fatalf("results = %#v", results)
	}
	if calls.Load() != 1 {
		t.Fatalf("HTTP calls after mixed batch = %d", calls.Load())
	}

	drafts, err := client.GenerateDrafts(context.Background(), []Input{{ID: "empty", OriginalTitle: "Local only", URL: "https://example.test/empty", EvidenceTitle: "Title only"}})
	if err != nil || len(drafts) != 0 {
		t.Fatalf("all-empty drafts = %#v, error = %v", drafts, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("HTTP calls after all-empty batch = %d", calls.Load())
	}
}

func TestOpenAIClientOmitsFetchedTitleThatDuplicatesManualTitle(t *testing.T) {
	const privateTitle = "PRIVATE-MANUAL-SAME-AS-PAGE-TITLE-X17"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), privateTitle) || !strings.Contains(string(body), "Actual extracted body") {
			t.Fatalf("outbound request leaked manual title or lost the body: %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": `{"results":[{"id":"one","name":"Recovered from body"}]}`},
		}}})
	}))
	defer server.Close()
	client := NewOpenAIClient(server.Client(), server.URL, "key", "test-model")
	if _, err := client.GenerateDrafts(context.Background(), []Input{{
		ID: "one", OriginalTitle: privateTitle, EvidenceTitle: privateTitle,
		EvidenceContent: "Actual extracted body",
	}}); err != nil {
		t.Fatal(err)
	}
}
