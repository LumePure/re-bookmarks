package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

// maxEvidenceContentBytes is the durable evidence limit. Excerpts are kept
// separately and remain intentionally small for classification prompts.
const maxEvidenceContentBytes = 256 * 1024

// setEvidenceContent stores a normalized body and computes its hash over the
// exact bytes that are persisted. forcedTruncated is used when the transport
// itself stopped reading before the provider returned its full body.
func setEvidenceContent(evidence *domain.Evidence, raw string, forcedTruncated bool) {
	content := normalizeStoredContent(raw)
	truncated := forcedTruncated || len([]byte(content)) > maxEvidenceContentBytes
	if truncated {
		content = truncateUTF8Bytes(content, maxEvidenceContentBytes)
	}
	evidence.Content = content
	evidence.Truncated = truncated
	if content != "" {
		digest := sha256.Sum256([]byte(content))
		evidence.ContentHash = hex.EncodeToString(digest[:])
	}
}

func normalizeStoredContent(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func truncateUTF8Bytes(value string, limit int) string {
	if limit <= 0 || len([]byte(value)) <= limit {
		return value
	}
	value = value[:limit]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

func compactText(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	if limit <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}
