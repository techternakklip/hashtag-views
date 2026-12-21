package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/fbengine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

const fbTag = "starwars"

var (
	fbAlice  = facebook.Owner{ID: "1001", Name: "Alice"}
	fbBob    = facebook.Owner{ID: "1002", Name: "Bob"}
	fbLimits = fbengine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 40, MaxProfilePages: 10, StopSearchAfterEmptyPages: 5}
)

// ---- hand-made Facebook pages ----

type fbFound struct {
	id    string
	owner facebook.Owner
}

func fbSearchBody(t *testing.T, endCursor string, items ...fbFound) []byte {
	t.Helper()
	edges := make([]any, len(items))
	for i, it := range items {
		edges[i] = map[string]any{"rendering_strategy": map[string]any{"view_model": map[string]any{"story": map[string]any{
			"post_id": "p" + it.id, "creation_time": 1796000000, "permalink_url": "https://www.facebook.com/reel/" + it.id,
			"actors":         []any{map[string]any{"id": it.owner.ID, "name": it.owner.Name}},
			"attachments":    []any{map[string]any{"media": map[string]any{"__typename": "Video", "id": it.id}}},
			"comet_sections": map[string]any{"content": map[string]any{"story": map[string]any{"message": map[string]any{"text": "Hello there #StarWars"}}}},
		}}}}
	}
	return fbJSON(t, map[string]any{"data": map[string]any{"serpResponse": map[string]any{"results": map[string]any{
		"edges": edges, "page_info": map[string]any{"has_next_page": endCursor != "", "end_cursor": endCursor},
	}}}})
}

type fbOnTab struct{ id, label string }

// fbTabBody is the first (and only) page of a Reels tab, every Reel posted at
// the same time as the search results.
func fbTabBody(t *testing.T, reels ...fbOnTab) []byte {
	t.Helper()
	edges := make([]any, len(reels))
	for i, r := range reels {
		media := map[string]any{}
		if r.label != "" {
			media["play_count_reduced"] = r.label
		}
		edges[i] = map[string]any{"profile_reel_node": map[string]any{"node": map[string]any{
			"creation_time": 1796000000, "video": map[string]any{"id": r.id}, "attachments": []any{map[string]any{"media": media}},
		}}}
	}
	return fbJSON(t, map[string]any{"data": map[string]any{"node": map[string]any{
		"section_type":    "REELS",
		"nav_collections": map[string]any{"nodes": []any{map[string]any{"id": "col"}}},
		"all_collections": map[string]any{"nodes": []any{map[string]any{"style_renderer": map[string]any{"collection": map[string]any{
			"aggregated_fb_shorts": map[string]any{"edges": edges, "page_info": map[string]any{"has_next_page": false, "end_cursor": ""}},
		}}}}},
	}}})
}

func fbJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// ---- world ----

type fbWorld struct {
	t      *testing.T
	repo   *store.Repository
	p      *facebook.FixtureProvider
	runner *service.FBRunner

	unlimitedProviders []bool
}

func newFBWorld(t *testing.T) *fbWorld {
	w := &fbWorld{t: t, repo: openMigrated(t)}
	w.p = facebook.NewFixtureProvider(os.DirFS("../facebook/testdata"))
	w.runner = service.NewFBRunner(w.repo, func(unlimited bool) service.FBRunProvider {
		w.unlimitedProviders = append(w.unlimitedProviders, unlimited)
		return w.p
	}, fbLimits)
	return w
}

// facebook serves a fresh Facebook: one search page, and the Reels tab of each owner given.
func (w *fbWorld) facebook(search []byte, tabs map[facebook.Owner][]byte) {
	w.p = facebook.NewFixtureProvider(os.DirFS("../facebook/testdata"))
	w.p.ServeBody(facebook.EndpointSearch, facebook.SearchKey(fbTag, ""), search)
	for owner, body := range tabs {
		w.p.ServeBody(facebook.EndpointReelsSection, facebook.ReelsKey(owner.ID, ""), body)
	}
}

func (w *fbWorld) start(hashtag string) int64 {
	w.t.Helper()
	id, err := service.StartFBRun(context.Background(), w.repo, hashtag, false, time.Now())
	if err != nil {
		w.t.Fatalf("start run: %v", err)
	}
	return id
}

