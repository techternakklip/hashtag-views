package store

import (
	"context"
	"database/sql"
	"testing"

	"meta-hashtag-views/internal/domain"
)

func newFBRun(t *testing.T, repo *Repository, hashtag string, at int64) int64 {
	t.Helper()
	id, created, err := repo.FBCreateRun(context.Background(), hashtag, false, at)
	if err != nil || !created {
		t.Fatalf("FBCreateRun = %d %v %v", id, created, err)
	}
	return id
}

func finishFBRun(t *testing.T, repo *Repository, id, at int64) {
	t.Helper()
	if err := repo.FBFinishRun(context.Background(), id, FBRunEnd{Status: "succeeded", FinishedAt: at}); err != nil {
		t.Fatal(err)
	}
}

func fbSnapshot(runID int64, videoID string, playCount *int64, label, status string, at int64) FBSnapshotRow {
	return FBSnapshotRow{
		RunID: runID, Hashtag: "starwars", VideoID: videoID, PostID: "p" + videoID, OwnerID: "1001", OwnerName: "Alice",
		Caption: "#starwars", PostedAt: 1790000000, Permalink: "https://www.facebook.com/reel/" + videoID,
		PlayCount: playCount, PlayCountLabel: label, Status: status, Source: "search", CreatedAt: at,
	}
}

func insertFBSnapshots(t *testing.T, repo *Repository, s ...FBSnapshotRow) {
	t.Helper()
	if err := repo.FBInsertSnapshots(context.Background(), s); err != nil {
		t.Fatal(err)
	}
}

func fbStatesByVideo(t *testing.T, repo *Repository, at int64) map[string]FBReelState {
	t.Helper()
	states, err := repo.FBReelStates(context.Background(), "starwars", at)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]FBReelState{}
	for _, s := range states {
		out[s.Latest.VideoID] = s
	}
	return out
}

func TestFBAReelKeepsItsLastCountedViewsAndLabelWhenALaterCheckFails(t *testing.T) {
	repo, _ := openIGRepo(t)
	run1 := newFBRun(t, repo, "starwars", 100)
	insertFBSnapshots(t, repo, fbSnapshot(run1, "v1", igViews(229_000), "229K", "counted", 100))
	finishFBRun(t, repo, run1, 110)
	run2 := newFBRun(t, repo, "starwars", 200)
	insertFBSnapshots(t, repo, fbSnapshot(run2, "v1", nil, "", "not_found", 200))

	st := fbStatesByVideo(t, repo, 300)["v1"]

	if st.Latest.Status != "not_found" || st.CountedViews == nil || *st.CountedViews != 229_000 || st.CountedLabel != "229K" ||
		st.CountedAt != 100 || st.FirstRunID != run1 || st.FirstSeenAt != 100 {
		t.Errorf("state = %+v", st)
	}
}

func TestFBTheStateAtATimeIgnoresLaterSnapshots(t *testing.T) {
	repo, _ := openIGRepo(t)
	run1 := newFBRun(t, repo, "starwars", 100)
	insertFBSnapshots(t, repo, fbSnapshot(run1, "v1", igViews(1_000), "1K", "counted", 100))
	finishFBRun(t, repo, run1, 110)
	run2 := newFBRun(t, repo, "starwars", 200)
	insertFBSnapshots(t, repo,
		fbSnapshot(run2, "v1", igViews(2_000), "2K", "counted", 200),
		fbSnapshot(run2, "v2", igViews(5_000), "5K", "counted", 200))

	states := fbStatesByVideo(t, repo, 150)

	if len(states) != 1 || *states["v1"].CountedViews != 1_000 {
		t.Errorf("states at 150 = %+v", states)
	}
}

func TestFBANeverCountedReelHasNoCountedViewsButKeepsItsLabel(t *testing.T) {
	repo, _ := openIGRepo(t)
	run := newFBRun(t, repo, "starwars", 100)
	insertFBSnapshots(t, repo, fbSnapshot(run, "v1", nil, "lots", "views_hidden", 100))

	st := fbStatesByVideo(t, repo, 200)["v1"]

	if st.CountedViews != nil || st.CountedLabel != "" || st.Latest.PlayCountLabel != "lots" || st.Latest.PlayCount != nil {
		t.Errorf("state = %+v", st)
	}
}

