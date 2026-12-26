package service_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

type heldFBSearches struct {
	*facebook.FixtureProvider
	mu      sync.Mutex
	running int
	most    int
	arrived chan string
	release chan struct{}
	blockOn string
	block   chan struct{}
}

func (h *heldFBSearches) SearchVideos(ctx context.Context, tag, cursor string) (facebook.SearchPage, error) {
	h.mu.Lock()
	h.running++
	h.most = max(h.most, h.running)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.running--
		h.mu.Unlock()
	}()
	h.arrived <- tag
	if tag == h.blockOn {
		select {
		case <-h.block:
		case <-ctx.Done():
			return facebook.SearchPage{}, context.Cause(ctx)
		}
		return facebook.SearchPage{}, &facebook.BlockedError{Endpoint: facebook.EndpointSearch, Reason: igdomain.StopRateLimited}
	}
	select {
	case <-h.release:
	case <-ctx.Done():
		return facebook.SearchPage{}, context.Cause(ctx)
	case <-time.After(5 * time.Second):
		return facebook.SearchPage{}, errors.New("never released")
	}
	return h.FixtureProvider.SearchVideos(ctx, tag, cursor)
}

func heldFBWorld(t *testing.T, tags []string) (*fbWorld, *heldFBSearches) {
	w := newFBWorld(t)
	p := facebook.NewFixtureProvider(os.DirFS("../facebook/testdata"))
	for _, tg := range tags {
		p.ServeBody(facebook.EndpointSearch, facebook.SearchKey(tg, ""), fbSearchBodyTagged(t, tg, fbFound{"101", fbAlice}))
	}
	p.ServeBody(facebook.EndpointReelsSection, facebook.ReelsKey(fbAlice.ID, ""), fbTabBody(t, fbOnTab{"101", "1K"}))
	h := &heldFBSearches{FixtureProvider: p, arrived: make(chan string, len(tags)), release: make(chan struct{}), block: make(chan struct{})}
	return w, h
}

func fbSearchBodyTagged(t *testing.T, tag string, items ...fbFound) []byte {
	t.Helper()
	edges := make([]any, len(items))
	for i, it := range items {
		edges[i] = map[string]any{"rendering_strategy": map[string]any{"view_model": map[string]any{"story": map[string]any{
			"post_id": "p" + it.id, "creation_time": 1796000000, "permalink_url": "https://www.facebook.com/reel/" + it.id,
			"actors":         []any{map[string]any{"id": it.owner.ID, "name": it.owner.Name}},
			"attachments":    []any{map[string]any{"media": map[string]any{"__typename": "Video", "id": it.id}}},
			"comet_sections": map[string]any{"content": map[string]any{"story": map[string]any{"message": map[string]any{"text": "#" + tag}}}},
		}}}}
	}
	return fbJSON(t, map[string]any{"data": map[string]any{"serpResponse": map[string]any{"results": map[string]any{
		"edges": edges, "page_info": map[string]any{"has_next_page": false, "end_cursor": ""},
	}}}})
}

