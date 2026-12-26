package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"meta-hashtag-views/internal/domain"
)

func TestTheFBConstraintsMigrationCleansUpAnOlderDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := runMigrations(old, migrationsUpTo(t, "006")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO fb_run (id, hashtag, status, created_at) VALUES
			(1, 'a', 'succeeded', 1), (2, 'a', 'running', 2), (3, 'a', 'queued', 3), (4, 'b', 'queued', 4)`,
		`INSERT INTO fb_reel_snapshot (id, run_id, hashtag, video_id, post_id, owner_id, owner_name, caption, posted_at, permalink, play_count, status, source, created_at) VALUES
			(1, 1, 'a', '11', 'p', 'o', 'u', '', 1, '', 10, 'counted', 'search', 1),
			(2, 1, 'a', '11', 'p', 'o', 'u', '', 1, '', 20, 'counted', 'refresh', 1),
			(3, 1, 'a', '22', 'p', 'o', 'u', '', 1, '', 30, 'counted', 'search', 1),
			(4, 2, 'a', '11', 'p', 'o', 'u', '', 1, '', 40, 'counted', 'refresh', 2)`,
	} {
		if _, err := old.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = old.Close()

	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var ids []int64
	rows, err := db.Query(`SELECT id FROM fb_reel_snapshot ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if fmt.Sprint(ids) != "[2 3 4]" {
		t.Fatalf("snapshots after the migration = %v, want the newest 11 of run 1, 22 and run 2's 11 (2,3,4)", ids)
	}

	statuses := map[int64]string{}
	rows, err = db.Query(`SELECT id, status FROM fb_run`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		var status string
		if err := rows.Scan(&id, &status); err != nil {
			t.Fatal(err)
		}
		statuses[id] = status
	}
	_ = rows.Close()
	for id, s := range map[int64]string{1: "succeeded", 2: "running", 3: "failed", 4: "queued"} {
		if statuses[id] != s {
			t.Errorf("run %d is %q, want %q (one open run per hashtag, the oldest stays)", id, statuses[id], s)
		}
	}
}

func TestTheDatabaseRefusesASecondOpenFBRunOfAHashtag(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	if _, ok, err := repo.FBCreateRun(ctx, "a", 1); err != nil || !ok {
		t.Fatalf("first run: ok=%v err=%v", ok, err)
	}
	_, err := repo.db.ExecContext(ctx, `INSERT INTO fb_run (hashtag, status, created_at) VALUES ('a', 'running', 2)`)
	if !isUniqueViolation(err) {
		t.Fatalf("a second open run of a hashtag: err = %v, want a unique violation", err)
	}
	if _, err := repo.db.ExecContext(ctx, `INSERT INTO fb_run (hashtag, status, created_at) VALUES ('a', 'succeeded', 2)`); err != nil {
		t.Fatalf("a finished run next to an open one must be allowed: %v", err)
	}
	if _, err := repo.db.ExecContext(ctx, `INSERT INTO fb_run (hashtag, status, created_at) VALUES ('b', 'queued', 2)`); err != nil {
		t.Fatalf("an open run of another hashtag must be allowed: %v", err)
	}
}

func TestTheDatabaseRefusesTheSameFBReelTwiceInARun(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	id, _, err := repo.FBCreateRun(ctx, "a", 1)
	if err != nil {
		t.Fatal(err)
	}
	snap := FBSnapshotRow{RunID: id, Hashtag: "a", VideoID: "11", OwnerID: "o", OwnerName: "u", Status: "counted", Source: "search", CreatedAt: 1}
	if err := repo.FBInsertSnapshots(ctx, []FBSnapshotRow{snap}); err != nil {
		t.Fatal(err)
	}
	if err := repo.FBInsertSnapshots(ctx, []FBSnapshotRow{snap}); !isUniqueViolation(err) {
		t.Fatalf("the same Reel twice in run %d: err = %v, want a unique violation", id, err)
	}
}

