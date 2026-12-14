package hierarchy

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseMarkdownTreePreservesFourLevelPathsAndRemovesAnnotations(t *testing.T) {
	source := `# Rules
## 三、三级文件夹体系（严格路径）

💻 技术开发
├── AI与智能体
│   ├── AI基础设施
│   │   ├── MCP生态
│   │   └── Skills生态（含Claude插件）
│   └── VibeCoding（含SoloIDE）

🛠️ 工具箱
└── 搜索资源
    └── AI搜索

## 四、支持平台标识规则
ignored`

	paths, err := ParseMarkdownTree(strings.NewReader(source))
	if err != nil {
		t.Fatalf("ParseMarkdownTree() error = %v", err)
	}
	want := [][]string{
		{"💻 技术开发"},
		{"💻 技术开发", "AI与智能体"},
		{"💻 技术开发", "AI与智能体", "AI基础设施"},
		{"💻 技术开发", "AI与智能体", "AI基础设施", "MCP生态"},
		{"💻 技术开发", "AI与智能体", "AI基础设施", "Skills生态"},
		{"💻 技术开发", "AI与智能体", "VibeCoding"},
		{"🛠️ 工具箱"},
		{"🛠️ 工具箱", "搜索资源"},
		{"🛠️ 工具箱", "搜索资源", "AI搜索"},
	}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths = %#v\nwant = %#v", paths, want)
	}
}
