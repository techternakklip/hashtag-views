package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"meta-hashtag-views/internal/domain"
)

func openIGRepo(t *testing.T) (*Repository, *sql.DB) {
	t.Helper()
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "ig.db"))
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewRepository(db), db
}

func igViews(n int64) *int64 { return &n }

func newIGRun(t *testing.T, repo *Repository, hashtag string, at int64) int64 {
	t.Helper()
	id, created, err := repo.IGCreateRun(context.Background(), hashtag, at)
	if err != nil || !created {
		t.Fatalf("IGCreateRun = %d %v %v", id, created, err)
	}
	return id
}

func finishIGRun(t *testing.T, repo *Repository, id, at int64) {
	t.Helper()
	if err := repo.IGFinishRun(context.Background(), id, IGRunEnd{Status: "succeeded", FinishedAt: at}); err != nil {
		t.Fatal(err)
	}
}

func igSnapshot(runID int64, code string, playCount *int64, status string, at int64) IGSnapshotRow {
	return IGSnapshotRow{
		RunID: runID, Hashtag: "cars", Code: code, PK: 4042015890504787577, OwnerID: "1", OwnerUsername: "owner",
		Caption: "#cars", TakenAt: 1790000000, PlayCount: playCount, Status: status, Source: "search", CreatedAt: at,
	}
}

func insertIGSnapshots(t *testing.T, repo *Repository, s ...IGSnapshotRow) {
	t.Helper()
	if err := repo.IGInsertSnapshots(context.Background(), s); err != nil {
		t.Fatal(err)
	}
}

func igStatesByCode(t *testing.T, repo *Repository, upToRun int64) map[string]IGReelState {
	t.Helper()
	states, err := repo.IGReelStates(context.Background(), "cars", upToRun)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]IGReelState{}
	for _, s := range states {
		out[s.Latest.Code] = s
	}
	return out
}

func TestIGAReelKeepsItsLastCountedViewsWhenALaterCheckFails(t *testing.T) {
	repo, _ := openIGRepo(t)
	first := newIGRun(t, repo, "cars", 100)
	finishIGRun(t, repo, first, 100)
	second := newIGRun(t, repo, "cars", 200)
	insertIGSnapshots(t, repo, igSnapshot(first, "DgA", igViews(500), "counted", 100))
	insertIGSnapshots(t, repo, igSnapshot(second, "DgA", nil, "not_found", 200))

	got := igStatesByCode(t, repo, IGAllRuns)["DgA"]

	if got.Latest.Status != "not_found" || got.CountedViews == nil || *got.CountedViews != 500 || got.CountedAt != 100 {
		t.Errorf("state = %+v, want latest not_found with 500 counted at 100", got)
	}
	if got.FirstRunID != first || got.FirstSeenAt != 100 {
		t.Errorf("first seen = run %d at %d, want run %d at 100", got.FirstRunID, got.FirstSeenAt, first)
	}
}

func TestIGTheStateAsOfARunIgnoresLaterRunsEvenInTheSameSecond(t *testing.T) {
	repo, _ := openIGRepo(t)
	first := newIGRun(t, repo, "cars", 100)
	finishIGRun(t, repo, first, 100)
	second := newIGRun(t, repo, "cars", 100)
	insertIGSnapshots(t, repo, igSnapshot(first, "DgA", igViews(500), "counted", 100))
	insertIGSnapshots(t, repo, igSnapshot(second, "DgA", igViews(900), "counted", 100), igSnapshot(second, "DgB", igViews(10), "counted", 100))

	states := igStatesByCode(t, repo, first)

	if len(states) != 1 || *states["DgA"].CountedViews != 500 {
		t.Errorf("states as of the first run = %+v, want only DgA at 500", states)
	}
	if now := igStatesByCode(t, repo, IGAllRuns); len(now) != 2 || *now["DgA"].CountedViews != 900 {
		t.Errorf("states now = %+v, want DgA at 900 and DgB", now)
	}
}