func TestFBTwoRunsWhoseSearchesOverlapGiveTheUnionWithTheLatestViews(t *testing.T) {
	repo, _ := openIGRepo(t)
	run1 := newFBRun(t, repo, "starwars", 100)
	insertFBSnapshots(t, repo,
		fbSnapshot(run1, "v1", igViews(1_000), "1K", "counted", 100),
		fbSnapshot(run1, "v2", igViews(2_000), "2K", "counted", 100))
	finishFBRun(t, repo, run1, 110)
	run2 := newFBRun(t, repo, "starwars", 200)
	insertFBSnapshots(t, repo,
		fbSnapshot(run2, "v2", igViews(3_000), "3K", "counted", 200),
		fbSnapshot(run2, "v3", igViews(4_000), "4K", "counted", 200))

	states := fbStatesByVideo(t, repo, 300)

	var total int64
	for _, st := range states {
		total += *st.CountedViews
	}
	if len(states) != 3 || total != 8_000 || states["v3"].FirstRunID != run2 {
		t.Errorf("states = %+v, total %d; want v1+v2(latest)+v3 = 8000", states, total)
	}
}

func TestFBOnlyAQueuedOrRunningRunIsActiveAndBlocksASecondOne(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	id := newFBRun(t, repo, "starwars", 100)

	if got, ok, err := repo.FBActiveRunFor(ctx, "starwars"); err != nil || !ok || got != id {
		t.Fatalf("active = %d %v %v, want %d", got, ok, err, id)
	}
	if _, created, err := repo.FBCreateRun(ctx, "starwars", false, 150); err != nil || created {
		t.Fatalf("second FBCreateRun created = %v, err = %v; want refused", created, err)
	}
	if started, err := repo.FBStartRun(ctx, id, 160); err != nil || !started {
		t.Fatalf("start = %v %v", started, err)
	}
	finishFBRun(t, repo, id, 200)
	if _, ok, _ := repo.FBActiveRunFor(ctx, "starwars"); ok {
		t.Error("a finished run is still active")
	}
	run, _, _ := repo.FBGetRun(ctx, id)
	if run.Status != "succeeded" || run.StartedAt != 160 || run.FinishedAt != 200 || run.StopReason != "" {
		t.Errorf("run = %+v", run)
	}
}

func TestFBTheRunTablesAreSeparateFromInstagram(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	newIGRun(t, repo, "starwars", 100)

	if _, ok, err := repo.FBActiveRunFor(ctx, "starwars"); err != nil || ok {
		t.Fatalf("an Instagram run is active on Facebook: %v %v", ok, err)
	}
	newFBRun(t, repo, "starwars", 100)
	if runs, _ := repo.IGListRuns(ctx, 10); len(runs) != 1 {
		t.Errorf("instagram runs = %d, want 1", len(runs))
	}
}

func TestFBStoppingAQueuedRunAndAskingARunningOneToStop(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	queued := newFBRun(t, repo, "a", 100)
	running := newFBRun(t, repo, "b", 100)
	if _, err := repo.FBStartRun(ctx, running, 110); err != nil {
		t.Fatal(err)
	}

	if ok, err := repo.FBStopQueuedRun(ctx, queued, "cancelled", 120); err != nil || !ok {
		t.Fatalf("stop queued = %v %v", ok, err)
	}
	if ok, _ := repo.FBStopQueuedRun(ctx, running, "cancelled", 120); ok {
		t.Error("a running run was stopped as if queued")
	}
	if ok, err := repo.FBRequestStop(ctx, running, 130); err != nil || !ok {
		t.Fatalf("request stop = %v %v", ok, err)
	}
	if ok, _ := repo.FBRequestStop(ctx, queued, 130); ok {
		t.Error("a stopped run took a stop request")
	}
	q, _, _ := repo.FBGetRun(ctx, queued)
	r, _, _ := repo.FBGetRun(ctx, running)
	if q.Status != "stopped" || q.StopReason != "cancelled" || q.FinishedAt != 120 || r.Status != "running" || r.StopRequestedAt != 130 {
		t.Errorf("queued = %+v\nrunning = %+v", q, r)
	}
}

