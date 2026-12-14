package classifier

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var (
	referenceSuffixPattern = regexp.MustCompile(`(?i)参考[:：].*$`)
	URLPattern             = regexp.MustCompile(`(?i)https?://\S+`)
	domainPattern          = regexp.MustCompile(`(?i)\b[\w.-]+\.[a-z]{2,}(?:/\S*)?`)
)

func BuildSystemPrompt(options Options) string {
	maxTopLevel := options.MaxTopLevelFolders
	if maxTopLevel <= 0 {
		maxTopLevel = 8
	}
	maxSubfolders := options.MaxSubfoldersPerFolder
	if !options.AllowNestedFolders {
		maxSubfolders = 0
	} else if maxSubfolders <= 0 {
		maxSubfolders = 4
	}
	base := strings.TrimSpace(options.CustomPrompt)
	if base == "" {
		base = "你是浏览器书签分类助手。必须输出合法 JSON，不要 Markdown，不要解释。"
	}
	compactInstruction := fmt.Sprintf("整体分类必须尽量克制，优先复用少量通用文件夹。一级分类总数尽量不超过 %d 个；每个一级分类下尽量不超过 %d 个二级分类。先判断书签的内容或用途是否明确，再判断现有目录是否合适。内容明确且已有目录合适时 decision=\"existing_folder\"；内容明确但现有目录体系未覆盖时 decision=\"new_folder\"，提出命名通用、可继续容纳同类书签的路径；只有内容或用途本身难以判断、分类证据不足时才 decision=\"defer\"。不要仅因当前只有一条书签就禁止新建目录，也不要用具体网站名或单篇文章名建立目录。", maxTopLevel, maxSubfolders)
	metadataInstruction := "网页正文 metadata.excerpt 是首要证据；仅当正文不足时，再参考网页提取的 metadata.title、metadata.description、metadata.ogSiteName、域名与脱敏 URL。未提供原书签标题；证据不足时应暂缓，不根据 URL 猜测具体用途。"
	contentBoundaryInstruction := "目录只做粗定位，技术语言、平台、媒介、题材和运行载体写入描述与标签。内容生产、营销文案和通用设计统一归工具箱/内容与设计；账号矩阵、跨平台发布、定时排期、运营数据与舆情监控、话题发现归工具箱/运营工具；媒体处理只收已有文件的查看、编辑、剪辑和转码；AI 生图、AI 视频、AI 漫剧、AI 影视等生成项目归内容与设计。"

	parts := []string{base, compactInstruction, metadataInstruction, contentBoundaryInstruction}
	if len(options.ExistingCategories) > 0 {
		parts = append(parts, fmt.Sprintf("前面批次已形成这些一级分类：%s。后续批次应优先复用；若出现内容明确且这些分类确实未覆盖的新主题，仍可 decision=\"new_folder\" 新增一个可复用分类，不得因批次顺序而暂缓。", strings.Join(options.ExistingCategories, "、")))
	}
	if len(options.ExistingFolderPaths) > 0 {
		encoded, _ := json.Marshal(options.ExistingFolderPaths)
		parts = append(parts, fmt.Sprintf("以下是调用时最新的完整现有文件夹路径清单：%s。先逐项检查语义相符的路径，避免创建同义或近义目录。若复用其中路径，返回 decision=\"existing_folder\"；若目标完整路径不在清单中，返回 decision=\"new_folder\"。", encoded))
	} else {
		parts = append(parts, "当前没有可供复用的用户文件夹路径；内容明确时可提出可复用的新目录。")
	}
	if options.HabitProfile != nil {
		parts = append(parts, buildHabitInstruction(*options.HabitProfile))
	}
	parts = append(parts, `输出必须是 JSON 对象，格式为 {"results":[{"id":"输入 id","decision":"existing_folder|new_folder|defer","categoryPath":["一级分类","二级分类"],"confidence":0.8,"reason":"说明内容依据，以及为何复用、为何新建或为何暂缓"}]}。results 中每一项必须对应输入中的一个 id。decision="defer" 时 categoryPath 必须为空数组；其他 decision 必须提供路径。confidence 必须是 0 到 1 的数字，仅表示你对书签内容和用途判断的相对自评，不得把它表述为经过验证的正确率。`)
	return strings.Join(parts, " ")
}

func BuildUserPrompt(inputs []Input) string {
	encoded, _ := json.Marshal(modelBookmarks(inputs))
	return "请分类这些书签，并为每个输入 id 返回一项结果。只返回 JSON：\n" + string(encoded)
}

