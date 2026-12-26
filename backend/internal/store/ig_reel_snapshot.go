package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
)

type IGSnapshotRow struct {
	RunID         int64
	Hashtag       string
	Code          string
	PK            uint64
	OwnerID       string
	OwnerUsername string
	Caption       string
	TakenAt       int64
	PlayCount     *int64
	Status        string
	Source        string
	CreatedAt     int64
}

type IGReelState struct {
	Latest       IGSnapshotRow
	CountedViews *int64
	CountedAt    int64
	FirstRunID   int64
	FirstSeenAt  int64
}

const igSnapshotColumns = `run_id, hashtag, code, pk, owner_id, owner_username, caption, taken_at, play_count, status, source, created_at`

// IGInsertSnapshots stores all the snapshots or none of them.
func (r *Repository) IGInsertSnapshots(ctx context.Context, snapshots []IGSnapshotRow) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin insert ig snapshots tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := igInsertSnapshots(ctx, tx, snapshots); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit ig snapshots: %w", err)
	}
	return nil
}

func igInsertSnapshots(ctx context.Context, tx *sql.Tx, snapshots []IGSnapshotRow) error {
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO ig_reel_snapshot (`+igSnapshotColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare ig snapshot insert: %w", err)
	}
	defer stmt.Close()
	for _, s := range snapshots {
		_, err := stmt.ExecContext(ctx,
			s.RunID, s.Hashtag, s.Code, strconv.FormatUint(s.PK, 10), s.OwnerID, s.OwnerUsername, s.Caption, s.TakenAt,
			nullableInt64(s.PlayCount), s.Status, s.Source, s.CreatedAt)
		if err != nil {
			return fmt.Errorf("insert ig snapshot %s: %w", s.Code, err)
		}
	}
	return nil
}

func (r *Repository) IGSnapshotsOfRun(ctx context.Context, runID int64) ([]IGSnapshotRow, error) {
	return r.queryIGSnapshots(ctx, `SELECT `+igSnapshotColumns+` FROM ig_reel_snapshot WHERE run_id = ? ORDER BY id`, runID)
}

func (r *Repository) IGSnapshotsOfHashtag(ctx context.Context, hashtag string) ([]IGSnapshotRow, error) {
	return r.queryIGSnapshots(ctx, `SELECT `+igSnapshotColumns+` FROM ig_reel_snapshot WHERE hashtag = ? ORDER BY run_id, id`, hashtag)
}

func (r *Repository) queryIGSnapshots(ctx context.Context, query string, args ...any) ([]IGSnapshotRow, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list ig snapshots: %w", err)
	}
	defer rows.Close()
	var out []IGSnapshotRow
	for rows.Next() {
		s, err := scanIGSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

const IGAllRuns int64 = math.MaxInt64

func (r *Repository) IGReelStates(ctx context.Context, hashtag string, upToRun int64) ([]IGReelState, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH s AS (
			SELECT *, (status = 'counted' AND play_count IS NOT NULL) AS is_counted
			FROM ig_reel_snapshot WHERE hashtag = ? AND run_id <= ?
		), ranked AS (
			SELECT s.*,
				ROW_NUMBER() OVER (PARTITION BY code ORDER BY run_id DESC, id DESC) AS newest,
				FIRST_VALUE(run_id) OVER (PARTITION BY code ORDER BY run_id, id) AS first_run_id,
				MIN(created_at) OVER (PARTITION BY code) AS first_seen_at,
				FIRST_VALUE(CASE WHEN is_counted THEN play_count END)
					OVER (PARTITION BY code ORDER BY is_counted DESC, run_id DESC, id DESC) AS counted_views,
				FIRST_VALUE(CASE WHEN is_counted THEN created_at END)
					OVER (PARTITION BY code ORDER BY is_counted DESC, run_id DESC, id DESC) AS counted_at
			FROM s
		)
		SELECT r.run_id, r.hashtag, r.code, r.pk, r.owner_id, r.owner_username, r.caption, r.taken_at, r.play_count,
			r.status, r.source, r.created_at, r.counted_views, r.counted_at, r.first_run_id, r.first_seen_at
		FROM ranked r
		WHERE r.newest = 1
		ORDER BY r.taken_at DESC, r.code`, hashtag, upToRun)
	if err != nil {
		return nil, fmt.Errorf("ig reel states of %s: %w", hashtag, err)
	}
	defer rows.Close()
	var out []IGReelState
	for rows.Next() {
		var st IGReelState
		var pk string
		var playCount, countedViews, countedAt sql.NullInt64
		l := &st.Latest
		if err := rows.Scan(&l.RunID, &l.Hashtag, &l.Code, &pk, &l.OwnerID, &l.OwnerUsername, &l.Caption, &l.TakenAt, &playCount,
			&l.Status, &l.Source, &l.CreatedAt, &countedViews, &countedAt, &st.FirstRunID, &st.FirstSeenAt); err != nil {
			return nil, fmt.Errorf("scan ig reel state: %w", err)
		}
		if l.PK, err = strconv.ParseUint(pk, 10, 64); err != nil {
			return nil, fmt.Errorf("ig reel %s pk %q: %w", l.Code, pk, err)
		}
		l.PlayCount = nullInt64Ptr(playCount)
		st.CountedViews = nullInt64Ptr(countedViews)
		st.CountedAt = countedAt.Int64
		out = append(out, st)
	}
	return out, rows.Err()
}

func scanIGSnapshot(row rowScanner) (IGSnapshotRow, error) {
	var s IGSnapshotRow
	var pk string
	var playCount sql.NullInt64
	if err := row.Scan(&s.RunID, &s.Hashtag, &s.Code, &pk, &s.OwnerID, &s.OwnerUsername, &s.Caption, &s.TakenAt, &playCount,
		&s.Status, &s.Source, &s.CreatedAt); err != nil {
		return IGSnapshotRow{}, fmt.Errorf("scan ig snapshot: %w", err)
	}
	var err error
	if s.PK, err = strconv.ParseUint(pk, 10, 64); err != nil {
		return IGSnapshotRow{}, fmt.Errorf("ig snapshot %s pk %q: %w", s.Code, pk, err)
	}
	s.PlayCount = nullInt64Ptr(playCount)
	return s, nil
}
