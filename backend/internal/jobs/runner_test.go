package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

type fakeResolver struct{}

func (fakeResolver) Resolve(_ context.Context, bookmark domain.Bookmark) (domain.Resolution, error) {
	attempt := domain.Attempt{Provider: domain.ProviderFirecrawl, Operation: "scrape"}
	if bookmark.ID == "bad" {
		attempt.Status = "failed"
		attempt.Error = "no evidence"
		return domain.Resolution{Attempts: []domain.Attempt{attempt}}, errors.New("no evidence")
	}
	attempt.Status = "success"
	return domain.Resolution{
		Evidence: domain.Evidence{
			Title:       "Resolved " + bookmark.Title,
			Description: "Resolved description",
			Provider:    domain.ProviderFirecrawl,
		},
		Attempts: []domain.Attempt{attempt},
	}, nil
}

func TestRunnerPersistsEachTerminalItem(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "remarks.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	defer store.Close()
	job, err := store.CreateJob(ctx, []domain.Bookmark{
		{ID: "good", Title: "Good", URL: "https://good.example"},
		{ID: "bad", Title: "Bad", URL: "https://bad.example"},
	})
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}

	processed, err := NewRunner(store, fakeResolver{}).RunBatch(ctx, job.ID, 20)
	if err != nil {
		t.Fatalf("RunBatch() error = %v", err)
	}
	if processed != 2 {
		t.Fatalf("processed = %d, want 2", processed)
	}

	snapshot, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if snapshot.Completed != 1 || snapshot.Failed != 1 || snapshot.Pending != 0 || snapshot.Status != JobCompleted {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}

func TestRunnerHonorsBatchLimit(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "remarks.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	defer store.Close()
	job, err := store.CreateJob(ctx, []domain.Bookmark{
		{ID: "one", Title: "One", URL: "https://one.example"},
		{ID: "two", Title: "Two", URL: "https://two.example"},
	})
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}

	processed, err := NewRunner(store, fakeResolver{}).RunBatch(ctx, job.ID, 1)
	if err != nil || processed != 1 {
		t.Fatalf("RunBatch() = %d, %v", processed, err)
	}
	snapshot, _ := store.GetJob(ctx, job.ID)
	if snapshot.Completed != 1 || snapshot.Pending != 1 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}
