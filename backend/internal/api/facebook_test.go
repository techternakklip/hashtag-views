package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/fbengine"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

const fbTag = "starwars"

var (
	fbAlice  = facebook.Owner{ID: "1001", Name: "Alice"}
	fbLimits = fbengine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 40, MaxProfilePages: 10, StopSearchAfterEmptyPages: 5}
)

func fbJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fbSearchBody is a search page with Alice's tagged videos, pointing on to next.
func fbSearchBody(t *testing.T, next string, ids ...string) []byte {
	t.Helper()
	edges := make([]any, len(ids))
	for i, id := range ids {
		edges[i] = map[string]any{"rendering_strategy": map[string]any{"view_model": map[string]any{"story": map[string]any{
			"post_id": "p" + id, "creation_time": 1796000000, "permalink_url": "https://www.facebook.com/reel/" + id,
			"actors":         []any{map[string]any{"id": fbAlice.ID, "name": fbAlice.Name}},
			"attachments":    []any{map[string]any{"media": map[string]any{"__typename": "Video", "id": id}}},
			"comet_sections": map[string]any{"content": map[string]any{"story": map[string]any{"message": map[string]any{"text": "May the force #StarWars"}}}},
		}}}}
	}
	return fbJSON(t, map[string]any{"data": map[string]any{"serpResponse": map[string]any{"results": map[string]any{
		"edges": edges, "page_info": map[string]any{"has_next_page": next != "", "end_cursor": next},
	}}}})
}

// fbTabBody is Alice's whole Reels tab: each video ID with its label.
func fbTabBody(t *testing.T, reels ...[2]string) []byte {
	t.Helper()
	edges := make([]any, len(reels))
	for i, r := range reels {
		edges[i] = map[string]any{"profile_reel_node": map[string]any{"node": map[string]any{
			"creation_time": 1796000000, "video": map[string]any{"id": r[0]},
			"attachments": []any{map[string]any{"media": map[string]any{"play_count_reduced": r[1]}}},
		}}}
	}
	return fbJSON(t, map[string]any{"data": map[string]any{"node": map[string]any{
		"section_type":    "REELS",
		"nav_collections": map[string]any{"nodes": []any{map[string]any{"id": "col"}}},
		"all_collections": map[string]any{"nodes": []any{map[string]any{"style_renderer": map[string]any{"collection": map[string]any{
			"aggregated_fb_shorts": map[string]any{"edges": edges, "page_info": map[string]any{"has_next_page": false, "end_cursor": ""}},
		}}}}},
	}}})
}

type fbWorld struct {
	t       *testing.T
	repo    *store.Repository
	fixture *facebook.FixtureProvider
	runner  *service.FBRunner
	srv     *httptest.Server
}

