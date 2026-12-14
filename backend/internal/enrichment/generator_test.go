package enrichment

import (
	"context"
	"strings"
	"testing"
)

type fakeDraftClient struct {
	drafts []Draft
}

func (f fakeDraftClient) GenerateDrafts(context.Context, []Input) ([]Draft, error) {
	return f.drafts, nil
}

func TestGeneratorNormalizesVisibleTagsAndBuildsStableBookmarkTitle(t *testing.T) {
	generator := NewGenerator(fakeDraftClient{drafts: []Draft{{
		ID:          "one",
		Name:        "imgview - 本地图片查看工具 - 双击秒开与方向键翻页",
		VisibleTags: []string{"媒体处理", "免费", "效率提升", "免费"},
		Summary:     "轻量本地图片查看器，支持快速翻页和本地隐私保护",
		Description: Description{Function: "本地看图", Scenario: "浏览本地图片", Platform: []string{"Windows"}},
		Tags:        []string{"图片查看器", "免费", "Windows", "免费"},
	}}})

	results, err := generator.Generate(context.Background(), []Input{{
		ID:            "one",
		OriginalTitle: "old",
		CategoryPath:  []string{"🛠️ 工具箱", "媒体处理", "图片查看"},
	}})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %#v", results)
	}
	if got := results[0].BookmarkTitle; got != "imgview - 图片查看,媒体处理 - 轻量本地图片查看器，支持快速翻页和本地隐私" {
		t.Fatalf("bookmark title = %q", got)
	}
	if len(results[0].VisibleTags) != 2 || strings.Join(results[0].VisibleTags, ",") != "图片查看,媒体处理" {
		t.Fatalf("visible tags = %v", results[0].VisibleTags)
	}
	if len(results[0].Tags) != 4 || results[0].Tags[0] != "图片查看" {
		t.Fatalf("full tags = %v", results[0].Tags)
	}
}

func TestGeneratorUsesCanonicalLeafCategoryForDesktopAgentTitle(t *testing.T) {
	generator := NewGenerator(fakeDraftClient{drafts: []Draft{{
		ID:          "one",
		Name:        "Wanta",
		VisibleTags: []string{"AI桌面助手", "本地优先"},
		Summary:     "连接本地文件与团队工具",
		Tags:        []string{"桌面智能体", "AI助手"},
	}}})

	results, err := generator.Generate(context.Background(), []Input{{
		ID:            "one",
		OriginalTitle: "Wanta",
		CategoryPath:  []string{"💻 技术开发", "AI与智能体", "AI桌面智能体"},
	}})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if got := results[0].BookmarkTitle; got != "Wanta - AI桌面智能体,AI桌面助手 - 连接本地文件与团队工具" {
		t.Fatalf("bookmark title = %q", got)
	}
	if got := strings.Join(results[0].Tags, ","); got != "AI桌面智能体,桌面智能体,AI助手" {
		t.Fatalf("full tags = %q", got)
	}
}

func TestGeneratorFallsBackForMissingDraft(t *testing.T) {
	generator := NewGenerator(fakeDraftClient{})
	results, err := generator.Generate(context.Background(), []Input{{ID: "one", OriginalTitle: "Original bookmark"}})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if results[0].BookmarkTitle != "Original bookmark - 待分类" {
		t.Fatalf("bookmark title = %q", results[0].BookmarkTitle)
	}
}