func fbLoop(t *testing.T, runner *service.FBRunner) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Loop(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func TestFBAtMostThreeRunsRunAtOnceAndTheFourthWaitsItsTurn(t *testing.T) {
	tags := []string{"cars", "bikes", "boats", "trains"}
	w, h := heldFBWorld(t, tags)
	ids := make([]int64, len(tags))
	for i, tg := range tags {
		ids[i] = w.start(tg)
	}
	fbLoop(t, service.NewFBRunner(w.repo, func() service.FBRunProvider { return h }, fbLimits))

	for range 3 {
		<-h.arrived
	}
	time.Sleep(100 * time.Millisecond)
	if d := w.detail(ids[3]); d.Run.Status != igdomain.RunQueued || d.Run.QueuePosition != 1 {
		t.Fatalf("fourth run = %+v, want it queued first in line while three run", d.Run)
	}
	close(h.release)
	waitFor(t, "every run to finish", func() bool {
		for _, id := range ids {
			if !finished(w.detail(id).Run.Status) {
				return false
			}
		}
		return true
	})

	for i, id := range ids {
		if d := w.detail(id); d.Run.Status != igdomain.RunSucceeded {
			t.Errorf("%s run = %+v, want succeeded", tags[i], d.Run)
		}
	}
	if h.most != 3 {
		t.Errorf("most runs searching at once = %d, want 3", h.most)
	}
}

func TestFBABlockInOneRunStopsTheRunningAndTheQueuedRunsWithTheSameReason(t *testing.T) {
	tags := []string{"cars", "bikes", "boats", "trains"}
	w, h := heldFBWorld(t, tags)
	h.blockOn = "cars"
	ids := make([]int64, len(tags))
	for i, tg := range tags {
		ids[i] = w.start(tg)
	}
	fbLoop(t, service.NewFBRunner(w.repo, func() service.FBRunProvider { return h }, fbLimits))

	for range 3 {
		<-h.arrived
	}
	close(h.block)
	waitFor(t, "every run to end", func() bool {
		for _, id := range ids {
			if !finished(w.detail(id).Run.Status) {
				return false
			}
		}
		return true
	})

	for i, id := range ids {
		d := w.detail(id)
		if d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopRateLimited {
			t.Errorf("%s run = %+v, want stopped as rate_limited", tags[i], d.Run)
		}
	}
	select {
	case tg := <-h.arrived:
		t.Errorf("%s searched after the block", tg)
	default:
	}
}

func TestFBARunWhoseResultCannotBeStoredEndsAsFailedAndFreesItsHashtag(t *testing.T) {
	sqlDB, err := store.OpenSQLite(filepath.Join(t.TempDir(), "fb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if _, err := sqlDB.Exec(`CREATE TRIGGER no_snapshots BEFORE INSERT ON fb_reel_snapshot BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	w := &fbWorld{t: t, repo: store.NewRepository(sqlDB)}
	w.runner = service.NewFBRunner(w.repo, func() service.FBRunProvider { return w.p }, fbLimits)
	w.facebook(fbSearchBody(t, "", fbFound{"101", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"101", "1K"})})
	id := w.start(fbTag)

	w.runNext()

	d := w.detail(id)
	if d.Run.Status != igdomain.RunFailed || d.Run.ErrorMessage == "" || d.Run.FinishedAt == 0 {
		t.Errorf("run = %+v, want failed with a message, not left running", d.Run)
	}
	if _, err := service.StartFBRun(context.Background(), w.repo, fbTag, time.Now()); err != nil {
		t.Errorf("starting the hashtag again: %v, want it free", err)
	}
}

type fbSnap struct {
	id     string
	status igdomain.ReelStatus
	source igdomain.SnapshotSource
}

func seedFBSnapshots(t *testing.T, db *store.Repository, finishedAt int64, snaps ...fbSnap) int64 {
	t.Helper()
	ctx := context.Background()
	id, _, err := db.FBCreateRun(ctx, fbTag, finishedAt-60)
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]store.FBSnapshotRow, len(snaps))
	for i, s := range snaps {
		var views *int64
		if s.status == igdomain.ReelCounted {
			v := int64(100)
			views = &v
		}
		rows[i] = store.FBSnapshotRow{
			RunID: id, Hashtag: fbTag, VideoID: s.id, OwnerID: "1", OwnerName: "owner", Caption: "#" + fbTag,
			PostedAt: at(1, 0), PlayCount: views, Status: string(s.status), Source: string(s.source), CreatedAt: finishedAt,
		}
	}
	if err := db.FBFinishRunWithSnapshots(ctx, id, store.FBRunEnd{Status: string(igdomain.RunSucceeded), FinishedAt: finishedAt}, rows); err != nil {
		t.Fatal(err)
	}
	return id
}