func newFBWorld(t *testing.T, configure func(h *Handler) *Handler) *fbWorld {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("OpenSQLite error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := store.NewRepository(db)

	p := facebook.NewFixtureProvider(os.DirFS("../facebook/testdata"))
	p.ServeBody(facebook.EndpointSearch, facebook.SearchKey(fbTag, ""), fbSearchBody(t, "", "v1", "v2"))
	p.ServeBody(facebook.EndpointReelsSection, facebook.ReelsKey(fbAlice.ID, ""), fbTabBody(t, [2]string{"v1", "229K"}, [2]string{"v2", "1.7M"}))
	runner := service.NewFBRunner(repo, func(bool) service.FBRunProvider { return p }, fbLimits)

	handler := NewHandler(repo)
	handler = configure(handler)
	srv := httptest.NewServer(NewRouter(handler, RouterOptions{AllowedOrigin: "http://localhost:5173"}))
	t.Cleanup(srv.Close)
	return &fbWorld{t: t, repo: repo, fixture: p, runner: runner, srv: srv}
}

func withFB(w **fbWorld) func(h *Handler) *Handler {
	return func(h *Handler) *Handler {
		return h.WithFacebook(FacebookRuns{
			Wake:         func() {},
			Stop:         func(id int64) { (*w).runner.Stop(id) },
			FinishSearch: func(ctx context.Context, id int64) error { return (*w).runner.FinishSearch(ctx, id) },
			Events:       func(id int64) []service.FBRunEvent { return (*w).runner.Events(id) },
			ActiveOwners: func(id int64) []service.FBActiveOwner { return (*w).runner.ActiveOwners(id) },
		})
	}
}

func (w *fbWorld) post(path, contentType, body string) (int, map[string]any) {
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

func (w *fbWorld) get(path string) (int, map[string]any) {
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

func (w *fbWorld) runNext() {
	w.t.Helper()
	if ran, err := w.runner.RunNext(context.Background()); err != nil || !ran {
		w.t.Fatalf("run next: ran %v, err %v", ran, err)
	}
}

func TestFBARunIsQueuedThenReadWithItsRoundedTotalAndLabels(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, withFB(&w))

	status, started := w.post("/api/facebook/runs", "application/json", `{"hashtag":"#StarWars"}`)
	if status != http.StatusAccepted {
		t.Fatalf("start = %d %v, want 202", status, started)
	}
	runPath := "/api/facebook/runs/" + jsonNumber(started["id"].(float64))

	_, queued := w.get(runPath)
	if run := queued["run"].(map[string]any); run["status"] != "queued" || run["queuePosition"] != float64(1) || queued["total"] != nil {
		t.Fatalf("queued run = %v, want queued first in line without a total", queued)
	}

	w.runNext()

	status, done := w.get(runPath)
	if status != http.StatusOK {
		t.Fatalf("get run = %d", status)
	}
	run := done["run"].(map[string]any)
	total, _ := done["total"].(map[string]any)
	if run["status"] != "succeeded" || total == nil || total["totalViews"] != float64(229_000+1_700_000) || total["rounded"] != true {
		t.Fatalf("finished run = %v, want succeeded with the rounded total of both Reels", done)
	}
	if _, err := time.Parse(time.RFC3339, run["finishedAt"].(string)); err != nil {
		t.Errorf("finishedAt = %v, want an RFC3339 time", run["finishedAt"])
	}
	if events, ok := done["events"].([]any); !ok || len(events) != 0 {
		t.Errorf("events of a finished run = %v, want an empty list", done["events"])
	}
	if active, ok := done["activeOwners"].([]any); !ok || len(active) != 0 {
		t.Errorf("activeOwners of a finished run = %v, want an empty list", done["activeOwners"])
	}
	labels := map[string]any{}
	for _, r := range total["reels"].([]any) {
		reel := r.(map[string]any)
		labels[reel["videoId"].(string)] = reel["viewsLabel"]
		if reel["permalink"] != "https://www.facebook.com/reel/"+reel["videoId"].(string) || reel["ownerName"] != "Alice" || reel["ownerId"] != "1001" {
			t.Errorf("reel = %v", reel)
		}
	}
	if labels["v1"] != "229K" || labels["v2"] != "1.7M" {
		t.Errorf("labels = %v", labels)
	}

	_, overview := w.get("/api/facebook/hashtags/starwars")
	if overview["total"].(map[string]any)["totalViews"] != float64(1_929_000) || overview["lastRun"] == nil || overview["activeRun"] != nil {
		t.Errorf("hashtag = %v, want the stored total and the last run", overview)
	}
	_, history := w.get("/api/facebook/hashtags/starwars/history")
	if runs := history["runs"].([]any); len(runs) != 1 || runs[0].(map[string]any)["totalAfter"] != float64(1_929_000) {
		t.Errorf("history = %v", history)
	}
	_, list := w.get("/api/facebook/runs")
	if runs := list["runs"].([]any); len(runs) != 1 || runs[0].(map[string]any)["requestsSent"] != float64(2) {
		t.Errorf("runs = %v", list)
	}
}

func TestFBCanFinishSearchAndContinueTheSameRun(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, withFB(&w))
	w.fixture.ServeBody(facebook.EndpointSearch, facebook.SearchKey(fbTag, ""), fbSearchBody(t, "page-2", "v1"))
	w.fixture.ServeBody(facebook.EndpointSearch, facebook.SearchKey(fbTag, "page-2"), fbSearchBody(t, "", "v2"))
	_, started := w.post("/api/facebook/runs", "application/json", `{"hashtag":"starwars"}`)
	runPath := "/api/facebook/runs/" + jsonNumber(started["id"].(float64))
	if status, _ := w.post(runPath+"/finish-search", "application/json", "{}"); status != http.StatusConflict {
		t.Fatalf("finish queued search = %d, want 409", status)
	}
	w.runner = service.NewFBRunner(w.repo, func(bool) service.FBRunProvider {
		return finishOnPage{FixtureProvider: w.fixture, page: "page-2", finish: func() {
			if status, body := w.post(runPath+"/finish-search", "application/json", "{}"); status != http.StatusAccepted {
				t.Errorf("finish active search = %d %v, want 202", status, body)
			}
		}}
	}, fbLimits)

	w.runNext()

	_, done := w.get(runPath)
	total := done["total"].(map[string]any)
	if done["run"].(map[string]any)["status"] != "succeeded" || total["totalViews"] != float64(229_000) || len(total["reels"].([]any)) != 1 {
		t.Errorf("run = %v, want succeeded with v1 only", done)
	}
}

func TestFBARunningRunShowsTheOwnersBeingRead(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, withFB(&w))
	_, started := w.post("/api/facebook/runs", "application/json", `{"hashtag":"starwars"}`)
	runPath := "/api/facebook/runs/" + jsonNumber(started["id"].(float64))
	var seen map[string]any
	w.runner = service.NewFBRunner(w.repo, func(bool) service.FBRunProvider {
		return onOwnerReels{FixtureProvider: w.fixture, read: func() { _, seen = w.get(runPath) }}
	}, fbLimits)

	w.runNext()

	active, ok := seen["activeOwners"].([]any)
	if !ok || len(active) != 1 {
		t.Fatalf("activeOwners while Alice is read = %v, want one owner", seen["activeOwners"])
	}
	if o := active[0].(map[string]any); o["owner"] != "Alice" || o["page"] != float64(0) {
		t.Errorf("active owner = %v, want Alice on page 0", o)
	}
}

