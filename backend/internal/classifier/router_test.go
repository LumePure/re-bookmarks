package classifier

import (
	"reflect"
	"strings"
	"testing"
)

func TestPromptRouterRewritesNextSessionWithImmediateChildrenOnly(t *testing.T) {
	router, err := NewPromptRouter([][]string{
		{"💻 技术开发", "AI与智能体", "AI基础设施", "MCP生态"},
		{"🛠️ 工具箱", "媒体处理", "图片查看"},
		{"🛠️ 工具箱", "媒体处理", "图片编辑"},
		{"🛠️ 工具箱", "搜索资源", "AI搜索"},
	}, nil)
	if err != nil {
		t.Fatalf("NewPromptRouter() error = %v", err)
	}

	request, err := router.Rewrite([]string{"🛠️ 工具箱"}, []Input{{ID: "one", Title: "HANDWRITTEN_IMGVIEW_93841", Metadata: &InputMetadata{Excerpt: "网页正文展示本地图片浏览功能"}}})
	if err != nil {
		t.Fatalf("Rewrite() error = %v", err)
	}
	wantCandidates := []string{"媒体处理", "搜索资源"}
	if !reflect.DeepEqual(request.CandidateChildren, wantCandidates) {
		t.Fatalf("candidates = %v, want %v", request.CandidateChildren, wantCandidates)
	}
	for _, want := range []string{"已确认父路径：🛠️ 工具箱", "直接候选：媒体处理、搜索资源", "网页正文展示本地图片浏览功能"} {
		if !strings.Contains(request.SystemPrompt+request.UserPrompt, want) {
			t.Fatalf("rewritten prompts missing %q", want)
		}
	}
	for _, forbidden := range []string{"💻 技术开发", "AI与智能体", "MCP生态", "图片查看", "图片编辑", "AI搜索", "HANDWRITTEN_IMGVIEW_93841"} {
		if strings.Contains(request.SystemPrompt+request.UserPrompt, forbidden) {
			t.Fatalf("rewritten prompts leaked %q", forbidden)
		}
	}
}

func TestPromptRouterDoesNotAcceptPreviousDecisionReason(t *testing.T) {
	router, err := NewPromptRouter([][]string{{"🛠️ 工具箱", "媒体处理", "图片查看"}}, nil)
	if err != nil {
		t.Fatalf("NewPromptRouter() error = %v", err)
	}
	request, err := router.Rewrite([]string{"🛠️ 工具箱", "媒体处理"}, []Input{{ID: "one", Title: "imgview"}})
	if err != nil {
		t.Fatalf("Rewrite() error = %v", err)
	}
	if strings.Contains(request.SystemPrompt+request.UserPrompt, "上一轮") || strings.Contains(request.SystemPrompt+request.UserPrompt, "置信度") {
		t.Fatalf("router prompt contains previous-session state: %s %s", request.SystemPrompt, request.UserPrompt)
	}
}
