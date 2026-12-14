package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestSetEvidenceContentTruncatesUTF8AndHashesStoredBytes(t *testing.T) {
	var evidence domain.Evidence
	setEvidenceContent(&evidence, strings.Repeat("测试正文 ", 100000), false)

	if !evidence.Truncated {
		t.Fatal("Truncated = false, want true")
	}
	if len([]byte(evidence.Content)) > maxEvidenceContentBytes {
		t.Fatalf("content bytes = %d, want <= %d", len([]byte(evidence.Content)), maxEvidenceContentBytes)
	}
	digest := sha256.Sum256([]byte(evidence.Content))
	if evidence.ContentHash != hex.EncodeToString(digest[:]) {
		t.Fatalf("content hash = %q, want hash of stored content", evidence.ContentHash)
	}
}