func (w *fbWorld) runNext() {
	w.t.Helper()
	ran, err := w.runner.RunNext(context.Background())
	if err != nil || !ran {
		w.t.Fatalf("run next: ran %v, err %v", ran, err)
	}
}

func (w *fbWorld) detail(id int64) service.FBRunDetail {
	w.t.Helper()
	d, err := service.GetFBRun(context.Background(), w.repo, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

func (w *fbWorld) hashtag() service.FBHashtagOverview {
	w.t.Helper()
	o, err := service.GetFBHashtag(context.Background(), w.repo, fbTag, time.Now())
	if err != nil {
		w.t.Fatal(err)
	}
	return o
}

func (w *fbWorld) stop(id int64) bool {
	w.t.Helper()
	running, err := service.StopFBRun(context.Background(), w.repo, id, time.Now())
	if err != nil {
		w.t.Fatalf("stop run %d: %v", id, err)
	}
	return running
}

func fbReelsByID(total *service.FBHashtagTotal) map[string]service.FBTotalReel {
	out := map[string]service.FBTotalReel{}
	for _, r := range total.Reels {
		out[r.VideoID] = r
	}
	return out
}

// hooked lets a test act in the middle of a run: before an owner's Reels tab
// or a search page is read.
type hooked struct {
	*facebook.FixtureProvider
	onReels  func(ownerID, cursor string)
	onSearch func(cursor string)
}

func (h hooked) OwnerReels(ctx context.Context, ownerID, collectionID, cursor string) (facebook.ReelsPage, error) {
	if h.onReels != nil {
		h.onReels(ownerID, cursor)
	}
	return h.FixtureProvider.OwnerReels(ctx, ownerID, collectionID, cursor)
}

func (h hooked) SearchVideos(ctx context.Context, tag, cursor string) (facebook.SearchPage, error) {
	if h.onSearch != nil {
		h.onSearch(cursor)
	}
	return h.FixtureProvider.SearchVideos(ctx, tag, cursor)
}

// ---- UC1: start ----

func TestFBTheSameHashtagCannotBeQueuedTwice(t *testing.T) {
	w := newFBWorld(t)
	w.start("starwars")

	_, err := service.StartFBRun(context.Background(), w.repo, "#STARWARS", false, time.Now())

	if service.IGErrorKindOf(err) != service.IGConflict {
		t.Errorf("error = %v, want a conflict", err)
	}
}

func TestFBAHashtagThatIsNotOneIsRefused(t *testing.T) {
	_, err := service.StartFBRun(context.Background(), newFBWorld(t).repo, "star wars", false, time.Now())

	if service.IGErrorKindOf(err) != service.IGBadRequest {
		t.Errorf("error = %v, want bad request", err)
	}
}

func TestFBQueuedRunsKnowTheirPlaceInLine(t *testing.T) {
	w := newFBWorld(t)
	first, second := w.start("starwars"), w.start("mandalorian")

	list, err := service.ListFBRuns(context.Background(), w.repo)
	if err != nil {
		t.Fatal(err)
	}

	places := map[int64]int{}
	for _, r := range list {
		places[r.ID] = r.QueuePosition
	}
	if places[first] != 1 || places[second] != 2 {
		t.Errorf("places = %v, want %d first and %d second", places, first, second)
	}
}

func TestFBNothingQueuedMeansNothingRuns(t *testing.T) {
	ran, err := newFBWorld(t).runner.RunNext(context.Background())

	if ran || err != nil {
		t.Errorf("ran = %v, err = %v; want nothing", ran, err)
	}
}

func TestFBAnUnlimitedRunIsKeptAsSuchAndGetsAnUncappedProvider(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "1K"})})
	id, err := service.StartFBRun(context.Background(), w.repo, fbTag, true, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	w.runNext()

	if d := w.detail(id); !d.Run.Unlimited || d.Run.Status != igdomain.RunSucceeded {
		t.Errorf("run = %+v, want an unlimited run that succeeded", d.Run)
	}
	if !slices.Equal(w.unlimitedProviders, []bool{true}) {
		t.Errorf("providers asked = %v, want one uncapped", w.unlimitedProviders)
	}
}

// ---- UC3, UC4, UC9: counts and totals ----

