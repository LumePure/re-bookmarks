package classifier

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

type scriptedLevelClassifier struct {
	calls  []LevelRequest
	sizes  []int
	decide func(input Input, request LevelRequest, callNumber int) LevelResult
}

func (c *scriptedLevelClassifier) ClassifyLevel(_ context.Context, inputs []Input, request LevelRequest) ([]LevelResult, error) {
	c.calls = append(c.calls, request)
	c.sizes = append(c.sizes, len(inputs))
	callNumber := len(c.calls)
	results := make([]LevelResult, 0, len(inputs))
	for _, input := range inputs {
		results = append(results, c.decide(input, request, callNumber))
	}
	return results, nil
}

func TestStrategyClassifiesOneIsolatedLevelAtATimeUntilLeaf(t *testing.T) {
	client := &scriptedLevelClassifier{}
	client.decide = func(input Input, request LevelRequest, _ int) LevelResult {
		selected := map[string]string{
			"":                 "💻 技术开发",
			"💻 技术开发":           "AI与智能体",
			"💻 技术开发\x00AI与智能体": "AI基础设施",
			"💻 技术开发\x00AI与智能体\x00AI基础设施": "MCP生态",
		}[pathKey(request.ParentPath)]
		return LevelResult{ID: input.ID, Decision: LevelDecisionSelect, SelectedChild: selected, Confidence: 0.95, Reason: "stage reason"}
	}
	options := Options{ExistingFolderPaths: [][]string{
		{"💻 技术开发", "AI与智能体", "AI基础设施", "MCP生态"},
		{"💻 技术开发", "AI与智能体", "AI基础设施", "Skills生态"},
		{"🛠️ 工具箱", "搜索资源", "AI搜索"},
	}}

	results, err := NewStrategy(client).Classify(context.Background(), []Input{{ID: "one", Title: "MCP server"}}, options)
	if err != nil {
		t.Fatalf("Classify() error = %v", err)
	}
	wantPath := []string{"💻 技术开发", "AI与智能体", "AI基础设施", "MCP生态"}
	if len(results) != 1 || !reflect.DeepEqual(results[0].CategoryPath, wantPath) {
		t.Fatalf("results = %#v, want path %v", results, wantPath)
	}
	if len(client.calls) != 4 {
		t.Fatalf("level call count = %d, want 4", len(client.calls))
	}
	wantRequests := []LevelRequest{
		{ParentPath: []string{}, CandidateChildren: []string{"💻 技术开发", "🛠️ 工具箱"}},
		{ParentPath: []string{"💻 技术开发"}, CandidateChildren: []string{"AI与智能体"}},
		{ParentPath: []string{"💻 技术开发", "AI与智能体"}, CandidateChildren: []string{"AI基础设施"}},
		{ParentPath: []string{"💻 技术开发", "AI与智能体", "AI基础设施"}, CandidateChildren: []string{"MCP生态", "Skills生态"}},
	}
	for index, want := range wantRequests {
		if pathKey(client.calls[index].ParentPath) != pathKey(want.ParentPath) || !reflect.DeepEqual(client.calls[index].CandidateChildren, want.CandidateChildren) {
			t.Fatalf("call %d = %#v, want parent=%v candidates=%v", index, client.calls[index], want.ParentPath, want.CandidateChildren)
		}
	}
}

func TestStrategyLocksLowConfidenceParentAndContinuesWithoutRecheck(t *testing.T) {
	client := &scriptedLevelClassifier{}
	client.decide = func(input Input, request LevelRequest, _ int) LevelResult {
		if len(request.ParentPath) == 0 {
			return LevelResult{ID: input.ID, Decision: LevelDecisionSelect, SelectedChild: "💻 技术开发", Confidence: 0.55, Reason: "low but legal"}
		}
		return LevelResult{ID: input.ID, Decision: LevelDecisionSelect, SelectedChild: "AI与智能体", Confidence: 0.90, Reason: "child"}
	}
	options := Options{
		ExistingFolderPaths: [][]string{
			{"💻 技术开发", "AI与智能体"},
			{"🛠️ 工具箱"},
		},
	}

	results, err := NewStrategy(client).Classify(context.Background(), []Input{{ID: "one"}}, options)
	if err != nil {
		t.Fatalf("Classify() error = %v", err)
	}
	wantPath := []string{"💻 技术开发", "AI与智能体"}
	if len(results) != 1 || results[0].Decision != DecisionExistingFolder || !reflect.DeepEqual(results[0].CategoryPath, wantPath) {
		t.Fatalf("results = %#v, want locked path %v", results, wantPath)
	}
	if len(client.calls) != 2 {
		t.Fatalf("calls = %d, want one request per level", len(client.calls))
	}
	if !reflect.DeepEqual(client.calls[1].ParentPath, []string{"💻 技术开发"}) {
		t.Fatalf("second level parent = %v, want locked first result", client.calls[1].ParentPath)
	}
}

func TestStrategyBatchesEachLevelByTen(t *testing.T) {
	client := &scriptedLevelClassifier{}
	client.decide = func(input Input, _ LevelRequest, _ int) LevelResult {
		return LevelResult{ID: input.ID, Decision: LevelDecisionSelect, SelectedChild: "💻 技术开发", Confidence: 0.95}
	}
	inputs := make([]Input, 45)
	for index := range inputs {
		inputs[index] = Input{ID: fmt.Sprintf("bookmark-%d", index)}
	}
	results, err := NewStrategy(client).Classify(context.Background(), inputs, Options{
		ExistingFolderPaths: [][]string{{"💻 技术开发"}, {"🛠️ 工具箱"}},
	})
	if err != nil {
		t.Fatalf("Classify() error = %v", err)
	}
	if len(results) != 45 {
		t.Fatalf("results = %d, want 45", len(results))
	}
	if !reflect.DeepEqual(client.sizes, []int{10, 10, 10, 10, 5}) {
		t.Fatalf("batch sizes = %v, want [10 10 10 10 5]", client.sizes)
	}
}
