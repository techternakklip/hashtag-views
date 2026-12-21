package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"meta-hashtag-views/internal/domain"
)

func int64Ptr(v int64) *int64 { return &v }

func TestRepositoryDeduplicationAndDelta(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	repo := NewRepository(db)
	ctx := context.Background()

	run1, err := repo.CreateRun(ctx, domain.RunOptions{
		Hashtag:   "gta",
		Platforms: []domain.Platform{domain.PlatformTikTok},
		Limit:     10,
		Mode:      domain.ModeMock,
	})
	if err != nil {
		t.Fatalf("CreateRun 1 failed: %v", err)
	}

	batch1 := []domain.NormalizedVideo{
		{
			Platform:    domain.PlatformTikTok,
			VideoID:     "tt_10",
			Hashtag:     "gta",
			Permalink:   "https://www.tiktok.com/video/tt_10/",
			AuthorName:  "gamer1",
			Caption:     "First GTA clip #gta",
			MediaType:   "reel",
			PublishedAt: "2026-11-18T10:00:00Z",
			ViewsCount:  int64Ptr(1000),
			ViewsSource: "videoPlayCount",
			LikesCount:  int64Ptr(50),
		},
		{
			Platform:    domain.PlatformTikTok,
			VideoID:     "tt_1",
			Hashtag:     "gta",
			Permalink:   "https://www.tiktok.com/video/tt_1/",
			AuthorName:  "TT Gamer",
			Caption:     "TikTok clip #gta",
			MediaType:   "reel",
			PublishedAt: "2026-11-18T11:00:00Z",
			ViewsCount:  int64Ptr(500),
			ViewsSource: "playCount",
		},
		{
			Platform:    domain.PlatformTikTok,
			VideoID:     "tt_2",
			Hashtag:     "gta",
			Permalink:   "https://www.tiktok.com/video/tt_2",
			AuthorName:  "TT Page",
			Caption:     "Feed video without public views #gta",
			MediaType:   "video",
			PublishedAt: "2026-11-18T12:00:00Z",
			ViewsCount:  nil,
			ViewsSource: "unavailable",
		},
	}

	if err := repo.SaveVideosAndSnapshots(ctx, run1.ID, "gta", batch1); err != nil {
		t.Fatalf("SaveVideosAndSnapshots 1 failed: %v", err)
	}
	if err := repo.FinalizeRun(ctx, run1.ID, RunCompletionUpdate{
		Status:             domain.StatusCompleted,
		RawItemsCount:      4,
		VideoItemsCount:    3,
		MissingViewsCount:  1,
		TotalViewsSnapshot: 1500,
	}); err != nil {
		t.Fatalf("FinalizeRun 1 failed: %v", err)
	}

	sum1, err := repo.GetHashtagSummary(ctx, "gta")
	if err != nil {
		t.Fatalf("GetHashtagSummary 1 failed: %v", err)
	}
	if sum1.GrandTotalViews != 1500 || sum1.TotalVideos != 3 || sum1.VideosMissingViews != 1 {
		t.Fatalf("unexpected summary 1: %+v", sum1)
	}
	if sum1.DeltaViews != nil {
		t.Fatalf("expected nil delta on first run, got %d", *sum1.DeltaViews)
	}

	run2, err := repo.CreateRun(ctx, domain.RunOptions{
		Hashtag:   "gta",
		Platforms: []domain.Platform{domain.PlatformTikTok},
		Limit:     10,
		Mode:      domain.ModeMock,
	})
	if err != nil {
		t.Fatalf("CreateRun 2 failed: %v", err)
	}

	batch2 := []domain.NormalizedVideo{
		{
			Platform:    domain.PlatformTikTok,
			VideoID:     "tt_10",
			Hashtag:     "gta",
			Permalink:   "https://www.tiktok.com/video/tt_10/",
			AuthorName:  "gamer1",
			Caption:     "First GTA clip #gta",
			MediaType:   "reel",
			PublishedAt: "2026-11-18T10:00:00Z",
			ViewsCount:  int64Ptr(1400),
			ViewsSource: "videoPlayCount",
		},
		{
			Platform:    domain.PlatformTikTok,
			VideoID:     "tt_11",
			Hashtag:     "gta",
			Permalink:   "https://www.tiktok.com/video/tt_11/",
			AuthorName:  "gamer2",
			Caption:     "Second GTA clip #gta",
			MediaType:   "reel",
			PublishedAt: "2026-11-19T09:00:00Z",
			ViewsCount:  int64Ptr(600),
			ViewsSource: "videoPlayCount",
		},
		{
			Platform:    domain.PlatformTikTok,
			VideoID:     "tt_1",
			Hashtag:     "gta",
			Permalink:   "https://www.tiktok.com/video/tt_1/",
			AuthorName:  "TT Gamer",
			Caption:     "TikTok clip #gta",
			MediaType:   "reel",
			PublishedAt: "2026-11-18T11:00:00Z",
			ViewsCount:  int64Ptr(500),
			ViewsSource: "playCount",
		},
	}

	if err := repo.SaveVideosAndSnapshots(ctx, run2.ID, "gta", batch2); err != nil {
		t.Fatalf("SaveVideosAndSnapshots 2 failed: %v", err)
	}
	if err := repo.FinalizeRun(ctx, run2.ID, RunCompletionUpdate{
		Status:             domain.StatusCompleted,
		RawItemsCount:      3,
		VideoItemsCount:    3,
		MissingViewsCount:  0,
		TotalViewsSnapshot: 2500,
	}); err != nil {
		t.Fatalf("FinalizeRun 2 failed: %v", err)
	}

	sum2, err := repo.GetHashtagSummary(ctx, "gta")
	if err != nil {
		t.Fatalf("GetHashtagSummary 2 failed: %v", err)
	}
	if sum2.GrandTotalViews != 2500 {
		t.Fatalf("got GrandTotalViews=%d, want 2500 (deduplicated)", sum2.GrandTotalViews)
	}
	if sum2.TotalVideos != 4 {
		t.Fatalf("got TotalVideos=%d, want 4", sum2.TotalVideos)
	}
	if sum2.DeltaViews == nil || *sum2.DeltaViews != 1000 {
		t.Fatalf("got DeltaViews=%v, want 1000", sum2.DeltaViews)
	}
	if sum2.DeltaVideos == nil || *sum2.DeltaVideos != 1 {
		t.Fatalf("got DeltaVideos=%v, want 1", sum2.DeltaVideos)
	}

	ttStats := sum2.Platforms[domain.PlatformTikTok]
	if ttStats.TotalViews != 2500 || ttStats.TotalVideos != 4 {
		t.Fatalf("unexpected TikTok breakdown: %+v", ttStats)
	}

	videos, err := repo.ListHashtagVideos(ctx, "gta", domain.VideoQueryOptions{
		Sort: "views_desc",
	})
	if err != nil {
		t.Fatalf("ListHashtagVideos failed: %v", err)
	}
	if len(videos) != 4 || videos[0].VideoID != "tt_10" || videos[3].ViewsCount != nil {
		t.Fatalf("unexpected videos ordering: %+v", videos)
	}

	tracked, err := repo.ListTrackedHashtags(ctx)
	if err != nil {
		t.Fatalf("ListTrackedHashtags failed: %v", err)
	}
	if len(tracked) != 1 || tracked[0].GrandTotalViews != 2500 || tracked[0].TotalVideos != 4 {
		t.Fatalf("unexpected tracked hashtags: %+v", tracked)
	}
}

