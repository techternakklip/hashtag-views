package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"meta-hashtag-views/migrations"
)

func TestEveryConnectionGetsThePragmas(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "with space", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	// Throw the first connection away, so the pool opens a new one.
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()

	for pragma, want := range map[string]string{
		"busy_timeout": "5000",
		"foreign_keys": "1",
		"journal_mode": "wal",
		"synchronous":  "1",
	} {
		var got string
		if err := db.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("PRAGMA %s on a new connection = %s, want %s", pragma, got, want)
		}
	}
}

// migrationsUpTo is the embedded migrations before the named file.
func migrationsUpTo(t *testing.T, before string) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".sql") || e.Name() >= before {
			continue
		}
		body, err := fs.ReadFile(migrations.FS, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = &fstest.MapFile{Data: body}
	}
	return out
}

func TestTheConstraintsMigrationCleansUpAnOlderDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := runMigrations(old, migrationsUpTo(t, "005")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO ig_run (id, hashtag, status, created_at) VALUES
			(1, 'a', 'succeeded', 1), (2, 'a', 'running', 2), (3, 'a', 'queued', 3), (4, 'b', 'queued', 4)`,
		`INSERT INTO ig_reel_snapshot (id, run_id, hashtag, code, pk, owner_id, owner_username, caption, taken_at, play_count, status, source, created_at) VALUES
			(1, 1, 'a', 'X', '1', 'o', 'u', '', 1, 10, 'counted', 'search', 1),
			(2, 1, 'a', 'X', '1', 'o', 'u', '', 1, 20, 'counted', 'refresh', 1),
			(3, 1, 'a', 'Y', '2', 'o', 'u', '', 1, 30, 'counted', 'search', 1),
			(4, 2, 'a', 'X', '1', 'o', 'u', '', 1, 40, 'counted', 'refresh', 2)`,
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
	rows, err := db.Query(`SELECT id FROM ig_reel_snapshot ORDER BY id`)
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
		t.Fatalf("snapshots after the migration = %v, want the newest X of run 1, Y and run 2's X (2,3,4)", ids)
	}

	statuses := map[int64]string{}
	rows, err = db.Query(`SELECT id, status FROM ig_run`)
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
	want := map[int64]string{1: "succeeded", 2: "running", 3: "failed", 4: "queued"}
	for id, s := range want {
		if statuses[id] != s {
			t.Errorf("run %d is %q, want %q (one open run per hashtag, the oldest stays)", id, statuses[id], s)
		}
	}
}

func TestTheDatabaseRefusesASecondOpenRunOfAHashtag(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	if _, ok, err := repo.IGCreateRun(ctx, "a", 1); err != nil || !ok {
		t.Fatalf("first run: ok=%v err=%v", ok, err)
	}
	_, err := repo.db.ExecContext(ctx, `INSERT INTO ig_run (hashtag, status, created_at) VALUES ('a', 'running', 2)`)
	if !isUniqueViolation(err) {
		t.Fatalf("a second open run of a hashtag: err = %v, want a unique violation", err)
	}
	if _, err := repo.db.ExecContext(ctx, `INSERT INTO ig_run (hashtag, status, created_at) VALUES ('a', 'succeeded', 2)`); err != nil {
		t.Fatalf("a finished run next to an open one must be allowed: %v", err)
	}
	if _, err := repo.db.ExecContext(ctx, `INSERT INTO ig_run (hashtag, status, created_at) VALUES ('b', 'queued', 2)`); err != nil {
		t.Fatalf("an open run of another hashtag must be allowed: %v", err)
	}
}

func TestTheDatabaseRefusesTheSameReelTwiceInARun(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	id, _, err := repo.IGCreateRun(ctx, "a", 1)
	if err != nil {
		t.Fatal(err)
	}
	snap := IGSnapshotRow{RunID: id, Hashtag: "a", Code: "X", PK: 1, OwnerID: "o", OwnerUsername: "u", Status: "counted", Source: "search", CreatedAt: 1}
	if err := repo.IGInsertSnapshots(ctx, []IGSnapshotRow{snap}); err != nil {
		t.Fatal(err)
	}
	if err := repo.IGInsertSnapshots(ctx, []IGSnapshotRow{snap}); !isUniqueViolation(err) {
		t.Fatalf("the same Reel twice in run %d: err = %v, want a unique violation", id, err)
	}
}

func TestTheRunListsUseAnIndexForTheirOrder(t *testing.T) {
	repo := openTestRepo(t)
	for name, query := range map[string]string{
		"IGListRuns":          `SELECT id FROM ig_run ORDER BY created_at DESC, id DESC LIMIT 20`,
		"IGLatestFinishedRun": `SELECT id FROM ig_run WHERE hashtag = 'a' AND status IN ('succeeded', 'stopped') ORDER BY finished_at DESC, id DESC LIMIT 1`,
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

func TestOldRequestLogRowsAreRemoved(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	for _, at := range []int64{100, 199, 200, 300} {
		if err := repo.IGInsertRequestLog(ctx, IGRequestLogEntry{Endpoint: "search", Outcome: "ok", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := repo.IGDeleteRequestLogBefore(ctx, 200)
	if err != nil || n != 2 {
		t.Fatalf("removed %d rows (err %v), want 2", n, err)
	}
	left, err := repo.IGCountRequestsSince(ctx, 0)
	if err != nil || left != 2 {
		t.Fatalf("%d rows left (err %v), want 2", left, err)
	}
}

func TestSnapshotsAreStoredAllOrNone(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	id, _, err := repo.IGCreateRun(ctx, "a", 1)
	if err != nil {
		t.Fatal(err)
	}
	snap := func(code string) IGSnapshotRow {
		return IGSnapshotRow{RunID: id, Hashtag: "a", Code: code, PK: 1, OwnerID: "o", OwnerUsername: "u", Status: "counted", Source: "search", CreatedAt: 1}
	}
	if err := repo.IGInsertSnapshots(ctx, []IGSnapshotRow{snap("X"), snap("Y"), snap("X")}); err == nil {
		t.Fatal("a batch with the same Reel twice was stored")
	}
	stored, err := repo.IGSnapshotsOfRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 0 {
		t.Errorf("%d snapshots of a failed batch were kept, want none", len(stored))
	}
}
