package hierarchy

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestCurrentHierarchyHasSixRootsAndNoRemovedBusinessLayers(t *testing.T) {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller() failed")
	}
	configPath := filepath.Join(filepath.Dir(filename), "..", "..", "config", "classification-hierarchy-v2.md")
	file, err := os.Open(configPath)
	if err != nil {
		t.Fatalf("open hierarchy: %v", err)
	}
	defer file.Close()
	paths, err := ParseMarkdownTree(file)
	if err != nil {
		t.Fatalf("ParseMarkdownTree() error = %v", err)
	}

	var roots []string
	seenRoots := map[string]bool{}
	pathSet := map[string]bool{}
	for _, path := range paths {
		pathSet[pathKeyForTest(path)] = true
		if len(path) == 1 && !seenRoots[path[0]] {
			seenRoots[path[0]] = true
			roots = append(roots, path[0])
		}
	}
	wantRoots := []string{"💻 技术开发", "🛠️ 工具箱", "📚 知识库", "📰 信息流", "🎮 兴趣站", "📥 收件箱"}
	if !reflect.DeepEqual(roots, wantRoots) {
		t.Fatalf("roots = %v, want %v", roots, wantRoots)
	}
	if !pathSet[pathKeyForTest([]string{"🛠️ 工具箱", "运营工具"})] {
		t.Fatal("missing 工具箱/运营工具")
	}
	if !pathSet[pathKeyForTest([]string{"🛠️ 工具箱", "搜索与办公"})] {
		t.Fatal("missing 工具箱/搜索与办公")
	}
	for _, path := range [][]string{
		{"💻 技术开发", "应用开发"},
		{"💻 技术开发", "AI与智能体", "智能体产品"},
		{"💻 技术开发", "数据与基础设施"},
		{"💻 技术开发", "开源项目"},
		{"🛠️ 工具箱", "内容与设计"},
		{"🛠️ 工具箱", "媒体处理"},
		{"🛠️ 工具箱", "搜索与办公"},
		{"🛠️ 工具箱", "效率提升"},
		{"🛠️ 工具箱", "开发工具"},
		{"📚 知识库", "技术知识"},
		{"📚 知识库", "行业研究"},
		{"📚 知识库", "语言学习"},
		{"📰 信息流", "科技动态"},
		{"📰 信息流", "行业资讯"},
		{"📰 信息流", "社区论坛"},
		{"🎮 兴趣站", "网络文学"},
		{"🎮 兴趣站", "生活与出行"},
	} {
		if !pathSet[pathKeyForTest(path)] {
			t.Fatalf("missing path %v", path)
		}
	}
	for _, removed := range [][]string{
		{"💻 技术开发", "前端与移动端"},
		{"💻 技术开发", "后端架构"},
		{"💻 技术开发", "开源业务系统"},
		{"💻 技术开发", "数据库与存储"},
		{"💻 技术开发", "DevOps与基建"},
		{"💻 技术开发", "开源评估"},
		{"💻 技术开发", "AI与智能体", "AI桌面智能体"},
		{"💻 技术开发", "AI与智能体", "GUI智能体"},
		{"💻 技术开发", "AI与智能体", "AI终端智能体"},
		{"💻 技术开发", "AI与智能体", "AI编程智能体"},
		{"💻 技术开发", "AI与智能体", "AI浏览器智能体"},
		{"💻 技术开发", "AI与智能体", "AI手机智能体"},
		{"🛠️ 工具箱", "营销增长"},
		{"🛠️ 工具箱", "营销增长", "营销工具"},
		{"🛠️ 工具箱", "营销增长", "私域运营"},
		{"🛠️ 工具箱", "设计创作"},
		{"🛠️ 工具箱", "设计创作", "平面设计"},
		{"🛠️ 工具箱", "设计创作", "3D与原型"},
		{"🛠️ 工具箱", "设计创作", "素材资源"},
		{"🛠️ 工具箱", "设计创作", "配色字体"},
		{"🛠️ 工具箱", "设计创作", "AI生图"},
		{"🛠️ 工具箱", "内容创作"},
		{"🛠️ 工具箱", "内容创作", "小说写作"},
		{"🛠️ 工具箱", "内容创作", "文章写作"},
		{"🛠️ 工具箱", "内容创作", "脚本与分镜"},
		{"🎮 兴趣站", "网络文学", "小说阅读"},
		{"🎮 兴趣站", "网络文学", "有声小说"},
		{"🎮 兴趣站", "网络文学", "文学社区"},
		{"🎮 兴趣站", "网络文学", "网文资讯"},
		{"🛠️ 工具箱", "媒体处理", "图片查看"},
		{"🛠️ 工具箱", "媒体处理", "图片编辑"},
		{"🛠️ 工具箱", "媒体处理", "视频工具"},
		{"🛠️ 工具箱", "媒体处理", "GIF与动图"},
		{"🛠️ 工具箱", "媒体处理", "音频处理"},
		{"🛠️ 工具箱", "媒体处理", "格式转换"},
		{"🛠️ 工具箱", "搜索资源"},
		{"🛠️ 工具箱", "在线办公"},
		{"🛠️ 工具箱", "效率提升", "浏览器与增强"},
		{"📚 知识库", "技术文档"},
		{"📰 信息流", "科技动态", "GitHub"},
		{"🎮 兴趣站", "出行美食"},
	} {
		if pathSet[pathKeyForTest(removed)] {
			t.Fatalf("removed ambiguous path remains: %v", removed)
		}
	}
	if !pathSet[pathKeyForTest([]string{"💻 技术开发", "AI与智能体", "智能体产品"})] {
		t.Fatal("missing 技术开发/AI与智能体/智能体产品")
	}
	if pathSet[pathKeyForTest([]string{"💻 技术开发", "AI与智能体", "VibeCoding"})] {
		t.Fatal("removed VibeCoding category remains")
	}
	for _, path := range paths {
		for _, part := range path {
			if part == "🏭 宸玑研造" || part == "业务运营" {
				t.Fatalf("removed category remains in path %v", path)
			}
		}
	}
}

func pathKeyForTest(path []string) string {
	key := ""
	for _, part := range path {
		key += "\x00" + part
	}
	return key
}