func TestIGTheNewestStateFollowsTheRunOrderNotTheClock(t *testing.T) {
	repo, _ := openIGRepo(t)
	first := newIGRun(t, repo, "cars", 200)
	finishIGRun(t, repo, first, 200)
	second := newIGRun(t, repo, "cars", 150)
	insertIGSnapshots(t, repo, igSnapshot(first, "DgA", igViews(500), "counted", 200))
	insertIGSnapshots(t, repo, igSnapshot(second, "DgA", igViews(900), "counted", 150))

	got := igStatesByCode(t, repo, IGAllRuns)["DgA"]

	if got.Latest.RunID != second || *got.CountedViews != 900 || got.FirstRunID != first {
		t.Errorf("state = %+v, want the second run's 900 as newest though its clock went back", got)
	}
}

func TestIGANeverCountedReelHasNoCountedViews(t *testing.T) {
	repo, _ := openIGRepo(t)
	run := newIGRun(t, repo, "cars", 100)
	insertIGSnapshots(t, repo, igSnapshot(run, "DgA", nil, "limit_reached", 100))

	got := igStatesByCode(t, repo, IGAllRuns)["DgA"]

	if got.CountedViews != nil || got.Latest.PK != 4042015890504787577 {
		t.Errorf("state = %+v, want no counted views and the pk read back whole", got)
	}
}

func TestIGOnlyAQueuedOrRunningRunIsActiveAndBlocksASecondOne(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	id := newIGRun(t, repo, "cars", 100)

	if got, ok, err := repo.IGActiveRunFor(ctx, "cars"); err != nil || !ok || got != id {
		t.Fatalf("active = %d %v %v, want %d", got, ok, err, id)
	}
	if _, created, err := repo.IGCreateRun(ctx, "cars", 150); err != nil || created {
		t.Fatalf("second IGCreateRun created = %v, err = %v; want refused", created, err)
	}
	finishIGRun(t, repo, id, 200)
	if _, ok, _ := repo.IGActiveRunFor(ctx, "cars"); ok {
		t.Error("a finished run is still active")
	}
	run, _, _ := repo.IGGetRun(ctx, id)
	if run.Status != "succeeded" || run.FinishedAt != 200 || run.StopReason != "" {
		t.Errorf("run = %+v", run)
	}
}

func TestIGFinishingARunStoresItsSnapshotsAndItsEndTogether(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	id := newIGRun(t, repo, "cars", 100)

	err := repo.IGFinishRunWithSnapshots(ctx, id, IGRunEnd{Status: "stopped", StopReason: "rate_limited", RequestsSent: 7, FinishedAt: 300},
		[]IGSnapshotRow{igSnapshot(id, "DgA", igViews(42), "counted", 300), igSnapshot(id, "DgB", nil, "blocked", 300)})
	if err != nil {
		t.Fatal(err)
	}

	run, _, _ := repo.IGGetRun(ctx, id)
	if run.Status != "stopped" || run.StopReason != "rate_limited" || run.RequestsSent != 7 || run.FinishedAt != 300 {
		t.Errorf("run = %+v", run)
	}
	snaps, err := repo.IGSnapshotsOfRun(ctx, id)
	if err != nil || len(snaps) != 2 || snaps[1].PlayCount != nil {
		t.Errorf("snapshots = %+v, err %v; want two, the blocked one with no views", snaps, err)
	}
}

func TestIGASnapshotOfAnUnknownRunIsRefused(t *testing.T) {
	repo, _ := openIGRepo(t)

	err := repo.IGInsertSnapshots(context.Background(), []IGSnapshotRow{igSnapshot(999, "DgA", igViews(1), "counted", 100)})

	if err == nil {
		t.Error("a snapshot of run 999 was stored; foreign keys are off")
	}
}

