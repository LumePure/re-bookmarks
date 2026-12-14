package classifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Each Choice compares exactly two options. Several independent pair questions
// can share one System One request; no question sees the entire sibling list.
const maxPairwiseQuestionsPerRequest = 64

type typeSafePair struct {
	left  int
	right int
}

type typeSafeMatch struct {
	bookmark int
	pair     int
	key      string
}

type typeSafePairAnswer struct {
	leftProbability  float64
	rightProbability float64
	confidence       float64
	valid            bool
}

type typeSafeResponse struct {
	Model   string                    `json:"model"`
	Answers map[string]typeSafeAnswer `json:"answers"`
}

func (c *TypeSafeClient) ClassifyLevel(ctx context.Context, inputs []Input, request LevelRequest) ([]LevelResult, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if c.endpoint == "" || c.apiKey == "" || c.model == "" {
		return nil, errors.New("TypeSafe endpoint, API key, and model are required")
	}
	if len(request.CandidateChildren) == 0 {
		return nil, errors.New("TypeSafe pairwise choice requires direct children")
	}

	choices := append([]string(nil), request.CandidateChildren...)
	cards := make(map[string]any, len(choices))
	for _, child := range request.CandidateChildren {
		path := append(append([]string(nil), request.ParentPath...), child)
		cards[child] = typeSafeCriteria(path)
	}
	pairs := make([]typeSafePair, 0, len(choices)*(len(choices)-1)/2)
	for left := 0; left < len(choices); left++ {
		for right := left + 1; right < len(choices); right++ {
			pairs = append(pairs, typeSafePair{left: left, right: right})
		}
	}
	matches := make([]typeSafeMatch, 0, len(inputs)*len(pairs))
	answers := make([][]typeSafePairAnswer, len(inputs))
	for index := range inputs {
		answers[index] = make([]typeSafePairAnswer, len(pairs))
		if !hasTypeSafeEvidence(inputs[index]) {
			continue
		}
		for pairIndex := range pairs {
			matches = append(matches, typeSafeMatch{
				bookmark: index, pair: pairIndex,
				key: fmt.Sprintf("bookmark_%03d_pair_%03d", index, pairIndex),
			})
		}
	}
	modelInput := modelBookmarks(inputs)
	modelVersion := c.model
	for start := 0; start < len(matches); start += maxPairwiseQuestionsPerRequest {
		end := min(start+maxPairwiseQuestionsPerRequest, len(matches))
		questions := make(map[string]typeSafeQuestion, end-start)
		for _, match := range matches[start:end] {
			pair := pairs[match.pair]
			left, right := choices[pair.left], choices[pair.right]
			questions[match.key] = typeSafeQuestion{
				Type: "choice",
				Instructions: map[string]any{
					"question":      fmt.Sprintf("仅依据 `bookmarks[%d].metadata.excerpt` 的网页正文判断：在当前锁定父级下，以下两个选项哪个更贴合网页主要用途？正文不足时再参考同一书签的网页描述和页面提取标题。", match.bookmark),
					"locked_parent": strings.Join(request.ParentPath, " / "),
					"boundary":      "只比较这两个选项；网页实现方式和孤立宣传词不等于核心用途。",
				},
				Criteria: map[string]any{left: cards[left], right: cards[right]},
			}
		}
		response, err := c.pairwiseRequest(ctx, modelInput, questions)
		if err != nil {
			return nil, err
		}
		if response.Model != "" {
			modelVersion = response.Model
		}
		for _, match := range matches[start:end] {
			pair := pairs[match.pair]
			answer, ok := response.Answers[match.key]
			if !ok {
				continue
			}
			answers[match.bookmark][match.pair] = validateTypeSafePair(answer, choices[pair.left], choices[pair.right])
		}
	}

	results := make([]LevelResult, len(inputs))
	for index, input := range inputs {
		if !hasTypeSafeEvidence(input) {
			results[index] = LevelResult{ID: input.ID, Decision: LevelDecisionDefer, Reason: "网页正文和搜索描述不足，未按原书签标题猜测目录"}
			continue
		}
		results[index] = rankTypeSafePairs(input.ID, choices, pairs, answers[index], modelVersion)
	}
	return results, nil
}