func TestFBASucceededRunShowsTheRoundedTotalWithEachLabel(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}, fbFound{"v2", fbAlice}, fbFound{"v3", fbBob}),
		map[facebook.Owner][]byte{
			fbAlice: fbTabBody(t, fbOnTab{"v1", "229K"}, fbOnTab{"v2", ""}),
			fbBob:   fbTabBody(t, fbOnTab{"v3", "1.7M"}),
		})
	id := w.start(fbTag)

	w.runNext()

	d := w.detail(id)
	if d.Run.Status != igdomain.RunSucceeded || d.Total == nil || d.Total.TotalViews != 1_929_000 || d.Total.Counted != 2 ||
		d.Total.LeftOut[igdomain.ReelViewsHidden] != 1 || d.Gathered.New != 3 {
		t.Fatalf("detail = %+v, total %+v", d, d.Total)
	}
	reels := fbReelsByID(d.Total)
	if reels["v1"].Label != "229K" || reels["v3"].Label != "1.7M" || reels["v2"].Views != nil || reels["v1"].Permalink == "" {
		t.Errorf("reels = %+v", reels)
	}
	if d.Run.RequestsSent != 3 || d.Run.OwnersDone != 2 || d.Run.SearchPages != 1 {
		t.Errorf("run = %+v", d.Run)
	}
}

func TestFBTwoRunsWhoseSearchesOverlapGiveTheUnionWithTheLatestViews(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}, fbFound{"v2", fbBob}),
		map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "1K"}), fbBob: fbTabBody(t, fbOnTab{"v2", "2K"})})
	w.start(fbTag)
	w.runNext()
	w.facebook(fbSearchBody(t, "", fbFound{"v2", fbBob}, fbFound{"v3", fbBob}),
		map[facebook.Owner][]byte{fbBob: fbTabBody(t, fbOnTab{"v2", "5K"}, fbOnTab{"v3", "3K"})})
	second := w.start(fbTag)
	w.runNext()

	total := w.detail(second).Total
	if total == nil || total.TotalViews != 9_000 || len(total.Reels) != 3 {
		t.Fatalf("total = %+v, want v1 1K + v2 5K + v3 3K", total)
	}
	reels := fbReelsByID(total)
	if !reels["v3"].New || reels["v2"].New || reels["v1"].SeenThisRun {
		t.Errorf("reels = %+v", reels)
	}
}

func TestFBAKnownReelSeenOnACrawledPageIsRefreshed(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "1K"})})
	w.start(fbTag)
	w.runNext()
	w.facebook(fbSearchBody(t, "", fbFound{"v2", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "4K"}, fbOnTab{"v2", "2K"})})
	second := w.start(fbTag)
	w.runNext()

	snapshots, err := w.repo.FBSnapshotsOfRun(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{}
	for _, s := range snapshots {
		sources[s.VideoID] = s.Source
	}
	if sources["v1"] != "refresh" || sources["v2"] != "search" {
		t.Errorf("sources = %v", sources)
	}
	if d := w.detail(second); d.Total.TotalViews != 6_000 || d.Gathered.Refreshed != 1 || d.Gathered.New != 1 {
		t.Errorf("total %d, gathered %+v", d.Total.TotalViews, d.Gathered)
	}
}

func TestFBAReelCountedThenNotFoundKeepsItsViewsInTheTotal(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "7K"})})
	w.start(fbTag)
	w.runNext()
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t)})
	second := w.start(fbTag)
	w.runNext()

	reel := fbReelsByID(w.detail(second).Total)["v1"]
	if reel.Status != igdomain.ReelNotFound || reel.Views == nil || *reel.Views != 7_000 || reel.Label != "7K" {
		t.Errorf("reel = %+v, want not_found now but 7K kept", reel)
	}
	if o := w.hashtag(); o.Total.Stale != 1 || o.Total.TotalViews != 7_000 {
		t.Errorf("hashtag total = %+v", o.Total)
	}
}

// ---- UC5 and UC7: stops and failures ----

