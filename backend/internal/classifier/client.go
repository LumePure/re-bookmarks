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

const maxAIResponseBytes = 2 * 1024 * 1024

var defaultAIRetryDelays = []time.Duration{
	2 * time.Second,
	4 * time.Second,
	8 * time.Second,
	16 * time.Second,
	30 * time.Second,
}

type OpenAICompatibleClient struct {
	client      *http.Client
	endpoint    string
	apiKey      string
	model       string
	retryDelays []time.Duration
}

func NewOpenAICompatibleClient(client *http.Client, endpoint, apiKey, model string) *OpenAICompatibleClient {
	if client == nil {
		client = http.DefaultClient
	}
	return &OpenAICompatibleClient{
		client:      client,
		endpoint:    endpoint,
		apiKey:      apiKey,
		model:       model,
		retryDelays: append([]time.Duration(nil), defaultAIRetryDelays...),
	}
}

func (c *OpenAICompatibleClient) ClassifyBatch(ctx context.Context, inputs []Input, options Options) ([]Result, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if c.endpoint == "" || c.apiKey == "" || c.model == "" {
		return nil, errors.New("AI endpoint, API key, and model are required")
	}
	payload := map[string]any{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": BuildSystemPrompt(options)},
			{"role": "user", "content": BuildUserPrompt(inputs)},
		},
		"max_tokens":  8192,
		"temperature": 0.2,
		"response_format": map[string]string{
			"type": "json_object",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode classification request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create classification request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Content-Type", "application/json")

	response, err := c.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("call classification provider: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 32*1024))
		return nil, fmt.Errorf("classification provider returned HTTP %d", response.StatusCode)
	}
	var completion struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAIResponseBytes)).Decode(&completion); err != nil {
		return nil, errors.New("classification provider returned invalid JSON")
	}
	if len(completion.Choices) == 0 || completion.Choices[0].Message.Content == "" {
		return nil, errors.New("classification provider returned no content")
	}
	results, err := ParseResults(completion.Choices[0].Message.Content)
	if err != nil {
		preview := completion.Choices[0].Message.Content
		if len(preview) > 500 {
			preview = preview[:500]
		}
		return nil, fmt.Errorf("%w; finish_reason=%q; preview=%q", err, completion.Choices[0].FinishReason, preview)
	}
	return results, nil
}

func (c *OpenAICompatibleClient) ClassifyLevel(ctx context.Context, inputs []Input, levelRequest LevelRequest) ([]LevelResult, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	systemPrompt := levelRequest.SystemPrompt
	if systemPrompt == "" {
		systemPrompt = BuildLevelSystemPrompt(levelRequest)
	}
	// Rebuild the user payload from the outbound allowlist even if a caller
	// supplied a prompt containing the local bookmark title.
	userPrompt := BuildLevelUserPrompt(inputs, levelRequest)
	var lastContent, lastFinishReason string
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		content, finishReason, err := c.complete(ctx, systemPrompt, userPrompt)
		lastContent, lastFinishReason = content, finishReason
		if err != nil {
			lastErr = err
			continue
		}
		results, parseErr := ParseLevelResults(content, levelRequest.CandidateChildren)
		if parseErr == nil {
			return results, nil
		}
		lastErr = parseErr
	}
	preview := lastContent
	if len(preview) > 500 {
		preview = preview[:500]
	}
	return nil, fmt.Errorf("%w; finish_reason=%q; preview=%q", lastErr, lastFinishReason, preview)
}

func (c *OpenAICompatibleClient) complete(ctx context.Context, systemPrompt, userPrompt string) (string, string, error) {
	var lastFinishReason string
	var lastErr error
	for attempt := 0; attempt <= len(c.retryDelays); attempt++ {
		if attempt > 0 {
			if err := waitForAIRetry(ctx, c.retryDelays[attempt-1]); err != nil {
				return "", lastFinishReason, err
			}
		}
		content, finishReason, err := c.completeOnce(ctx, systemPrompt, userPrompt)
		lastFinishReason = finishReason
		if err == nil && !isTransientAIResponse(content) {
			return content, finishReason, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = errors.New("classification provider returned a transient failure message")
		}
	}
	return "", lastFinishReason, lastErr
}

func (c *OpenAICompatibleClient) completeOnce(ctx context.Context, systemPrompt, userPrompt string) (string, string, error) {
	if c.endpoint == "" || c.apiKey == "" || c.model == "" {
		return "", "", errors.New("AI endpoint, API key, and model are required")
	}
	payload := map[string]any{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"max_tokens":      8192,
		"temperature":     0.2,
		"response_format": map[string]string{"type": "json_object"},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", "", fmt.Errorf("encode classification request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", "", fmt.Errorf("create classification request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return "", "", fmt.Errorf("call classification provider: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 32*1024))
		return "", "", fmt.Errorf("classification provider returned HTTP %d", response.StatusCode)
	}
	var completion struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAIResponseBytes)).Decode(&completion); err != nil {
		return "", "", errors.New("classification provider returned invalid JSON")
	}
	if len(completion.Choices) == 0 || completion.Choices[0].Message.Content == "" {
		return "", "", errors.New("classification provider returned no content")
	}
	return completion.Choices[0].Message.Content, completion.Choices[0].FinishReason, nil
}

func waitForAIRetry(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("classification retry canceled: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

func isTransientAIResponse(content string) bool {
	normalized := strings.ToLower(strings.TrimSpace(content))
	return strings.Contains(normalized, "request could not be completed") &&
		strings.Contains(normalized, "retry later")
}
