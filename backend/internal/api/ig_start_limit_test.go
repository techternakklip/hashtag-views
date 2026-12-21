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

// stepClock moves on by step at every read, so the start rate limit never
// gets in the way of a test that is about something else.
func stepClock(step time.Duration) func() time.Time {
	var mu sync.Mutex
	at := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		at = at.Add(step)
		return at
	}
}

func TestIGAFullQueueRefusesANewRunWith429(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, func(h *Handler) *Handler { return withIG(&w)(h.WithClock(stepClock(time.Minute))) })

	for i := range store.IGMaxOpenRuns {
		if status, body := w.post("/api/instagram/runs", "application/json", fmt.Sprintf(`{"hashtag":"tag%d"}`, i)); status != http.StatusAccepted {
			t.Fatalf("run %d: %d %v, want 202", i+1, status, body)
		}
	}
	status, body := w.post("/api/instagram/runs", "application/json", `{"hashtag":"onemore"}`)
	if status != http.StatusTooManyRequests || !strings.Contains(fmt.Sprint(body["error"]), "Antrean Instagram penuh") {
		t.Fatalf("run %d: %d %v, want 429 queue full", store.IGMaxOpenRuns+1, status, body)
	}

	_, listed := w.get("/api/instagram/runs")
	first := listed["runs"].([]any)[len(listed["runs"].([]any))-1].(map[string]any)
	if status, _ := w.post("/api/instagram/runs/"+jsonNumber(first["id"].(float64))+"/stop", "application/json", `{}`); status >= 300 {
		t.Fatalf("stop = %d", status)
	}
	if status, body := w.post("/api/instagram/runs", "application/json", `{"hashtag":"onemore"}`); status != http.StatusAccepted {
		t.Errorf("after one run left the queue: %d %v, want 202", status, body)
	}
}

func TestIGAtMostTenRunsStartInAMinute(t *testing.T) {
	now := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	var w *igWorld
	w = newIGWorld(t, func(h *Handler) *Handler { return withIG(&w)(h.WithClock(clock)) })

	for i := range igMaxStartsPerWindow {
		if status, body := w.post("/api/instagram/runs", "application/json", fmt.Sprintf(`{"hashtag":"tag%d"}`, i)); status != http.StatusAccepted {
			t.Fatalf("start %d: %d %v, want 202", i+1, status, body)
		}
	}
	resp, err := http.Post(w.srv.URL+"/api/instagram/runs", "application/json", strings.NewReader(`{"hashtag":"eleventh"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "60" {
		t.Fatalf("start 11: %d, Retry-After %q; want 429 and 60", resp.StatusCode, resp.Header.Get("Retry-After"))
	}

	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	if status, body := w.post("/api/instagram/runs", "application/json", `{"hashtag":"eleventh"}`); status != http.StatusAccepted {
		t.Errorf("a minute later: %d %v, want 202", status, body)
	}
}

func TestIGARefusedStartDoesNotCountTowardTheLimit(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, func(h *Handler) *Handler {
		return withIG(&w)(h.WithClock(func() time.Time { return time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC) }))
	})

	w.post("/api/instagram/runs", "application/json", `{"hashtag":"cars"}`)
	for range igMaxStartsPerWindow {
		if status, _ := w.post("/api/instagram/runs", "application/json", `{"hashtag":"cars"}`); status != http.StatusConflict {
			t.Fatalf("the same hashtag again = %d, want 409", status)
		}
	}
	if status, body := w.post("/api/instagram/runs", "application/json", `{"hashtag":"bikes"}`); status != http.StatusAccepted {
		t.Errorf("a second hashtag after refused starts: %d %v, want 202", status, body)
	}
}
