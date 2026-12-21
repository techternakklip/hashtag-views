package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

const igTag = "cars"

var igPrince = instagram.Owner{ID: "9785350534", Username: "prince_flackoo"}

type igWorld struct {
	t       *testing.T
	repo    *store.Repository
	fixture *instagram.FixtureProvider
	runner  *service.IGRunner
	srv     *httptest.Server
}

func igSearchBody(t *testing.T, next string) []byte {
	t.Helper()
	items := []map[string]any{}
	for code, pk := range map[string]string{"DgL9b2vtei6": "4038591685913340090", "DgK06V9N6zd": "4038272723614936285"} {
		items = append(items, map[string]any{
			"pk": pk, "code": code, "media_type": 2, "taken_at": 1796000000,
			"caption": map[string]any{"text": "Flyby #" + igTag},
			"user":    map[string]any{"pk": igPrince.ID, "id": igPrince.ID, "username": igPrince.Username, "is_private": false},
		})
	}
	body, err := json.Marshal(map[string]any{"data": map[string]any{"xdt_fbsearch__top_serp_graphql": map[string]any{
		"edges":     []any{map[string]any{"node": map[string]any{"items": items}}},
		"page_info": map[string]any{"has_next_page": next != "", "end_cursor": next},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func newIGWorld(t *testing.T, configure func(h *Handler) *Handler) *igWorld {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("OpenSQLite error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := store.NewRepository(db)

	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(igTag, ""), igSearchBody(t, ""))
	if err := p.Serve(instagram.EndpointProfileReels, instagram.ProfileReelsKey(igPrince.ID, ""), "profile_clips_page1.json"); err != nil {
		t.Fatal(err)
	}
	limits := engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 25}
	runner := service.NewIGRunner(repo, func() service.IGRunProvider { return p }, limits)

	handler := NewHandler(repo, service.NewRunnerWithProviders(repo, nil, nil, false))
	handler = configure(handler)
	srv := httptest.NewServer(NewRouter(handler, RouterOptions{AllowedOrigin: "http://localhost:5173"}))
	t.Cleanup(srv.Close)
	return &igWorld{t: t, repo: repo, fixture: p, runner: runner, srv: srv}
}

func withIG(w **igWorld) func(h *Handler) *Handler {
	return func(h *Handler) *Handler {
		return h.WithInstagram(InstagramRuns{
			Wake:         func() {},
			Stop:         func(id int64) { (*w).runner.Stop(id) },
			FinishSearch: func(ctx context.Context, id int64) error { return (*w).runner.FinishSearch(ctx, id) },
			Events:       func(id int64) []service.IGRunEvent { return (*w).runner.Events(id) },
			ActiveOwners: func(id int64) []service.IGActiveOwner { return (*w).runner.ActiveOwners(id) },
		})
	}
}

func (w *igWorld) post(path, contentType, body string) (int, map[string]any) {
	w.t.Helper()
	resp, err := http.Post(w.srv.URL+path, contentType, strings.NewReader(body))
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (w *igWorld) get(path string) (int, map[string]any) {
	w.t.Helper()
	resp, err := http.Get(w.srv.URL + path)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (w *igWorld) runNext() {
	w.t.Helper()
	if ran, err := w.runner.RunNext(context.Background()); err != nil || !ran {
		w.t.Fatalf("run next: ran %v, err %v", ran, err)
	}
}

type pausedIGProvider struct {
	*instagram.FixtureProvider
	pauseAt      string
	searchPaused chan struct{}
	viewsPaused  chan struct{}
}

func (p pausedIGProvider) SearchHashtag(ctx context.Context, tag, cursor string) (instagram.SearchPage, error) {
	if cursor != p.pauseAt {
		return p.FixtureProvider.SearchHashtag(ctx, tag, cursor)
	}
	close(p.searchPaused)
	<-ctx.Done()
	return instagram.SearchPage{}, ctx.Err()
}

func (p pausedIGProvider) ListProfileReels(ctx context.Context, userID, cursor string) (instagram.ProfileReelsPage, error) {
	if p.viewsPaused == nil {
		return p.FixtureProvider.ListProfileReels(ctx, userID, cursor)
	}
	close(p.viewsPaused)
	<-ctx.Done()
	return instagram.ProfileReelsPage{}, context.Cause(ctx)
}

func TestIGCanFinishSearchAndContinueTheSameRun(t *testing.T) {
	for _, tc := range []struct {
		name      string
		pauseAt   string
		stopViews bool
	}{
		{name: "reads the discovered Reels", pauseAt: "page-2"},
		{name: "finishes before finding any Reels"},
		{name: "can still stop while reading views", pauseAt: "page-2", stopViews: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w *igWorld
			w = newIGWorld(t, withIG(&w))
			w.fixture.ServeBody(instagram.EndpointSearch, instagram.SearchKey(igTag, ""), igSearchBody(t, "page-2"))
			provider := pausedIGProvider{
				FixtureProvider: w.fixture, pauseAt: tc.pauseAt, searchPaused: make(chan struct{}),
			}
			if tc.stopViews {
				provider.viewsPaused = make(chan struct{})
			}
			w.runner = service.NewIGRunner(w.repo, func() service.IGRunProvider { return provider },
				engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 25})

			status, started := w.post("/api/instagram/runs", "application/json", `{"hashtag":"cars"}`)
			if status != http.StatusAccepted {
				t.Fatalf("start = %d %v", status, started)
			}
			runPath := "/api/instagram/runs/" + jsonNumber(started["id"].(float64))
			finishPath := runPath + "/finish-search"
			if status, _ := w.post(finishPath, "application/json", "{}"); status != http.StatusConflict {
				t.Fatalf("finish queued search = %d, want 409", status)
			}

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			done := make(chan struct{})
			var ran bool
			var runErr error
			go func() {
				defer close(done)
				ran, runErr = w.runner.RunNext(ctx)
			}()
			defer func() { cancel(); <-done }()
			await := func(ch <-chan struct{}, step string) {
				t.Helper()
				select {
				case <-ch:
				case <-ctx.Done():
					t.Fatalf("timed out waiting for %s", step)
				}
			}
			await(provider.searchPaused, "a search request")
			if status, _ := w.post(finishPath, "application/json", "{}"); status != http.StatusAccepted {
				t.Fatalf("finish active search = %d, want 202", status)
			}
			if tc.stopViews {
				await(provider.viewsPaused, "a Reels tab request")
				if status, _ := w.post(finishPath, "application/json", "{}"); status != http.StatusConflict {
					t.Fatalf("finish search during views = %d, want 409", status)
				}
				if status, _ := w.post(runPath+"/stop", "application/json", "{}"); status != http.StatusAccepted {
					t.Fatalf("stop while reading views = %d, want 202", status)
				}
			}
			await(done, "the run to finish")
			if !ran || runErr != nil {
				t.Fatalf("run next: ran %v, err %v", ran, runErr)
			}

			_, response := w.get(runPath)
			run := response["run"].(map[string]any)
			wantCount, wantViews := float64(0), float64(0)
			var wantCalls []instagram.Call
			if tc.pauseAt != "" {
				wantCalls = append(wantCalls, instagram.Call{Endpoint: instagram.EndpointSearch, Key: instagram.SearchKey(igTag, "")})
				if !tc.stopViews {
					wantCalls = append(wantCalls, instagram.Call{Endpoint: instagram.EndpointProfileReels, Key: instagram.ProfileReelsKey(igPrince.ID, "")})
					wantCount, wantViews = 2, 43387+4029
				}
			}
			if !slices.Equal(w.fixture.Calls(), wantCalls) {
				t.Errorf("fixture calls = %v, want %v", w.fixture.Calls(), wantCalls)
			}
			if tc.stopViews {
				if run["status"] != "stopped" || run["stopReason"] != "cancelled" {
					t.Errorf("run = %v, want stopped as cancelled", run)
				}
				return
			}
			total, _ := response["total"].(map[string]any)
			if run["status"] != "succeeded" || run["step"] != "owners" || total["counted"] != wantCount || total["totalViews"] != wantViews {
				t.Errorf("result = %v, want succeeded with %.0f Reels and %.0f views", response, wantCount, wantViews)
			}
		})
	}
}

func TestIGARunIsQueuedThenReadWithItsTotal(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, withIG(&w))

	status, started := w.post("/api/instagram/runs", "application/json", `{"hashtag":"#Cars"}`)
	if status != http.StatusAccepted {
		t.Fatalf("start = %d %v, want 202", status, started)
	}
	id := started["id"].(float64)
	runPath := "/api/instagram/runs/" + jsonNumber(id)

	_, queued := w.get(runPath)
	run := queued["run"].(map[string]any)
	if run["status"] != "queued" || run["queuePosition"] != float64(1) || queued["total"] != nil {
		t.Fatalf("queued run = %v, want queued first in line without a total", queued)
	}

	w.runNext()

	status, done := w.get(runPath)
	if status != http.StatusOK {
		t.Fatalf("get run = %d", status)
	}
	run = done["run"].(map[string]any)
	total, _ := done["total"].(map[string]any)
	if run["status"] != "succeeded" || total == nil || total["totalViews"] != float64(43387+4029) {
		t.Fatalf("finished run = %v, want succeeded with the total of both Reels", done)
	}
	if _, err := time.Parse(time.RFC3339, run["finishedAt"].(string)); err != nil {
		t.Errorf("finishedAt = %v, want an RFC3339 time", run["finishedAt"])
	}
	if active, ok := done["activeOwners"].([]any); !ok || len(active) != 0 {
		t.Errorf("activeOwners of a finished run = %v, want an empty list", done["activeOwners"])
	}
	reels := total["reels"].([]any)
	first := reels[0].(map[string]any)
	if !strings.HasPrefix(first["permalink"].(string), "https://www.instagram.com/reel/") || first["ownerUsername"] != igPrince.Username {
		t.Errorf("reel = %v", first)
	}

	_, overview := w.get("/api/instagram/hashtags/cars")
	if overview["total"].(map[string]any)["totalViews"] != float64(43387+4029) || overview["lastRun"] == nil {
		t.Errorf("hashtag = %v, want the stored total and the last run", overview)
	}
	_, history := w.get("/api/instagram/hashtags/cars/history")
	if runs := history["runs"].([]any); len(runs) != 1 || runs[0].(map[string]any)["totalAfter"] != float64(43387+4029) {
		t.Errorf("history = %v", history)
	}
}

func jsonNumber(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

func TestIGTheSameHashtagCannotBeQueuedTwice(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, withIG(&w))
	w.post("/api/instagram/runs", "application/json", `{"hashtag":"cars"}`)

	status, body := w.post("/api/instagram/runs", "application/json", `{"hashtag":"#CARS"}`)

	if status != http.StatusConflict || !strings.Contains(body["error"].(string), "#cars") {
		t.Errorf("second start = %d %v, want 409 naming the hashtag", status, body)
	}
}

func TestIGAHashtagThatIsNotOneIsRefused(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, withIG(&w))

	status, body := w.post("/api/instagram/runs", "application/json", `{"hashtag":"star wars"}`)

	if status != http.StatusBadRequest || body["error"] == "" {
		t.Errorf("start = %d %v, want 400 with a message", status, body)
	}
}

func TestIGAStartThatIsNotJSONIsRefusedAndQueuesNothing(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, withIG(&w))

	status, _ := w.post("/api/instagram/runs", "text/plain", `{"hashtag":"cars"}`)

	if status != http.StatusUnsupportedMediaType {
		t.Errorf("start = %d, want 415", status)
	}
	if _, list := w.get("/api/instagram/runs"); len(list["runs"].([]any)) != 0 {
		t.Errorf("runs = %v, want none", list)
	}
}

func TestIGAnUnknownRunIsNotFound(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, withIG(&w))

	for _, path := range []string{"/api/instagram/runs/404", "/api/instagram/runs/abc"} {
		if status, _ := w.get(path); status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, status)
		}
	}
}