func hasTypeSafeEvidence(input Input) bool {
	return input.Metadata != nil && input.Metadata.Available &&
		(strings.TrimSpace(input.Metadata.Excerpt) != "" || strings.TrimSpace(input.Metadata.Description) != "")
}
func (c *TypeSafeClient) pairwiseRequest(ctx context.Context, inputs []modelBookmark, questions map[string]typeSafeQuestion) (typeSafeResponse, error) {
	payload := map[string]any{
		"state":     map[string]any{"bookmarks": inputs},
		"model":     c.model,
		"questions": questions,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return typeSafeResponse{}, fmt.Errorf("encode pairwise TypeSafe request: %w", err)
	}
	var lastErr error
	for attempt := 0; attempt <= len(c.retryDelays); attempt++ {
		if attempt > 0 {
			if err := waitForAIRetry(ctx, c.retryDelays[attempt-1]); err != nil {
				return typeSafeResponse{}, err
			}
		}
		var response typeSafeResponse
		lastErr = c.call(ctx, body, &response)
		if lastErr == nil {
			return response, nil
		}
	}
	return typeSafeResponse{}, lastErr
}

func validateTypeSafePair(answer typeSafeAnswer, left, right string) typeSafePairAnswer {
	if answer.Type != "choice" || (answer.Choice != left && answer.Choice != right) || len(answer.Probabilities) != 2 {
		return typeSafePairAnswer{}
	}
	pLeft, leftOK := answer.Probabilities[left]
	pRight, rightOK := answer.Probabilities[right]
	sum := pLeft + pRight
	if !leftOK || !rightOK || math.IsNaN(sum) || math.IsInf(sum, 0) || pLeft < 0 || pRight < 0 || pLeft > 1 || pRight > 1 || math.Abs(sum-1) > 0.06 {
		return typeSafePairAnswer{}
	}
	pLeft, pRight = pLeft/sum, pRight/sum
	if (answer.Choice == left && pLeft+0.01 < pRight) || (answer.Choice == right && pRight+0.01 < pLeft) {
		return typeSafePairAnswer{}
	}
	confidence := answer.Confidence
	if math.IsNaN(confidence) || math.IsInf(confidence, 0) || confidence < 0 || confidence > 1 {
		return typeSafePairAnswer{}
	}
	if confidence == 0 {
		confidence = math.Abs(pLeft - pRight)
	}
	return typeSafePairAnswer{leftProbability: pLeft, rightProbability: pRight, confidence: confidence, valid: true}
}

func rankTypeSafePairs(id string, choices []string, pairs []typeSafePair, answers []typeSafePairAnswer, model string) LevelResult {
	if len(choices) == 1 {
		return LevelResult{ID: id, Decision: LevelDecisionSelect, SelectedChild: choices[0], Confidence: 1, Reason: "当前父级只有一个直接目录"}
	}
	for _, answer := range answers {
		if !answer.valid {
			return LevelResult{ID: id, Decision: LevelDecisionDefer, Reason: "Jev 二选一结果缺失或概率无效"}
		}
	}
	scores := make([]float64, len(choices))
	for index, pair := range pairs {
		scores[pair.left] += answers[index].leftProbability
		scores[pair.right] += answers[index].rightProbability
	}
	best, runner := 0, 1
	if scores[runner] > scores[best] {
		best, runner = runner, best
	}
	for candidate := 2; candidate < len(choices); candidate++ {
		if scores[candidate] > scores[best] {
			runner, best = best, candidate
		} else if scores[candidate] > scores[runner] {
			runner = candidate
		}
	}

	var directProbability, directConfidence float64
	for index, pair := range pairs {
		if pair.left == best && pair.right == runner {
			directProbability, directConfidence = answers[index].leftProbability, answers[index].confidence
			break
		}
		if pair.left == runner && pair.right == best {
			directProbability, directConfidence = answers[index].rightProbability, answers[index].confidence
			break
		}
	}
	if directProbability < 0.53 || (scores[best]-scores[runner])/float64(len(choices)-1) < 0.01 || directConfidence <= 0 {
		return LevelResult{ID: id, Decision: LevelDecisionDefer, Reason: fmt.Sprintf("Jev 二选一不确定；候选=%s；次名=%s；直接概率=%.3f；confidence=%.3f；平均分差=%.3f", choices[best], choices[runner], directProbability, directConfidence, (scores[best]-scores[runner])/float64(len(choices)-1))}
	}
	return LevelResult{
		ID: id, Decision: LevelDecisionSelect, SelectedChild: choices[best], Confidence: directConfidence,
		Reason: fmt.Sprintf("TypeSafe pairwise；模型=%s；胜出=%s(%.3f)；次名=%s(%.3f)；直接胜率=%.3f；confidence=%.3f", model, choices[best], scores[best]/float64(len(choices)-1), choices[runner], scores[runner]/float64(len(choices)-1), directProbability, directConfidence),
	}
}
