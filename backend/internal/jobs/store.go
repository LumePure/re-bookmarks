package jobs

import (
	"context"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
)

type JobStatus string

const (
	JobPending    JobStatus = "pending"
	JobProcessing JobStatus = "processing"
	JobCompleted  JobStatus = "completed"
)

type ItemState string

const (
	ItemPending       ItemState = "pending"
	ItemProcessing    ItemState = "processing"
	ItemEvidenceReady ItemState = "evidence_ready"
	ItemFailed        ItemState = "failed"
)

type Job struct {
	ID        string    `json:"id"`
	Status    JobStatus `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Item struct {
	ID           int64           `json:"id"`
	JobID        string          `json:"jobId"`
	Bookmark     domain.Bookmark `json:"bookmark"`
	State        ItemState       `json:"state"`
	AttemptCount int             `json:"attemptCount"`
	Evidence     domain.Evidence `json:"evidence,omitempty"`
	Error        string          `json:"error,omitempty"`
}

type Snapshot struct {
	Job
	Total      int    `json:"total"`
	Pending    int    `json:"pending"`
	Processing int    `json:"processing"`
	Completed  int    `json:"completed"`
	Failed     int    `json:"failed"`
	Items      []Item `json:"items"`
}

type Store interface {
	CreateJob(ctx context.Context, bookmarks []domain.Bookmark) (Job, error)
	GetJob(ctx context.Context, jobID string) (Snapshot, error)
	ClaimPending(ctx context.Context, jobID string, limit int) ([]Item, error)
	CompleteItem(ctx context.Context, itemID int64, evidence domain.Evidence, attempts []domain.Attempt) error
	FailItem(ctx context.Context, itemID int64, message string, attempts []domain.Attempt) error
}