func BuildLevelSystemPrompt(request LevelRequest) string {
	parentText := "根目录"
	if len(request.ParentPath) > 0 {
		parentText = strings.Join(request.ParentPath, " / ")
	}
	parts := []string{
		"你是浏览器书签逐级分类助手。每次请求都是独立会话，不得推断或引用其他会话内容。必须输出合法 JSON，不要 Markdown，不要解释 JSON 以外的内容。",
		"优先依据 metadata.excerpt 中冻结的网页正文判断当前级；只有正文不足时，才参考网页提取标题、描述、域名和脱敏 URL。不得假设存在原书签标题或原目录。",
		"已确认父路径：" + parentText + "。",
		"允许的直接子节点：" + strings.Join(request.CandidateChildren, "、") + "。",
		"只能选择一个直接子节点，不得返回父节点、孙节点、完整路径或候选之外的名称；证据不足时 decision=\"defer\"。",
	}
	parts = append(parts, buildCandidateGuidance(request.ParentPath, request.CandidateChildren)...)
	parts = append(parts, buildLevelPreferenceHints(request)...)
	parts = append(parts, `输出格式为 {"results":[{"id":"输入 id","decision":"select|defer","selectedChild":"直接子节点名称","confidence":0.8,"reason":"仅说明当前级选择依据"}]}。decision="defer" 时 selectedChild 必须为空字符串。confidence 必须是 0 到 1 的数字。`)
	return strings.Join(parts, " ")
}