func TestIGStoppingAQueuedRunEndsItAsCancelled(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, withIG(&w))
	_, started := w.post("/api/instagram/runs", "application/json", `{"hashtag":"cars"}`)
	path := "/api/instagram/runs/" + jsonNumber(started["id"].(float64))

	if status, _ := w.post(path+"/stop", "application/json", `{}`); status != http.StatusAccepted {
		t.Fatalf("stop = %d, want 202", status)
	}

	_, detail := w.get(path)
	if run := detail["run"].(map[string]any); run["status"] != "stopped" || run["stopReason"] != "cancelled" {
		t.Errorf("run = %v, want stopped, cancelled", run)
	}
}

func TestIGRoutesAreForbiddenWhenInstagramIsNotEnabled(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, func(h *Handler) *Handler {
		return withIG(&w)(h).WithEnabledPlatforms([]string{"tiktok"})
	})

	if status, _ := w.post("/api/instagram/runs", "application/json", `{"hashtag":"cars"}`); status != http.StatusForbidden {
		t.Errorf("start = %d, want 403", status)
	}
	if status, _ := w.get("/api/instagram/hashtags/cars"); status != http.StatusForbidden {
		t.Errorf("hashtag = %d, want 403", status)
	}
}

func TestIGAServerWithoutARunnerOrAConfigSaysSo(t *testing.T) {
	w := newIGWorld(t, func(h *Handler) *Handler { return h })
	if status, _ := w.post("/api/instagram/runs", "application/json", `{"hashtag":"cars"}`); status != http.StatusServiceUnavailable {
		t.Errorf("start without a runner = %d, want 503", status)
	}

	w = newIGWorld(t, func(h *Handler) *Handler {
		return h.WithInstagram(InstagramRuns{Unavailable: "Konfigurasi Instagram belum siap."})
	})
	status, body := w.post("/api/instagram/runs", "application/json", `{"hashtag":"cars"}`)
	if status != http.StatusServiceUnavailable || body["error"] != "Konfigurasi Instagram belum siap." {
		t.Errorf("start with no config = %d %v, want 503 with the message", status, body)
	}
}

func TestIGHealthReportsNoApifyRateLimitForInstagram(t *testing.T) {
	var w *igWorld
	w = newIGWorld(t, withIG(&w))

	_, health := w.get("/api/health")

	limits := health["rateLimits"].(map[string]any)
	if _, ok := limits["instagram"]; ok {
		t.Errorf("rateLimits = %v, want no instagram entry: Instagram runs are paced by the engine, not this limiter", limits)
	}
	if _, ok := limits["facebook"]; !ok {
		t.Errorf("rateLimits = %v, want facebook still limited", limits)
	}
}