func TestFBAStoppedRunKeepsWhatItGatheredAndNeverShowsATotal(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}, fbFound{"v2", fbBob}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "3K"})})
	w.p.Fail(facebook.EndpointReelsSection, facebook.ReelsKey(fbBob.ID, ""), &facebook.BlockedError{Endpoint: facebook.EndpointReelsSection, Reason: igdomain.StopCheckpoint})
	id := w.start(fbTag)

	w.runNext()

	d := w.detail(id)
	if d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopCheckpoint || d.Total != nil {
		t.Fatalf("run = %+v, total %v; want stopped by the checkpoint, no total", d.Run, d.Total)
	}
	if d.Gathered.Counted != 1 || d.Gathered.Views != 3_000 || d.Gathered.LeftOut[igdomain.ReelBlocked] != 1 {
		t.Errorf("gathered = %+v", d.Gathered)
	}
}

func TestFBAnErrorOfOursFailsTheRunAndStoresNothing(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}), nil)
	w.p.Fail(facebook.EndpointReelsSection, facebook.ReelsKey(fbAlice.ID, ""), errors.New("bug"))
	id := w.start(fbTag)

	w.runNext()

	d := w.detail(id)
	if d.Run.Status != igdomain.RunFailed || d.Run.ErrorMessage == "" || strings.Contains(d.Run.ErrorMessage, "bug") {
		t.Errorf("run = %+v, want failed with a message of its own", d.Run)
	}
	if snapshots, _ := w.repo.FBSnapshotsOfRun(context.Background(), id); len(snapshots) != 0 {
		t.Errorf("a failed run stored %d snapshots", len(snapshots))
	}
}

func TestFBARunLeftRunningByAStoppedServerBecomesFailed(t *testing.T) {
	w := newFBWorld(t)
	id := w.start(fbTag)
	if _, err := w.repo.FBStartRun(context.Background(), id, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}

	if err := service.FailInterruptedFBRuns(context.Background(), w.repo, time.Now()); err != nil {
		t.Fatal(err)
	}

	if d := w.detail(id); d.Run.Status != igdomain.RunFailed || !strings.Contains(d.Run.ErrorMessage, "Server berhenti") {
		t.Errorf("run = %+v, want failed by the restart", d.Run)
	}
}

func TestFBStoppingAQueuedRunEndsItAtOnceWithoutARequest(t *testing.T) {
	w := newFBWorld(t)
	id := w.start(fbTag)

	running := w.stop(id)

	d := w.detail(id)
	if running || d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopCancelled || d.Run.FinishedAt == 0 {
		t.Errorf("running %v, run = %+v; want stopped as cancelled", running, d.Run)
	}
	if ran, err := w.runner.RunNext(context.Background()); ran || err != nil || w.unlimitedProviders != nil {
		t.Errorf("run next: ran %v, err %v, providers %v; want nothing run", ran, err, w.unlimitedProviders)
	}
}

func TestFBStoppingARunningRunKeepsWhatWasRead(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}, fbFound{"v2", fbBob}),
		map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "3K"}), fbBob: fbTabBody(t, fbOnTab{"v2", "9K"})})
	id := w.start(fbTag)
	var runner *service.FBRunner
	runner = service.NewFBRunner(w.repo, func(bool) service.FBRunProvider {
		return hooked{FixtureProvider: w.p, onReels: func(ownerID, _ string) {
			if ownerID == fbBob.ID && w.stop(id) {
				runner.Stop(id)
			}
		}}
	}, fbLimits)

	if ran, err := runner.RunNext(context.Background()); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	d := w.detail(id)
	if d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopCancelled || !d.Run.StopRequested {
		t.Fatalf("run = %+v, want stopped as cancelled", d.Run)
	}
	if d.Gathered.Counted != 1 || d.Gathered.Views != 3_000 || d.Gathered.LeftOut[igdomain.ReelCancelled] != 1 || d.Total != nil {
		t.Errorf("gathered = %+v, total %v", d.Gathered, d.Total)
	}
	if o := w.hashtag(); o.Total == nil || o.Total.TotalViews != 3_000 {
		t.Errorf("hashtag total = %+v, want the Reel read before the stop", o.Total)
	}
}

func TestFBAFinishedRunCannotBeStopped(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, ""), nil)
	id := w.start(fbTag)
	w.runNext()

	_, err := service.StopFBRun(context.Background(), w.repo, id, time.Now())

	if service.IGErrorKindOf(err) != service.IGConflict {
		t.Errorf("error = %v, want a conflict", err)
	}
}

