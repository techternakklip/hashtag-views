package instagram

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"meta-hashtag-views/internal/igdomain"
)

func TestABlockStopsEveryRunMadeBeforeItFromSendingAgain(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 2 })
	blocked, sibling := c.NewRun(), c.NewRun()

	steps := []struct {
		name string
		run  *WebProvider
	}{{"the blocked run", blocked}, {"the blocked run again", blocked}, {"a run made before the block", sibling}}
	for _, step := range steps {
		_, err := step.run.GetPostDetail(context.Background(), "DgYIAlyBaZ5")
		if b, ok := errors.AsType[*BlockedError](err); !ok || b.Reason != igdomain.StopRateLimited {
			t.Errorf("%s: error = %v, want rate_limited", step.name, err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("requests = %d, want only the one that was blocked", hits.Load())
	}

	if _, err := c.NewRun().GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
		t.Errorf("a run made after the block: %v, want it to send", err)
	}
	if hits.Load() != 2 {
		t.Errorf("requests = %d, want 2", hits.Load())
	}
}

func TestAWorkerWaitingForTheSlotSendsNothingAfterABlock(t *testing.T) {
	var hits atomic.Int32
	arrived, answer := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(arrived)
			<-answer
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 1 })
	run := c.NewRun()

	first := make(chan error, 1)
	go func() {
		_, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5")
		first <- err
	}()
	<-arrived
	waiting := make(chan error, 1)
	go func() {
		_, err := run.GetPostDetail(context.Background(), "DgL9b2vtei6")
		waiting <- err
	}()
	close(answer)

	for _, err := range []error{<-first, <-waiting} {
		if b, ok := errors.AsType[*BlockedError](err); !ok || b.Reason != igdomain.StopRateLimited {
			t.Errorf("error = %v, want rate_limited", err)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("requests = %d, want only the one that was blocked", hits.Load())
	}
}

func TestAnAnswerThatIsNotABlockDoesNotStopOtherRuns(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Media not found","status":"fail"}`))
			return
		}
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)
	run := c.NewRun()

	if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want not found", err)
	}
	if _, err := run.GetPostDetail(context.Background(), "DgL9b2vtei6"); err != nil {
		t.Errorf("next request: %v, want it sent", err)
	}
}
