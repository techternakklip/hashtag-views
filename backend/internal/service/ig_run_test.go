package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

const tag = "cars"

var (
	adelheid = instagram.Owner{ID: "1945400178", Username: "adelheid_dagoat"}
	prince   = instagram.Owner{ID: "9785350534", Username: "prince_flackoo"}
	limits   = engine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 40, MaxProfilePages: 10, StopSearchAfterEmptyPages: 5}
)

type searchItem struct {
	code  string
	pk    uint64
	owner instagram.Owner
}

func searchPage(t *testing.T, items ...searchItem) []byte {
	t.Helper()
	payload := make([]map[string]any, len(items))
	for i, it := range items {
		payload[i] = map[string]any{
			"pk": fmt.Sprint(it.pk), "code": it.code, "media_type": 2, "taken_at": 1796000000,
			"caption": map[string]any{"text": "Flyby #" + tag},
			"user":    map[string]any{"pk": it.owner.ID, "id": it.owner.ID, "username": it.owner.Username, "is_private": false},
		}
	}
	body, err := json.Marshal(map[string]any{"data": map[string]any{"xdt_fbsearch__top_serp_graphql": map[string]any{
		"edges":     []any{map[string]any{"node": map[string]any{"items": payload}}},
		"page_info": map[string]any{"has_next_page": false, "end_cursor": ""},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func fixture(t *testing.T, file string) string {
	t.Helper()
	body, err := os.ReadFile("../instagram/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

type world struct {
	t      *testing.T
	repo   *store.Repository
	p      *instagram.FixtureProvider
	runner *service.IGRunner

	unlimitedProviders []bool
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, repo: openMigrated(t)}
	w.runner = service.NewIGRunner(w.repo, func(unlimited bool) service.IGRunProvider {
		w.unlimitedProviders = append(w.unlimitedProviders, unlimited)
		return w.p
	}, limits)
	return w
}

func (w *world) instagram(search []byte, princeTab string) {
	w.p = instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	w.p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""), search)
	if princeTab != "" {
		w.p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(prince.ID, ""), []byte(princeTab))
	}
}

func (w *world) start(hashtag string) int64 {
	w.t.Helper()
	id, err := service.StartIGRun(context.Background(), w.repo, hashtag, false, time.Now())
	if err != nil {
		w.t.Fatalf("start run: %v", err)
	}
	return id
}

func (w *world) runNext() {
	w.t.Helper()
	ran, err := w.runner.RunNext(context.Background())
	if err != nil || !ran {
		w.t.Fatalf("run next: ran %v, err %v", ran, err)
	}
}

func (w *world) detail(id int64) service.IGRunDetail {
	w.t.Helper()
	d, err := service.GetIGRun(context.Background(), w.repo, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return d
}

func reelsByCode(total *service.IGHashtagTotal) map[string]service.IGTotalReel {
	out := map[string]service.IGTotalReel{}
	for _, r := range total.Reels {
		out[r.Code] = r
	}
	return out
}

func TestTwoRunsWhoseSearchesOverlapGiveTheUnionWithTheLatestViews(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}, searchItem{"DgK06V9N6zd", 4038272723614936285, prince}),
		fixture(t, "profile_clips_page1.json"))
	first := w.start(tag)
	w.runNext()

	grown := strings.Replace(fixture(t, "profile_clips_page1.json"), `"play_count": 43387`, `"play_count": 50000`, 1)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}), grown)
	second := w.start("#Cars")
	w.runNext()

	d := w.detail(second)
	if d.Run.Status != igdomain.RunSucceeded || d.Total == nil {
		t.Fatalf("run = %+v, want succeeded with a total", d.Run)
	}
	if d.Total.TotalViews != 50000+4029 || d.Total.Counted != 2 {
		t.Errorf("total = %d from %d Reels, want %d from 2", d.Total.TotalViews, d.Total.Counted, 50000+4029)
	}
	reels := reelsByCode(d.Total)
	if r := reels["DgL9b2vtei6"]; *r.Views != 50000 || r.New || !r.SeenThisRun {
		t.Errorf("DgL9b2vtei6 = %+v, want 50000, known from the first run, seen again", r)
	}
	if r := reels["DgK06V9N6zd"]; *r.Views != 4029 || r.Status != igdomain.ReelCounted {
		t.Errorf("DgK06V9N6zd = %+v, want 4029 kept", r)
	}
	if d.Gathered.New != 0 || d.Gathered.Counted != 2 {
		t.Errorf("gathered = %+v, want nothing new and 2 counted (one found, one refreshed)", d.Gathered)
	}
	if first == second {
		t.Fatal("same run id twice")
	}
}

func TestAKnownReelSeenOnACrawledPageIsRefreshed(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}, searchItem{"DgK06V9N6zd", 4038272723614936285, prince}),
		fixture(t, "profile_clips_page1.json"))
	w.start(tag)
	w.runNext()

	grown := strings.Replace(fixture(t, "profile_clips_page1.json"), `"play_count": 4029`, `"play_count": 6000`, 1)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}), grown)
	second := w.start(tag)
	w.runNext()

	snapshots, err := w.repo.IGSnapshotsOfRun(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	var refreshed *store.IGSnapshotRow
	for i := range snapshots {
		if snapshots[i].Code == "DgK06V9N6zd" {
			refreshed = &snapshots[i]
		}
	}
	if refreshed == nil || refreshed.Source != string(igdomain.SourceRefresh) || *refreshed.PlayCount != 6000 {
		t.Fatalf("snapshot of DgK06V9N6zd = %+v, want a refresh at 6000", refreshed)
	}
	if got := w.detail(second).Total.TotalViews; got != 43387+6000 {
		t.Errorf("total = %d, want %d", got, 43387+6000)
	}
}

func TestAReelCountedThenNotFoundKeepsItsViewsInTheTotal(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}, searchItem{"DgK06V9N6zd", 4038272723614936285, prince}),
		fixture(t, "profile_clips_page1.json"))
	w.start(tag)
	w.runNext()

	gone := strings.Replace(fixture(t, "profile_clips_page1.json"), `"has_next_page": true`, `"has_next_page": false`, 1)
	gone = strings.ReplaceAll(gone, "DgK06V9N6zd", "DgGONExxxxx")
	w.instagram(searchPage(t, searchItem{"DgK06V9N6zd", 4038272723614936285, prince}), gone)
	second := w.start(tag)
	w.runNext()

	total := w.detail(second).Total
	r := reelsByCode(total)["DgK06V9N6zd"]
	if r.Status != igdomain.ReelNotFound || r.Views == nil || *r.Views != 4029 {
		t.Errorf("DgK06V9N6zd = %+v, want not_found now and 4029 kept", r)
	}
	if total.TotalViews != 43387+4029 || total.Stale != 1 {
		t.Errorf("total = %d with %d stale, want %d with 1", total.TotalViews, total.Stale, 43387+4029)
	}
}

func TestAStoppedRunKeepsWhatItGatheredAndNeverShowsATotal(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}, searchItem{"DgYIAlyBaZ5", 4042015890504787577, adelheid}),
		fixture(t, "profile_clips_page1.json"))
	w.p.Fail(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, ""),
		&instagram.BlockedError{Endpoint: instagram.EndpointProfileReels, Reason: igdomain.StopLoginRequired})
	id := w.start(tag)
	w.runNext()

	d := w.detail(id)
	if d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopLoginRequired {
		t.Fatalf("run = %+v, want stopped on login_required", d.Run)
	}
	if d.Total != nil {
		t.Errorf("a stopped run shows a total: %+v", d.Total)
	}
	if d.Gathered.Views != 43387 || d.Gathered.Counted != 1 || d.Gathered.LeftOut[igdomain.ReelBlocked] != 1 {
		t.Errorf("gathered = %+v, want 43387 from 1 Reel and 1 blocked", d.Gathered)
	}
}

func TestAnErrorOfOursFailsTheRunAndStoresNothing(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}), "")
	w.p.Fail(instagram.EndpointProfileReels, instagram.ProfileReelsKey(prince.ID, ""), errors.New("bug"))
	id := w.start(tag)
	w.runNext()

	d := w.detail(id)
	if d.Run.Status != igdomain.RunFailed || d.Run.ErrorMessage == "" || strings.Contains(d.Run.ErrorMessage, "bug") {
		t.Errorf("run = %+v, want failed with a message of its own", d.Run)
	}
	if snapshots, _ := w.repo.IGSnapshotsOfRun(context.Background(), id); len(snapshots) != 0 {
		t.Errorf("a failed run stored %d snapshots", len(snapshots))
	}
}

func TestAQueuedRunAfterABlockStillRuns(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t), "")
	recordBlockAt(t, w.repo, time.Now().Add(-time.Minute))
	id := w.start(tag)

	w.runNext()

	if d := w.detail(id); d.Run.Status == igdomain.RunQueued || w.p.RequestsSent() == 0 {
		t.Errorf("run = %+v after %d requests, want it run: an earlier block refuses nothing", d.Run, w.p.RequestsSent())
	}
}

func TestTheSameHashtagCannotBeQueuedTwice(t *testing.T) {
	w := newWorld(t)
	w.start("cars")

	_, err := service.StartIGRun(context.Background(), w.repo, "#CARS", false, time.Now())

	if service.IGErrorKindOf(err) != service.IGConflict {
		t.Errorf("error = %v, want a conflict", err)
	}
}

func TestAHashtagThatIsNotOneIsRefused(t *testing.T) {
	w := newWorld(t)

	_, err := service.StartIGRun(context.Background(), w.repo, "star wars", false, time.Now())

	if service.IGErrorKindOf(err) != service.IGBadRequest {
		t.Errorf("error = %v, want bad request", err)
	}
}

func TestQueuedRunsKnowTheirPlaceInLine(t *testing.T) {
	w := newWorld(t)
	first, second := w.start("cars"), w.start("bikes")

	list, err := service.ListIGRuns(context.Background(), w.repo)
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

func TestARunLeftRunningByAStoppedServerBecomesFailed(t *testing.T) {
	w := newWorld(t)
	id := w.start(tag)
	if _, err := w.repo.IGStartRun(context.Background(), id, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}

	if err := service.FailInterruptedIGRuns(context.Background(), w.repo, time.Now()); err != nil {
		t.Fatal(err)
	}

	if d := w.detail(id); d.Run.Status != igdomain.RunFailed || !strings.Contains(d.Run.ErrorMessage, "Server berhenti") {
		t.Errorf("run = %+v, want failed by the restart", d.Run)
	}
}

func TestNothingQueuedMeansNothingRuns(t *testing.T) {
	w := newWorld(t)

	ran, err := w.runner.RunNext(context.Background())

	if ran || err != nil {
		t.Errorf("ran = %v, err = %v; want nothing", ran, err)
	}
}

func recordBlockAt(t *testing.T, db *store.Repository, at time.Time) {
	t.Helper()
	err := service.NewIGRequestLog(db).Record(context.Background(), instagram.RequestRecord{
		Endpoint: instagram.EndpointSearch, Status: 429, Outcome: instagram.OutcomeBlocked,
		Detail: string(igdomain.StopRateLimited), At: at,
	})
	if err != nil {
		t.Fatal(err)
	}
}
