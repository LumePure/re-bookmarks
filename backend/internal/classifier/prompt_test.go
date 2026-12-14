package classifier

import (
	"strings"
	"testing"
)

func TestBuildSystemPromptPreservesReMarksClassificationSemantics(t *testing.T) {
	prompt := BuildSystemPrompt(Options{
		AllowNestedFolders:     true,
		MaxTopLevelFolders:     8,
		MaxSubfoldersPerFolder: 4,
		ExistingCategories:     []string{"💻 技术开发", "🛠️ 工具箱"},
		ExistingFolderPaths: [][]string{
			{"💻 技术开发", "AI与智能体", "智能体产品"},
		},
		HabitProfile: &HabitProfile{
			PromptHint:               "优先使用固定目录。",
			PreferredTopLevelFolders: []string{"💻 技术开发"},
			FolderRules: []FolderRule{{
				FolderPath: []string{"💻 技术开发", "AI与智能体"},
				Pattern:    "主要放置 AI 工程资料。参考：https://example.com",
			}},
			AvoidRules: []string{"避免为单个网站建目录"},
		},
	})

	wants := []string{
		"整体分类必须尽量克制",
		"decision=\"existing_folder\"",
		"decision=\"new_folder\"",
		"decision=\"defer\"",
		"前面批次已形成这些一级分类：💻 技术开发、🛠️ 工具箱",
		"最新的完整现有文件夹路径清单",
		"目录只做粗定位",
		"优先使用固定目录",
		"可复用文件夹规则",
		"避免规则",
		`{"results":[{"id":"输入 id"`,
	}
	for _, want := range wants {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "https://example.com") {
		t.Fatal("folder rule reference URL was not removed")
	}
}

func TestBuildLevelSystemPromptExposesOnlyParentAndImmediateChildren(t *testing.T) {
	prompt := BuildLevelSystemPrompt(LevelRequest{
		ParentPath:        []string{"💻 技术开发", "AI与智能体"},
		CandidateChildren: []string{"LLM API", "智能体框架", "智能体产品", "AI基础设施", "Prompt工程", "RAG与知识库"},
		HabitProfile: &HabitProfile{
			PromptHint: "完整目录含 MCP生态、Skills生态，不应泄漏。",
			FolderRules: []FolderRule{
				{FolderPath: []string{"💻 技术开发", "AI与智能体", "AI基础设施", "MCP生态"}, Pattern: "MCP servers"},
				{FolderPath: []string{"🛠️ 工具箱", "搜索资源", "AI搜索"}, Pattern: "AI search"},
			},
		},
	})

	for _, want := range []string{
		"已确认父路径：💻 技术开发 / AI与智能体",
		"允许的直接子节点：LLM API、智能体框架、智能体产品、AI基础设施、Prompt工程、RAG与知识库",
		"智能体框架：用于构建智能体的 SDK、运行时、编排库和通用框架",
		"智能体产品：定位：可直接使用的 AI Agent 产品和工作台",
		`"selectedChild":"直接子节点名称"`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("level prompt missing %q:\n%s", want, prompt)
		}
	}
	for _, forbidden := range []string{"MCP生态", "Skills生态", "AI搜索", "完整目录含"} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("level prompt leaked %q:\n%s", forbidden, prompt)
		}
	}
}

func TestBuildLevelSystemPromptExplainsRootRoutingWithoutLeakingDescendants(t *testing.T) {
	prompt := BuildLevelSystemPrompt(LevelRequest{
		CandidateChildren: []string{"💻 技术开发", "🛠️ 工具箱", "📚 知识库", "📰 信息流", "🎮 兴趣站", "📥 收件箱"},
	})
	for _, want := range []string{
		"💻 技术开发：定位：产出、运行或评估技术资产",
		"纳入：应用开发、AI 工程、数据基础设施和开源项目",
		"🛠️ 工具箱：定位：帮助完成具体工作的通用工具",
		"排除：作为技术资产本身的框架、教程、新闻和社区",
		"📚 知识库：定位：供学习、研究和长期查阅的知识资料",
		"📥 收件箱：定位：当前规则无法可靠判断的内容",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("root prompt missing %q:\n%s", want, prompt)
		}
	}
	for _, forbidden := range []string{"MCP生态", "Skills生态", "营销增长", "营销工具", "AI搜索"} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("root prompt leaked descendant %q:\n%s", forbidden, prompt)
		}
	}
}

