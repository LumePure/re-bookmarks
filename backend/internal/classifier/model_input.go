package classifier

import (
	"net/url"
	"strings"
)

// modelBookmark is the outbound allowlist for every classification or audit AI call.
// Browser bookmark titles and original folder paths remain local-only.
type modelBookmark struct {
	ID           string         `json:"id"`
	Domain       string         `json:"domain,omitempty"`
	SanitizedURL string         `json:"sanitizedUrl,omitempty"`
	Metadata     *modelMetadata `json:"metadata,omitempty"`
}

type modelMetadata struct {
	Available   bool   `json:"available"`
	Excerpt     string `json:"excerpt,omitempty"`
	Description string `json:"description,omitempty"`
	Title       string `json:"title,omitempty"`
	SiteName    string `json:"ogSiteName,omitempty"`
	FinalURL    string `json:"finalUrl,omitempty"`
	HTTPStatus  int    `json:"httpStatus,omitempty"`
}

type modelAuditInput struct {
	Evidence  modelBookmark `json:"evidence"`
	FinalPath []string      `json:"finalPath"`
}

func modelBookmarks(inputs []Input) []modelBookmark {
	result := make([]modelBookmark, len(inputs))
	for index, input := range inputs {
		result[index] = modelBookmarkForAI(input)
	}
	return result
}

func modelBookmarkForAI(input Input) modelBookmark {
	result := modelBookmark{
		ID:           input.ID,
		Domain:       input.Domain,
		SanitizedURL: modelSafeURL(input.SanitizedURL),
	}
	if input.Metadata != nil {
		pageTitle := modelText(input.Metadata.Title, 240)
		if strings.EqualFold(pageTitle, strings.TrimSpace(input.Title)) {
			pageTitle = ""
		}
		result.Metadata = &modelMetadata{
			Available:   input.Metadata.Available,
			Excerpt:     modelText(input.Metadata.Excerpt, 2200),
			Description: modelText(input.Metadata.Description, 500),
			Title:       pageTitle,
			SiteName:    modelText(input.Metadata.SiteName, 120),
			FinalURL:    modelSafeURL(input.Metadata.FinalURL),
			HTTPStatus:  input.Metadata.HTTPStatus,
		}
	}
	return result
}

func modelAuditInputs(inputs []AuditInput) []modelAuditInput {
	result := make([]modelAuditInput, len(inputs))
	for index, input := range inputs {
		result[index] = modelAuditInput{
			Evidence:  modelBookmarkForAI(input.Input),
			FinalPath: append([]string(nil), input.FinalPath...),
		}
	}
	return result
}

func modelText(value string, maxRunes int) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return value
}

func modelSafeURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" {
		return ""
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	parsed.RawFragment = ""
	return parsed.String()
}