func TestFBProgressIsStoredAndSearchedAtIsKeptFromTheFirstTime(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	id := newFBRun(t, repo, "starwars", 100)
	for _, p := range []FBRunProgress{
		{Step: "owners", ReelsFound: 4, SearchPages: 3, OwnersTotal: 2, At: 150, SearchedAt: 150},
		{Step: "owners", ReelsFound: 4, SearchPages: 3, OwnersTotal: 2, OwnersDone: 1, ReelsRead: 20, RequestsSent: 9, CurrentOwner: "Alice", Page: 2, At: 160, SearchedAt: 160},
	} {
		if err := repo.FBUpdateRunProgress(ctx, id, p); err != nil {
			t.Fatal(err)
		}
	}

	run, _, _ := repo.FBGetRun(ctx, id)
	if run.SearchedAt != 150 || run.ProgressAt != 160 || run.OwnersDone != 1 || run.CurrentOwner != "Alice" || run.Page != 2 || run.RequestsSent != 9 {
		t.Errorf("run = %+v", run)
	}
}

func TestFBFinishingARunStoresItsSnapshotsAndItsEndTogether(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	id := newFBRun(t, repo, "starwars", 100)

	err := repo.FBFinishRunWithSnapshots(ctx, id, FBRunEnd{Status: "stopped", StopReason: "rate_limited", RequestsSent: 7, FinishedAt: 300},
		[]FBSnapshotRow{fbSnapshot(id, "v1", igViews(42_000), "42K", "counted", 300), fbSnapshot(id, "v2", nil, "", "blocked", 300)})
	if err != nil {
		t.Fatal(err)
	}

	run, _, _ := repo.FBGetRun(ctx, id)
	if run.Status != "stopped" || run.StopReason != "rate_limited" || run.RequestsSent != 7 || run.FinishedAt != 300 {
		t.Errorf("run = %+v", run)
	}
	snaps, err := repo.FBSnapshotsOfRun(ctx, id)
	if err != nil || len(snaps) != 2 || snaps[0].PlayCountLabel != "42K" || snaps[1].PlayCount != nil || snaps[1].PlayCountLabel != "" {
		t.Errorf("snapshots = %+v, err %v", snaps, err)
	}
	if latest, ok, _ := repo.FBLatestFinishedRun(ctx, "starwars"); !ok || latest.ID != id {
		t.Errorf("latest finished = %+v %v", latest, ok)
	}
}

func TestFBASnapshotOfAnUnknownRunIsRefused(t *testing.T) {
	repo, _ := openIGRepo(t)

	err := repo.FBInsertSnapshots(context.Background(), []FBSnapshotRow{fbSnapshot(999, "v1", igViews(1), "1", "counted", 100)})

	if err == nil {
		t.Error("a snapshot of run 999 was stored; foreign keys are off")
	}
}

func TestFBARunLeftRunningByAStoppedServerBecomesFailed(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	running := newFBRun(t, repo, "a", 100)
	queued := newFBRun(t, repo, "b", 100)
	if _, err := repo.FBStartRun(ctx, running, 110); err != nil {
		t.Fatal(err)
	}

	n, err := repo.FBFailRunningRuns(ctx, "server stopped", 200)

	if err != nil || n != 1 {
		t.Fatalf("failed = %d %v", n, err)
	}
	r, _, _ := repo.FBGetRun(ctx, running)
	q, _, _ := repo.FBGetRun(ctx, queued)
	if r.Status != "failed" || r.ErrorMessage != "server stopped" || q.Status != "queued" {
		t.Errorf("running = %+v\nqueued = %+v", r, q)
	}
}

