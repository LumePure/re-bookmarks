package resolver

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

type allowValidator struct{}

func (allowValidator) Validate(context.Context, string) error { return nil }

type fakeProvider struct {
	name     domain.ProviderName
	evidence domain.Evidence
	err      error
	calls    *[]domain.ProviderName
}

func (p fakeProvider) Name() domain.ProviderName { return p.name }

func (p fakeProvider) Resolve(context.Context, domain.Bookmark) domain.ProviderOutcome {
	*p.calls = append(*p.calls, p.name)
	return domain.ProviderOutcome{
		Evidence: p.evidence,
		Attempts: []domain.Attempt{{Provider: p.name, Operation: "resolve"}},
		Err:      p.err,
	}
}

func TestResolverUsesApprovedOrderAndStopsAtFirstUsableEvidence(t *testing.T) {
	var calls []domain.ProviderName
	providers := []Provider{
		fakeProvider{name: domain.ProviderFirecrawl, evidence: domain.Evidence{Provider: domain.ProviderFirecrawl}, calls: &calls},
		fakeProvider{name: domain.ProviderJina, evidence: domain.Evidence{
			Provider:    domain.ProviderJina,
			Title:       "Useful title",
			Description: "Useful description",
			EvidenceURL: "https://example.com/article",
		}, calls: &calls},
		fakeProvider{name: domain.ProviderTavily, calls: &calls},
		fakeProvider{name: domain.ProviderExa, calls: &calls},
		fakeProvider{name: domain.ProviderLocal, calls: &calls},
	}

	resolution, err := New(providers, allowValidator{}).Resolve(context.Background(), domain.Bookmark{
		ID:    "bookmark-1",
		Title: "Example",
		URL:   "https://example.com/article",
	})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}

	wantCalls := []domain.ProviderName{domain.ProviderFirecrawl, domain.ProviderJina}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("provider calls = %v, want %v", calls, wantCalls)
	}
	if resolution.Evidence.Provider != domain.ProviderJina {
		t.Fatalf("evidence provider = %q, want %q", resolution.Evidence.Provider, domain.ProviderJina)
	}
	if len(resolution.Attempts) != 2 {
		t.Fatalf("attempt count = %d, want 2", len(resolution.Attempts))
	}
}

func TestResolverReturnsAllAttemptsWhenNoProviderProducesEvidence(t *testing.T) {
	var calls []domain.ProviderName
	providers := []Provider{
		fakeProvider{name: domain.ProviderFirecrawl, err: errors.New("quota exhausted"), calls: &calls},
		fakeProvider{name: domain.ProviderLocal, calls: &calls},
	}

	resolution, err := New(providers, allowValidator{}).Resolve(context.Background(), domain.Bookmark{
		ID:  "bookmark-1",
		URL: "https://example.com",
	})
	if !errors.Is(err, ErrNoUsableEvidence) {
		t.Fatalf("Resolve() error = %v, want ErrNoUsableEvidence", err)
	}
	if len(resolution.Attempts) != 2 {
		t.Fatalf("attempt count = %d, want 2", len(resolution.Attempts))
	}
}