func TestFBStoppingAnUnknownRunIsNotFound(t *testing.T) {
	_, err := service.StopFBRun(context.Background(), newFBWorld(t).repo, 404, time.Now())

	if service.IGErrorKindOf(err) != service.IGNotFound {
		t.Errorf("error = %v, want not found", err)
	}
}

// ---- UC6: finish search ----

func TestFBFinishingSearchGoesOnToTheOwnersWithTheReelsFoundSoFar(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "s1", fbFound{"v1", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "2K"})})
	w.p.ServeBody(facebook.EndpointSearch, facebook.SearchKey(fbTag, "s1"), fbSearchBody(t, "", fbFound{"v2", fbBob}))
	id := w.start(fbTag)
	var runner *service.FBRunner
	runner = service.NewFBRunner(w.repo, func(bool) service.FBRunProvider {
		return hooked{FixtureProvider: w.p, onSearch: func(cursor string) {
			if cursor == "s1" {
				if err := runner.FinishSearch(context.Background(), id); err != nil {
					t.Errorf("finish search: %v", err)
				}
			}
		}}
	}, fbLimits)

	if ran, err := runner.RunNext(context.Background()); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	d := w.detail(id)
	if d.Run.Status != igdomain.RunSucceeded || d.Total == nil || d.Total.TotalViews != 2_000 || len(d.Total.Reels) != 1 {
		t.Errorf("run = %+v, total %+v; want succeeded with v1 only", d.Run, d.Total)
	}
}

func TestFBFinishingSearchOutsideTheSearchStepIsAConflict(t *testing.T) {
	w := newFBWorld(t)
	id := w.start(fbTag)

	err := w.runner.FinishSearch(context.Background(), id)

	if service.IGErrorKindOf(err) != service.IGConflict {
		t.Errorf("error = %v, want a conflict for a queued run", err)
	}
}

func TestFBFinishingSearchOfAnUnknownRunIsNotFound(t *testing.T) {
	err := newFBWorld(t).runner.FinishSearch(context.Background(), 404)

	if service.IGErrorKindOf(err) != service.IGNotFound {
		t.Errorf("error = %v, want not found", err)
	}
}

// ---- one run at a time ----

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ---- progress ----

func TestFBARunningRunShowsTheOwnerBeingCrawledItsRequestsAndRecentOwners(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}, fbFound{"v2", fbBob}),
		map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "1K"}), fbBob: fbTabBody(t, fbOnTab{"v2", "1K"})})
	id := w.start(fbTag)
	var seen service.FBRun
	var events []service.FBRunEvent
	var runner *service.FBRunner
	runner = service.NewFBRunner(w.repo, func(bool) service.FBRunProvider {
		return hooked{FixtureProvider: w.p, onReels: func(ownerID, _ string) {
			if ownerID == fbBob.ID {
				seen = w.detail(id).Run
				events = runner.Events(id)
			}
		}}
	}, fbLimits)

	if ran, err := runner.RunNext(context.Background()); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	if seen.Step != "owners" || seen.CurrentOwner != "Bob" || seen.OwnersDone != 1 || seen.OwnersTotal != 2 ||
		seen.ReelsFound != 2 || seen.ReelsRead != 1 || seen.RequestsSent != 2 || seen.SearchedAt == 0 {
		t.Errorf("run while Bob is read = %+v", seen)
	}
	kinds := make([]string, len(events))
	for i, e := range events {
		kinds[i] = fmt.Sprintf("%s %s %d", e.Kind, e.Owner, e.Reels)
	}
	if !slices.Equal(kinds, []string{"checking Alice 0", "done Alice 1", "checking Bob 0"}) {
		t.Errorf("events = %v", kinds)
	}
	if got := runner.Events(id); len(got) != 0 {
		t.Errorf("events after the run = %v, want forgotten", got)
	}
}

// ---- UC9: hashtag and history ----

func TestFBAHashtagNeverCountedHasNoTotalAndNoRun(t *testing.T) {
	o := newFBWorld(t).hashtag()

	if o.Total != nil || o.LastRun != nil || o.ActiveRun != nil {
		t.Errorf("overview = %+v, want empty", o)
	}
}

