package classifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultTypeSafeEndpoint  = "https://api.typesafe.ai/v1/systemone"
	maxTypeSafeResponseBytes = 2 * 1024 * 1024
)

type TypeSafeClient struct {
	client      *http.Client
	endpoint    string
	apiKey      string
	model       string
	retryDelays []time.Duration
}

type typeSafeQuestion struct {
	Type         string         `json:"type"`
	Instructions any            `json:"instructions"`
	Criteria     map[string]any `json:"criteria"`
}

type typeSafeAnswer struct {
	Type          string             `json:"type"`
	Choice        string             `json:"choice"`
	Confidence    float64            `json:"confidence"`
	Probabilities map[string]float64 `json:"probabilities"`
}

func NewTypeSafeClient(client *http.Client, endpoint, apiKey, model string) *TypeSafeClient {
	if client == nil {
		client = http.DefaultClient
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultTypeSafeEndpoint
	}
	if strings.TrimSpace(model) == "" {
		model = "jev-latest"
	}
	return &TypeSafeClient{
		client:      client,
		endpoint:    strings.TrimSpace(endpoint),
		apiKey:      strings.TrimSpace(apiKey),
		model:       strings.TrimSpace(model),
		retryDelays: append([]time.Duration(nil), defaultAIRetryDelays...),
	}
}

func (c *TypeSafeClient) call(ctx context.Context, body []byte, output any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create TypeSafe request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("call TypeSafe: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 32*1024))
		return fmt.Errorf("TypeSafe returned HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxTypeSafeResponseBytes)).Decode(output); err != nil {
		return errors.New("TypeSafe returned invalid JSON")
	}
	return nil
}

func typeSafeCriteria(path []string) map[string]any {
	descriptor, ok := typeSafeBoundaryDescriptors[pathKey(path)]
	if !ok {
		descriptor, ok = categoryDescriptors[pathKey(path)]
	}
	if !ok {
		return map[string]any{
			"what":     candidateDescription(path),
			"not_for":  "不属于当前候选核心功能的内容",
			"examples": []string{},
		}
	}
	return map[string]any{
		"what":     descriptor.Scope,
		"include":  descriptor.Include,
		"not_for":  descriptor.Exclude,
		"examples": []string{descriptor.Examples},
	}
}

// Jev-specific sibling boundaries keep Choice criteria concrete without changing other model prompts.
var typeSafeBoundaryDescriptors = map[string]categoryDescriptor{
	"💻 技术开发\x00开源项目": {
		Scope:    "按核心用途仍无法归入应用开发、AI与智能体或数据与基础设施的通用开源项目入口",
		Include:  "跨领域开源项目发现、比较和跟踪，以及核心功能不属于其他直接子目录的通用工程",
		Exclude:  "不能仅因为网址是 GitHub 或代码开源就选择这里；有明确应用开发、AI 工程或数据基础设施用途时，选择当前同级的对应目录",
		Examples: "跨领域项目目录、开源项目比较、项目生态导航",
	},
	"💻 技术开发\x00应用开发": {
		Scope:    "建造网站、移动端、桌面端、后端和业务应用所需的技术工程",
		Include:  "前后端、小程序、业务 API、界面工程和聚焦应用开发的代码模板或领域技能",
		Exclude:  "通用 Agent SDK 或运行时归 AI与智能体；数据库和部署基础设施归数据与基础设施；开源只是发布方式",
		Examples: "Web 应用开发框架、前端工程技能、业务服务代码",
	},
	"💻 技术开发\x00AI与智能体\x00智能体框架": {
		Scope:    "供开发者引用来构建、扩展或编排多种 Agent 的可复用 SDK、运行时与框架",
		Include:  "Agent SDK、工具调度库、Agent 执行运行时、通用编排框架",
		Exclude:  "可直接为用户完成任务的 AI 助手或工作台归智能体产品；协议、技能管理、记忆与评测等可复用支撑组件归 AI基础设施",
		Examples: "Agent 开发 SDK、可嵌入项目的执行运行时、通用编排库",
	},
	"💻 技术开发\x00AI与智能体\x00智能体产品": {
		Scope:    "最终用户可以直接操作并完成任务的成品 AI Agent 或工作台",
		Include:  "桌面、GUI、编程、浏览器、手机和多载体的可用智能体产品",
		Exclude:  "主要供开发者调用的 Agent SDK、执行运行时和编排库归智能体框架；可复用的支撑组件归 AI基础设施",
		Examples: "桌面操作智能体、编码助手、浏览器操作智能体、AI 工作台",
	},
}
