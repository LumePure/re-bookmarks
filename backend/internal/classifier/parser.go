package classifier

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

var missingLevelDecisionQuotePattern = regexp.MustCompile(`"decision"\s*:\s*"(select|defer),\s*"selectedChild"`)

func ParseResults(content string) ([]Result, error) {
	jsonText := extractJSONObject(content)
	var payload struct {
		Results []struct {
			ID           string   `json:"id"`
			Decision     string   `json:"decision"`
			CategoryPath []string `json:"categoryPath"`
			Confidence   float64  `json:"confidence"`
			Reason       string   `json:"reason"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(jsonText), &payload); err != nil {
		return nil, errors.New("AI response is not valid classification JSON")
	}

	results := make([]Result, 0, len(payload.Results))
	for _, item := range payload.Results {
		item.ID = strings.TrimSpace(item.ID)
		path := cleanCategoryPath(item.CategoryPath)
		decision := normalizeDecision(item.Decision, path)
		confidence := normalizeConfidence(item.Confidence)
		if item.ID == "" || confidence <= 0 || confidence > 1 {
			continue
		}
		if decision == DecisionDefer {
			path = []string{}
		} else if len(path) == 0 {
			continue
		}
		results = append(results, Result{
			ID:           item.ID,
			Decision:     decision,
			CategoryPath: path,
			Confidence:   confidence,
			Reason:       strings.TrimSpace(item.Reason),
		})
	}
	if len(results) == 0 {
		return nil, errors.New("AI response contains no usable classification results")
	}
	return results, nil
}

func ParseLevelResults(content string, allowedChildren []string) ([]LevelResult, error) {
	jsonText := extractJSONObject(content)
	arrayStart, objectStart := strings.Index(content, "["), strings.Index(content, "{")
	if arrayStart >= 0 && (objectStart < 0 || arrayStart < objectStart) {
		if end := strings.LastIndex(content, "]"); end > arrayStart {
			jsonText = `{"results":` + content[arrayStart:end+1] + "}"
		}
	}
	var payload struct {
		Results []struct {
			ID            string  `json:"id"`
			Decision      string  `json:"decision"`
			SelectedChild string  `json:"selectedChild"`
			Confidence    float64 `json:"confidence"`
			Reason        string  `json:"reason"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(jsonText), &payload); err != nil {
		repaired := missingLevelDecisionQuotePattern.ReplaceAllString(jsonText, `"decision":"$1","selectedChild"`)
		if repaired == jsonText || json.Unmarshal([]byte(repaired), &payload) != nil {
			return nil, errors.New("AI response is not valid level classification JSON")
		}
	}

	results := make([]LevelResult, 0, len(payload.Results))
	for _, item := range payload.Results {
		id := strings.TrimSpace(item.ID)
		confidence := normalizeConfidence(item.Confidence)
		decision := normalizeLevelDecision(item.Decision)
		selectedChild := strings.TrimSpace(item.SelectedChild)
		if id == "" || confidence <= 0 || confidence > 1 {
			continue
		}
		if decision == LevelDecisionDefer {
			selectedChild = ""
		} else if decision != LevelDecisionSelect || !containsString(allowedChildren, selectedChild) {
			continue
		}
		results = append(results, LevelResult{
			ID:            id,
			Decision:      decision,
			SelectedChild: selectedChild,
			Confidence:    confidence,
			Reason:        strings.TrimSpace(item.Reason),
		})
	}
	if len(results) == 0 {
		return nil, errors.New("AI response contains no usable level classification results")
	}
	return results, nil
}

func extractJSONObject(content string) string {
	content = strings.TrimSpace(content)
	if start := strings.Index(content, "{"); start >= 0 {
		if end := strings.LastIndex(content, "}"); end >= start {
			return content[start : end+1]
		}
	}
	return content
}

func cleanCategoryPath(path []string) []string {
	cleaned := make([]string, 0, len(path))
	for _, part := range path {
		if value := strings.TrimSpace(part); value != "" {
			cleaned = append(cleaned, value)
		}
	}
	return cleaned
}

func normalizeDecision(value string, path []string) Decision {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "defer", "abstain", "manual_review", "uncertain":
		return DecisionDefer
	case "new_folder", "propose_new_category", "new_category":
		return DecisionNewFolder
	case "existing_folder", "classify", "existing_category":
		return DecisionExistingFolder
	}
	for _, part := range path {
		if part == "待整理" || part == "未分类" {
			return DecisionDefer
		}
	}
	return DecisionExistingFolder
}

func normalizeConfidence(value float64) float64 {
	if value > 1 && value <= 100 {
		return value / 100
	}
	return value
}

func normalizeLevelDecision(value string) LevelDecision {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "select", "classify", "existing_folder":
		return LevelDecisionSelect
	case "defer", "abstain", "manual_review", "uncertain":
		return LevelDecisionDefer
	default:
		return ""
	}
}
