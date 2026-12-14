package classifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func (c *OpenAICompatibleClient) AuditBatch(ctx context.Context, inputs []AuditInput, validLeafPaths [][]string) ([]AuditResult, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	systemPrompt := `你是独立分类审核器。你不参与主分类，也不得修改主线结果。优先依据冻结网页的正文摘录，辅以页面描述和提取标题，检查最终叶子路径是否准确。原书签标题不参与审核。
verdict 只能是 supported、uncertain、incorrect。supported 表示证据明确支持；uncertain 表示信息不足或存在合理多义；incorrect 表示证据明确指向另一条合法叶子路径。
只有 incorrect 才填写 suggestedPath，并且必须从允许叶子路径中原样选择。只输出合法 JSON，不要输出 Markdown。
输出格式：{"results":[{"id":"输入id","verdict":"supported|uncertain|incorrect","confidence":0.8,"reason":"审核依据","suggestedPath":["合法","叶子","路径"]}]}`
	encodedInputs, _ := json.Marshal(modelAuditInputs(inputs))
	encodedPaths, _ := json.Marshal(validLeafPaths)
	userPrompt := fmt.Sprintf("允许叶子路径：%s\n待独立审核的最终路径与证据：%s", encodedPaths, encodedInputs)
	content, finishReason, err := c.complete(ctx, systemPrompt, userPrompt)
	if err != nil {
		return nil, err
	}
	results, err := ParseAuditResults(content, validLeafPaths)
	if err != nil {
		preview := content
		if len(preview) > 500 {
			preview = preview[:500]
		}
		return nil, fmt.Errorf("%w; finish_reason=%q; preview=%q", err, finishReason, preview)
	}
	return results, nil
}

func ParseAuditResults(content string, validLeafPaths [][]string) ([]AuditResult, error) {
	var payload struct {
		Results []AuditResult `json:"results"`
	}
	if err := json.Unmarshal([]byte(extractJSONObject(content)), &payload); err != nil {
		return nil, errors.New("AI response is not valid audit JSON")
	}
	validPaths := make(map[string]struct{}, len(validLeafPaths))
	for _, path := range validLeafPaths {
		validPaths[pathKey(path)] = struct{}{}
	}
	results := make([]AuditResult, 0, len(payload.Results))
	for _, result := range payload.Results {
		result.ID = strings.TrimSpace(result.ID)
		result.Reason = strings.TrimSpace(result.Reason)
		result.Confidence = normalizeConfidence(result.Confidence)
		if result.ID == "" || result.Confidence <= 0 || result.Confidence > 1 {
			continue
		}
		switch result.Verdict {
		case AuditSupported, AuditUncertain:
			result.SuggestedPath = nil
		case AuditIncorrect:
			if _, valid := validPaths[pathKey(result.SuggestedPath)]; !valid {
				result.Verdict = AuditUncertain
				result.SuggestedPath = nil
			}
		default:
			continue
		}
		results = append(results, result)
	}
	if len(results) == 0 {
		return nil, errors.New("AI response contains no usable audit results")
	}
	return results, nil
}
