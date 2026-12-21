package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"meta-hashtag-views/internal/domain"
)

func openTestRepo(t *testing.T) *Repository {
	t.Helper()
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewRepository(db)
}

func TestAnExportGetsEveryInstagramReelNotTheFirst2000(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	id, _, err := repo.IGCreateRun(ctx, "big", 100)
	if err != nil {
		t.Fatal(err)
	}
	snapshots := make([]IGSnapshotRow, 2001)
	for i := range snapshots {
		views := int64(i)
		snapshots[i] = IGSnapshotRow{RunID: id, Hashtag: "big", Code: fmt.Sprintf("C%05d", i), PK: uint64(i + 1), OwnerID: "1",
			OwnerUsername: "o", Caption: "#big", TakenAt: 1, PlayCount: &views, Status: "counted", Source: "search", CreatedAt: 200}
	}
	if err := repo.IGFinishRunWithSnapshots(ctx, id, IGRunEnd{Status: "succeeded", FinishedAt: 200}, snapshots); err != nil {
		t.Fatal(err)
	}

	all, err := repo.ListHashtagVideos(ctx, "big", domain.VideoQueryOptions{Platform: "instagram", Sort: "views_desc", All: true})
	if err != nil {
		t.Fatal(err)
	}
	page, err := repo.ListHashtagVideos(ctx, "big", domain.VideoQueryOptions{Platform: "instagram", Sort: "views_desc", Limit: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2001 || len(page) != 2000 {
		t.Errorf("export = %d rows, a page of 2000 = %d; want every one of the 2001 Reels in the export", len(all), len(page))
	}
}

func TestAnExportGetsEverySharedPlatformVideoNotTheFirst2000(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	run, err := repo.CreateRun(ctx, domain.RunOptions{Hashtag: "big", Platforms: []domain.Platform{domain.PlatformFacebook}, Limit: 10, Mode: domain.ModeMock})
	if err != nil {
		t.Fatal(err)
	}
	videos := make([]domain.NormalizedVideo, 2001)
	for i := range videos {
		views := int64(i)
		videos[i] = domain.NormalizedVideo{Platform: domain.PlatformFacebook, VideoID: fmt.Sprintf("fb_%d", i), Hashtag: "big",
			Permalink: fmt.Sprintf("https://www.facebook.com/reel/%d/", i), MediaType: "video", ViewsCount: &views, ViewsSource: "mock"}
	}
	if err := repo.SaveVideosAndSnapshots(ctx, run.ID, "big", videos); err != nil {
		t.Fatal(err)
	}

	all, err := repo.ListHashtagVideos(ctx, "big", domain.VideoQueryOptions{Platform: "facebook", Sort: "views_desc", All: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2001 {
		t.Errorf("export = %d rows, want all 2001", len(all))
	}
}

func TestOldApifyInstagramOnlyRunsAreLeftOutOfTheAllPlatformsViews(t *testing.T) {
	repo := openTestRepo(t)
	ctx := context.Background()
	for _, p := range []domain.Platform{domain.PlatformInstagram, domain.PlatformInstagram, domain.PlatformFacebook} {
		tag := "oldig"
		if p == domain.PlatformFacebook {
			tag = "fbtag"
		}
		run, err := repo.CreateRun(ctx, domain.RunOptions{Hashtag: tag, Platforms: []domain.Platform{p}, Limit: 10, Mode: domain.ModeMock})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.FinalizeRun(ctx, run.ID, RunCompletionUpdate{Status: domain.StatusCompleted}); err != nil {
			t.Fatal(err)
		}
	}

	tags, err := repo.ListTrackedHashtags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range tags {
		if tg.Hashtag == "oldig" {
			t.Errorf("tracked hashtags = %+v, want the old Instagram-only runs left out", tags)
		}
	}
	if n, err := repo.CountSuccessfulRuns(ctx, "oldig"); err != nil || n != 0 {
		t.Errorf("successful runs of oldig = %d, %v; want 0", n, err)
	}
}