var categoryGuidance = map[string]string{
	"💻 技术开发": "产出代码、系统、API 或技术资产，包括应用开发、AI 工程、数据基础设施和开源项目",
	"🛠️ 工具箱": "帮助完成具体工作的通用工具；内容与设计看内容创作，运营工具看账号管理与分发监控，媒体处理看已有文件操作",
	"📚 知识库":  "教程、文档、研究和长期知识积累",
	"📰 信息流":  "持续更新的资讯、社区、热榜、订阅源和数据查询入口",
	"🎮 兴趣站":  "娱乐、生活、模玩、影视、网络文学、音乐、游戏和出行内容",
	"📥 收件箱":  "无法识别、无对应规则或需要敏感审核的内容",

	"💻 技术开发\x00AI与智能体\x00LLM API":  "基础模型接口、模型网关、API 聚合与模型调用服务",
	"💻 技术开发\x00AI与智能体\x00智能体框架":    "用于构建智能体的 SDK、运行时、编排库和通用框架；具体运行载体的成品智能体归对应类别",
	"💻 技术开发\x00应用开发":               "网站、移动端、桌面端、后端、API 和业务应用开发；语言、框架和平台写入标签",
	"💻 技术开发\x00AI与智能体\x00智能体产品":    "可直接使用的 AI Agent 产品和工作台；桌面、GUI、终端、编程、浏览器、手机等运行载体写入描述和标签",
	"💻 技术开发\x00数据与基础设施":            "数据库、存储、部署、云服务、DevOps、监控、网络和系统基础设施；具体技术写入标签",
	"💻 技术开发\x00开源项目":               "可部署、可改造、可评估或值得跟踪的开源项目；业务类型、语言和评估维度写入标签",
	"💻 技术开发\x00AI与智能体\x00AI桌面智能体":  "具有模型判断、自主规划或持续协作能力的桌面 AI 工作站、智能体控制台和本地协作应用；固定规则或无模型流程归工具箱/效率提升/自动化，视觉操作归 GUI智能体",
	"💻 技术开发\x00AI与智能体\x00GUI智能体":   "通过视觉理解并点击、输入或导航图形界面的 Computer Use、GUI Agent 和跨应用自动化智能体",
	"💻 技术开发\x00AI与智能体\x00AI终端智能体":  "以终端、命令行或 SSH 为主要交互界面的自主执行智能体；普通终端工具不归此处",
	"💻 技术开发\x00AI与智能体\x00AI编程智能体":  "以代码生成、仓库修改或软件构建为核心的 AI IDE、网页编码平台和非终端编码智能体；VibeCoding 作为标签",
	"💻 技术开发\x00AI与智能体\x00AI浏览器智能体": "自主理解目标并操作网页或浏览器的智能体；普通浏览器、扩展和脚本不归此处",
	"💻 技术开发\x00AI与智能体\x00AI手机智能体":  "在 Android 或 iOS 上理解界面并执行手机任务的智能体；跨平台 GUI 操作智能体归 GUI智能体",
	"💻 技术开发\x00AI与智能体\x00AI基础设施":   "支撑 AI 系统运行的协议、扩展能力、记忆上下文和评测观测",
	"💻 技术开发\x00AI与智能体\x00Prompt工程": "提示词库、提示词优化、角色模板和输入端创作",
	"💻 技术开发\x00AI与智能体\x00RAG与知识库":  "面向文档知识的检索增强、向量检索和知识库系统；代码仓库上下文工具不归此处",

	"💻 技术开发\x00AI与智能体\x00AI基础设施\x00MCP生态":    "MCP 协议、服务器、客户端、导航和调试工具",
	"💻 技术开发\x00AI与智能体\x00AI基础设施\x00Skills生态": "Skill 的技能库、注册表、市场导航、安装升级、编写规范、依赖权限和管理；领域型 Skill 按实际解决的问题归类，不能仅因名称含 Skill 进入此处",
	"💻 技术开发\x00AI与智能体\x00AI基础设施\x00记忆与上下文":   "智能体记忆框架、上下文协议、长期记忆和会话记忆",
	"💻 技术开发\x00AI与智能体\x00AI基础设施\x00评测与观测":    "智能体评测、质量测试、运行追踪、可观测性和性能分析",

	"🛠️ 工具箱\x00运营工具":  "多账号矩阵管理、跨平台及定时发布、内容分发、账号与舆情监控、热点选题和话题发现；营销文案和广告素材归内容与设计",
	"🛠️ 工具箱\x00内容与设计": "内容生产、营销文案和通用设计工具，统一收纳平面、3D、原型、素材、配色、AI 生图、AI 视频、AI 漫剧、AI 影视、小说、文章、脚本、配音、商品主图、详情页和社媒素材；具体差异写入描述和标签",
	"🛠️ 工具箱\x00媒体处理":  "媒体文件查看、编辑、剪辑、压缩、转码和格式转换；AI 生图、AI 视频、AI 漫剧和 AI 影视生成归内容与设计",
	"🛠️ 工具箱\x00搜索与办公": "搜索、检索、文档、表格、PDF、教学、思维导图和协作办公工具；具体动作和资源类型写入标签",
	"🛠️ 工具箱\x00效率提升":  "书签、笔记、日历、剪贴板、密码、启动器、浏览器增强和通用自动化",
	"🛠️ 工具箱\x00开发工具":  "通用开发辅助软件，不负责产出完整业务系统",

	"🛠️ 工具箱\x00在线办公\x00AI教学工具": "教师搭建 AI 助教、互动教学、课程辅助和学习工作区等工具；教程、课程内容和学习资料归知识库",
	"🛠️ 工具箱\x00效率提升\x00自动化":    "固定规则、录制回放、触发器、RPA 和无模型自主判断的通用流程自动化；具备模型判断与持续协作的桌面 Agent 归 AI桌面智能体，视觉操作归 GUI智能体",

	"🎮 兴趣站\x00网络文学":  "小说阅读、有声小说、文学社区、书评、作者交流和网文资讯；写作与设计工具归工具箱/内容与设计",
	"🎮 兴趣站\x00生活与出行": "健康、运动、美食、购物、家居、旅行、地图、餐厅和交通等生活内容；具体主题写入标签",

	"🛠️ 工具箱\x00搜索资源\x00搜索引擎": "传统搜索、元搜索和多搜索源聚合",
	"🛠️ 工具箱\x00搜索资源\x00AI搜索": "AI 驱动的问答搜索、深度研究、网页检索与内容提取，不区分实现形态",
	"🛠️ 工具箱\x00搜索资源\x00网盘搜索": "文件、网盘和下载资源检索入口",
	"🛠️ 工具箱\x00搜索资源\x00磁力种子": "磁力链接和种子检索",
	"🛠️ 工具箱\x00搜索资源\x00以图搜图": "反向图片检索和相似图片查找",
	"🛠️ 工具箱\x00搜索资源\x00学术搜索": "论文、文献、专利和学术资源搜索",

	"🛠️ 工具箱\x00效率提升\x00浏览器与增强\x00浏览器":   "浏览器应用本体",
	"🛠️ 工具箱\x00效率提升\x00浏览器与增强\x00插件生态":  "浏览器扩展、扩展商店和插件管理",
	"🛠️ 工具箱\x00效率提升\x00浏览器与增强\x00油猴脚本":  "用户脚本、脚本市场和脚本管理器",
	"🛠️ 工具箱\x00效率提升\x00浏览器与增强\x00标签页管理": "标签页、会话和浏览工作区管理",

	"📚 知识库\x00技术文档": "语言、框架、教程、架构、算法和安全学习资料；标题明确写学习教程知识库时优先",
	"📚 知识库\x00行业研究": "产品制造、玩具、电商、设计和专利标准研究",
	"📚 知识库\x00通识学科": "哲学、心理、经济、历史人文和自然科学知识",
	"📚 知识库\x00语言学习": "词典、翻译、技术英语、日语和词汇记忆",
	"📚 知识库\x00玄学风水": "风水、命理、空间布局、择日和运势",
	"📚 知识库\x00读书笔记": "书单、阅读、知识管理、电子书和文献管理",

	"📚 知识库\x00技术文档\x00学习教程": "渐进式教学、课程、入门指南和标题明确标注的学习教程知识库",
	"📚 知识库\x00技术文档\x00语言文档": "编程语言 API 参考与官方手册",
	"📚 知识库\x00技术文档\x00框架手册": "开发框架、库和平台的参考文档",

	"📥 收件箱\x00待人工整理": "内容为空、失效、无法识别或没有相应分类规则",
	"📥 收件箱\x00敏感待审":  "套现、退款、账号交易、批量注册、赌博、成人、破解、刷量或凭证生成等高风险内容",
}

