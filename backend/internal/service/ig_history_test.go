package service_test

import (
	"context"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

var wib = time.FixedZone("WIB", 7*60*60)

func at(day, hour int) int64 {
	return time.Date(2026, time.December, day, hour, 0, 0, 0, wib).Unix()
}

type seenReel struct {
	code  string
	views *int64
}

func counted(code string, views int64) seenReel { return seenReel{code: code, views: &views} }
func notFound(code string) seenReel             { return seenReel{code: code} }

func seedRun(t *testing.T, db *store.Repository, hashtag string, status igdomain.RunStatus, finishedAt int64, reels ...seenReel) int64 {
	t.Helper()
	ctx := context.Background()
	id, _, err := db.IGCreateRun(ctx, hashtag, false, finishedAt-60)
	if err != nil {
		t.Fatal(err)
	}
	snapshots := make([]store.IGSnapshotRow, len(reels))
	for i, r := range reels {
		status := string(igdomain.ReelCounted)
		if r.views == nil {
			status = string(igdomain.ReelNotFound)
		}
		snapshots[i] = store.IGSnapshotRow{
			RunID: id, Hashtag: hashtag, Code: r.code, PK: uint64(i + 1), OwnerID: "1", OwnerUsername: "owner_" + r.code,
			Caption: "#" + hashtag, TakenAt: at(1, 0), PlayCount: r.views, Status: status, Source: string(igdomain.SourceSearch),
			CreatedAt: finishedAt,
		}
	}
	if err := db.IGInsertSnapshots(ctx, snapshots); err != nil {
		t.Fatal(err)
	}
	end := store.IGRunEnd{Status: string(status), FinishedAt: finishedAt}
	if status == igdomain.RunStopped {
		end.StopReason = string(igdomain.StopCancelled)
	}
	if err := db.IGFinishRun(ctx, id, end); err != nil {
		t.Fatal(err)
	}
	return id
}

func seedThreeRuns(t *testing.T, db *store.Repository) (first, stopped, last int64) {
	t.Helper()
	first = seedRun(t, db, tag, igdomain.RunSucceeded, at(1, 10), counted("A", 100), counted("B", 50))
	stopped = seedRun(t, db, tag, igdomain.RunStopped, at(2, 10), counted("A", 150))
	last = seedRun(t, db, tag, igdomain.RunSucceeded, at(5, 10), counted("B", 80), counted("C", 20))
	return first, stopped, last
}

func history(t *testing.T, db *store.Repository) service.IGHashtagHistory {
	t.Helper()
	h, err := service.GetIGHashtagHistory(context.Background(), db, "#"+tag)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func value(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestHistoryListsRunsNewestFirstWithTheAccumulatedTotalAfterEachSucceededRun(t *testing.T) {
	db := openMigrated(t)
	first, stopped, last := seedThreeRuns(t, db)
	seedRun(t, db, "other", igdomain.RunSucceeded, at(3, 10), counted("Z", 999))

	h := history(t, db)

	if len(h.Runs) != 3 || h.Runs[0].Run.ID != last || h.Runs[1].Run.ID != stopped || h.Runs[2].Run.ID != first {
		t.Fatalf("runs = %+v, want %d, %d, %d of #%s only", h.Runs, last, stopped, first, tag)
	}
	newest, partial, oldest := h.Runs[0], h.Runs[1], h.Runs[2]
	if value(newest.TotalAfter) != int64(150+80+20) || value(newest.Gain) != int64(100) || newest.ReelsAfter != 3 {
		t.Errorf("last run total %v gain %v reels %d, want 250, +100 and 3: A keeps 150 from the stopped run",
			value(newest.TotalAfter), value(newest.Gain), newest.ReelsAfter)
	}
	if newest.New != 1 || newest.Refreshed != 1 || newest.Counted != 2 || newest.ViewsRead != 100 {
		t.Errorf("last run = %+v, want C new, B refreshed, 100 views read", newest)
	}
	if value(oldest.TotalAfter) != int64(150) || oldest.Gain != nil || oldest.New != 2 {
		t.Errorf("first run total %v gain %v new %d, want 150, no gain and 2 new", value(oldest.TotalAfter), value(oldest.Gain), oldest.New)
	}
	if partial.TotalAfter != nil || partial.Counted != 1 || partial.ViewsRead != 150 {
		t.Errorf("stopped run = %+v, want what it read and no total", partial)
	}
}

func TestAFailedRunIsListedWithNothingRead(t *testing.T) {
	db := openMigrated(t)
	ctx := context.Background()
	id, _, err := db.IGCreateRun(ctx, tag, false, at(1, 9))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.IGFinishRun(ctx, id, store.IGRunEnd{Status: string(igdomain.RunFailed), ErrorMessage: "x", FinishedAt: at(1, 10)}); err != nil {
		t.Fatal(err)
	}

	h := history(t, db)

	if len(h.Runs) != 1 || h.Runs[0].Found != 0 || h.Runs[0].TotalAfter != nil {
		t.Errorf("runs = %+v, want the failed run with nothing read and no total", h.Runs)
	}
}

func TestAHashtagWithNoRunHasAnEmptyHistory(t *testing.T) {
	if h := history(t, openMigrated(t)); len(h.Runs) != 0 {
		t.Errorf("runs = %+v, want none", h.Runs)
	}
}