func TestFBRequestCountSinceSkipsOlderRowsAndKeepsTheMetaError(t *testing.T) {
	repo, db := openIGRepo(t)
	ctx := context.Background()
	for _, e := range []FBRequestLogEntry{
		{Endpoint: "search", Status: 200, Outcome: "ok", CreatedAt: 100},
		{Endpoint: "reels_section", Status: 200, Outcome: "blocked", MetaError: 1675004, CreatedAt: 200},
		{Endpoint: "search", Outcome: "network_error", CreatedAt: 300},
	} {
		if err := repo.FBInsertRequestLog(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	n, err := repo.FBCountRequestsSince(ctx, 200)
	if err != nil || n != 2 {
		t.Errorf("count = %d, err %v; want 2", n, err)
	}
	var status, metaError sql.NullInt64
	if err := db.QueryRow(`SELECT status, meta_error FROM fb_request_log WHERE created_at = 300`).Scan(&status, &metaError); err != nil {
		t.Fatal(err)
	}
	if status.Valid || metaError.Valid {
		t.Errorf("status %v, meta error %v; want both NULL", status, metaError)
	}
	if err := db.QueryRow(`SELECT meta_error FROM fb_request_log WHERE created_at = 200`).Scan(&metaError); err != nil || metaError.Int64 != 1675004 {
		t.Errorf("meta error = %v, err %v", metaError, err)
	}
}

func TestFBTheFacebookScreensReadTheEngineTables(t *testing.T) {
	repo, _ := openIGRepo(t)
	ctx := context.Background()
	views := func(n int64) *int64 { return &n }

	first := newFBRun(t, repo, "starwars", 100)
	insertFBSnapshots(t, repo,
		fbSnapshot(first, "a", views(229000), "229K", "counted", 110),
		fbSnapshot(first, "b", views(1500000), "1.5M", "counted", 110),
	)
	finishFBRun(t, repo, first, 120)
	second := newFBRun(t, repo, "starwars", 200)
	// "a" could not be read this time: it keeps its earlier count. "c" is new
	// and was never counted.
	insertFBSnapshots(t, repo,
		fbSnapshot(second, "a", nil, "", "limit_reached", 210),
		fbSnapshot(second, "c", nil, "", "not_found", 210),
	)
	finishFBRun(t, repo, second, 220)

	summary, err := repo.GetHashtagSummaryByPlatform(ctx, "starwars", domain.PlatformFacebook)
	if err != nil {
		t.Fatal(err)
	}
	fb := summary.Platforms[domain.PlatformFacebook]
	if summary.GrandTotalViews != 1729000 || summary.TotalVideos != 3 || summary.VideosWithViews != 2 ||
		summary.VideosMissingViews != 1 || fb.TotalViews != 1729000 || summary.Disclaimer != FBSummaryDisclaimer {
		t.Fatalf("summary = %+v", summary)
	}

	videos, err := repo.ListHashtagVideos(ctx, "starwars", domain.VideoQueryOptions{Platform: "facebook", Sort: "views_desc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(videos) != 3 || videos[0].VideoID != "b" || videos[1].VideoID != "a" || videos[2].VideoID != "c" {
		t.Fatalf("videos = %+v", videos)
	}
	a := videos[1]
	if *a.ViewsCount != 229000 || a.ViewsSource != "play_count_reduced" || a.AuthorName != "Alice" ||
		a.Permalink != "https://www.facebook.com/reel/a" || a.Platform != domain.PlatformFacebook {
		t.Errorf("a = %+v, want its earlier count kept", a)
	}
	if videos[2].ViewsCount != nil || videos[2].ViewsSource != "not_found" {
		t.Errorf("c = %+v, want no views", videos[2])
	}
	searched, err := repo.ListHashtagVideos(ctx, "starwars", domain.VideoQueryOptions{Platform: "facebook", Search: "alice"})
	if err != nil || len(searched) != 3 {
		t.Errorf("search by owner name = %d %v, want 3", len(searched), err)
	}

	tags, err := repo.ListTrackedHashtagsByPlatform(ctx, domain.PlatformFacebook)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0].Hashtag != "starwars" || tags[0].GrandTotalViews != 1729000 ||
		tags[0].FacebookViews != 1729000 || tags[0].TotalVideos != 3 || tags[0].VideosMissingViews != 1 ||
		tags[0].LastRunStatus != "succeeded" {
		t.Fatalf("tags = %+v", tags)
	}
	if ig, err := repo.ListTrackedHashtagsByPlatform(ctx, domain.PlatformInstagram); err != nil || len(ig) != 0 {
		t.Errorf("instagram tags = %+v %v, want none", ig, err)
	}
}