func fbHistory(t *testing.T, db *store.Repository) service.FBHashtagHistory {
	t.Helper()
	h, err := service.GetFBHashtagHistory(context.Background(), db, "#"+fbTag)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestFBOnlyReelsWhoseViewsWereReadCountAsRefreshedAndOnlySearchFindsCount(t *testing.T) {
	db := openMigrated(t)
	seedFBSnapshots(t, db, at(1, 10),
		fbSnap{"1", igdomain.ReelCounted, igdomain.SourceSearch},
		fbSnap{"2", igdomain.ReelCounted, igdomain.SourceSearch},
		fbSnap{"4", igdomain.ReelCounted, igdomain.SourceSearch})
	second := seedFBSnapshots(t, db, at(2, 10),
		fbSnap{"1", igdomain.ReelBlocked, igdomain.SourceRefresh},
		fbSnap{"2", igdomain.ReelCounted, igdomain.SourceRefresh},
		fbSnap{"4", igdomain.ReelCancelled, igdomain.SourceSearch},
		fbSnap{"3", igdomain.ReelCounted, igdomain.SourceSearch})

	h := fbHistory(t, db).Runs[0]
	if h.Run.ID != second || h.Found != 2 || h.New != 1 || h.Refreshed != 1 {
		t.Errorf("second run in history: found %d, new %d, refreshed %d; want 2 found by search, 1 new, 1 refreshed", h.Found, h.New, h.Refreshed)
	}

	d, err := service.GetFBRun(context.Background(), db, second)
	if err != nil {
		t.Fatal(err)
	}
	if d.Gathered.New != 1 || d.Gathered.Refreshed != 1 {
		t.Errorf("second run gathered = %+v, want 1 new and 1 refreshed", d.Gathered)
	}
}

func TestFBTwoRunsFinishedInTheSameSecondKeepTheirOwnTotals(t *testing.T) {
	db := openMigrated(t)
	first := seedFBRun(t, db, igdomain.RunSucceeded, at(1, 10), counted("1", 100))
	second := seedFBRun(t, db, igdomain.RunSucceeded, at(1, 10), counted("1", 150), counted("2", 50))

	totals := map[int64]any{}
	gains := map[int64]any{}
	for _, h := range fbHistory(t, db).Runs {
		totals[h.Run.ID], gains[h.Run.ID] = value(h.TotalAfter), value(h.Gain)
	}
	if totals[first] != int64(100) || totals[second] != int64(200) || gains[second] != int64(100) {
		t.Errorf("totals = %v, gains = %v; want 100 after the first run, 200 (+100) after the second", totals, gains)
	}

	d, err := service.GetFBRun(context.Background(), db, first)
	if err != nil {
		t.Fatal(err)
	}
	if d.Total == nil || d.Total.TotalViews != 100 || d.Total.Counted != 1 {
		t.Errorf("first run's total = %+v, want 100 from its one Reel, nothing from the second run", d.Total)
	}
}

func TestFBTheRequestLogKeepsThirtyDays(t *testing.T) {
	repo := openMigrated(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	for _, age := range []time.Duration{31 * day, 30*day + time.Minute, 29 * day, time.Hour} {
		entry := store.FBRequestLogEntry{Endpoint: "search", Outcome: "ok", CreatedAt: now.Add(-age).Unix()}
		if err := repo.FBInsertRequestLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.PruneFBRequestLog(ctx, repo, now); err != nil {
		t.Fatal(err)
	}
	left, err := repo.FBCountRequestsSince(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if left != 2 {
		t.Fatalf("%d request rows left, want the 2 from the last 30 days", left)
	}
}

func TestFBAFullQueueRefusesANewRunAsTooMany(t *testing.T) {
	w := newFBWorld(t)
	for i := range store.FBMaxOpenRuns {
		w.start(fmt.Sprintf("tag%d", i))
	}

	_, err := service.StartFBRun(context.Background(), w.repo, "onemore", time.Now())

	if service.IGErrorKindOf(err) != service.IGTooMany {
		t.Errorf("err = %v (%s), want too many", err, service.IGErrorKindOf(err))
	}
}
