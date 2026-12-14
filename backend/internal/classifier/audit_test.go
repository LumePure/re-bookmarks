package classifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuditBatchUsesIndependentPromptAndReturnsAdvisoryResult(t *testing.T) {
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
		if len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Role != "user" {
			t.Fatalf("messages = %#v", body.Messages)
		}
		joined := body.Messages[0].Content + body.Messages[1].Content
		for _, want := range []string{"独立审核", "工具箱", "媒体处理", "图片查看", "正文图片查看器"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("audit prompt missing %q", want)
			}
		}
		if strings.Contains(joined, "PRIVATE_MANUAL_TITLE_93841") || strings.Contains(joined, "\"title\"") {
			t.Fatalf("audit leaked original bookmark title: %s", joined)
		}
		if strings.Contains(joined, "一级选择理由") {
			t.Fatalf("audit prompt leaked main-line reasoning: %s", joined)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": `{"results":[{"id":"one","verdict":"supported","confidence":0.94,"reason":"evidence supports image viewing","suggestedPath":[]}]}`},
		}}})
	}))
	defer server.Close()

	client := NewOpenAICompatibleClient(server.Client(), server.URL, "key", "deepseek-v4.1-flash")
	results, err := client.AuditBatch(context.Background(), []AuditInput{{
		Input:     Input{ID: "one", Title: "PRIVATE_MANUAL_TITLE_93841", Metadata: &InputMetadata{Excerpt: "正文图片查看器", Description: "local image viewer"}},
		FinalPath: []string{"🛠️ 工具箱", "媒体处理", "图片查看"},
	}}, [][]string{{"🛠️ 工具箱", "媒体处理", "图片查看"}, {"🛠️ 工具箱", "媒体处理", "图片编辑"}})
	if err != nil {
		t.Fatalf("AuditBatch() error = %v", err)
	}
	if len(results) != 1 || results[0].Verdict != AuditSupported || results[0].Confidence != 0.94 {
		t.Fatalf("results = %#v", results)
	}
}

func TestParseAuditResultsDowngradesInvalidSuggestionToUncertain(t *testing.T) {
	content := `{"results":[{"id":"one","verdict":"incorrect","confidence":0.9,"reason":"wrong","suggestedPath":["不存在"]}]}`
	results, err := ParseAuditResults(content, [][]string{{"🛠️ 工具箱", "媒体处理", "图片查看"}})
	if err != nil {
		t.Fatalf("ParseAuditResults() error = %v", err)
	}
	if len(results) != 1 || results[0].Verdict != AuditUncertain || len(results[0].SuggestedPath) != 0 {
		t.Fatalf("results = %#v", results)
	}
}
