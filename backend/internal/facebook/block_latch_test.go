package facebook

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
)

func TestFBABlockStopsEveryRunMadeBeforeItFromSendingAgain(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){
		"SearchInitial": {status(http.StatusTooManyRequests), body(emptySearch)},
	})
	blocked, sibling := h.client.NewRun(), h.client.NewRun()
	if err := sibling.CheckSession(context.Background()); err != nil {
		t.Fatal(err)
	}

	steps := []struct {
		name string
		run  *WebProvider
	}{{"the blocked run", blocked}, {"the blocked run again", blocked}, {"a run made before the block", sibling}}
	for _, step := range steps {
		_, err := step.run.SearchVideos(context.Background(), "gta", "")
		if b, ok := errors.AsType[*BlockedError](err); !ok || b.Reason != igdomain.StopRateLimited {
			t.Errorf("%s: error = %v, want rate_limited", step.name, err)
		}
	}
	if len(h.fb.posts) != 1 {
		t.Fatalf("searches = %d, want only the one that was blocked", len(h.fb.posts))
	}

	if _, err := h.client.NewRun().SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Errorf("a run made after the block: %v, want it to send", err)
	}
	if len(h.fb.posts) != 2 {
		t.Errorf("searches = %d, want 2", len(h.fb.posts))
	}
}

func TestFBExpiredTokensThatRenewDoNotStopOtherRuns(t *testing.T) {
	expired := body(`for (;;);{"error":1357004}`)
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){
		"SearchInitial": {expired, body(emptySearch), body(emptySearch)},
	})
	run, sibling := h.client.NewRun(), h.client.NewRun()

	if _, err := run.SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Fatalf("renewed search: %v", err)
	}
	if _, err := sibling.SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Errorf("another run after a renewal: %v, want it to send", err)
	}
}

func TestFBTokensStillExpiredAfterARenewalStopOtherRuns(t *testing.T) {
	expired := body(`for (;;);{"error":1357004}`)
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){
		"SearchInitial": {expired, expired},
	})
	run, sibling := h.client.NewRun(), h.client.NewRun()

	_, err := run.SearchVideos(context.Background(), "gta", "")
	if b, ok := errors.AsType[*BlockedError](err); !ok || b.Reason != igdomain.StopLoginRequired {
		t.Fatalf("error = %v, want login_required", err)
	}
	_, err = sibling.SearchVideos(context.Background(), "gta", "")
	if b, ok := errors.AsType[*BlockedError](err); !ok || b.Reason != igdomain.StopLoginRequired {
		t.Errorf("another run: error = %v, want the same login_required without sending", err)
	}
	if len(h.fb.posts) != 2 {
		t.Errorf("searches = %d, want only the two of the expired run", len(h.fb.posts))
	}
}

func TestFBAnUnauthorizedAnswerIsLoginRequired(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){
		"SearchInitial": {status(http.StatusUnauthorized)},
	})
	_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
	if b, ok := errors.AsType[*BlockedError](err); !ok || b.Reason != igdomain.StopLoginRequired {
		t.Errorf("error = %v, want login_required", err)
	}
}

func TestFBSavingTheSessionDoesNotHoldUpOtherRequests(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {
		func(w http.ResponseWriter, _ *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "fr", Value: "newer"})
			fmt.Fprint(w, emptySearch)
		},
	}})
	h.client.KeepSessionWith(func(SessionCookie) {
		done := make(chan struct{})
		go func() {
			h.client.cookieHeader()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("the session lock was held while the session was saved")
		}
	})
	if _, err := h.client.NewRun().SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Fatal(err)
	}
}
