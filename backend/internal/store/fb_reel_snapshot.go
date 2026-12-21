package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
)

type FBSnapshotRow struct {
	RunID          int64
	Hashtag        string
	VideoID        string
	PostID         string
	OwnerID        string
	OwnerName      string
	Caption        string
	PostedAt       int64
	Permalink      string
	PlayCount      *int64
	PlayCountLabel string
	Status         string
	Source         string
	CreatedAt      int64
}

type FBReelState struct {
	Latest       FBSnapshotRow
	CountedViews *int64
	CountedLabel string
	CountedAt    int64
	FirstRunID   int64
	FirstSeenAt  int64
}

const fbSnapshotColumns = `run_id, hashtag, video_id, post_id, owner_id, owner_name, caption, posted_at, permalink,
	play_count, play_count_label, status, source, created_at`

func (r *Repository) FBInsertSnapshots(ctx context.Context, snapshots []FBSnapshotRow) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin insert fb snapshots tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fbInsertSnapshots(ctx, tx, snapshots); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit fb snapshots: %w", err)
	}
	return nil
}

func fbInsertSnapshots(ctx context.Context, tx *sql.Tx, snapshots []FBSnapshotRow) error {
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO fb_reel_snapshot (`+fbSnapshotColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare fb snapshot insert: %w", err)
	}
	defer stmt.Close()
	for _, s := range snapshots {
		_, err := stmt.ExecContext(ctx,
			s.RunID, s.Hashtag, s.VideoID, s.PostID, s.OwnerID, s.OwnerName, s.Caption, s.PostedAt, s.Permalink,
			nullableInt64(s.PlayCount), s.PlayCountLabel, s.Status, s.Source, s.CreatedAt)
		if err != nil {
			return fmt.Errorf("insert fb snapshot %s: %w", s.VideoID, err)
		}
	}
	return nil
}

func (r *Repository) FBSnapshotsOfRun(ctx context.Context, runID int64) ([]FBSnapshotRow, error) {
	return r.queryFBSnapshots(ctx, `SELECT `+fbSnapshotColumns+` FROM fb_reel_snapshot WHERE run_id = ? ORDER BY id`, runID)
}

func (r *Repository) FBSnapshotsOfHashtag(ctx context.Context, hashtag string) ([]FBSnapshotRow, error) {
	return r.queryFBSnapshots(ctx, `SELECT `+fbSnapshotColumns+` FROM fb_reel_snapshot WHERE hashtag = ? ORDER BY run_id, id`, hashtag)
}

func (r *Repository) queryFBSnapshots(ctx context.Context, query string, args ...any) ([]FBSnapshotRow, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list fb snapshots: %w", err)
	}
	defer rows.Close()
	var out []FBSnapshotRow
	for rows.Next() {
		var s FBSnapshotRow
		var playCount sql.NullInt64
		var label sql.NullString
		if err := rows.Scan(&s.RunID, &s.Hashtag, &s.VideoID, &s.PostID, &s.OwnerID, &s.OwnerName, &s.Caption, &s.PostedAt,
			&s.Permalink, &playCount, &label, &s.Status, &s.Source, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan fb snapshot: %w", err)
		}
		s.PlayCount, s.PlayCountLabel = nullInt64Ptr(playCount), label.String
		out = append(out, s)
	}
	return out, rows.Err()
}

const FBAllRuns int64 = math.MaxInt64

func (r *Repository) FBReelStates(ctx context.Context, hashtag string, upToRun int64) ([]FBReelState, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH s AS (
			SELECT *, (status = 'counted' AND play_count IS NOT NULL) AS is_counted
			FROM fb_reel_snapshot WHERE hashtag = ? AND run_id <= ?
		), ranked AS (
			SELECT s.*,
				ROW_NUMBER() OVER (PARTITION BY video_id ORDER BY run_id DESC, id DESC) AS newest,
				FIRST_VALUE(run_id) OVER (PARTITION BY video_id ORDER BY run_id, id) AS first_run_id,
				MIN(created_at) OVER (PARTITION BY video_id) AS first_seen_at,
				FIRST_VALUE(CASE WHEN is_counted THEN play_count END)
					OVER (PARTITION BY video_id ORDER BY is_counted DESC, run_id DESC, id DESC) AS counted_views,
				FIRST_VALUE(CASE WHEN is_counted THEN play_count_label END)
					OVER (PARTITION BY video_id ORDER BY is_counted DESC, run_id DESC, id DESC) AS counted_label,
				FIRST_VALUE(CASE WHEN is_counted THEN created_at END)
					OVER (PARTITION BY video_id ORDER BY is_counted DESC, run_id DESC, id DESC) AS counted_at
			FROM s
		)
		SELECT r.run_id, r.hashtag, r.video_id, r.post_id, r.owner_id, r.owner_name, r.caption, r.posted_at, r.permalink,
			r.play_count, r.play_count_label, r.status, r.source, r.created_at,
			r.counted_views, r.counted_label, r.counted_at, r.first_run_id, r.first_seen_at
		FROM ranked r
		WHERE r.newest = 1
		ORDER BY r.posted_at DESC, r.video_id`, hashtag, upToRun)
	if err != nil {
		return nil, fmt.Errorf("fb reel states of %s: %w", hashtag, err)
	}
	defer rows.Close()
	var out []FBReelState
	for rows.Next() {
		var st FBReelState
		var playCount, countedViews, countedAt sql.NullInt64
		var label, countedLabel sql.NullString
		l := &st.Latest
		if err := rows.Scan(&l.RunID, &l.Hashtag, &l.VideoID, &l.PostID, &l.OwnerID, &l.OwnerName, &l.Caption, &l.PostedAt, &l.Permalink,
			&playCount, &label, &l.Status, &l.Source, &l.CreatedAt,
			&countedViews, &countedLabel, &countedAt, &st.FirstRunID, &st.FirstSeenAt); err != nil {
			return nil, fmt.Errorf("scan fb reel state: %w", err)
		}
		l.PlayCount, l.PlayCountLabel = nullInt64Ptr(playCount), label.String
		st.CountedViews, st.CountedLabel, st.CountedAt = nullInt64Ptr(countedViews), countedLabel.String, countedAt.Int64
		out = append(out, st)
	}
	return out, rows.Err()
}