type categoryDescriptor struct {
	Scope    string
	Include  string
	Exclude  string
	Examples string
}

// Candidate cards explain the current branch without exposing its descendants.
// They are deliberately about scope and evidence, not folder names, so each
// progressive session still sees only its direct choices.
var categoryDescriptors = map[string]categoryDescriptor{
	"💻 技术开发": {
		Scope:    "产出、运行或评估技术资产",
		Include:  "应用开发、AI 工程、数据基础设施和开源项目",
		Exclude:  "单纯使用工具、学习教程、持续资讯和生活兴趣",
		Examples: "代码仓库、开发平台、服务端系统、技术基础设施",
	},
	"🛠️ 工具箱": {
		Scope:    "帮助完成具体工作的通用工具",
		Include:  "内容创作、账号运营、媒体文件操作、搜索、办公、效率和开发辅助工具",
		Exclude:  "作为技术资产本身的框架、教程、新闻和社区；按实际用途区分内容创作、运营工作和媒体文件操作",
		Examples: "文案与广告素材制作、矩阵账号发布、媒体文件转码",
	},
	"📚 知识库": {
		Scope:    "供学习、研究和长期查阅的知识资料",
		Include:  "技术文档、教程、行业研究、学科资料、语言学习和读书资料",
		Exclude:  "只提供操作功能的工具、持续更新的新闻和社区入口",
		Examples: "官方手册、课程、研究报告、方法论文章",
	},
	"📰 信息流": {
		Scope:    "持续更新的外部信息入口",
		Include:  "科技动态、行业资讯、热榜、社区、RSS 和数据查询",
		Exclude:  "一次性教程、静态知识资料和实际操作工具",
		Examples: "新闻站、论坛、订阅源、榜单和数据看板",
	},
	"🎮 兴趣站": {
		Scope:    "娱乐、生活和个人兴趣内容",
		Include:  "模玩、影视、网络文学、音乐、游戏、健康、美食、购物、家居和出行",
		Exclude:  "工作工具、开发资产、教程和行业研究",
		Examples: "兴趣社区、内容站、娱乐平台和生活服务",
	},
	"📥 收件箱": {
		Scope:    "当前规则无法可靠判断的内容",
		Include:  "证据不足、内容混杂或没有合适候选的书签",
		Exclude:  "已有明确证据且能匹配固定目录的书签",
		Examples: "待人工整理、敏感待审",
	},
	"💻 技术开发\x00应用开发": {
		Scope:    "网站、移动端、桌面端、后端、API 和业务应用开发",
		Include:  "前端、后端、小程序、跨平台、服务端和业务系统开发",
		Exclude:  "数据库与基础设施、纯教程、通用设计和成品使用工具",
		Examples: "Web 应用、移动应用、API 服务和业务系统工程",
	},
	"💻 技术开发\x00AI与智能体": {
		Scope:    "构建或运行 AI 模型与智能体的技术资产",
		Include:  "模型接口、Agent 框架、运行载体、基础设施、Prompt 和 RAG",
		Exclude:  "单纯 AI 搜索、运营工具、教学内容和普通办公应用",
		Examples: "模型 API、智能体运行时、AI 工程项目",
	},
	"💻 技术开发\x00数据库与存储": {
		Scope:    "保存、检索和同步数据的技术基础设施",
		Include:  "关系库、NoSQL、向量库、文件存储和数据同步系统",
		Exclude:  "普通表格工具、知识库产品和业务数据查询入口",
		Examples: "数据库服务、存储引擎、同步组件",
	},
	"💻 技术开发\x00DevOps与基建": {
		Scope:    "部署、运行和维护技术系统的基础设施",
		Include:  "Linux、容器、CI/CD、Serverless、监控和网络域名",
		Exclude:  "应用业务代码、普通开发工具和教程资料",
		Examples: "云平台、容器平台、部署流水线、监控服务",
	},
	"💻 技术开发\x00开源评估": {
		Scope:    "发现、比较和评估开源项目",
		Include:  "GitHub 导航、项目对比、Star、依赖和社区活跃度",
		Exclude:  "具体项目源码、开发教程和一般科技新闻",
		Examples: "开源排行榜、项目目录、依赖分析工具",
	},
	"💻 技术开发\x00AI与智能体\x00AI基础设施": {
		Scope:    "支撑 AI 和 Agent 运行的共用基础能力",
		Include:  "协议、扩展、技能管理、记忆上下文、评测和观测",
		Exclude:  "具体业务 Agent、AI 编程产品和 AI 搜索应用",
		Examples: "模型网关、协议服务、技能注册表、评测平台",
	},
	"💻 技术开发\x00AI与智能体\x00AI基础设施\x00Skills生态": {
		Scope:    "Skill 本身的发现、安装和管理",
		Include:  "技能库、注册表、市场导航、安装升级、编写规范、依赖和权限",
		Exclude:  "使用 Skill 解决的具体领域问题，例如营销、设计、视频或产品管理",
		Examples: "Skill marketplace、技能包管理器、Skill 编写规范",
	},
	"💻 技术开发\x00AI与智能体\x00智能体产品": {
		Scope:    "可直接使用的 AI Agent 产品和工作台",
		Include:  "桌面、GUI、终端、编程、浏览器、手机和多载体智能体产品",
		Exclude:  "通用 Agent SDK、固定规则自动化和仅供学习的教程",
		Examples: "AI 工作站、Computer Use、编码 Agent、浏览器 Agent 和手机 Agent",
	},
	"💻 技术开发\x00数据与基础设施": {
		Scope:    "数据库、存储、部署、云服务、DevOps、监控、网络和系统基础设施",
		Include:  "关系库、NoSQL、向量库、文件存储、容器、CI/CD、Linux 和网络服务",
		Exclude:  "业务应用、普通开发工具、学习教程和数据查询内容",
		Examples: "数据库、云平台、容器平台、部署流水线和监控服务",
	},
	"💻 技术开发\x00开源项目": {
		Scope:    "可部署、可改造、可评估或值得跟踪的开源项目",
		Include:  "开源业务系统、GitHub 项目、项目导航、依赖分析和社区活跃度",
		Exclude:  "普通商业 SaaS、教程文章和非技术兴趣内容",
		Examples: "开源项目源码、项目目录、Star 和依赖分析工具",
	},
	"🛠️ 工具箱\x00运营工具": {
		Scope:    "管理账号、发布分发内容并跟踪运营表现的工具",
		Include:  "多账号矩阵、跨平台和定时发布、内容分发、账号数据与舆情监控、热点选题和话题发现",
		Exclude:  "文案、商品主图、详情页和社媒素材制作；技术系统监控、静态营销教程及持续资讯",
		Examples: "矩阵管理平台、排期发布器、账号监控台和选题发现工具",
	},
	"🛠️ 工具箱\x00内容与设计": {
		Scope:    "以内容生产或通用设计为核心的工具和项目",
		Include:  "平面、3D、原型、素材、配色、AI 生图、AI 视频、AI 漫剧、AI 影视、小说、文章、脚本、配音、营销文案、商品主图、详情页和社媒素材",
		Exclude:  "账号矩阵、定时发布、运营数据监控、媒体查看编辑转码、内容消费站点和教程资料",
		Examples: "设计软件、素材站、AI 内容工作台、小说工具、视频生成项目、漫剧制作工具和广告创意工具",
	},
	"🛠️ 工具箱\x00媒体处理": {
		Scope:    "查看、编辑和转换已有媒体文件的工具",
		Include:  "图片、视频、动图、音频、压缩、剪辑和格式转换",
		Exclude:  "AI 生图、AI 视频、AI 漫剧、AI 影视等内容生成，通用设计、影视资讯、内容社区和制作教程",
		Examples: "播放器、剪辑器、转码器、看图工具和音频处理器",
	},
	"🛠️ 工具箱\x00搜索与办公": {
		Scope:    "主动查找资料或处理日常文档协作的工具",
		Include:  "搜索、AI 检索、网盘、图片、学术、文档、表格、PDF、教学和白板",
		Exclude:  "开发资产、内容生产、静态教程和资讯订阅",
		Examples: "搜索服务、协作文档、在线表格、PDF 工具和 AI 教学工作区",
	},
	"🎮 兴趣站\x00网络文学": {
		Scope:    "网络文学内容消费和交流入口",
		Include:  "小说阅读、有声小说、文学社区、书评、作者交流和网文资讯",
		Exclude:  "写作与设计工具、内容生产项目、教程资料和普通影视音乐内容",
		Examples: "在线书库、听书平台、网文论坛和网文榜单",
	},
	"🎮 兴趣站\x00生活与出行": {
		Scope:    "健康、运动、美食、购物、家居、旅行、地图、餐厅和交通等生活内容",
		Include:  "生活服务、消费参考、旅行攻略和出行信息",
		Exclude:  "工作工具、行业研究、持续行业资讯和开发资产",
		Examples: "健康内容、购物攻略、旅行站点、地图和餐厅推荐",
	},
	"🛠️ 工具箱\x00在线办公": {
		Scope:    "在线处理文档和协作工作的工具",
		Include:  "文档、表格、PDF、AI 教学、思维导图、白板和演示",
		Exclude:  "教程内容、知识库资料和企业内部业务系统",
		Examples: "协作文档、在线编辑器、教师 AI 助教工作区",
	},
	"🛠️ 工具箱\x00效率提升": {
		Scope:    "管理信息和减少重复操作的通用工具",
		Include:  "书签、笔记、日程、剪贴板、密码、浏览器增强和自动化",
		Exclude:  "具备自主规划的 AI Agent、开发框架及账号矩阵与内容发布工具",
		Examples: "效率应用、RPA、浏览器增强、个人管理工具",
	},
	"🛠️ 工具箱\x00开发工具": {
		Scope:    "辅助开发但本身不是业务系统的工具",
		Include:  "IDE、API 测试、正则、数据格式、版本控制、终端和硬件工具",
		Exclude:  "完整业务系统、编程 Agent 和开发教程",
		Examples: "编辑器、调试器、命令行工具、开发辅助站",
	},
	"📚 知识库\x00技术文档": {
		Scope:    "学习和查阅技术知识",
		Include:  "语言文档、框架手册、教程、架构、算法和安全资料",
		Exclude:  "可直接操作的工具、持续更新的技术新闻和代码 Agent",
		Examples: "官方文档、课程、技术文章和学习路径",
	},
	"📚 知识库\x00行业研究": {
		Scope:    "理解行业、产品和市场规律的资料",
		Include:  "产品制造、玩具、电商、设计、专利和标准研究",
		Exclude:  "日常新闻、操作型运营工具和具体业务后台",
		Examples: "行业报告、趋势研究、标准和专利资料",
	},
	"📚 知识库\x00语言学习": {
		Scope:    "语言学习和翻译知识资料",
		Include:  "词典、技术英语、翻译、日语和词汇记忆",
		Exclude:  "一次性翻译工具和普通办公软件",
		Examples: "词典、课程、语言笔记和记忆材料",
	},
	"📰 信息流\x00科技动态": {
		Scope:    "持续更新的科技和开发生态信息",
		Include:  "GitHub 动态、开发者社区、科技媒体和产品发现",
		Exclude:  "单个开源项目源码、技术教程和开发工具",
		Examples: "技术新闻、项目趋势、社区动态",
	},
	"📰 信息流\x00行业资讯": {
		Scope:    "持续更新的行业消息和活动信息",
		Include:  "玩具、设计、电商、展会和微信生态资讯",
		Exclude:  "行业研究报告、报名工具和企业业务后台",
		Examples: "行业媒体、活动资讯、政策和展会信息",
	},
	"📰 信息流\x00社区论坛": {
		Scope:    "持续产生讨论的社区和论坛入口",
		Include:  "技术、模玩、综合和小众兴趣社区",
		Exclude:  "单篇教程、产品官网和新闻聚合",
		Examples: "论坛、社区首页、讨论板块",
	},
}

