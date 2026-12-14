package resolver

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

var ErrNoUsableEvidence = errors.New("no provider produced usable evidence")

type URLValidator interface {
	Validate(ctx context.Context, rawURL string) error
}

type Provider interface {
	Name() domain.ProviderName
	Resolve(ctx context.Context, bookmark domain.Bookmark) domain.ProviderOutcome
}

type Resolver struct {
	providers []Provider
	validator URLValidator
}

func New(providers []Provider, validator URLValidator) *Resolver {
	return &Resolver{providers: providers, validator: validator}
}

func (r *Resolver) Resolve(ctx context.Context, bookmark domain.Bookmark) (domain.Resolution, error) {
	if r.validator == nil {
		return domain.Resolution{}, errors.New("URL validator is required")
	}
	if err := r.validator.Validate(ctx, bookmark.URL); err != nil {
		return domain.Resolution{}, fmt.Errorf("validate bookmark URL: %w", err)
	}

	resolution := domain.Resolution{}
	for _, provider := range r.providers {
		outcome := provider.Resolve(ctx, bookmark)
		if len(outcome.Attempts) == 0 {
			attempt := domain.Attempt{
				Provider:    provider.Name(),
				Operation:   "resolve",
				AttemptedAt: time.Now().UTC(),
			}
			if outcome.Err != nil {
				attempt.Error = outcome.Err.Error()
			}
			outcome.Attempts = []domain.Attempt{attempt}
		}
		resolution.Attempts = append(resolution.Attempts, outcome.Attempts...)
		if outcome.Evidence.Usable() {
			resolution.Evidence = outcome.Evidence
			return resolution, nil
		}
	}

	return resolution, ErrNoUsableEvidence
}