type onOwnerReels struct {
	*facebook.FixtureProvider
	read func()
}

func (p onOwnerReels) OwnerReels(ctx context.Context, ownerID, collectionID, cursor string) (facebook.ReelsPage, error) {
	p.read()
	return p.FixtureProvider.OwnerReels(ctx, ownerID, collectionID, cursor)
}

type finishOnPage struct {
	*facebook.FixtureProvider
	page   string
	finish func()
}

func (p finishOnPage) SearchVideos(ctx context.Context, tag, cursor string) (facebook.SearchPage, error) {
	if cursor == p.page {
		p.finish()
	}
	return p.FixtureProvider.SearchVideos(ctx, tag, cursor)
}

func TestFBTheSameHashtagCannotBeQueuedTwice(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, withFB(&w))
	w.post("/api/facebook/runs", "application/json", `{"hashtag":"starwars"}`)

	status, body := w.post("/api/facebook/runs", "application/json", `{"hashtag":"#STARWARS"}`)

	if status != http.StatusConflict || !strings.Contains(body["error"].(string), "#starwars") {
		t.Errorf("second start = %d %v, want 409 naming the hashtag", status, body)
	}
}

func TestFBAHashtagThatIsNotOneIsRefused(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, withFB(&w))

	status, body := w.post("/api/facebook/runs", "application/json", `{"hashtag":"star wars"}`)

	if status != http.StatusBadRequest || body["error"] == "" {
		t.Errorf("start = %d %v, want 400 with a message", status, body)
	}
}

func TestFBAStartThatIsNotJSONIsRefusedAndQueuesNothing(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, withFB(&w))

	status, _ := w.post("/api/facebook/runs", "text/plain", `{"hashtag":"starwars"}`)

	if status != http.StatusUnsupportedMediaType {
		t.Errorf("start = %d, want 415", status)
	}
	if _, list := w.get("/api/facebook/runs"); len(list["runs"].([]any)) != 0 {
		t.Errorf("runs = %v, want none", list)
	}
}

func TestFBAnUnknownRunIsNotFound(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, withFB(&w))

	for _, path := range []string{"/api/facebook/runs/404", "/api/facebook/runs/abc"} {
		if status, _ := w.get(path); status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, status)
		}
	}
	for _, path := range []string{"/api/facebook/runs/404/stop", "/api/facebook/runs/404/finish-search"} {
		if status, _ := w.post(path, "application/json", "{}"); status != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, status)
		}
	}
}

func TestFBStoppingAQueuedRunEndsItAsCancelled(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, withFB(&w))
	_, started := w.post("/api/facebook/runs", "application/json", `{"hashtag":"starwars"}`)
	path := "/api/facebook/runs/" + jsonNumber(started["id"].(float64))

	if status, _ := w.post(path+"/stop", "application/json", `{}`); status != http.StatusAccepted {
		t.Fatalf("stop = %d, want 202", status)
	}

	_, detail := w.get(path)
	if run := detail["run"].(map[string]any); run["status"] != "stopped" || run["stopReason"] != "cancelled" {
		t.Errorf("run = %v, want stopped, cancelled", run)
	}
	if status, _ := w.post(path+"/stop", "application/json", `{}`); status != http.StatusConflict {
		t.Errorf("second stop = %d, want 409", status)
	}
}

func TestFBRoutesAreForbiddenWhenFacebookIsNotEnabled(t *testing.T) {
	var w *fbWorld
	w = newFBWorld(t, func(h *Handler) *Handler {
		return withFB(&w)(h).WithEnabledPlatforms([]string{"tiktok"})
	})

	if status, _ := w.post("/api/facebook/runs", "application/json", `{"hashtag":"starwars"}`); status != http.StatusForbidden {
		t.Errorf("start = %d, want 403", status)
	}
	if status, _ := w.get("/api/facebook/hashtags/starwars"); status != http.StatusForbidden {
		t.Errorf("hashtag = %d, want 403", status)
	}
}

func TestFBAServerWithoutARunnerOrAConfigSaysSo(t *testing.T) {
	w := newFBWorld(t, func(h *Handler) *Handler { return h })
	if status, _ := w.post("/api/facebook/runs", "application/json", `{"hashtag":"starwars"}`); status != http.StatusServiceUnavailable {
		t.Errorf("start without a runner = %d, want 503", status)
	}

	w = newFBWorld(t, func(h *Handler) *Handler {
		return h.WithFacebook(FacebookRuns{Unavailable: "Konfigurasi Facebook belum siap."})
	})
	status, body := w.post("/api/facebook/runs", "application/json", `{"hashtag":"starwars"}`)
	if status != http.StatusServiceUnavailable || body["error"] != "Konfigurasi Facebook belum siap." {
		t.Errorf("start with no config = %d %v, want 503 with the message", status, body)
	}
}