func renderCategoryDescriptor(descriptor categoryDescriptor) string {
	parts := make([]string, 0, 4)
	if descriptor.Scope != "" {
		parts = append(parts, "定位："+descriptor.Scope)
	}
	if descriptor.Include != "" {
		parts = append(parts, "纳入："+descriptor.Include)
	}
	if descriptor.Exclude != "" {
		parts = append(parts, "排除："+descriptor.Exclude)
	}
	if descriptor.Examples != "" {
		parts = append(parts, "代表："+descriptor.Examples)
	}
	return strings.Join(parts, "；")
}

func candidateDescription(path []string) string {
	key := pathKey(path)
	if descriptor, ok := categoryDescriptors[key]; ok {
		return renderCategoryDescriptor(descriptor)
	}
	if guidance := categoryGuidance[key]; guidance != "" {
		return guidance
	}
	return "根据候选名称判断其主题和使用目的；优先选择核心功能最匹配的候选，无法区分时保留不确定性。"
}

func buildCandidateGuidance(parent, candidates []string) []string {
	hints := make([]string, 0, len(candidates))
	for _, child := range candidates {
		path := append(append([]string(nil), parent...), child)
		hints = append(hints, child+"："+candidateDescription(path)+"。")
	}
	return hints
}

func BuildLevelUserPrompt(inputs []Input, request LevelRequest) string {
	encoded, _ := json.Marshal(modelBookmarks(inputs))
	parentText := "根目录"
	if len(request.ParentPath) > 0 {
		parentText = strings.Join(request.ParentPath, " / ")
	}
	return fmt.Sprintf(
		"这是一个逐级目录选择任务。父路径：%s。直接候选：%s。候选说明：%s。以网页正文为主要证据，选择核心功能最匹配的一个候选；不得询问、解释任务或创造新字段。只输出 {\"results\":[{\"id\":\"输入id\",\"decision\":\"select|defer\",\"selectedChild\":\"直接候选名称\",\"confidence\":0.8,\"reason\":\"当前级依据\"}]}。输入：\n%s",
		parentText,
		strings.Join(request.CandidateChildren, "、"),
		strings.Join(buildCandidateGuidance(request.ParentPath, request.CandidateChildren), " "),
		string(encoded),
	)
}

