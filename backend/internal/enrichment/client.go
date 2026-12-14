package enrichment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxEvidencePromptBytes = 24 * 1024
	maxResponseBytes       = 2 * 1024 * 1024
)

var defaultRetryDelays = []time.Duration{
	2 * time.Second,
	4 * time.Second,
	8 * time.Second,
	16 * time.Second,
	30 * time.Second,
}

type OpenAIClient struct {
	client      *http.Client
	endpoint    string
	apiKey      string
	model       string
	retryDelays []time.Duration
}

func NewOpenAIClient(client *http.Client, endpoint, apiKey, model string) *OpenAIClient {
	if client == nil {
		client = http.DefaultClient
	}
	return &OpenAIClient{
		client:      client,
		endpoint:    endpoint,
		apiKey:      apiKey,
		model:       model,
		retryDelays: append([]time.Duration(nil), defaultRetryDelays...),
	}
}

// promptInput contains only evidence and routing context allowed to leave the process.
type promptInput struct {
	ID                  string   `json:"id"`
	URL                 string   `json:"url"`
	CategoryPath        []string `json:"categoryPath"`
	EvidenceTitle       string   `json:"evidenceTitle,omitempty"`
	EvidenceDescription string   `json:"evidenceDescription,omitempty"`
	SearchDescription   string   `json:"searchDescription,omitempty"`
	EvidenceContent     string   `json:"evidenceContent,omitempty"`
}

func sanitizedPromptURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host, Path: parsed.Path, RawPath: parsed.RawPath}).String()
}

func (c *OpenAIClient) GenerateDrafts(ctx context.Context, inputs []Input) ([]Draft, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	// Build an outbound allowlist: OriginalTitle is only available for local fallback.
	// A URL and page title alone are not enough evidence to reconstruct a bookmark.
	promptInputs := make([]promptInput, 0, len(inputs))
	for _, input := range inputs {
		if strings.TrimSpace(input.EvidenceContent) == "" && strings.TrimSpace(input.EvidenceDescription) == "" && strings.TrimSpace(input.SearchDescription) == "" {
			continue
		}
		pageTitle := input.EvidenceTitle
		if strings.EqualFold(strings.TrimSpace(pageTitle), strings.TrimSpace(input.OriginalTitle)) {
			pageTitle = ""
		}
		promptInputs = append(promptInputs, promptInput{
			ID:                  input.ID,
			URL:                 sanitizedPromptURL(input.URL),
			CategoryPath:        input.CategoryPath,
			EvidenceTitle:       pageTitle,
			EvidenceDescription: input.EvidenceDescription,
			SearchDescription:   input.SearchDescription,
			EvidenceContent:     truncateUTF8Bytes(input.EvidenceContent, maxEvidencePromptBytes),
		})
	}
	if len(promptInputs) == 0 {
		return nil, nil
	}
	if c.endpoint == "" || c.apiKey == "" || c.model == "" {
		return nil, errors.New("enrichment endpoint, API key, and model are required")
	}
	encodedInputs, err := json.Marshal(promptInputs)
	if err != nil {
		return nil, fmt.Errorf("encode enrichment inputs: %w", err)
	}
	payload := map[string]any{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": enrichmentSystemPrompt},
			{"role": "user", "content": "根据以下网页正文证据生成结果：\n" + string(encodedInputs)},
		},
		"temperature":     0.1,
		"max_tokens":      8192,
		"response_format": map[string]string{"type": "json_object"},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode enrichment request: %w", err)
	}
	var lastErr error
	for attempt := 0; attempt <= len(c.retryDelays); attempt++ {
		if attempt > 0 {
			if err := waitForRetry(ctx, c.retryDelays[attempt-1]); err != nil {
				return nil, err
			}
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("create enrichment request: %w", err)
		}
		request.Header.Set("Authorization", "Bearer "+c.apiKey)
		request.Header.Set("Content-Type", "application/json")
		response, err := c.client.Do(request)
		if err != nil {
			lastErr = fmt.Errorf("call enrichment provider: %w", err)
			continue
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 32*1024))
			_ = response.Body.Close()
			lastErr = fmt.Errorf("enrichment provider returned HTTP %d", response.StatusCode)
			continue
		}
		var completion struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(&completion)
		_ = response.Body.Close()
		if decodeErr != nil {
			lastErr = errors.New("enrichment provider returned invalid JSON")
			continue
		}
		if len(completion.Choices) == 0 {
			lastErr = errors.New("enrichment provider returned no choices")
			continue
		}
		content := extractJSONObject(completion.Choices[0].Message.Content)
		var result struct {
			Results []Draft `json:"results"`
		}
		if err := json.Unmarshal([]byte(content), &result); err != nil || len(result.Results) == 0 {
			lastErr = errors.New("enrichment provider returned no usable drafts")
			continue
		}
		return result.Results, nil
	}
	return nil, lastErr
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("enrichment retry canceled: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

const enrichmentSystemPrompt = `你负责把网页证据整理为浏览器书签和知识库字段。只输出合法 JSON，不得添加证据中没有的事实。
主要以 evidenceContent 网页正文判断内容；evidenceTitle、evidenceDescription、searchDescription 和 URL 用于核对；无正文时仅依据可用证据，不猜测。
书签标题规范：正式名称 - 标签1,标签2 - 核心用途。visibleTags 生成 1 至 2 个，第一个必须原样使用 categoryPath 的最后一级目录名，第二个才补充内容特征；summary 使用 8 至 20 个汉字，说明核心用途；不要把平台、价格和宣传语塞进 summary。
完整 tags 生成 3 至 8 个，供知识库检索，可以比 visibleTags 更具体。分类目录较粗时，必须把具体媒介、题材和工作流写入 tags，例如 AI视频、AI漫剧、AI影视、AI生图、小说写作、脚本、配音；不要为了这些标签新建分类目录。
description.function 写核心功能；description.scenario 写使用场景；description.platform 是平台字符串数组；description.notes 写价格、限制、依赖或风险提示。
输出格式：{"results":[{"id":"输入id","name":"正式名称","visibleTags":["标签1","标签2"],"summary":"核心用途","description":{"function":"核心功能","scenario":"使用场景","platform":["平台"],"notes":"注意事项"},"tags":["完整标签"],"evidenceSummary":"证据摘要"}]}`

func extractJSONObject(content string) string {
	content = strings.TrimSpace(content)
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start >= 0 && end >= start {
		return content[start : end+1]
	}
	return content
}

func truncateUTF8Bytes(value string, limit int) string {
	if len([]byte(value)) <= limit {
		return value
	}
	value = value[:limit]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}
