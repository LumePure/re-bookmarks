package enrichment

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

type DraftClient interface {
	GenerateDrafts(ctx context.Context, inputs []Input) ([]Draft, error)
}

type Generator struct {
	client DraftClient
}

func NewGenerator(client DraftClient) *Generator {
	return &Generator{client: client}
}

func (g *Generator) Generate(ctx context.Context, inputs []Input) ([]Result, error) {
	if g.client == nil {
		return nil, errors.New("enrichment draft client is required")
	}
	drafts, err := g.client.GenerateDrafts(ctx, inputs)
	if err != nil {
		return nil, err
	}
	draftByID := make(map[string]Draft, len(drafts))
	for _, draft := range drafts {
		draftByID[draft.ID] = draft
	}
	results := make([]Result, 0, len(inputs))
	for _, input := range inputs {
		draft, exists := draftByID[input.ID]
		if !exists {
			fallback := strings.TrimSpace(input.OriginalTitle)
			if fallback == "" {
				fallback = input.URL
			}
			results = append(results, Result{
				Draft:         Draft{ID: input.ID, Name: fallback, Summary: "待分类"},
				BookmarkTitle: fallback + " - 待分类",
			})
			continue
		}
		draft.Name = truncateRunes(formalName(draft.Name), 32)
		if draft.Name == "" {
			draft.Name = truncateRunes(strings.TrimSpace(input.OriginalTitle), 32)
		}
		canonicalTag := categoryLeaf(input.CategoryPath)
		draft.VisibleTags = prependUnique(canonicalTag, draft.VisibleTags, 2)
		draft.Tags = prependUnique(canonicalTag, draft.Tags, 8)
		draft.Summary = truncateRunes(strings.TrimSpace(draft.Summary), 21)
		if draft.Summary == "" {
			draft.Summary = "待分类"
		}
		results = append(results, Result{
			Draft:         draft,
			BookmarkTitle: buildBookmarkTitle(draft.Name, draft.VisibleTags, draft.Summary),
		})
	}
	return results, nil
}

func formalName(value string) string {
	value = strings.TrimSpace(value)
	if before, _, found := strings.Cut(value, " - "); found && strings.TrimSpace(before) != "" {
		return strings.TrimSpace(before)
	}
	return value
}

func buildBookmarkTitle(name string, visibleTags []string, summary string) string {
	if len(visibleTags) == 0 {
		return name + " - " + summary
	}
	return name + " - " + strings.Join(visibleTags, ",") + " - " + summary
}

func categoryLeaf(path []string) string {
	for index := len(path) - 1; index >= 0; index-- {
		if value := strings.TrimSpace(path[index]); value != "" {
			return value
		}
	}
	return ""
}

func prependUnique(first string, values []string, limit int) []string {
	if strings.TrimSpace(first) == "" {
		return uniqueNonEmpty(values, limit)
	}
	return uniqueNonEmpty(append([]string{first}, values...), limit)
}

func uniqueNonEmpty(values []string, limit int) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, min(len(values), limit))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
		if len(result) == limit {
			break
		}
	}
	return result
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}
