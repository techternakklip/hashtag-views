package store

import (
	"context"
	"fmt"
)

type IGRequestLogEntry struct {
	Endpoint   string
	Status     int
	Outcome    string
	Detail     string
	DurationMS int64
	CreatedAt  int64
}

func (r *Repository) IGInsertRequestLog(ctx context.Context, e IGRequestLogEntry) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO ig_request_log (endpoint, status, outcome, detail, duration_ms, created_at)
		 VALUES (?, NULLIF(?, 0), ?, NULLIF(?, ''), ?, ?)`,
		e.Endpoint, e.Status, e.Outcome, e.Detail, e.DurationMS, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert ig_request_log: %w", err)
	}
	return nil
}

func (r *Repository) IGCountRequestsSince(ctx context.Context, since int64) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM ig_request_log WHERE created_at >= ?`, since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count ig_request_log: %w", err)
	}
	return n, nil
}

// IGDeleteRequestLogBefore removes the request rows logged before the given time.
func (r *Repository) IGDeleteRequestLogBefore(ctx context.Context, before int64) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM ig_request_log WHERE created_at < ?`, before)
	if err != nil {
		return 0, fmt.Errorf("prune ig_request_log: %w", err)
	}
	return res.RowsAffected()
}