func TestIGRequestCountSinceSkipsOlderRowsAndANoResponseRowHasNoStatus(t *testing.T) {
	repo, db := openIGRepo(t)
	ctx := context.Background()
	for _, e := range []IGRequestLogEntry{
		{Endpoint: "search", Status: 200, Outcome: "ok", CreatedAt: 100},
		{Endpoint: "profile_reels", Status: 200, Outcome: "ok", CreatedAt: 200},
		{Endpoint: "search", Outcome: "network_error", CreatedAt: 300},
	} {
		if err := repo.IGInsertRequestLog(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	n, err := repo.IGCountRequestsSince(ctx, 200)
	if err != nil || n != 2 {
		t.Errorf("count = %d, err %v; want 2", n, err)
	}
	var status sql.NullInt64
	if err := db.QueryRow(`SELECT status FROM ig_request_log WHERE created_at = 300`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status.Valid {
		t.Errorf("status = %d, want NULL", status.Int64)
	}
}

func TestIGArchivedApifyInstagramRowsAreNotShownAndInstagramReadsTheNewTables(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	old, err := repo.CreateRun(ctx, domain.RunOptions{Hashtag: "cars", Platforms: []domain.Platform{domain.PlatformFacebook, domain.PlatformTikTok}, Limit: 10, Mode: domain.ModeMock})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveVideosAndSnapshots(ctx, old.ID, "cars", []domain.NormalizedVideo{
		{Platform: domain.PlatformInstagram, VideoID: "apify_ig", Hashtag: "cars", Permalink: "https://www.instagram.com/reel/apify_ig/", ViewsCount: igViews(9999)},
		{Platform: domain.PlatformFacebook, VideoID: "fb_1", Hashtag: "cars", Permalink: "https://www.facebook.com/reel/fb_1/", ViewsCount: igViews(500)},
		{Platform: domain.PlatformTikTok, VideoID: "tt_1", Hashtag: "cars", Permalink: "https://www.tiktok.com/video/tt_1", ViewsCount: igViews(300)},
	}); err != nil {
		t.Fatal(err)
	}
	run := newIGRun(t, repo, "cars", 100)
	insertIGSnapshots(t, repo, igSnapshot(run, "DgA", igViews(700), "counted", 100), igSnapshot(run, "DgB", nil, "views_hidden", 100))
	finishIGRun(t, repo, run, 100)

	all, err := repo.GetHashtagSummary(ctx, "cars")
	if err != nil || all.GrandTotalViews != 300 || all.TotalVideos != 1 {
		t.Errorf("all-platform summary = %+v, err %v; want only the TikTok video, not the archived Instagram or Facebook ones", all, err)
	}
	videos, _ := repo.ListHashtagVideos(ctx, "cars", domain.VideoQueryOptions{})
	if len(videos) != 1 || videos[0].VideoID != "tt_1" {
		t.Errorf("all-platform videos = %+v, want tt_1 only", videos)
	}

	ig, err := repo.GetHashtagSummaryByPlatform(ctx, "cars", domain.PlatformInstagram)
	if err != nil || ig.GrandTotalViews != 700 || ig.TotalVideos != 2 || ig.VideosMissingViews != 1 || ig.Disclaimer != IGSummaryDisclaimer {
		t.Errorf("instagram summary = %+v, err %v; want 700 from DgA, DgB left out", ig, err)
	}
	igVideos, _ := repo.ListHashtagVideos(ctx, "cars", domain.VideoQueryOptions{Platform: "instagram", Sort: "views_desc"})
	if len(igVideos) != 2 || igVideos[0].VideoID != "DgA" || igVideos[1].ViewsCount != nil || igVideos[1].ViewsSource != "views_hidden" {
		t.Errorf("instagram videos = %+v, want DgA then DgB with no views", igVideos)
	}
	tracked, _ := repo.ListTrackedHashtagsByPlatform(ctx, domain.PlatformInstagram)
	if len(tracked) != 1 || tracked[0].InstagramViews != 700 || tracked[0].TotalVideos != 2 || tracked[0].LastRunStatus != "succeeded" {
		t.Errorf("instagram tracked = %+v, want #cars with 700", tracked)
	}
}