func TestBuildLevelPromptsExposeCurrentCandidateCardsWithoutOtherBranches(t *testing.T) {
	request := LevelRequest{
		ParentPath:        []string{"💻 技术开发", "AI与智能体"},
		CandidateChildren: []string{"智能体框架", "智能体产品"},
	}
	systemPrompt := BuildLevelSystemPrompt(request)
	userPrompt := BuildLevelUserPrompt([]Input{{ID: "one", Title: "desktop agent"}}, request)
	for _, prompt := range []string{systemPrompt, userPrompt} {
		for _, want := range []string{
			"智能体产品：定位：可直接使用的 AI Agent 产品和工作台",
			"桌面、GUI、终端、编程、浏览器、手机和多载体智能体产品",
		} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("prompt missing candidate-card field %q:\n%s", want, prompt)
			}
		}
		for _, forbidden := range []string{"MCP生态", "Skills生态", "AI搜索", "图片查看"} {
			if strings.Contains(prompt, forbidden) {
				t.Fatalf("prompt leaked other branch %q:\n%s", forbidden, prompt)
			}
		}
	}
}

func TestBuildLevelSystemPromptUsesMergedCreativeAndLiteratureBuckets(t *testing.T) {
	toolPrompt := BuildLevelSystemPrompt(LevelRequest{
		ParentPath:        []string{"🛠️ 工具箱"},
		CandidateChildren: []string{"内容与设计", "运营工具", "媒体处理"},
	})
	for _, want := range []string{
		"内容与设计：定位：以内容生产或通用设计为核心的工具和项目",
		"营销文案、商品主图、详情页和社媒素材",
		"运营工具：定位：管理账号、发布分发内容并跟踪运营表现的工具",
		"多账号矩阵、跨平台和定时发布、内容分发、账号数据与舆情监控、热点选题和话题发现",
		"媒体处理：定位：查看、编辑和转换已有媒体文件的工具",
	} {
		if !strings.Contains(toolPrompt, want) {
			t.Fatalf("tool prompt missing %q:\n%s", want, toolPrompt)
		}
	}
	if strings.Contains(toolPrompt, "营销增长") || strings.Contains(toolPrompt, "营销工具") {
		t.Fatalf("tool prompt leaked removed marketing branch:\n%s", toolPrompt)
	}

	literaturePrompt := BuildLevelSystemPrompt(LevelRequest{
		ParentPath:        []string{"🎮 兴趣站"},
		CandidateChildren: []string{"网络文学", "影视资源"},
	})
	for _, want := range []string{
		"网络文学：定位：网络文学内容消费和交流入口",
		"小说阅读、有声小说、文学社区、书评、作者交流和网文资讯",
	} {
		if !strings.Contains(literaturePrompt, want) {
			t.Fatalf("literature prompt missing %q:\n%s", want, literaturePrompt)
		}
	}
}

func TestBuildLevelSystemPromptLimitsSkillsEcosystemToSkillManagement(t *testing.T) {
	prompt := BuildLevelSystemPrompt(LevelRequest{
		ParentPath:        []string{"💻 技术开发", "AI与智能体", "AI基础设施"},
		CandidateChildren: []string{"MCP生态", "Skills生态", "记忆与上下文", "评测与观测"},
	})

	for _, want := range []string{
		"Skills生态：定位：Skill 本身的发现、安装和管理",
		"纳入：技能库、注册表、市场导航、安装升级、编写规范、依赖和权限",
		"排除：使用 Skill 解决的具体领域问题",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("level prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestBuildLevelUserPromptRepeatsCurrentLevelContract(t *testing.T) {
	prompt := BuildLevelUserPrompt([]Input{{ID: "one", Title: "imgview"}}, LevelRequest{
		ParentPath:        []string{"🛠️ 工具箱"},
		CandidateChildren: []string{"内容与设计", "媒体处理"},
	})
	for _, want := range []string{
		"父路径：🛠️ 工具箱",
		"直接候选：内容与设计、媒体处理",
		"选择核心功能最匹配的一个候选",
		`"decision":"select|defer"`,
		`"selectedChild":"直接候选名称"`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("user prompt missing %q:\n%s", want, prompt)
		}
	}
}