func TestFBAHashtagShowsTheRunThatIsQueuedForIt(t *testing.T) {
	w := newFBWorld(t)
	id := w.start(fbTag)

	if o := w.hashtag(); o.ActiveRun == nil || o.ActiveRun.ID != id || o.ActiveRun.QueuePosition != 1 {
		t.Errorf("overview = %+v", o)
	}
}

func seedFBRun(t *testing.T, db *store.Repository, status igdomain.RunStatus, finishedAt int64, reels ...seenReel) int64 {
	t.Helper()
	ctx := context.Background()
	id, _, err := db.FBCreateRun(ctx, fbTag, false, finishedAt-60)
	if err != nil {
		t.Fatal(err)
	}
	snapshots := make([]store.FBSnapshotRow, len(reels))
	for i, r := range reels {
		reelStatus := string(igdomain.ReelCounted)
		if r.views == nil {
			reelStatus = string(igdomain.ReelNotFound)
		}
		snapshots[i] = store.FBSnapshotRow{
			RunID: id, Hashtag: fbTag, VideoID: r.code, OwnerID: "1", OwnerName: "Owner " + r.code, Caption: "#" + fbTag,
			PostedAt: at(1, 0), PlayCount: r.views, Status: reelStatus, Source: string(igdomain.SourceSearch), CreatedAt: finishedAt,
		}
	}
	end := store.FBRunEnd{Status: string(status), FinishedAt: finishedAt}
	if status == igdomain.RunStopped {
		end.StopReason = string(igdomain.StopCancelled)
	}
	if err := db.FBFinishRunWithSnapshots(ctx, id, end, snapshots); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestFBHistoryListsRunsNewestFirstWithTheAccumulatedTotalAfterEachSucceededRun(t *testing.T) {
	repo := openMigrated(t)
	first := seedFBRun(t, repo, igdomain.RunSucceeded, at(1, 10), counted("A", 100), counted("B", 50))
	stopped := seedFBRun(t, repo, igdomain.RunStopped, at(2, 10), counted("A", 150))
	last := seedFBRun(t, repo, igdomain.RunSucceeded, at(5, 10), counted("B", 80), counted("C", 20))

	h, err := service.GetFBHashtagHistory(context.Background(), repo, "#"+fbTag)
	if err != nil {
		t.Fatal(err)
	}

	if len(h.Runs) != 3 || h.Runs[0].Run.ID != last || h.Runs[1].Run.ID != stopped || h.Runs[2].Run.ID != first {
		t.Fatalf("runs = %+v, want newest first", h.Runs)
	}
	type row struct {
		total, gain     any
		reels, new, ref int
	}
	got := []row{}
	for _, r := range h.Runs {
		got = append(got, row{value(r.TotalAfter), value(r.Gain), r.ReelsAfter, r.New, r.Refreshed})
	}
	want := []row{
		{int64(250), int64(100), 3, 1, 1}, // A 150 (from the stopped run) + B 80 + C 20
		{nil, nil, 0, 0, 1},               // a stopped run has no total of its own
		{int64(150), nil, 2, 2, 0},
	}
	if !slices.Equal(got, want) {
		t.Errorf("history = %+v, want %+v", got, want)
	}
}

func TestFBAHashtagWithNoRunHasAnEmptyHistory(t *testing.T) {
	h, err := service.GetFBHashtagHistory(context.Background(), openMigrated(t), fbTag)

	if err != nil || len(h.Runs) != 0 {
		t.Errorf("history = %+v, err %v", h, err)
	}
}

// ---- request log ----

func TestFBTheRequestLogStoresEachRequestAndCountsTheLastDay(t *testing.T) {
	repo := openMigrated(t)
	log := service.NewFBRequestLog(repo)
	ctx := context.Background()
	now := time.Now()
	for _, r := range []facebook.RequestRecord{
		{Endpoint: facebook.EndpointSearch, Status: 200, Outcome: facebook.OutcomeOK, At: now.Add(-25 * time.Hour)},
		{Endpoint: facebook.EndpointReelsSection, Status: 200, Outcome: facebook.OutcomeBlocked, MetaError: 1675004, At: now},
	} {
		if err := log.Record(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	n, err := log.CountSince(ctx, now.Add(-24*time.Hour))

	if err != nil || n != 1 {
		t.Errorf("count = %d, err %v; want 1", n, err)
	}
}
