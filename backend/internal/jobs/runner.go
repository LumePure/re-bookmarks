package jobs

import (
	"context"
	"fmt"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

type EvidenceResolver interface {
	Resolve(ctx context.Context, bookmark domain.Bookmark) (domain.Resolution, error)
}

type Runner struct {
	store    Store
	resolver EvidenceResolver
}

func NewRunner(store Store, evidenceResolver EvidenceResolver) *Runner {
	return &Runner{store: store, resolver: evidenceResolver}
}

func (r *Runner) RunBatch(ctx context.Context, jobID string, limit int) (int, error) {
	items, err := r.store.ClaimPending(ctx, jobID, limit)
	if err != nil {
		return 0, fmt.Errorf("claim job items: %w", err)
	}
	processed := 0
	for _, item := range items {
		resolution, resolveErr := r.resolver.Resolve(ctx, item.Bookmark)
		if resolveErr != nil {
			if err := r.store.FailItem(ctx, item.ID, resolveErr.Error(), resolution.Attempts); err != nil {
				return processed, fmt.Errorf("persist failed item: %w", err)
			}
		} else {
			if err := r.store.CompleteItem(ctx, item.ID, resolution.Evidence, resolution.Attempts); err != nil {
				return processed, fmt.Errorf("persist completed item: %w", err)
			}
		}
		processed++
	}
	return processed, nil
}
