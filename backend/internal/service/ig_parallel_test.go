package service_test

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
)

type searchesMeet struct {
	*instagram.FixtureProvider
	arrived *atomic.Int32
	both    chan struct{}
}

func (s searchesMeet) SearchHashtag(ctx context.Context, hashtag, cursor string) (instagram.SearchPage, error) {
	if s.arrived.Add(1) == 2 {
		close(s.both)
	}
	select {
	case <-s.both:
	case <-time.After(5 * time.Second):
		return instagram.SearchPage{}, errors.New("the other run never searched while this one did")
	}
	return s.FixtureProvider.SearchHashtag(ctx, hashtag, cursor)
}

func TestTwoQueuedRunsRunAtTheSameTime(t *testing.T) {
	w := newWorld(t)
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	page := searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince})
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""), page)
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey("bikes", ""), page)
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(prince.ID, ""), []byte(fixture(t, "profile_clips_page1.json")))
	meet := searchesMeet{FixtureProvider: p, arrived: &atomic.Int32{}, both: make(chan struct{})}
	runner := service.NewIGRunner(w.repo, func(bool) service.IGRunProvider { return meet }, limits)
	cars, bikes := w.start(tag), w.start("bikes")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Loop(ctx)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for !finished(w.detail(cars).Run.Status) || !finished(w.detail(bikes).Run.Status) {
		if time.Now().After(deadline) {
			t.Fatalf("runs did not finish: cars %s, bikes %s", w.detail(cars).Run.Status, w.detail(bikes).Run.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	for name, id := range map[string]int64{"cars": cars, "bikes": bikes} {
		if d := w.detail(id); d.Run.Status != igdomain.RunSucceeded {
			t.Errorf("%s run = %+v, want succeeded after searching alongside the other", name, d.Run)
		}
	}
	if d := w.detail(cars); d.Gathered.Counted != 1 || d.Gathered.Views != 43387 {
		t.Errorf("cars gathered = %+v, want the one Reel with its views", d.Gathered)
	}
}

func TestStoppingOneOfTwoRunningRunsLeavesTheOtherRunning(t *testing.T) {
	w := newWorld(t)
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	page := searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince})
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""), page)
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey("bikes", ""), page)
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(prince.ID, ""), []byte(fixture(t, "profile_clips_page1.json")))
	cars, bikes := w.start(tag), w.start("bikes")
	var runner *service.IGRunner
	meet := searchesMeet{FixtureProvider: p, arrived: &atomic.Int32{}, both: make(chan struct{})}
	stopCars := stopOnSearch{searchesMeet: meet, hashtag: tag, stop: func() {
		if w.stop(cars) {
			runner.Stop(cars)
		}
	}}
	runner = service.NewIGRunner(w.repo, func(bool) service.IGRunProvider { return stopCars }, limits)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Loop(ctx)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for !finished(w.detail(cars).Run.Status) || !finished(w.detail(bikes).Run.Status) {
		if time.Now().After(deadline) {
			t.Fatalf("runs did not finish: cars %s, bikes %s", w.detail(cars).Run.Status, w.detail(bikes).Run.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	if d := w.detail(cars); d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopCancelled {
		t.Errorf("cars run = %+v, want stopped as cancelled", d.Run)
	}
	if d := w.detail(bikes); d.Run.Status != igdomain.RunSucceeded {
		t.Errorf("bikes run = %+v, want it to finish untouched by the other run's stop", d.Run)
	}
}

type stopOnSearch struct {
	searchesMeet
	hashtag string
	stop    func()
}

func (s stopOnSearch) SearchHashtag(ctx context.Context, hashtag, cursor string) (instagram.SearchPage, error) {
	page, err := s.searchesMeet.SearchHashtag(ctx, hashtag, cursor)
	if hashtag == s.hashtag {
		s.stop()
		<-ctx.Done()
		return instagram.SearchPage{}, context.Cause(ctx)
	}
	return page, err
}

func finished(status igdomain.RunStatus) bool {
	return status != igdomain.RunQueued && status != igdomain.RunRunning
}
