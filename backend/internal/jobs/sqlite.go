package jobs

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/waangzh/re-bookmarks/backend/internal/domain"
	_ "modernc.org/sqlite"
)

var ErrJobNotFound = errors.New("job not found")

type SQLiteStore struct {
	db *sql.DB
}

func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	store := &SQLiteStore{db: db}
	if err := store.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

func (s *SQLiteStore) migrate(ctx context.Context) error {
	statements := []string{
		`PRAGMA foreign_keys = ON`,
		`PRAGMA journal_mode = WAL`,
		`CREATE TABLE IF NOT EXISTS jobs (
			id TEXT PRIMARY KEY,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS job_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			bookmark_id TEXT NOT NULL,
			title TEXT NOT NULL,
			url TEXT NOT NULL,
			path_json TEXT NOT NULL,
			state TEXT NOT NULL,
			attempt_count INTEGER NOT NULL DEFAULT 0,
			evidence_json TEXT,
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(job_id, bookmark_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_items_claim ON job_items(job_id, state, id)`,
		`CREATE TABLE IF NOT EXISTS item_attempts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			item_id INTEGER NOT NULL REFERENCES job_items(id) ON DELETE CASCADE,
			provider TEXT NOT NULL,
			operation TEXT NOT NULL,
			status TEXT NOT NULL,
			retryable INTEGER NOT NULL,
			request_id TEXT NOT NULL,
			error TEXT NOT NULL,
			attempted_at TEXT NOT NULL
		)`,
		`UPDATE job_items SET state = 'pending' WHERE state = 'processing'`,
		`UPDATE jobs SET status = 'pending', updated_at = datetime('now') WHERE status = 'processing'`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate database: %w", err)
		}
	}
	return nil
}