func buildLevelPreferenceHints(request LevelRequest) []string {
	profile := request.HabitProfile
	if profile == nil {
		return nil
	}
	var hints []string
	for _, rule := range profile.FolderRules {
		if len(rule.FolderPath) != len(request.ParentPath)+1 || !pathHasPrefix(rule.FolderPath, request.ParentPath) {
			continue
		}
		child := rule.FolderPath[len(request.ParentPath)]
		if containsString(request.CandidateChildren, child) {
			hints = append(hints, fmt.Sprintf("候选“%s”的适用内容：%s。", child, summarizeRulePattern(rule.Pattern)))
		}
	}
	if profile.Learning == nil {
		return hints
	}
	for _, preference := range profile.Learning.DomainPreferences {
		child, ok := immediateChild(preference.FolderPath, request.ParentPath, request.CandidateChildren)
		if ok {
			hints = append(hints, fmt.Sprintf("历史反馈：域名 %s 在当前级偏好“%s”。", preference.Domain, child))
		}
	}
	return hints
}

func pathHasPrefix(path, prefix []string) bool {
	if len(path) < len(prefix) {
		return false
	}
	for index := range prefix {
		if path[index] != prefix[index] {
			return false
		}
	}
	return true
}

func immediateChild(path, parent, candidates []string) (string, bool) {
	if len(path) <= len(parent) || !pathHasPrefix(path, parent) {
		return "", false
	}
	child := path[len(parent)]
	return child, containsString(candidates, child)
}

