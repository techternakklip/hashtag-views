package service_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
)

type heldSearches struct {
	*instagram.FixtureProvider
	mu      sync.Mutex
	running int
	most    int
	arrived chan string
	release chan struct{}
	blockOn string
	block   chan struct{}
}

func (h *heldSearches) SearchHashtag(ctx context.Context, hashtag, cursor string) (instagram.SearchPage, error) {
	h.mu.Lock()
	h.running++
	h.most = max(h.most, h.running)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.running--
		h.mu.Unlock()
	}()
	h.arrived <- hashtag
	if hashtag == h.blockOn {
		select {
		case <-h.block:
		case <-ctx.Done():
			return instagram.SearchPage{}, context.Cause(ctx)
		}
		return instagram.SearchPage{}, &instagram.BlockedError{Endpoint: instagram.EndpointSearch, Reason: igdomain.StopRateLimited}
	}
	select {
	case <-h.release:
	case <-ctx.Done():
		return instagram.SearchPage{}, context.Cause(ctx)
	case <-time.After(5 * time.Second):
		return instagram.SearchPage{}, errors.New("never released")
	}
	return h.FixtureProvider.SearchHashtag(ctx, hashtag, cursor)
}

func heldWorld(t *testing.T, tags []string) (*world, *heldSearches) {
	w := newWorld(t)
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	page := searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince})
	for _, tg := range tags {
		p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tg, ""), page)
	}
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(prince.ID, ""), []byte(fixture(t, "profile_clips_page1.json")))
	h := &heldSearches{FixtureProvider: p, arrived: make(chan string, len(tags)), release: make(chan struct{}), block: make(chan struct{})}
	return w, h
}

func loop(t *testing.T, runner *service.IGRunner) {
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

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAtMostThreeRunsRunAtOnceAndTheFourthWaitsItsTurn(t *testing.T) {
	tags := []string{"cars", "bikes", "boats", "trains"}
	w, h := heldWorld(t, tags)
	ids := make([]int64, len(tags))
	for i, tg := range tags {
		ids[i] = w.start(tg)
	}
	loop(t, service.NewIGRunner(w.repo, func() service.IGRunProvider { return h }, limits))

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

func TestABlockInOneRunStopsTheRunningAndTheQueuedRunsWithTheSameReason(t *testing.T) {
	tags := []string{"cars", "bikes", "boats", "trains"}
	w, h := heldWorld(t, tags)
	h.blockOn = "cars"
	ids := make([]int64, len(tags))
	for i, tg := range tags {
		ids[i] = w.start(tg)
	}
	loop(t, service.NewIGRunner(w.repo, func() service.IGRunProvider { return h }, limits))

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
