package store

import (
	"context"
	"fmt"
)

type FBRequestLogEntry struct {
	Endpoint   string
	Status     int
	Outcome    string
	Detail     string
	MetaError  int
	DurationMS int64
	CreatedAt  int64
}

func (r *Repository) FBInsertRequestLog(ctx context.Context, e FBRequestLogEntry) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO fb_request_log (endpoint, status, outcome, detail, meta_error, duration_ms, created_at)
		 VALUES (?, NULLIF(?, 0), ?, NULLIF(?, ''), NULLIF(?, 0), ?, ?)`,
		e.Endpoint, e.Status, e.Outcome, e.Detail, e.MetaError, e.DurationMS, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert fb_request_log: %w", err)
	}
	return nil
}

func (r *Repository) FBCountRequestsSince(ctx context.Context, since int64) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM fb_request_log WHERE created_at >= ?`, since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count fb_request_log: %w", err)
	}
	return n, nil
}

func (r *Repository) FBDeleteRequestLogBefore(ctx context.Context, before int64) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM fb_request_log WHERE created_at < ?`, before)
	if err != nil {
		return 0, fmt.Errorf("prune fb_request_log: %w", err)
	}
	return res.RowsAffected()
}
