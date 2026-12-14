package classifier

import (
	"math"
	"testing"
)

func TestParseResultsNormalizesConfidenceAndDeferredPath(t *testing.T) {
	content := "```json\n" + `{
		"results": [
			{"id":"one","decision":"existing_folder","categoryPath":["技术开发","AI与智能体"],"confidence":82,"reason":"matched"},
			{"id":"two","decision":"defer","categoryPath":["待整理"],"confidence":0.4,"reason":"uncertain"}
		]
	}` + "\n```"

	results, err := ParseResults(content)
	if err != nil {
		t.Fatalf("ParseResults() error = %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("result count = %d", len(results))
	}
	if math.Abs(results[0].Confidence-0.82) > 0.0001 {
		t.Fatalf("confidence = %f, want 0.82", results[0].Confidence)
	}
	if len(results[1].CategoryPath) != 0 {
		t.Fatalf("deferred category path = %v, want empty", results[1].CategoryPath)
	}
}

func TestParseResultsRejectsMissingUsableResults(t *testing.T) {
	if _, err := ParseResults(`{"results":[{"id":"","confidence":0}]}`); err == nil {
		t.Fatal("ParseResults() error = nil, want invalid response error")
	}
}

func TestParseLevelResultsRejectsSelectionsOutsideImmediateChildren(t *testing.T) {
	content := `{"results":[
		{"id":"one","decision":"select","selectedChild":"AI基础设施","confidence":0.92,"reason":"matched"},
		{"id":"two","decision":"select","selectedChild":"MCP生态","confidence":0.95,"reason":"not an immediate child"},
		{"id":"three","decision":"defer","selectedChild":"","confidence":0.6,"reason":"uncertain"}
	]}`
	results, err := ParseLevelResults(content, []string{"LLM API", "智能体框架", "AI基础设施"})
	if err != nil {
		t.Fatalf("ParseLevelResults() error = %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %#v, want valid select + defer", results)
	}
	if results[0].SelectedChild != "AI基础设施" || results[1].Decision != LevelDecisionDefer {
		t.Fatalf("results = %#v", results)
	}
}

func TestParseLevelResultsRepairsMissingQuoteBeforeSelectedChild(t *testing.T) {
	content := `{"results":[{"id":"one","decision":"select,"selectedChild":"音频处理","confidence":0.85,"reason":"matched"}]}`
	results, err := ParseLevelResults(content, []string{"音频处理", "视频工具"})
	if err != nil {
		t.Fatalf("ParseLevelResults() error = %v", err)
	}
	if len(results) != 1 || results[0].Decision != LevelDecisionSelect || results[0].SelectedChild != "音频处理" {
		t.Fatalf("results = %#v", results)
	}
}

func TestParseLevelResultsAcceptsTopLevelArray(t *testing.T) {
	content := "```json\n" + `[
		{"id":"one","decision":"select","selectedChild":"工具箱","confidence":0.92,"reason":"matched"},
		{"id":"two","decision":"select","selectedChild":"MCP生态","confidence":0.95,"reason":"not an immediate child"},
		{"id":"three","decision":"defer","selectedChild":"","confidence":0.6,"reason":"uncertain"}
	]` + "\n```"
	results, err := ParseLevelResults(content, []string{"工具箱", "技术开发"})
	if err != nil {
		t.Fatalf("ParseLevelResults() error = %v", err)
	}
	if len(results) != 2 || results[0].SelectedChild != "工具箱" || results[1].Decision != LevelDecisionDefer {
		t.Fatalf("results = %#v, want valid select + defer", results)
	}
}
