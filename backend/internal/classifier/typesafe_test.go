package classifier

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTypeSafeClientAsksOnlyTwoOptionsPerQuestionAndKeepsBody(t *testing.T) {
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		requestCount++
		if got := request.Header.Get("Authorization"); got != "Bearer typesafe-key" {
			t.Errorf("authorization = %q", got)
		}
		var body struct {
			State struct {
				Bookmarks []Input `json:"bookmarks"`
			} `json:"state"`
			Model     string                      `json:"model"`
			Questions map[string]typeSafeQuestion `json:"questions"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if body.Model != "jev-latest" || len(body.State.Bookmarks) != 2 || len(body.Questions) != 2 {
			t.Errorf("request shape: model=%s bookmarks=%d questions=%d", body.Model, len(body.State.Bookmarks), len(body.Questions))
		}
		if body.State.Bookmarks[0].Title != "" || body.State.Bookmarks[0].Path != "" || body.State.Bookmarks[0].Metadata == nil || body.State.Bookmarks[0].Metadata.Excerpt != "Extracted body about an agent product" {
			t.Errorf("TypeSafe leaked local title or dropped body: %#v", body.State.Bookmarks[0])
		}
		answers := make(map[string]any, len(body.Questions))
		for id, question := range body.Questions {
			if question.Type != "choice" || len(question.Criteria) != 2 {
				t.Errorf("question %s is not a binary Choice: %#v", id, question)
				continue
			}
			if card, ok := question.Criteria["智能体产品"].(map[string]any); ok {
				if card["what"] == nil || card["include"] == nil || card["not_for"] == nil || card["examples"] == nil {
					t.Errorf("missing category boundary: %#v", card)
				}
				if strings.Contains(fmt.Sprint(card), "MCP生态") {
					t.Errorf("leaked a descendant category: %#v", card)
				}
			}
			priority := func(option string) int {

				if strings.HasPrefix(id, "bookmark_000_") {
					if option == "智能体产品" {
						return 2
					}
					return 1
				}
				if option == "智能体框架" {
					return 2
				}
				return 1
			}
			var winner string
			for candidate := range question.Criteria {
				if winner == "" || priority(candidate) > priority(winner) {
					winner = candidate
				}
			}
			probabilities := map[string]float64{}
			for candidate := range question.Criteria {
				probabilities[candidate] = 0.1
			}
			probabilities[winner] = 0.9
			answers[id] = map[string]any{"type": "choice", "choice": winner, "confidence": 0.8, "probabilities": probabilities}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "jev-1.13.0", "answers": answers})
	}))
	defer server.Close()

	client := NewTypeSafeClient(server.Client(), server.URL, "typesafe-key", "jev-latest")
	client.retryDelays = nil
	results, err := client.ClassifyLevel(context.Background(), []Input{
		{ID: "one", Title: "PRIVATE_MANUAL_TITLE_93841", Path: "Old folder", Metadata: &InputMetadata{Available: true, Excerpt: "Extracted body about an agent product", Title: "Page title"}},
		{ID: "two", Metadata: &InputMetadata{Available: true, Excerpt: "Extracted framework library body"}},
	}, LevelRequest{ParentPath: []string{"💻 技术开发", "AI与智能体"}, CandidateChildren: []string{"智能体产品", "智能体框架"}})
	if err != nil {
		t.Fatal(err)
	}
	if requestCount != 1 || len(results) != 2 || results[0].SelectedChild != "智能体产品" || results[1].SelectedChild != "智能体框架" {
		t.Fatalf("results = %#v", results)
	}
}

func TestTypeSafePairwiseRejectsUncalibratedOrTooCloseResult(t *testing.T) {
	invalid := validateTypeSafePair(typeSafeAnswer{Type: "choice", Choice: "A", Confidence: 0.9, Probabilities: map[string]float64{"A": 0.7, "B": 0.7}}, "A", "B")
	if invalid.valid {
		t.Fatalf("accepted probabilities that do not sum to one: %#v", invalid)
	}
	result := rankTypeSafePairs("one", []string{"A", "B"}, []typeSafePair{{left: 0, right: 1}}, []typeSafePairAnswer{{leftProbability: 0.51, rightProbability: 0.49, confidence: 0.1, valid: true}}, "jev-1.13.0")
	if result.Decision != LevelDecisionDefer {
		t.Fatalf("close binary comparison should defer: %#v", result)
	}
}

func TestTypeSafePairwiseSplitsLargeSiblingSetIntoBoundedBinaryRequests(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		calls++
		var payload struct {
			Questions map[string]typeSafeQuestion `json:"questions"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if len(payload.Questions) == 0 || len(payload.Questions) > maxPairwiseQuestionsPerRequest {
			t.Errorf("question count in one request = %d", len(payload.Questions))
		}
		answers := map[string]any{}
		for key, question := range payload.Questions {
			if len(question.Criteria) != 2 {
				t.Errorf("question %s has %d options", key, len(question.Criteria))
			}
			winner := ""
			priority := func(option string) int {

				return int('F'-rune(option[0])) + 1
			}
			probabilities := map[string]float64{}
			for candidate := range question.Criteria {
				probabilities[candidate] = 0.1
				if winner == "" || priority(candidate) > priority(winner) {
					winner = candidate
				}
			}
			probabilities[winner] = 0.9
			answers[key] = map[string]any{"type": "choice", "choice": winner, "confidence": 0.8, "probabilities": probabilities}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "jev-1.13.0", "answers": answers})
	}))
	defer server.Close()
	client := NewTypeSafeClient(server.Client(), server.URL, "key", "jev-1.13.0")
	client.retryDelays = nil
	results, err := client.ClassifyLevel(context.Background(), []Input{{ID: "one", Metadata: &InputMetadata{Available: true, Excerpt: "web body"}}, {ID: "two", Metadata: &InputMetadata{Available: true, Excerpt: "web body"}}, {ID: "three", Metadata: &InputMetadata{Available: true, Excerpt: "web body"}}, {ID: "four", Metadata: &InputMetadata{Available: true, Excerpt: "web body"}}, {ID: "five", Metadata: &InputMetadata{Available: true, Excerpt: "web body"}}}, LevelRequest{
		CandidateChildren: []string{"A", "B", "C", "D", "E", "F"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls < 2 || len(results) != 5 || results[0].SelectedChild != "A" || results[4].SelectedChild != "A" {
		t.Fatalf("calls=%d results=%#v", calls, results)
	}
}

func TestTypeSafePairwiseDefersMissingEvidenceWithoutCallingModel(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := NewTypeSafeClient(server.Client(), server.URL, "key", "jev-1.13.0")
	client.retryDelays = nil
	results, err := client.ClassifyLevel(context.Background(), []Input{{ID: "one", Title: "Manual heading without webpage evidence"}}, LevelRequest{CandidateChildren: []string{"工具箱", "知识库"}})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || len(results) != 1 || results[0].Decision != LevelDecisionDefer {
		t.Fatalf("calls=%d results=%#v", calls, results)
	}
}