func (s *SQLiteStore) CreateJob(ctx context.Context, bookmarks []domain.Bookmark) (Job, error) {
	if len(bookmarks) == 0 {
		return Job{}, errors.New("at least one bookmark is required")
	}
	jobID, err := newID("job")
	if err != nil {
		return Job{}, err
	}
	now := time.Now().UTC()
	job := Job{ID: jobID, Status: JobPending, CreatedAt: now, UpdatedAt: now}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, fmt.Errorf("begin create job: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO jobs(id, status, created_at, updated_at) VALUES(?, ?, ?, ?)`,
		job.ID, job.Status, formatTime(now), formatTime(now),
	); err != nil {
		return Job{}, fmt.Errorf("insert job: %w", err)
	}
	for _, bookmark := range bookmarks {
		pathJSON, err := json.Marshal(bookmark.Path)
		if err != nil {
			return Job{}, fmt.Errorf("encode bookmark path: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO job_items(job_id, bookmark_id, title, url, path_json, state, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			job.ID, bookmark.ID, bookmark.Title, bookmark.URL, string(pathJSON), ItemPending, formatTime(now), formatTime(now),
		); err != nil {
			return Job{}, fmt.Errorf("insert job item: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Job{}, fmt.Errorf("commit create job: %w", err)
	}
	return job, nil
}

func (s *SQLiteStore) GetJob(ctx context.Context, jobID string) (Snapshot, error) {
	var snapshot Snapshot
	var createdAt, updatedAt string
	if err := s.db.QueryRowContext(ctx,
		`SELECT id, status, created_at, updated_at FROM jobs WHERE id = ?`, jobID,
	).Scan(&snapshot.ID, &snapshot.Status, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Snapshot{}, ErrJobNotFound
		}
		return Snapshot{}, fmt.Errorf("get job: %w", err)
	}
	snapshot.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	snapshot.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, bookmark_id, title, url, path_json, state, attempt_count,
		       COALESCE(evidence_json, ''), error
		FROM job_items WHERE job_id = ? ORDER BY id`, jobID)
	if err != nil {
		return Snapshot{}, fmt.Errorf("list job items: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanItem(rows, jobID)
		if err != nil {
			return Snapshot{}, err
		}
		snapshot.Items = append(snapshot.Items, item)
		countItem(&snapshot, item.State)
	}
	if err := rows.Err(); err != nil {
		return Snapshot{}, fmt.Errorf("iterate job items: %w", err)
	}
	return snapshot, nil
}

func (s *SQLiteStore) ClaimPending(ctx context.Context, jobID string, limit int) ([]Item, error) {
	if limit <= 0 {
		return nil, errors.New("claim limit must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin claim: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT id, bookmark_id, title, url, path_json, state, attempt_count,
		       COALESCE(evidence_json, ''), error
		FROM job_items WHERE job_id = ? AND state = ? ORDER BY id LIMIT ?`, jobID, ItemPending, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending items: %w", err)
	}
	var items []Item
	for rows.Next() {
		item, err := scanItem(rows, jobID)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close pending items: %w", err)
	}
	now := formatTime(time.Now().UTC())
	for index := range items {
		result, err := tx.ExecContext(ctx, `
			UPDATE job_items SET state = ?, attempt_count = attempt_count + 1, updated_at = ?
			WHERE id = ? AND state = ?`, ItemProcessing, now, items[index].ID, ItemPending)
		if err != nil {
			return nil, fmt.Errorf("claim item: %w", err)
		}
		changed, _ := result.RowsAffected()
		if changed != 1 {
			return nil, errors.New("pending item was claimed concurrently")
		}
		items[index].State = ItemProcessing
		items[index].AttemptCount++
	}
	if len(items) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET status = ?, updated_at = ? WHERE id = ?`, JobProcessing, now, jobID); err != nil {
			return nil, fmt.Errorf("update job status: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit claim: %w", err)
	}
	return items, nil
}

func (s *SQLiteStore) CompleteItem(ctx context.Context, itemID int64, evidence domain.Evidence, attempts []domain.Attempt) error {
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return fmt.Errorf("encode evidence: %w", err)
	}
	return s.finishItem(ctx, itemID, ItemEvidenceReady, string(evidenceJSON), "", attempts)
}

func (s *SQLiteStore) FailItem(ctx context.Context, itemID int64, message string, attempts []domain.Attempt) error {
	return s.finishItem(ctx, itemID, ItemFailed, "", message, attempts)
}

func (s *SQLiteStore) finishItem(ctx context.Context, itemID int64, state ItemState, evidenceJSON, message string, attempts []domain.Attempt) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin finish item: %w", err)
	}
	defer tx.Rollback()
	var jobID string
	if err := tx.QueryRowContext(ctx, `SELECT job_id FROM job_items WHERE id = ?`, itemID).Scan(&jobID); err != nil {
		return fmt.Errorf("find item job: %w", err)
	}
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `
		UPDATE job_items SET state = ?, evidence_json = NULLIF(?, ''), error = ?, updated_at = ? WHERE id = ?`,
		state, evidenceJSON, message, formatTime(now), itemID,
	); err != nil {
		return fmt.Errorf("finish item: %w", err)
	}
	for _, attempt := range attempts {
		attemptedAt := attempt.AttemptedAt
		if attemptedAt.IsZero() {
			attemptedAt = now
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO item_attempts(item_id, provider, operation, status, retryable, request_id, error, attempted_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			itemID, attempt.Provider, attempt.Operation, attempt.Status, attempt.Retryable,
			attempt.RequestID, attempt.Error, formatTime(attemptedAt),
		); err != nil {
			return fmt.Errorf("insert item attempt: %w", err)
		}
	}
	if err := updateJobStatus(ctx, tx, jobID, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit finish item: %w", err)
	}
	return nil
}

func updateJobStatus(ctx context.Context, tx *sql.Tx, jobID string, now time.Time) error {
	var remaining int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM job_items WHERE job_id = ? AND state IN (?, ?)`,
		jobID, ItemPending, ItemProcessing,
	).Scan(&remaining); err != nil {
		return fmt.Errorf("count remaining items: %w", err)
	}
	status := JobProcessing
	if remaining == 0 {
		status = JobCompleted
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET status = ?, updated_at = ? WHERE id = ?`, status, formatTime(now), jobID); err != nil {
		return fmt.Errorf("update completed job: %w", err)
	}
	return nil
}

type itemScanner interface {
	Scan(dest ...any) error
}

func scanItem(scanner itemScanner, jobID string) (Item, error) {
	var item Item
	var pathJSON, evidenceJSON string
	if err := scanner.Scan(
		&item.ID, &item.Bookmark.ID, &item.Bookmark.Title, &item.Bookmark.URL,
		&pathJSON, &item.State, &item.AttemptCount, &evidenceJSON, &item.Error,
	); err != nil {
		return Item{}, fmt.Errorf("scan job item: %w", err)
	}
	item.JobID = jobID
	if err := json.Unmarshal([]byte(pathJSON), &item.Bookmark.Path); err != nil {
		return Item{}, fmt.Errorf("decode bookmark path: %w", err)
	}
	if evidenceJSON != "" {
		if err := json.Unmarshal([]byte(evidenceJSON), &item.Evidence); err != nil {
			return Item{}, fmt.Errorf("decode item evidence: %w", err)
		}
	}
	return item, nil
}

func countItem(snapshot *Snapshot, state ItemState) {
	snapshot.Total++
	switch state {
	case ItemPending:
		snapshot.Pending++
	case ItemProcessing:
		snapshot.Processing++
	case ItemEvidenceReady:
		snapshot.Completed++
	case ItemFailed:
		snapshot.Failed++
	}
}

func newID(prefix string) (string, error) {
	buffer := make([]byte, 12)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("generate ID: %w", err)
	}
	return prefix + "_" + hex.EncodeToString(buffer), nil
}

func formatTime(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }
