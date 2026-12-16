package service_test

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
)

type stopOnReelsTab struct {
	*instagram.FixtureProvider
	ownerID string
	stop    func()
}

func (s stopOnReelsTab) ListProfileReels(ctx context.Context, userID, cursor string) (instagram.ProfileReelsPage, error) {
	if userID == s.ownerID {
		s.stop()
	}
	return s.FixtureProvider.ListProfileReels(ctx, userID, cursor)
}

func (w *world) stop(id int64) bool {
	w.t.Helper()
	running, err := service.StopIGRun(context.Background(), w.repo, id, time.Now())
	if err != nil {
		w.t.Fatalf("stop run %d: %v", id, err)
	}
	return running
}

func TestAnUnlimitedRunIsKeptAsSuchAndGetsAnUncappedProvider(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}), fixture(t, "profile_clips_page1.json"))
	id, err := service.StartIGRun(context.Background(), w.repo, tag, true, time.Now())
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

func TestANormalRunGetsACappedProvider(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}), fixture(t, "profile_clips_page1.json"))
	id := w.start(tag)

	w.runNext()

	if d := w.detail(id); d.Run.Unlimited || !slices.Equal(w.unlimitedProviders, []bool{false}) {
		t.Errorf("run unlimited = %v, providers = %v; want a capped run", d.Run.Unlimited, w.unlimitedProviders)
	}
}

func TestStoppingAQueuedRunEndsItAtOnceWithoutARequest(t *testing.T) {
	w := newWorld(t)
	id := w.start(tag)

	running := w.stop(id)

	d := w.detail(id)
	if running || d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopCancelled || d.Run.FinishedAt == 0 {
		t.Errorf("running %v, run = %+v; want stopped as cancelled", running, d.Run)
	}
	if ran, err := w.runner.RunNext(context.Background()); ran || err != nil {
		t.Errorf("run next: ran %v, err %v; want nothing left to run", ran, err)
	}
	if w.unlimitedProviders != nil {
		t.Error("a provider was made for a stopped run")
	}
}

func TestStoppingARunningRunKeepsWhatWasRead(t *testing.T) {
	w := newWorld(t)
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""),
		searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}, searchItem{"DgYIAlyBaZ5", 4042015890504787577, adelheid}))
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(prince.ID, ""), []byte(fixture(t, "profile_clips_page1.json")))
	id := w.start(tag)
	var runner *service.IGRunner
	runner = service.NewIGRunner(w.repo, func(bool) service.IGRunProvider {
		return stopOnReelsTab{FixtureProvider: p, ownerID: adelheid.ID, stop: func() {
			if w.stop(id) {
				runner.Stop(id)
			}
		}}
	}, limits)

	if ran, err := runner.RunNext(context.Background()); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	d := w.detail(id)
	if d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopCancelled || !d.Run.StopRequested {
		t.Fatalf("run = %+v, want stopped as cancelled", d.Run)
	}
	if d.Gathered.Counted != 1 || d.Gathered.Views != 43387 || d.Gathered.LeftOut[igdomain.ReelCancelled] != 1 || d.Total != nil {
		t.Errorf("gathered = %+v, total %v; want prince's Reel kept, adelheid's cancelled, no total", d.Gathered, d.Total)
	}
	if o := w.hashtag(tag); o.Total == nil || o.Total.TotalViews != 43387 {
		t.Errorf("hashtag total = %+v, want the Reel read before the stop", o.Total)
	}
}

func TestAFinishedRunCannotBeStopped(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}), fixture(t, "profile_clips_page1.json"))
	id := w.start(tag)
	w.runNext()

	_, err := service.StopIGRun(context.Background(), w.repo, id, time.Now())

	if service.IGErrorKindOf(err) != service.IGConflict {
		t.Errorf("error = %v, want a conflict", err)
	}
}

func TestStoppingAnUnknownRunIsNotFound(t *testing.T) {
	_, err := service.StopIGRun(context.Background(), newWorld(t).repo, 404, time.Now())

	if service.IGErrorKindOf(err) != service.IGNotFound {
		t.Errorf("error = %v, want not found", err)
	}
}