func buildHabitInstruction(profile HabitProfile) string {
	parts := []string{"用户已有分类习惯："}
	if profile.PromptHint != "" {
		parts = append(parts, profile.PromptHint)
	}
	if values := limitStrings(profile.PreferredTopLevelFolders, 12); len(values) > 0 {
		parts = append(parts, "优先复用这些一级分类："+strings.Join(values, "、")+"。")
	}
	var rules []string
	for index, rule := range limitFolderRules(profile.FolderRules, 12) {
		rules = append(rules, fmt.Sprintf("%d. %s：%s", index+1, strings.Join(rule.FolderPath, " / "), summarizeRulePattern(rule.Pattern)))
	}
	if len(rules) > 0 {
		parts = append(parts, "可复用文件夹规则："+strings.Join(rules, "；")+"。分类时优先匹配这些路径体现的主题和粒度。")
	}
	if values := limitStrings(profile.AvoidRules, 8); len(values) > 0 {
		var numbered []string
		for index, value := range values {
			numbered = append(numbered, fmt.Sprintf("%d. %s", index+1, value))
		}
		parts = append(parts, "避免规则："+strings.Join(numbered, "；")+"。")
	}
	appendLearningInstructions(&parts, profile.Learning)
	parts = append(parts, "如果书签明显匹配已有文件夹规则，优先返回该规则路径；内容明确但现有目录不覆盖时，应提出可复用的新分类；只有内容或用途本身难以判断时才暂缓分类。")
	return strings.Join(parts, " ")
}

