package jobs

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

func TestSQLiteStorePersistsJobsAcrossReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "remarks.db")
	store, err := NewSQLiteStore(databasePath)
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	job, err := store.CreateJob(ctx, []domain.Bookmark{
		{ID: "one", Title: "One", URL: "https://one.example", Path: []string{"Inbox"}},
		{ID: "two", Title: "Two", URL: "https://two.example"},
	})
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	store, err = NewSQLiteStore(databasePath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer store.Close()

	snapshot, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if snapshot.Total != 2 || snapshot.Pending != 2 || len(snapshot.Items) != 2 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	if len(snapshot.Items[0].Bookmark.Path) != 1 || snapshot.Items[0].Bookmark.Path[0] != "Inbox" {
		t.Fatalf("bookmark path was not persisted: %#v", snapshot.Items[0].Bookmark.Path)
	}
}

func TestSQLiteStoreResumesInterruptedItemsWithoutRepeatingCompletedItems(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "remarks.db")
	store, err := NewSQLiteStore(databasePath)
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	job, err := store.CreateJob(ctx, []domain.Bookmark{
		{ID: "one", Title: "One", URL: "https://one.example"},
		{ID: "two", Title: "Two", URL: "https://two.example"},
	})
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	claimed, err := store.ClaimPending(ctx, job.ID, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("ClaimPending() = %#v, %v", claimed, err)
	}
	interruptedItemID := claimed[0].ID
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	store, err = NewSQLiteStore(databasePath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer store.Close()
	claimed, err = store.ClaimPending(ctx, job.ID, 1)
	if err != nil || len(claimed) != 1 || claimed[0].ID != interruptedItemID {
		t.Fatalf("resumed claim = %#v, %v; want item %d", claimed, err, interruptedItemID)
	}

	evidence := domain.Evidence{
		Title:       "Resolved",
		Description: "Resolved description",
		Provider:    domain.ProviderFirecrawl,
	}
	if err := store.CompleteItem(ctx, claimed[0].ID, evidence, []domain.Attempt{{
		Provider:  domain.ProviderFirecrawl,
		Operation: "scrape",
		Status:    "success",
	}}); err != nil {
		t.Fatalf("CompleteItem() error = %v", err)
	}

	claimed, err = store.ClaimPending(ctx, job.ID, 10)
	if err != nil || len(claimed) != 1 || claimed[0].Bookmark.ID != "two" {
		t.Fatalf("next claim = %#v, %v", claimed, err)
	}
}

func TestSQLiteStorePersistsCompleteEvidenceArchive(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "remarks.db")
	store, err := NewSQLiteStore(databasePath)
	if err != nil {
		t.Fatalf("NewSQLiteStore() error = %v", err)
	}
	job, err := store.CreateJob(ctx, []domain.Bookmark{{ID: "one", Title: "One", URL: "https://one.example"}})
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	claimed, err := store.ClaimPending(ctx, job.ID, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("ClaimPending() = %#v, %v", claimed, err)
	}
	want := domain.Evidence{
		Title:             "One",
		Content:           "stored cleaned body",
		SearchDescription: "search summary",
		ContentHash:       "hash",
		Truncated:         true,
		Provider:          domain.ProviderTavily,
	}
	if err := store.CompleteItem(ctx, claimed[0].ID, want, nil); err != nil {
		t.Fatalf("CompleteItem() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	store, err = NewSQLiteStore(databasePath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer store.Close()
	snapshot, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if len(snapshot.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(snapshot.Items))
	}
	got := snapshot.Items[0].Evidence
	if got.Content != want.Content || got.SearchDescription != want.SearchDescription || got.ContentHash != want.ContentHash || got.Truncated != want.Truncated {
		t.Fatalf("persisted evidence = %#v, want %#v", got, want)
	}
}
