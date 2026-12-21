package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type FBRunRow struct {
	ID              int64
	Hashtag         string
	Status          string
	StopReason      string
	ErrorMessage    string
	Step            string
	OwnersDone      int
	OwnersTotal     int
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

type FBRunProgress struct {
	Step         string
	OwnersDone   int
	OwnersTotal  int
	ReelsFound   int
	ReelsRead    int
	SearchPages  int
	RequestsSent int
	CurrentOwner string
	Page         int
	At           int64
	SearchedAt   int64
}

type FBRunEnd struct {
	Status       string
	StopReason   string
	ErrorMessage string
	RequestsSent int
	FinishedAt   int64
}

const fbRunColumns = `id, hashtag, status, stop_reason, error_message, step, owners_done, owners_total,
	reels_found, reels_read, search_pages, requests_sent, current_owner, page, stop_requested_at,
	created_at, started_at, searched_at, progress_at, finished_at`

func scanFBRun(row rowScanner) (FBRunRow, error) {
	var r FBRunRow
	var stopReason, errorMessage, step, currentOwner sql.NullString
	var stopRequestedAt, startedAt, searchedAt, progressAt, finishedAt sql.NullInt64
	err := row.Scan(&r.ID, &r.Hashtag, &r.Status, &stopReason, &errorMessage, &step, &r.OwnersDone, &r.OwnersTotal,
		&r.ReelsFound, &r.ReelsRead, &r.SearchPages, &r.RequestsSent, &currentOwner, &r.Page, &stopRequestedAt,
		&r.CreatedAt, &startedAt, &searchedAt, &progressAt, &finishedAt)
	r.StopReason, r.ErrorMessage, r.Step, r.CurrentOwner = stopReason.String, errorMessage.String, step.String, currentOwner.String
	r.StopRequestedAt, r.StartedAt, r.SearchedAt = stopRequestedAt.Int64, startedAt.Int64, searchedAt.Int64
	r.ProgressAt, r.FinishedAt = progressAt.Int64, finishedAt.Int64
	return r, err
}

const FBMaxOpenRuns = 20

var ErrFBQueueFull = errors.New("the facebook queue is full")

func (r *Repository) FBCreateRun(ctx context.Context, hashtag string, createdAt int64) (int64, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, fmt.Errorf("begin fb run tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, busy, err := fbActiveRunFor(ctx, tx, hashtag); err != nil {
		return 0, false, err
	} else if busy {
		return 0, false, nil
	}
	var open int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM fb_run WHERE status IN ('queued', 'running')`).Scan(&open); err != nil {
		return 0, false, fmt.Errorf("count open fb runs: %w", err)
	}
	if open >= FBMaxOpenRuns {
		return 0, false, ErrFBQueueFull
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO fb_run (hashtag, status, created_at) VALUES (?, 'queued', ?)`,
		hashtag, createdAt)
	if isUniqueViolation(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("insert fb run: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, false, fmt.Errorf("insert fb run: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, false, fmt.Errorf("commit fb run: %w", err)
	}
	return id, true, nil
}

func (r *Repository) FBGetRun(ctx context.Context, id int64) (FBRunRow, bool, error) {
	run, err := scanFBRun(r.db.QueryRowContext(ctx, `SELECT `+fbRunColumns+` FROM fb_run WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return FBRunRow{}, false, nil
	}
	if err != nil {
		return FBRunRow{}, false, fmt.Errorf("get fb run %d: %w", id, err)
	}
	return run, true, nil
}

func (r *Repository) FBRunsOfHashtag(ctx context.Context, hashtag string, limit int) ([]FBRunRow, error) {
	return r.queryFBRuns(ctx, `SELECT `+fbRunColumns+` FROM fb_run WHERE hashtag = ? ORDER BY created_at DESC, id DESC LIMIT ?`, hashtag, limit)
}

func (r *Repository) FBListRuns(ctx context.Context, limit int) ([]FBRunRow, error) {
	return r.queryFBRuns(ctx, `SELECT `+fbRunColumns+` FROM fb_run ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
}

func (r *Repository) FBRunsWithStatus(ctx context.Context, status string) ([]FBRunRow, error) {
	return r.queryFBRuns(ctx, `SELECT `+fbRunColumns+` FROM fb_run WHERE status = ? ORDER BY created_at, id`, status)
}

func (r *Repository) queryFBRuns(ctx context.Context, query string, args ...any) ([]FBRunRow, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list fb runs: %w", err)
	}
	defer rows.Close()
	var runs []FBRunRow
	for rows.Next() {
		run, err := scanFBRun(rows)
		if err != nil {
			return nil, fmt.Errorf("scan fb run: %w", err)
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (r *Repository) FBActiveRunFor(ctx context.Context, hashtag string) (int64, bool, error) {
	return fbActiveRunFor(ctx, r.db, hashtag)
}

func fbActiveRunFor(ctx context.Context, q igQuerier, hashtag string) (int64, bool, error) {
	var id int64
	err := q.QueryRowContext(ctx,
		`SELECT id FROM fb_run WHERE hashtag = ? AND status IN ('queued', 'running') ORDER BY id LIMIT 1`, hashtag).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("active fb run for %s: %w", hashtag, err)
	}
	return id, true, nil
}

func (r *Repository) FBStartRun(ctx context.Context, id, startedAt int64) (bool, error) {
	return fbChangedOne(r.db.ExecContext(ctx,
		`UPDATE fb_run SET status = 'running', started_at = ? WHERE id = ? AND status = 'queued'`, startedAt, id))
}

func (r *Repository) FBStopQueuedRun(ctx context.Context, id int64, stopReason string, at int64) (bool, error) {
	return fbChangedOne(r.db.ExecContext(ctx,
		`UPDATE fb_run SET status = 'stopped', stop_reason = ?, stop_requested_at = ?, finished_at = ? WHERE id = ? AND status = 'queued'`,
		stopReason, at, at, id))
}

func (r *Repository) FBRequestStop(ctx context.Context, id, at int64) (bool, error) {
	return fbChangedOne(r.db.ExecContext(ctx,
		`UPDATE fb_run SET stop_requested_at = COALESCE(stop_requested_at, ?) WHERE id = ? AND status = 'running'`, at, id))
}

func fbChangedOne(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, fmt.Errorf("update fb run: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("update fb run: %w", err)
	}
	return n == 1, nil
}

func (r *Repository) FBUpdateRunProgress(ctx context.Context, id int64, p FBRunProgress) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE fb_run SET step = ?, owners_done = ?, owners_total = ?, reels_found = ?, reels_read = ?,
			search_pages = ?, requests_sent = ?, current_owner = NULLIF(?, ''), page = ?, progress_at = ?,
			searched_at = COALESCE(searched_at, NULLIF(?, 0)) WHERE id = ?`,
		p.Step, p.OwnersDone, p.OwnersTotal, p.ReelsFound, p.ReelsRead,
		p.SearchPages, p.RequestsSent, p.CurrentOwner, p.Page, p.At, p.SearchedAt, id)
	if err != nil {
		return fmt.Errorf("update fb run %d progress: %w", id, err)
	}
	return nil
}

func (r *Repository) FBFinishRun(ctx context.Context, id int64, end FBRunEnd) error {
	return fbFinishRun(ctx, r.db, id, end)
}

func fbFinishRun(ctx context.Context, q igQuerier, id int64, end FBRunEnd) error {
	_, err := q.ExecContext(ctx,
		`UPDATE fb_run SET status = ?, stop_reason = NULLIF(?, ''), error_message = NULLIF(?, ''), requests_sent = ?, finished_at = ?
		 WHERE id = ?`,
		end.Status, end.StopReason, end.ErrorMessage, end.RequestsSent, end.FinishedAt, id)
	if err != nil {
		return fmt.Errorf("finish fb run %d: %w", id, err)
	}
	return nil
}

func (r *Repository) FBFinishRunWithSnapshots(ctx context.Context, id int64, end FBRunEnd, snapshots []FBSnapshotRow) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin finish fb run tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fbInsertSnapshots(ctx, tx, snapshots); err != nil {
		return err
	}
	if err := fbFinishRun(ctx, tx, id, end); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit finish fb run %d: %w", id, err)
	}
	return nil
}

func (r *Repository) FBFailRunningRuns(ctx context.Context, message string, at int64) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE fb_run SET status = 'failed', error_message = ?, finished_at = ? WHERE status = 'running'`, message, at)
	if err != nil {
		return 0, fmt.Errorf("fail running fb runs: %w", err)
	}
	return res.RowsAffected()
}

func (r *Repository) FBLatestFinishedRun(ctx context.Context, hashtag string) (FBRunRow, bool, error) {
	run, err := scanFBRun(r.db.QueryRowContext(ctx,
		`SELECT `+fbRunColumns+` FROM fb_run WHERE hashtag = ? AND status IN ('succeeded', 'stopped')
		 ORDER BY finished_at DESC, id DESC LIMIT 1`, hashtag))
	if errors.Is(err, sql.ErrNoRows) {
		return FBRunRow{}, false, nil
	}
	if err != nil {
		return FBRunRow{}, false, fmt.Errorf("latest finished fb run of %s: %w", hashtag, err)
	}
	return run, true, nil
}
