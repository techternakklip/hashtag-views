package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

type igQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type IGRunRow struct {
	ID              int64
	Hashtag         string
	Status          string
	StopReason      string
	ErrorMessage    string
	Step            string
	OwnersDone      int
	OwnersTotal     int
	OwnersSkipped   int
	ReelsFound      int
	ReelsRead       int
	SearchPages     int
	RequestsSent    int
	CurrentOwner    string
	Page            int
	StopRequestedAt int64
	CreatedAt       int64
	StartedAt       int64
	SearchedAt      int64
	ProgressAt      int64
	FinishedAt      int64
}

type IGRunProgress struct {
	Step          string
	OwnersDone    int
	OwnersTotal   int
	OwnersSkipped int
	ReelsFound    int
	ReelsRead     int
	SearchPages   int
	RequestsSent  int
	CurrentOwner  string
	Page          int
	At            int64
	SearchedAt    int64
}

type IGRunEnd struct {
	Status       string
	StopReason   string
	ErrorMessage string
	RequestsSent int
	FinishedAt   int64
}

const igRunColumns = `id, hashtag, status, stop_reason, error_message, step, owners_done, owners_total, owners_skipped,
	reels_found, reels_read, search_pages, requests_sent, current_owner, page, stop_requested_at,
	created_at, started_at, searched_at, progress_at, finished_at`

func scanIGRun(row rowScanner) (IGRunRow, error) {
	var r IGRunRow
	var stopReason, errorMessage, step, currentOwner sql.NullString
	var stopRequestedAt, startedAt, searchedAt, progressAt, finishedAt sql.NullInt64
	err := row.Scan(&r.ID, &r.Hashtag, &r.Status, &stopReason, &errorMessage, &step, &r.OwnersDone, &r.OwnersTotal, &r.OwnersSkipped,
		&r.ReelsFound, &r.ReelsRead, &r.SearchPages, &r.RequestsSent, &currentOwner, &r.Page, &stopRequestedAt,
		&r.CreatedAt, &startedAt, &searchedAt, &progressAt, &finishedAt)
	r.StopReason, r.ErrorMessage, r.Step, r.CurrentOwner = stopReason.String, errorMessage.String, step.String, currentOwner.String
	r.StopRequestedAt, r.StartedAt, r.SearchedAt = stopRequestedAt.Int64, startedAt.Int64, searchedAt.Int64
	r.ProgressAt, r.FinishedAt = progressAt.Int64, finishedAt.Int64
	return r, err
}

// IGMaxOpenRuns caps the runs that are queued or running at once.
const IGMaxOpenRuns = 20

// ErrIGQueueFull means IGMaxOpenRuns runs are already queued or running.
var ErrIGQueueFull = errors.New("the instagram queue is full")

func (r *Repository) IGCreateRun(ctx context.Context, hashtag string, createdAt int64) (int64, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, fmt.Errorf("begin ig run tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, busy, err := igActiveRunFor(ctx, tx, hashtag); err != nil {
		return 0, false, err
	} else if busy {
		return 0, false, nil
	}
	var open int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ig_run WHERE status IN ('queued', 'running')`).Scan(&open); err != nil {
		return 0, false, fmt.Errorf("count open ig runs: %w", err)
	}
	if open >= IGMaxOpenRuns {
		return 0, false, ErrIGQueueFull
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO ig_run (hashtag, status, created_at) VALUES (?, 'queued', ?)`,
		hashtag, createdAt)
	if isUniqueViolation(err) {
		// idx_ig_run_one_open_per_hashtag: another start of this hashtag won.
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("insert ig run: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, false, fmt.Errorf("insert ig run: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, false, fmt.Errorf("commit ig run: %w", err)
	}
	return id, true, nil
}