func appendLearningInstructions(parts *[]string, learning *HabitLearning) {
	if learning == nil {
		return
	}
	var corrections []string
	for _, item := range learning.CategoryCorrections[:min(len(learning.CategoryCorrections), 10)] {
		corrections = append(corrections, fmt.Sprintf("%s → %s（用户调整 %d 次）", strings.Join(item.FromFolderPath, " / "), strings.Join(item.ToFolderPath, " / "), item.Count))
	}
	if len(corrections) > 0 {
		*parts = append(*parts, "用户对 AI 分类的实际修正："+strings.Join(corrections, "；")+"。遇到相似分类时优先采用修正后的路径。")
	}
	var domains []string
	for _, item := range learning.DomainPreferences[:min(len(learning.DomainPreferences), 12)] {
		domains = append(domains, fmt.Sprintf("%s → %s（用户确认 %d 次）", item.Domain, strings.Join(item.FolderPath, " / "), item.Count))
	}
	if len(domains) > 0 {
		*parts = append(*parts, "用户实际修改形成的域名偏好："+strings.Join(domains, "；")+"。这些反馈优先级高于通用推断。")
	}
	var rejected []string
	for _, item := range learning.RejectedFolderPaths[:min(len(learning.RejectedFolderPaths), 8)] {
		if item.IsNewFolder {
			rejected = append(rejected, fmt.Sprintf("不要新建 %s（用户拒绝 %d 次）", strings.Join(item.FolderPath, " / "), item.Count))
		} else {
			domainName := item.Domain
			if domainName == "" {
				domainName = "类似来源"
			}
			rejected = append(rejected, fmt.Sprintf("%s 不要归入 %s（用户拒绝 %d 次）", domainName, strings.Join(item.FolderPath, " / "), item.Count))
		}
	}
	if len(rejected) > 0 {
		*parts = append(*parts, "用户曾拒绝这些分类方式："+strings.Join(rejected, "；")+"。除非有很强的新证据，否则遵守这些反馈。")
	}
	if learning.DepthVotes.LevelOne+learning.DepthVotes.Nested >= 2 {
		if learning.DepthVotes.Nested > learning.DepthVotes.LevelOne {
			*parts = append(*parts, "用户更偏好二级目录结构。")
		} else {
			*parts = append(*parts, "用户更偏好一级目录结构。")
		}
	}
	if learning.StyleVotes.Topic+learning.StyleVotes.Purpose >= 2 {
		if learning.StyleVotes.Purpose > learning.StyleVotes.Topic {
			*parts = append(*parts, "用户更偏好按用途分类。")
		} else {
			*parts = append(*parts, "用户更偏好按主题分类。")
		}
	}
}

func summarizeRulePattern(value string) string {
	value = referenceSuffixPattern.ReplaceAllString(value, "")
	value = URLPattern.ReplaceAllString(value, "")
	value = domainPattern.ReplaceAllString(value, "")
	value = strings.Join(strings.Fields(value), " ")
	if value == "" {
		return "参考该文件夹的主题和内容类型"
	}
	if len(value) > 160 {
		value = value[:160]
	}
	return value
}

func limitStrings(values []string, limit int) []string {
	if len(values) > limit {
		return values[:limit]
	}
	return values
}

func limitFolderRules(values []FolderRule, limit int) []FolderRule {
	if len(values) > limit {
		return values[:limit]
	}
	return values
}