func TestFBSnapshotsAreStoredAllOrNone(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	id, _, err := repo.FBCreateRun(ctx, "a", 1)
	if err != nil {
		t.Fatal(err)
	}
	snap := func(videoID string) FBSnapshotRow {
		return FBSnapshotRow{RunID: id, Hashtag: "a", VideoID: videoID, OwnerID: "o", OwnerName: "u", Status: "counted", Source: "search", CreatedAt: 1}
	}
	if err := repo.FBInsertSnapshots(ctx, []FBSnapshotRow{snap("11"), snap("22"), snap("11")}); err == nil {
		t.Fatal("a batch with the same Reel twice was stored")
	}
	stored, err := repo.FBSnapshotsOfRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 0 {
		t.Errorf("%d snapshots of a failed batch were kept, want none", len(stored))
	}
}

func TestTheFBRunListsUseAnIndexForTheirOrder(t *testing.T) {
	repo := openTestRepo(t)
	for name, query := range map[string]string{
		"FBListRuns":          `SELECT id FROM fb_run ORDER BY created_at DESC, id DESC LIMIT 20`,
		"FBLatestFinishedRun": `SELECT id FROM fb_run WHERE hashtag = 'a' AND status IN ('succeeded', 'stopped') ORDER BY finished_at DESC, id DESC LIMIT 1`,
	} {
		rows, err := repo.db.Query(`EXPLAIN QUERY PLAN ` + query)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		_ = rows.Close()
		joined := strings.Join(plan, " | ")
		if strings.Contains(joined, "TEMP B-TREE") || !strings.Contains(joined, "USING INDEX") && !strings.Contains(joined, "USING COVERING INDEX") {
			t.Errorf("%s plan = %q, want it read in index order", name, joined)
		}
	}
}

func TestOldFBRequestLogRowsAreRemoved(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	for _, at := range []int64{100, 199, 200, 300} {
		if err := repo.FBInsertRequestLog(ctx, FBRequestLogEntry{Endpoint: "search", Outcome: "ok", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := repo.FBDeleteRequestLogBefore(ctx, 200)
	if err != nil || n != 2 {
		t.Fatalf("removed %d rows (err %v), want 2", n, err)
	}
	left, err := repo.FBCountRequestsSince(ctx, 0)
	if err != nil || left != 2 {
		t.Fatalf("%d rows left (err %v), want 2", left, err)
	}
}

func TestTheFBQueueHoldsAtMostTwentyOpenRuns(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	for i := range FBMaxOpenRuns {
		if _, ok, err := repo.FBCreateRun(ctx, fmt.Sprintf("tag%d", i), int64(i)); err != nil || !ok {
			t.Fatalf("run %d: ok=%v err=%v", i+1, ok, err)
		}
	}
	if _, ok, err := repo.FBCreateRun(ctx, "onemore", 100); !errors.Is(err, ErrFBQueueFull) || ok {
		t.Fatalf("run %d: ok=%v err=%v, want the queue full", FBMaxOpenRuns+1, ok, err)
	}
}

func TestAnExportGetsEveryFacebookReelNotTheFirst2000(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	id, _, err := repo.FBCreateRun(ctx, "big", 100)
	if err != nil {
		t.Fatal(err)
	}
	snapshots := make([]FBSnapshotRow, 2001)
	for i := range snapshots {
		views := int64(i)
		snapshots[i] = FBSnapshotRow{RunID: id, Hashtag: "big", VideoID: fmt.Sprint(1000 + i), OwnerID: "1", OwnerName: "o",
			Caption: "#big", PostedAt: 1, PlayCount: &views, PlayCountLabel: fmt.Sprint(i), Status: "counted", Source: "search", CreatedAt: 200}
	}
	if err := repo.FBFinishRunWithSnapshots(ctx, id, FBRunEnd{Status: "succeeded", FinishedAt: 200}, snapshots); err != nil {
		t.Fatal(err)
	}

	all, err := repo.ListHashtagVideos(ctx, "big", domain.VideoQueryOptions{Platform: "facebook", Sort: "views_desc", All: true})
	if err != nil {
		t.Fatal(err)
	}
	page, err := repo.ListHashtagVideos(ctx, "big", domain.VideoQueryOptions{Platform: "facebook", Sort: "views_desc", Limit: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2001 || len(page) != 2000 {
		t.Errorf("export = %d rows, a page of 2000 = %d; want every one of the 2001 Reels in the export", len(all), len(page))
	}
	if all[0].Permalink != "https://www.facebook.com/reel/3000" {
		t.Errorf("permalink of a Reel stored without one = %q, want the reel link", all[0].Permalink)
	}
}