func (r *Repository) IGGetRun(ctx context.Context, id int64) (IGRunRow, bool, error) {
	run, err := scanIGRun(r.db.QueryRowContext(ctx, `SELECT `+igRunColumns+` FROM ig_run WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return IGRunRow{}, false, nil
	}
	if err != nil {
		return IGRunRow{}, false, fmt.Errorf("get ig run %d: %w", id, err)
	}
	return run, true, nil
}

func (r *Repository) IGRunsOfHashtag(ctx context.Context, hashtag string, limit int) ([]IGRunRow, error) {
	return r.queryIGRuns(ctx, `SELECT `+igRunColumns+` FROM ig_run WHERE hashtag = ? ORDER BY created_at DESC, id DESC LIMIT ?`, hashtag, limit)
}

func (r *Repository) IGListRuns(ctx context.Context, limit int) ([]IGRunRow, error) {
	return r.queryIGRuns(ctx, `SELECT `+igRunColumns+` FROM ig_run ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
}

func (r *Repository) IGRunsWithStatus(ctx context.Context, status string) ([]IGRunRow, error) {
	return r.queryIGRuns(ctx, `SELECT `+igRunColumns+` FROM ig_run WHERE status = ? ORDER BY created_at, id`, status)
}

func (r *Repository) queryIGRuns(ctx context.Context, query string, args ...any) ([]IGRunRow, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list ig runs: %w", err)
	}
	defer rows.Close()
	var runs []IGRunRow
	for rows.Next() {
		run, err := scanIGRun(rows)
		if err != nil {
			return nil, fmt.Errorf("scan ig run: %w", err)
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (r *Repository) IGActiveRunFor(ctx context.Context, hashtag string) (int64, bool, error) {
	return igActiveRunFor(ctx, r.db, hashtag)
}

func igActiveRunFor(ctx context.Context, q igQuerier, hashtag string) (int64, bool, error) {
	var id int64
	err := q.QueryRowContext(ctx,
		`SELECT id FROM ig_run WHERE hashtag = ? AND status IN ('queued', 'running') ORDER BY id LIMIT 1`, hashtag).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("active ig run for %s: %w", hashtag, err)
	}
	return id, true, nil
}

func (r *Repository) IGStartRun(ctx context.Context, id, startedAt int64) (bool, error) {
	return igChangedOne(r.db.ExecContext(ctx,
		`UPDATE ig_run SET status = 'running', started_at = ? WHERE id = ? AND status = 'queued'`, startedAt, id))
}

func (r *Repository) IGStopQueuedRun(ctx context.Context, id int64, stopReason string, at int64) (bool, error) {
	return igChangedOne(r.db.ExecContext(ctx,
		`UPDATE ig_run SET status = 'stopped', stop_reason = ?, stop_requested_at = ?, finished_at = ? WHERE id = ? AND status = 'queued'`,
		stopReason, at, at, id))
}

func (r *Repository) IGRequestStop(ctx context.Context, id, at int64) (bool, error) {
	return igChangedOne(r.db.ExecContext(ctx,
		`UPDATE ig_run SET stop_requested_at = COALESCE(stop_requested_at, ?) WHERE id = ? AND status = 'running'`, at, id))
}

func igChangedOne(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, fmt.Errorf("update ig run: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("update ig run: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) IGUpdateRunProgress(ctx context.Context, id int64, p IGRunProgress) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE ig_run SET step = ?, owners_done = ?, owners_total = ?, owners_skipped = ?, reels_found = ?, reels_read = ?,
			search_pages = ?, requests_sent = ?, current_owner = NULLIF(?, ''), page = ?, progress_at = ?,
			searched_at = COALESCE(searched_at, NULLIF(?, 0)) WHERE id = ?`,
		p.Step, p.OwnersDone, p.OwnersTotal, p.OwnersSkipped, p.ReelsFound, p.ReelsRead,
		p.SearchPages, p.RequestsSent, p.CurrentOwner, p.Page, p.At, p.SearchedAt, id)
	if err != nil {
		return fmt.Errorf("update ig run %d progress: %w", id, err)
	}
	return nil
}

func (r *Repository) IGFinishRun(ctx context.Context, id int64, end IGRunEnd) error {
	return igFinishRun(ctx, r.db, id, end)
}

func igFinishRun(ctx context.Context, q igQuerier, id int64, end IGRunEnd) error {
	_, err := q.ExecContext(ctx,
		`UPDATE ig_run SET status = ?, stop_reason = NULLIF(?, ''), error_message = NULLIF(?, ''), requests_sent = ?, finished_at = ?
		 WHERE id = ?`,
		end.Status, end.StopReason, end.ErrorMessage, end.RequestsSent, end.FinishedAt, id)
	if err != nil {
		return fmt.Errorf("finish ig run %d: %w", id, err)
	}
	return nil
}

func (r *Repository) IGFinishRunWithSnapshots(ctx context.Context, id int64, end IGRunEnd, snapshots []IGSnapshotRow) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin finish ig run tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := igInsertSnapshots(ctx, tx, snapshots); err != nil {
		return err
	}
	if err := igFinishRun(ctx, tx, id, end); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit finish ig run %d: %w", id, err)
	}
	return nil
}

func (r *Repository) IGFailRunningRuns(ctx context.Context, message string, at int64) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE ig_run SET status = 'failed', error_message = ?, finished_at = ? WHERE status = 'running'`, message, at)
	if err != nil {
		return 0, fmt.Errorf("fail running ig runs: %w", err)
	}
	return res.RowsAffected()
}

func (r *Repository) IGLatestFinishedRun(ctx context.Context, hashtag string) (IGRunRow, bool, error) {
	run, err := scanIGRun(r.db.QueryRowContext(ctx,
		`SELECT `+igRunColumns+` FROM ig_run WHERE hashtag = ? AND status IN ('succeeded', 'stopped')
		 ORDER BY finished_at DESC, id DESC LIMIT 1`, hashtag))
	if errors.Is(err, sql.ErrNoRows) {
		return IGRunRow{}, false, nil
	}
	if err != nil {
		return IGRunRow{}, false, fmt.Errorf("latest finished ig run of %s: %w", hashtag, err)
	}
	return run, true, nil
}

func isUniqueViolation(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
