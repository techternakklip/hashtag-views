package facebook

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// inFlight counts the requests a server is answering at once.
type inFlight struct {
	now, most atomic.Int32
}

func (f *inFlight) enter() {
	n := f.now.Add(1)
	for {
		m := f.most.Load()
		if n <= m || f.most.CompareAndSwap(m, n) {
			return
		}
	}
}

func (f *inFlight) leave() { f.now.Add(-1) }

// slowFacebook answers the page with tokens and every search with no result,
// each after delay, and counts what is in flight.
func slowFacebook(t *testing.T, delay time.Duration) (*httptest.Server, *inFlight, *atomic.Int32) {
	t.Helper()
	counter, posts := &inFlight{}, &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counter.enter()
		defer counter.leave()
		time.Sleep(delay)
		if r.Method == http.MethodGet {
			fmt.Fprint(w, tokenPage)
			return
		}
		posts.Add(1)
		fmt.Fprint(w, emptySearch)
	}))
	t.Cleanup(server.Close)
	return server, counter, posts
}

func concurrentClient(t *testing.T, server *httptest.Server, set func(*WebConfig)) (*WebClient, *memLog) {
	t.Helper()
	cookie, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}
	cfg := testWebConfig(server.URL)
	set(&cfg)
	log := &memLog{}
	c := NewWebClient(cfg, cookie, log)
	c.followHost = func(string) bool { return true }
	return c, log
}

func inParallel(n int, do func()) {
	var wg sync.WaitGroup
	for range n {
		wg.Go(do)
	}
	wg.Wait()
}

func TestFBNoMoreRequestsAreInFlightThanTheConcurrencyAndTheyDoOverlap(t *testing.T) {
	server, counter, posts := slowFacebook(t, 30*time.Millisecond)
	c, log := concurrentClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 3 })
	run := c.NewRun()
	if err := run.CheckSession(context.Background()); err != nil {
		t.Fatal(err)
	}

	inParallel(9, func() {
		if _, err := run.SearchVideos(context.Background(), "starwars", ""); err != nil {
			t.Error(err)
		}
	})

	if most := counter.most.Load(); most > 3 || most < 2 {
		t.Errorf("at most %d requests were in flight, want more than 1 and no more than 3", most)
	}
	if posts.Load() != 9 || run.RequestsSent() != 10 {
		t.Errorf("searches = %d, requests counted %d; want 9 and 10 (with the page)", posts.Load(), run.RequestsSent())
	}
	if got := len(log.outcomes()); got != 10 {
		t.Errorf("logged %d requests, want 10", got)
	}
}

func TestFBEachRunHasItsOwnSlotsSoRunsSideBySideKeepTheirSpeed(t *testing.T) {
	server, counter, posts := slowFacebook(t, 150*time.Millisecond)
	c, _ := concurrentClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 2 })

	var wg sync.WaitGroup
	for range 2 {
		run := c.NewRun()
		for range 2 {
			wg.Go(func() {
				if _, err := run.SearchVideos(context.Background(), "starwars", ""); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()

	if most := counter.most.Load(); most != 4 {
		t.Errorf("at most %d requests were in flight for 2 runs of 2 slots each, want 4", most)
	}
	if posts.Load() != 4 {
		t.Errorf("searches = %d, want 4", posts.Load())
	}
}

func TestFBOneRunWithOneSlotSendsOneRequestAtATime(t *testing.T) {
	server, counter, posts := slowFacebook(t, 20*time.Millisecond)
	c, _ := concurrentClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 1 })
	run := c.NewRun()

	inParallel(4, func() {
		if _, err := run.SearchVideos(context.Background(), "starwars", ""); err != nil {
			t.Error(err)
		}
	})

	if most := counter.most.Load(); most != 1 {
		t.Errorf("at most %d requests of one run were in flight, want 1", most)
	}
	if posts.Load() != 4 {
		t.Errorf("searches = %d, want 4", posts.Load())
	}
}

func TestFBTheRunCapHoldsWhenWorkersRaceForTheLastRequests(t *testing.T) {
	server, _, posts := slowFacebook(t, 10*time.Millisecond)
	c, _ := concurrentClient(t, server, func(cfg *WebConfig) {
		cfg.Concurrency = 3
		cfg.MaxRequestsPerRun = 6
	})
	run := c.NewRun()
	if err := run.CheckSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	var refused atomic.Int32

	inParallel(10, func() {
		_, err := run.SearchVideos(context.Background(), "starwars", "")
		switch {
		case errors.Is(err, ErrLimitReached):
			refused.Add(1)
		case err != nil:
			t.Error(err)
		}
	})

	if posts.Load() != 5 || run.RequestsSent() != 6 || refused.Load() != 5 {
		t.Errorf("searches %d (counted %d with the page), refused %d; want 5, 6 and 5", posts.Load(), run.RequestsSent(), refused.Load())
	}
}

func TestFBAWaitForASlotEndsWhenTheRunIsCancelled(t *testing.T) {
	server, _, _ := slowFacebook(t, 300*time.Millisecond)
	c, _ := concurrentClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 1 })
	run := c.NewRun()
	if err := run.CheckSession(context.Background()); err != nil { // the page tokens are ready
		t.Fatal(err)
	}
	go func() { _, _ = run.SearchVideos(context.Background(), "starwars", "") }()
	time.Sleep(50 * time.Millisecond) // the run's only slot is taken

	ctx, cancel := context.WithCancelCause(context.Background())
	waited := make(chan error, 1)
	go func() {
		_, err := run.SearchVideos(ctx, "starwars", "")
		waited <- err
	}()
	cancel(ErrStopRequested)
	select {
	case err := <-waited:
		if !errors.Is(err, ErrStopRequested) {
			t.Errorf("error = %v, want ErrStopRequested", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("the run kept waiting for a slot after it was cancelled")
	}
}
