package service_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
)

// fbSearchesMeet makes each run's first search wait until the other run has
// searched too: it only passes when the two runs are running side by side.
type fbSearchesMeet struct {
	*facebook.FixtureProvider
	arrived *atomic.Int32
	both    chan struct{}
	onFirst func(tag string)
}

func (s fbSearchesMeet) SearchVideos(ctx context.Context, tag, cursor string) (facebook.SearchPage, error) {
	if cursor == "" {
		if s.arrived.Add(1) == 2 {
			close(s.both)
		}
		select {
		case <-s.both:
		case <-time.After(5 * time.Second):
			return facebook.SearchPage{}, errors.New("the other run never searched while this one did")
		}
		if s.onFirst != nil {
			s.onFirst(tag)
		}
	}
	return s.FixtureProvider.SearchVideos(ctx, tag, cursor)
}

// twoRuns serves #starwars (one Reel of Alice's) and an empty #mandalorian.
func twoRuns(t *testing.T) *fbWorld {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "1K"})})
	w.p.ServeBody(facebook.EndpointSearch, facebook.SearchKey("mandalorian", ""), fbSearchBody(t, ""))
	return w
}

func loopUntilFinished(t *testing.T, w *fbWorld, runner *service.FBRunner, ids ...int64) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Loop(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	deadline := time.Now().Add(10 * time.Second)
	for _, id := range ids {
		for !finished(w.detail(id).Run.Status) {
			if time.Now().After(deadline) {
				t.Fatalf("run %d did not finish: %s", id, w.detail(id).Run.Status)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func TestFBTwoQueuedRunsRunAtTheSameTime(t *testing.T) {
	w := twoRuns(t)
	meet := fbSearchesMeet{FixtureProvider: w.p, arrived: &atomic.Int32{}, both: make(chan struct{})}
	runner := service.NewFBRunner(w.repo, func(bool) service.FBRunProvider { return meet }, fbLimits)
	starwars, mandalorian := w.start(fbTag), w.start("mandalorian")

	loopUntilFinished(t, w, runner, starwars, mandalorian)

	for name, id := range map[string]int64{"starwars": starwars, "mandalorian": mandalorian} {
		if d := w.detail(id); d.Run.Status != igdomain.RunSucceeded {
			t.Errorf("%s run = %+v, want succeeded after searching alongside the other", name, d.Run)
		}
	}
	if d := w.detail(starwars); d.Gathered.Counted != 1 || d.Gathered.Views != 1000 {
		t.Errorf("starwars gathered = %+v, want Alice's one Reel with its views", d.Gathered)
	}
}

func TestFBStoppingOneOfTwoRunningRunsLeavesTheOtherRunning(t *testing.T) {
	w := twoRuns(t)
	starwars, mandalorian := w.start(fbTag), w.start("mandalorian")
	var runner *service.FBRunner
	meet := fbSearchesMeet{FixtureProvider: w.p, arrived: &atomic.Int32{}, both: make(chan struct{}), onFirst: func(tag string) {
		if tag == fbTag && w.stop(starwars) {
			runner.Stop(starwars)
		}
	}}
	runner = service.NewFBRunner(w.repo, func(bool) service.FBRunProvider { return meet }, fbLimits)

	loopUntilFinished(t, w, runner, starwars, mandalorian)

	if d := w.detail(starwars); d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopCancelled {
		t.Errorf("starwars run = %+v, want stopped as cancelled", d.Run)
	}
	if d := w.detail(mandalorian); d.Run.Status != igdomain.RunSucceeded {
		t.Errorf("mandalorian run = %+v, want it to finish untouched by the other run's stop", d.Run)
	}
}

func TestFBARunningRunShowsTheOwnersItsWorkersAreReading(t *testing.T) {
	w := newFBWorld(t)
	w.facebook(fbSearchBody(t, "", fbFound{"v1", fbAlice}), map[facebook.Owner][]byte{fbAlice: fbTabBody(t, fbOnTab{"v1", "1K"})})
	id := w.start(fbTag)
	var seen []service.FBActiveOwner
	var runner *service.FBRunner
	runner = service.NewFBRunner(w.repo, func(bool) service.FBRunProvider {
		return hooked{FixtureProvider: w.p, onReels: func(string, string) { seen = runner.ActiveOwners(id) }}
	}, fbLimits)

	if ran, err := runner.RunNext(context.Background()); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	if want := []service.FBActiveOwner{{OwnerID: fbAlice.ID, Owner: "Alice", Page: 0}}; !slices.Equal(seen, want) {
		t.Errorf("active owners while Alice is read = %+v, want %+v", seen, want)
	}
	if got := runner.ActiveOwners(id); len(got) != 0 {
		t.Errorf("active owners after the run = %+v, want none", got)
	}
}
