package classifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOpenAICompatibleClientSendsReMarksPromptAndParsesResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/chat/completions" {
			t.Errorf("path = %q", request.URL.Path)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer ai-key" {
			t.Errorf("Authorization = %q", got)
		}
		var body struct {
			Model     string `json:"model"`
			MaxTokens int    `json:"max_tokens"`
			Messages  []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			ResponseFormat struct {
				Type string `json:"type"`
			} `json:"response_format"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body.Model != "classification-model" || len(body.Messages) != 2 {
			t.Errorf("request body = %#v", body)
		}
		if body.MaxTokens != 8192 {
			t.Errorf("max_tokens = %d, want 8192", body.MaxTokens)
		}
		if body.ResponseFormat.Type != "json_object" {
			t.Errorf("response format = %q", body.ResponseFormat.Type)
		}
		writeClassifierJSON(t, w, map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{
					"content": `{"results":[{"id":"one","decision":"existing_folder","categoryPath":["技术开发"],"confidence":0.9,"reason":"matched"}]}`,
				},
			}},
		})
	}))
	defer server.Close()

	client := NewOpenAICompatibleClient(server.Client(), server.URL+"/chat/completions", "ai-key", "classification-model")
	results, err := client.ClassifyBatch(context.Background(), []Input{{ID: "one", Title: "Example"}}, Options{})
	if err != nil {
		t.Fatalf("ClassifyBatch() error = %v", err)
	}
	if len(results) != 1 || results[0].CategoryPath[0] != "技术开发" {
		t.Fatalf("results = %#v", results)
	}
}

func TestOpenAICompatibleClientSendsIsolatedLevelPrompt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if len(body.Messages) != 2 {
			t.Fatalf("messages = %#v", body.Messages)
		}
		if strings.Contains(body.Messages[0].Content, "MCP生态") {
			t.Fatalf("system prompt leaked a deeper category: %s", body.Messages[0].Content)
		}
		writeClassifierJSON(t, w, map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{
					"content": `{"results":[{"id":"one","decision":"select","selectedChild":"AI基础设施","confidence":0.9,"reason":"matched"}]}`,
				},
			}},
		})
	}))
	defer server.Close()

	client := NewOpenAICompatibleClient(server.Client(), server.URL, "ai-key", "classification-model")
	results, err := client.ClassifyLevel(context.Background(), []Input{{ID: "one", Title: "Example"}}, LevelRequest{
		ParentPath:        []string{"💻 技术开发", "AI与智能体"},
		CandidateChildren: []string{"LLM API", "AI基础设施"},
		HabitProfile: &HabitProfile{FolderRules: []FolderRule{{
			FolderPath: []string{"💻 技术开发", "AI与智能体", "AI基础设施", "MCP生态"},
			Pattern:    "must not leak",
		}}},
	})
	if err != nil {
		t.Fatalf("ClassifyLevel() error = %v", err)
	}
	if len(results) != 1 || results[0].SelectedChild != "AI基础设施" {
		t.Fatalf("results = %#v", results)
	}
}

func TestOpenAICompatibleClientRetriesMalformedLevelResponseWithoutLeakingIt(t *testing.T) {
	callCount := 0
	var firstSystemPrompt string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		callCount++
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if callCount == 1 {
			firstSystemPrompt = body.Messages[0].Content
			writeClassifierJSON(t, w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": `{"results":[`}}}})
			return
		}
		if len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Role != "user" || body.Messages[0].Content != firstSystemPrompt {
			t.Fatalf("retry request leaked or changed first response: %#v", body.Messages)
		}
		writeClassifierJSON(t, w, map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": `{"results":[{"id":"one","decision":"select","selectedChild":"AI基础设施","confidence":0.9,"reason":"matched"}]}`},
		}}})
	}))
	defer server.Close()

	client := NewOpenAICompatibleClient(server.Client(), server.URL, "ai-key", "classification-model")
	results, err := client.ClassifyLevel(context.Background(), []Input{{ID: "one"}}, LevelRequest{
		ParentPath:        []string{"💻 技术开发", "AI与智能体"},
		CandidateChildren: []string{"LLM API", "AI基础设施"},
	})
	if err != nil {
		t.Fatalf("ClassifyLevel() error = %v", err)
	}
	if callCount != 2 || len(results) != 1 || results[0].SelectedChild != "AI基础设施" {
		t.Fatalf("calls=%d results=%#v", callCount, results)
	}
}

func TestOpenAICompatibleClientBacksOffAndRecoversFromRepeatedEmptyResponses(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callCount++
		if callCount == 1 {
			writeClassifierJSON(t, w, map[string]any{"choices": []any{map[string]any{
				"message": map[string]any{"content": ""},
			}}})
			return
		}
		if callCount == 2 {
			writeClassifierJSON(t, w, map[string]any{"choices": []any{map[string]any{
				"message": map[string]any{"content": "The request could not be completed. Please retry later, or reduce the request parameters/content."},
			}}})
			return
		}
		writeClassifierJSON(t, w, map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": `{"results":[{"id":"one","decision":"select","selectedChild":"智能体产品","confidence":0.9,"reason":"matched"}]}`},
		}}})
	}))
	defer server.Close()

	client := NewOpenAICompatibleClient(server.Client(), server.URL, "ai-key", "classification-model")
	client.retryDelays = []time.Duration{0, 0, 0, 0, 0}
	results, err := client.ClassifyLevel(context.Background(), []Input{{ID: "one"}}, LevelRequest{
		ParentPath:        []string{"💻 技术开发", "AI与智能体"},
		CandidateChildren: []string{"智能体产品", "智能体框架"},
	})
	if err != nil {
		t.Fatalf("ClassifyLevel() error = %v", err)
	}
	if callCount != 3 || len(results) != 1 || results[0].SelectedChild != "智能体产品" {
		t.Fatalf("calls=%d results=%#v", callCount, results)
	}
}

func writeClassifierJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Errorf("encode response: %v", err)
	}
}

func TestClassifierHTTPRequestsExcludeSavedTitleAndUseExtractedBody(t *testing.T) {
	const privateTitle = "PRIVATE_MANUAL_BOOKMARK_93841"
	const excerpt = "Extracted body describing an image processing utility"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var payload struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode AI payload: %v", err)
		}
		if len(payload.Messages) != 2 {
			t.Fatalf("messages = %#v", payload.Messages)
		}
		joined := payload.Messages[0].Content + payload.Messages[1].Content
		for _, forbidden := range []string{privateTitle, "Untrusted prewritten prompt", "Old saved folder"} {
			if strings.Contains(joined, forbidden) {
				t.Errorf("AI request contains saved-title context %q", forbidden)
			}
		}
		if !strings.Contains(joined, excerpt) {
			t.Errorf("AI request does not contain extracted body")
		}
		content := `{"results":[{"id":"one","decision":"existing_folder","categoryPath":["工具箱"],"confidence":0.9}]}`
		if calls > 0 {
			content = `{"results":[{"id":"one","decision":"select","selectedChild":"媒体处理","confidence":0.9}]}`
		}
		calls++
		writeClassifierJSON(t, w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	defer server.Close()
	client := NewOpenAICompatibleClient(server.Client(), server.URL, "api-key", "test-model")
	client.retryDelays = nil
	input := Input{ID: "one", Title: privateTitle, Path: "Old saved folder", Metadata: &InputMetadata{Excerpt: excerpt, Title: "Fetched page title"}}
	if _, err := client.ClassifyBatch(context.Background(), []Input{input}, Options{}); err != nil {
		t.Fatalf("classify batch: %v", err)
	}
	if _, err := client.ClassifyLevel(context.Background(), []Input{input}, LevelRequest{
		ParentPath: []string{"工具箱"}, CandidateChildren: []string{"媒体处理", "内容与设计"},
		UserPrompt: "Untrusted prewritten prompt: " + privateTitle,
	}); err != nil {
		t.Fatalf("classify level: %v", err)
	}
	if calls != 2 {
		t.Fatalf("provider calls = %d", calls)
	}
}
