package api

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"meta-hashtag-views/internal/store"
)

func TestFBAFullQueueRefusesANewRunWith429(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, func(h *Handler) *Handler { return withFB(&w)(h.WithClock(stepClock(time.Minute))) })

	for i := range store.FBMaxOpenRuns {
		if status, body := w.post("/api/facebook/runs", "application/json", fmt.Sprintf(`{"hashtag":"tag%d"}`, i)); status != http.StatusAccepted {
			t.Fatalf("run %d: %d %v, want 202", i+1, status, body)
		}
	}
	status, body := w.post("/api/facebook/runs", "application/json", `{"hashtag":"onemore"}`)
	if status != http.StatusTooManyRequests || !strings.Contains(fmt.Sprint(body["error"]), "Antrean Facebook penuh") {
		t.Fatalf("run %d: %d %v, want 429 queue full", store.FBMaxOpenRuns+1, status, body)
	}
}

func TestFBAtMostTenRunsStartInAMinuteAndInstagramStartsDoNotCount(t *testing.T) {
	now := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	var w *fbWorld
	w = newFBWorld(t, func(h *Handler) *Handler {
		return withFB(&w)(h.WithClock(clock).WithInstagram(InstagramRuns{Wake: func() {}}))
	})

	for i := range igMaxStartsPerWindow {
		if status, body := w.post("/api/instagram/runs", "application/json", fmt.Sprintf(`{"hashtag":"ig%d"}`, i)); status != http.StatusAccepted {
			t.Fatalf("instagram start %d: %d %v, want 202", i+1, status, body)
		}
	}
	for i := range igMaxStartsPerWindow {
		if status, body := w.post("/api/facebook/runs", "application/json", fmt.Sprintf(`{"hashtag":"tag%d"}`, i)); status != http.StatusAccepted {
			t.Fatalf("facebook start %d: %d %v, want 202 (Instagram starts are counted apart)", i+1, status, body)
		}
	}
	resp, err := http.Post(w.srv.URL+"/api/facebook/runs", "application/json", strings.NewReader(`{"hashtag":"eleventh"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "60" {
		t.Fatalf("facebook start 11: %d, Retry-After %q; want 429 and 60", resp.StatusCode, resp.Header.Get("Retry-After"))
	}

	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	if status, body := w.post("/api/facebook/runs", "application/json", `{"hashtag":"eleventh"}`); status != http.StatusAccepted {
		t.Errorf("a minute later: %d %v, want 202", status, body)
	}
}

func TestFBARefusedStartDoesNotCountTowardTheLimit(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, func(h *Handler) *Handler {
		return withFB(&w)(h.WithClock(func() time.Time { return time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC) }))
	})

	w.post("/api/facebook/runs", "application/json", `{"hashtag":"cars"}`)
	for range igMaxStartsPerWindow {
		if status, _ := w.post("/api/facebook/runs", "application/json", `{"hashtag":"cars"}`); status != http.StatusConflict {
			t.Fatalf("the same hashtag again = %d, want 409", status)
		}
	}
	if status, body := w.post("/api/facebook/runs", "application/json", `{"hashtag":"bikes"}`); status != http.StatusAccepted {
		t.Errorf("a second hashtag after refused starts: %d %v, want 202", status, body)
	}
}