func TestArchivedFacebookRowsAreLeftOutOfTheAllPlatformViewLikeInstagram(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepository(db)
	ctx := context.Background()

	saveTag := func(tag string, platforms []domain.Platform, videos ...domain.NormalizedVideo) {
		t.Helper()
		run, err := repo.CreateRun(ctx, domain.RunOptions{Hashtag: tag, Platforms: platforms, Limit: 10, Mode: domain.ModeMock})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveVideosAndSnapshots(ctx, run.ID, tag, videos); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinalizeRun(ctx, run.ID, RunCompletionUpdate{Status: domain.StatusCompleted, VideoItemsCount: len(videos)}); err != nil {
			t.Fatal(err)
		}
	}
	save := func(platforms []domain.Platform, videos ...domain.NormalizedVideo) {
		t.Helper()
		saveTag("gta", platforms, videos...)
	}
	video := func(p domain.Platform, id string, views int64) domain.NormalizedVideo {
		return domain.NormalizedVideo{Platform: p, VideoID: id, Hashtag: "gta", Permalink: "https://example.com/" + id, ViewsCount: int64Ptr(views)}
	}

	save([]domain.Platform{domain.PlatformFacebook}, video(domain.PlatformFacebook, "fb_old", 9000))
	save([]domain.Platform{domain.PlatformInstagram, domain.PlatformFacebook}, video(domain.PlatformInstagram, "ig_old", 8000), video(domain.PlatformFacebook, "fb_old2", 7000))
	save([]domain.Platform{domain.PlatformFacebook, domain.PlatformTikTok}, video(domain.PlatformFacebook, "fb_mixed", 6000), video(domain.PlatformTikTok, "tt_1", 300))

	sum, err := repo.GetHashtagSummary(ctx, "gta")
	if err != nil || sum.GrandTotalViews != 300 || sum.TotalVideos != 1 || sum.Platforms[domain.PlatformFacebook].TotalViews != 0 {
		t.Errorf("all-platform summary = %+v, err %v; want only tt_1, no archived Facebook or Instagram rows", sum, err)
	}
	if len(sum.RunHistory) != 1 || sum.DeltaViews != nil {
		t.Errorf("run history = %+v, delta %v; want only the run that has TikTok, so no delta", sum.RunHistory, sum.DeltaViews)
	}
	videos, err := repo.ListHashtagVideos(ctx, "gta", domain.VideoQueryOptions{})
	if err != nil || len(videos) != 1 || videos[0].VideoID != "tt_1" {
		t.Errorf("all-platform videos = %+v, err %v; want tt_1 only", videos, err)
	}
	tracked, err := repo.ListTrackedHashtags(ctx)
	if err != nil || len(tracked) != 1 || tracked[0].GrandTotalViews != 300 || tracked[0].FacebookViews != 0 {
		t.Errorf("tracked = %+v, err %v; want #gta with 300 and no Facebook views", tracked, err)
	}
	if n, err := repo.CountSuccessfulRuns(ctx, "gta"); err != nil || n != 1 {
		t.Errorf("successful runs = %d, err %v; want 1: Facebook-only and Instagram+Facebook runs are archived", n, err)
	}

	save([]domain.Platform{domain.PlatformFacebook, domain.PlatformTikTok}, video(domain.PlatformFacebook, "fb_mixed", 6500), video(domain.PlatformTikTok, "tt_1", 400))
	sum, err = repo.GetHashtagSummary(ctx, "gta")
	if err != nil || sum.GrandTotalViews != 400 || sum.DeltaViews == nil || *sum.DeltaViews != 100 || *sum.DeltaVideos != 0 {
		t.Errorf("summary after a second TikTok run = %+v, err %v; want 400 with a delta of +100 from tt_1 only", sum, err)
	}

	smoke := video(domain.PlatformFacebook, "fb_smoke", 690000)
	smoke.Hashtag = "smokefb"
	saveTag("smokefb", []domain.Platform{domain.PlatformFacebook}, smoke)
	tracked, err = repo.ListTrackedHashtags(ctx)
	if err != nil || len(tracked) != 1 || tracked[0].Hashtag != "gta" {
		t.Errorf("tracked = %+v, err %v; want #gta only, not #smokefb that has only archived Facebook rows", tracked, err)
	}
}

func TestOpenSQLiteMigrationsAreIdempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "migrate.db")

	db1, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("first OpenSQLite failed: %v", err)
	}
	_ = db1.Close()

	db2, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("second OpenSQLite failed: %v", err)
	}
	defer db2.Close()

	var count int
	if err := db2.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = '001_init.sql'`).Scan(&count); err != nil {
		t.Fatalf("query schema_migrations failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 applied 001_init.sql record, got %d", count)
	}
	if err := db2.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = '002_aggregate_snapshots.sql'`).Scan(&count); err != nil {
		t.Fatalf("query schema_migrations 002 failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 applied 002_aggregate_snapshots.sql record, got %d", count)
	}
}

func TestAggregateSnapshotsForTikTok(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "tiktok.db")
	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	repo := NewRepository(db)
	ctx := context.Background()

	t1 := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

	snap1, err := repo.SaveAggregateSnapshot(ctx, domain.PlatformTikTok, "gta", 12450000, 150234567890, "tiktok_challenge_detail", t1)
	if err != nil {
		t.Fatalf("SaveAggregateSnapshot 1 failed: %v", err)
	}
	if snap1.ID <= 0 || snap1.TotalViews != 150234567890 {
		t.Fatalf("unexpected snap1: %+v", snap1)
	}

	sum1, err := repo.GetHashtagSummaryByPlatform(ctx, "gta", domain.PlatformTikTok)
	if err != nil {
		t.Fatalf("GetHashtagSummaryByPlatform 1 failed: %v", err)
	}
	if !sum1.IsAggregateOnly || sum1.GrandTotalViews != 150234567890 || sum1.TotalVideos != 12450000 {
		t.Fatalf("unexpected TikTok summary 1: %+v", sum1)
	}
	if sum1.DeltaViews != nil || sum1.DeltaVideos != nil {
		t.Fatalf("expected nil delta on first snapshot, got views=%v videos=%v", sum1.DeltaViews, sum1.DeltaVideos)
	}

	if _, err := repo.SaveAggregateSnapshot(ctx, domain.PlatformTikTok, "gta", 12450500, 150250000000, "tiktok_challenge_detail", t2); err != nil {
		t.Fatalf("SaveAggregateSnapshot 2 failed: %v", err)
	}

	sum2, err := repo.GetHashtagSummaryByPlatform(ctx, "gta", domain.PlatformTikTok)
	if err != nil {
		t.Fatalf("GetHashtagSummaryByPlatform 2 failed: %v", err)
	}
	if !sum2.IsAggregateOnly || sum2.GrandTotalViews != 150250000000 || sum2.TotalVideos != 12450500 {
		t.Fatalf("unexpected TikTok summary 2: %+v", sum2)
	}
	if sum2.DeltaViews == nil || *sum2.DeltaViews != 15432110 {
		t.Fatalf("got DeltaViews=%v, want 15432110", sum2.DeltaViews)
	}
	if sum2.DeltaVideos == nil || *sum2.DeltaVideos != 500 {
		t.Fatalf("got DeltaVideos=%v, want 500", sum2.DeltaVideos)
	}
	if len(sum2.RunHistory) != 2 || sum2.RunHistory[0].Mode != domain.ModeDirect {
		t.Fatalf("unexpected TikTok run history: %+v", sum2.RunHistory)
	}

	tracked, err := repo.ListTrackedHashtagsByPlatform(ctx, domain.PlatformTikTok)
	if err != nil {
		t.Fatalf("ListTrackedHashtagsByPlatform(tiktok) failed: %v", err)
	}
	if len(tracked) != 1 || tracked[0].Hashtag != "gta" || tracked[0].GrandTotalViews != 150250000000 || tracked[0].TikTokViews != 150250000000 {
		t.Fatalf("unexpected tracked TikTok hashtags: %+v", tracked)
	}
}
