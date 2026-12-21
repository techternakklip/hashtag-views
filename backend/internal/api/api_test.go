package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"meta-hashtag-views/internal/domain"
	"meta-hashtag-views/internal/ratelimit"
	"meta-hashtag-views/internal/store"
	"meta-hashtag-views/internal/tiktok"
)

// The Apify runner is removed, and Facebook's shared screens (summary, videos,
// export, tracked hashtags) read our own engine's fb_* tables.
func TestAPIFacebookScreensReadTheEngineTablesAndApifyIsGone(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("OpenSQLite error: %v", err)
	}
	defer db.Close()

	repo := store.NewRepository(db)

	router := NewRouter(NewHandler(repo).WithEnabledPlatforms([]string{"facebook"}), RouterOptions{
		AllowedOrigin: "http://localhost:5173",
	})
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health failed: %v", err)
	}
	defer resp.Body.Close()
	var health struct {
		RateLimits map[string]any `json:"rateLimits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("health = %d %v", resp.StatusCode, err)
	}
	if _, ok := health.RateLimits["facebook"]; ok {
		t.Errorf("rateLimits = %v, want no facebook Apify limit", health.RateLimits)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing expected security headers: %v", resp.Header)
	}

	// The Apify runner is gone: /api/runs does not exist any more.
	for _, path := range []string{"/api/runs", "/api/runs/1"} {
		postResp, err := http.Post(srv.URL+path, "application/json", bytes.NewBufferString(`{"hashtag":"gta","platforms":["facebook"]}`))
		if err != nil {
			t.Fatalf("POST %s failed: %v", path, err)
		}
		postResp.Body.Close()
		if postResp.StatusCode != http.StatusNotFound && postResp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("POST %s = %d, want 404 or 405: the Apify routes are removed", path, postResp.StatusCode)
		}
	}

	ctx := context.Background()
	views := func(n int64) *int64 { return &n }
	runID, _, err := repo.FBCreateRun(ctx, "gta", true, 1000)
	if err != nil {
		t.Fatal(err)
	}
	snap := func(id string, n *int64, label, status string) store.FBSnapshotRow {
		return store.FBSnapshotRow{
			RunID: runID, Hashtag: "gta", VideoID: id, OwnerID: "1", OwnerName: "Page " + id,
			Caption: "#gta", PostedAt: 900, Permalink: "https://www.facebook.com/reel/" + id + "/",
			PlayCount: n, PlayCountLabel: label, Status: status, Source: "search", CreatedAt: 1100,
		}
	}
	if err := repo.FBFinishRunWithSnapshots(ctx, runID, store.FBRunEnd{Status: "succeeded", FinishedAt: 1200}, []store.FBSnapshotRow{
		snap("v1", views(229000), "229K", "counted"),
		snap("v2", views(1500000), "1.5M", "counted"),
		snap("v3", nil, "", "not_found"),
	}); err != nil {
		t.Fatal(err)
	}

	sumResp, err := http.Get(srv.URL + "/api/hashtags/gta/summary?platform=facebook")
	if err != nil {
		t.Fatalf("GET summary failed: %v", err)
	}
	defer sumResp.Body.Close()
	var summary domain.HashtagSummary
	if err := json.NewDecoder(sumResp.Body).Decode(&summary); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if summary.GrandTotalViews != 1729000 || summary.TotalVideos != 3 || summary.VideosMissingViews != 1 ||
		summary.Disclaimer != store.FBSummaryDisclaimer {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	vidResp, err := http.Get(srv.URL + "/api/hashtags/gta/videos?platform=facebook&sort=views_desc")
	if err != nil {
		t.Fatalf("GET videos failed: %v", err)
	}
	defer vidResp.Body.Close()
	var vidBody struct {
		Count  int                   `json:"count"`
		Videos []domain.VideoViewRow `json:"videos"`
	}
	if err := json.NewDecoder(vidResp.Body).Decode(&vidBody); err != nil {
		t.Fatalf("decode videos: %v", err)
	}
	if vidBody.Count != 3 || vidBody.Videos[0].VideoID != "v2" || vidBody.Videos[0].AuthorName != "Page v2" ||
		vidBody.Videos[0].Permalink != "https://www.facebook.com/reel/v2/" || vidBody.Videos[2].ViewsCount != nil {
		t.Fatalf("unexpected videos: %+v", vidBody)
	}

	csvResp, err := http.Get(srv.URL + "/api/hashtags/gta/export?format=csv&platform=facebook")
	if err != nil {
		t.Fatalf("GET export csv failed: %v", err)
	}
	defer csvResp.Body.Close()
	if csvResp.StatusCode != http.StatusOK {
		t.Fatalf("export csv status = %d, want 200", csvResp.StatusCode)
	}
	var rawCSV bytes.Buffer
	_, _ = rawCSV.ReadFrom(csvResp.Body)
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(rawCSV.Bytes(), []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil {
		t.Fatalf("parse exported csv: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("expected 4 CSV rows (header + 3 videos), got %d", len(rows))
	}
	if sheet := getXLSXSheet(t, srv.URL+"/api/hashtags/gta/export?format=xlsx&platform=facebook", "hashtag-gta-facebook-views.xlsx"); !strings.Contains(sheet, `<row r="4">`) || strings.Contains(sheet, `<row r="5">`) {
		t.Fatalf("expected an xlsx sheet with header + 3 videos, got %s", sheet)
	}
	if resp, err := http.Get(srv.URL + "/api/hashtags/gta/export?format=pdf&platform=facebook"); err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("export pdf = %v %v, want 400", resp, err)
	}

	tagResp, err := http.Get(srv.URL + "/api/hashtags?platform=facebook")
	if err != nil {
		t.Fatalf("GET hashtags failed: %v", err)
	}
	defer tagResp.Body.Close()
	var tags struct {
		Hashtags []domain.TrackedHashtag `json:"hashtags"`
	}
	if err := json.NewDecoder(tagResp.Body).Decode(&tags); err != nil {
		t.Fatalf("decode hashtags: %v", err)
	}
	if len(tags.Hashtags) != 1 || tags.Hashtags[0].Hashtag != "gta" || tags.Hashtags[0].GrandTotalViews != 1729000 ||
		tags.Hashtags[0].FacebookViews != 1729000 || tags.Hashtags[0].LastRunStatus != "succeeded" {
		t.Fatalf("unexpected tracked hashtags: %+v", tags.Hashtags)
	}
}

func TestMiddlewareRecoveryHandlesPanic(t *testing.T) {
	silentLogger := slog.New(slog.NewTextHandler(io.Discard, nil))
	panicking := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic("simulated failure")
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	withRecovery(panicking, silentLogger).ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("got status %d, want 500", rr.Code)
	}
}

func TestAPITikTokDirectFetchSummaryAndExport(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "tiktok-api.db"))
	if err != nil {
		t.Fatalf("OpenSQLite error: %v", err)
	}
	defer db.Close()

	upstreamTikTok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("challengeName") {
		case "kuliner":
			_, _ = w.Write([]byte(`{"statusCode":0,"extra":{"now":1795164626000},"challengeInfo":{"challenge":{"title":"kuliner"},"statsV2":{"videoCount":"4721643","viewCount":"84098188263"}}}`))
		case "tidakada":
			_, _ = w.Write([]byte(`{"statusCode":10205,"statusMsg":"challenge not found"}`))
		default:
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer upstreamTikTok.Close()

	repo := store.NewRepository(db)

	handler := NewHandler(repo).
		WithTikTokClient(tiktok.NewClient(upstreamTikTok.URL)).
		WithTikTokMinInterval(0)
	srv := httptest.NewServer(NewRouter(handler, RouterOptions{}))
	defer srv.Close()

	resp1, err := http.Post(srv.URL+"/api/tiktok/fetch", "application/json", bytes.NewBufferString(`{"hashtag":"#Kuliner"}`))
	if err != nil {
		t.Fatalf("POST /api/tiktok/fetch failed: %v", err)
	}
	defer resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("fetch status = %d, want 200", resp1.StatusCode)
	}

	var fetched struct {
		Hashtag string                `json:"hashtag"`
		Summary domain.HashtagSummary `json:"summary"`
	}
	if err := json.NewDecoder(resp1.Body).Decode(&fetched); err != nil {
		t.Fatalf("decode fetch response: %v", err)
	}
	if fetched.Hashtag != "kuliner" || !fetched.Summary.IsAggregateOnly || fetched.Summary.GrandTotalViews != 84098188263 || fetched.Summary.TotalVideos != 4721643 {
		t.Fatalf("unexpected fetch response: %+v", fetched)
	}

	respNF, err := http.Post(srv.URL+"/api/tiktok/fetch", "application/json", bytes.NewBufferString(`{"hashtag":"tidakada"}`))
	if err != nil {
		t.Fatalf("POST /api/tiktok/fetch (10205) failed: %v", err)
	}
	respNF.Body.Close()
	if respNF.StatusCode != http.StatusNotFound {
		t.Fatalf("statusCode 10205 HTTP status = %d, want 404", respNF.StatusCode)
	}

	sumResp, err := http.Get(srv.URL + "/api/hashtags/kuliner/summary?platform=tiktok")
	if err != nil {
		t.Fatalf("GET tiktok summary failed: %v", err)
	}
	defer sumResp.Body.Close()
	var sum domain.HashtagSummary
	if err := json.NewDecoder(sumResp.Body).Decode(&sum); err != nil {
		t.Fatalf("decode tiktok summary: %v", err)
	}
	if !sum.IsAggregateOnly || sum.GrandTotalViews != 84098188263 {
		t.Fatalf("unexpected tiktok summary: %+v", sum)
	}

	csvResp, err := http.Get(srv.URL + "/api/hashtags/kuliner/export?format=csv&platform=tiktok")
	if err != nil {
		t.Fatalf("GET tiktok export csv failed: %v", err)
	}
	defer csvResp.Body.Close()
	if csvResp.StatusCode != http.StatusOK {
		t.Fatalf("tiktok export csv status = %d, want 200", csvResp.StatusCode)
	}
	var rawCSV bytes.Buffer
	_, _ = rawCSV.ReadFrom(csvResp.Body)
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(rawCSV.Bytes(), []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil {
		t.Fatalf("parse tiktok csv: %v", err)
	}
	if len(rows) != 2 || rows[0][0] != "snapshot_id" || rows[1][4] != "84098188263" {
		t.Fatalf("unexpected tiktok csv rows: %+v", rows)
	}
	if sheet := getXLSXSheet(t, srv.URL+"/api/hashtags/kuliner/export?format=xlsx&platform=tiktok", "hashtag-kuliner-tiktok-views.xlsx"); !strings.Contains(sheet, "<v>84098188263</v>") {
		t.Fatalf("expected the tiktok xlsx to hold the total views, got %s", sheet)
	}
}

// getXLSXSheet downloads an .xlsx export and returns its sheet's XML.
func getXLSXSheet(t *testing.T, url, filename string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d %s", url, resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Errorf("content type = %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="`+filename+`"` {
		t.Errorf("content disposition = %q", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("xlsx is not a zip: %v", err)
	}
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			sheet, _ := io.ReadAll(rc)
			return string(sheet)
		}
	}
	t.Fatal("xlsx has no sheet")
	return ""
}

func TestAPIRateLimitEnforcementAndCooldown(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "rl-api.db"))
	if err != nil {
		t.Fatalf("OpenSQLite error: %v", err)
	}
	defer db.Close()

	upstreamTikTok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("challengeName") == "throttle" {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"statusCode":0,"extra":{"now":1795164626000},"challengeInfo":{"challenge":{"title":"kuliner"},"statsV2":{"videoCount":"100","viewCount":"5000"}}}`))
	}))
	defer upstreamTikTok.Close()

	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	lim := ratelimit.NewLimiter(map[domain.Platform]ratelimit.Policy{
		domain.PlatformTikTok: {
			Limit:           2,
			Window:          10 * time.Minute,
			DefaultCooldown: 5 * time.Minute,
		},
	}).WithClock(func() time.Time { return now })

	repo := store.NewRepository(db)

	handler := NewHandler(repo).
		WithTikTokClient(tiktok.NewClient(upstreamTikTok.URL)).
		WithRateLimiter(lim).
		WithTikTokMinInterval(0).
		WithTikTokCacheTTL(0)
	srv := httptest.NewServer(NewRouter(handler, RouterOptions{}))
	defer srv.Close()

	rlResp, err := http.Get(srv.URL + "/api/rate-limits")
	if err != nil {
		t.Fatalf("GET /api/rate-limits failed: %v", err)
	}
	defer rlResp.Body.Close()
	if rlResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/rate-limits status = %d, want 200", rlResp.StatusCode)
	}
	var rlBody struct {
		Limits map[domain.Platform]ratelimit.Status `json:"limits"`
	}
	if err := json.NewDecoder(rlResp.Body).Decode(&rlBody); err != nil {
		t.Fatalf("decode rate-limits: %v", err)
	}
	if rlBody.Limits[domain.PlatformTikTok].Remaining != 2 || rlBody.Limits[domain.PlatformTikTok].Limit != 2 {
		t.Fatalf("unexpected initial tiktok quota: %+v", rlBody.Limits[domain.PlatformTikTok])
	}

	r1, err := http.Post(srv.URL+"/api/tiktok/fetch", "application/json", bytes.NewBufferString(`{"hashtag":"kuliner"}`))
	if err != nil {
		t.Fatalf("fetch 1 failed: %v", err)
	}
	var body1 struct {
		RateLimit ratelimit.Status `json:"rateLimit"`
	}
	_ = json.NewDecoder(r1.Body).Decode(&body1)
	r1.Body.Close()
	if r1.StatusCode != http.StatusOK || body1.RateLimit.Remaining != 1 {
		t.Fatalf("fetch 1 unexpected: status=%d rl=%+v", r1.StatusCode, body1.RateLimit)
	}

	r2, err := http.Post(srv.URL+"/api/tiktok/fetch", "application/json", bytes.NewBufferString(`{"hashtag":"throttle"}`))
	if err != nil {
		t.Fatalf("fetch 2 failed: %v", err)
	}
	var body2 struct {
		RateLimit ratelimit.Status `json:"rateLimit"`
	}
	_ = json.NewDecoder(r2.Body).Decode(&body2)
	r2.Body.Close()
	if r2.StatusCode != http.StatusTooManyRequests || !body2.RateLimit.UpstreamBlocked || body2.RateLimit.RetryAfterSeconds != 120 {
		t.Fatalf("fetch 2 unexpected: status=%d rl=%+v", r2.StatusCode, body2.RateLimit)
	}

	r3, err := http.Post(srv.URL+"/api/tiktok/fetch", "application/json", bytes.NewBufferString(`{"hashtag":"kuliner"}`))
	if err != nil {
		t.Fatalf("fetch 3 failed: %v", err)
	}
	r3.Body.Close()
	if r3.StatusCode != http.StatusTooManyRequests || r3.Header.Get("Retry-After") != "120" {
		t.Fatalf("fetch 3 expected 429 Retry-After=120, got status=%d header=%q", r3.StatusCode, r3.Header.Get("Retry-After"))
	}
}

func TestAPITikTokUnlimitedCacheAndForceRefresh(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "tiktok-cache.db"))
	if err != nil {
		t.Fatalf("OpenSQLite error: %v", err)
	}
	defer db.Close()

	now := time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC)
	var upstreamCalls int
	upstreamTikTok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tag := r.URL.Query().Get("challengeName")
		if tag == "throttle" {
			w.Header().Set("Retry-After", "90")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		upstreamCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"statusCode":0,"extra":{"now":` + strconv.FormatInt(now.UnixMilli(), 10) + `},"challengeInfo":{"challenge":{"title":"` + tag + `"},"statsV2":{"videoCount":"100","viewCount":"` + strconv.FormatInt(int64(5000+upstreamCalls), 10) + `"}}}`))
	}))
	defer upstreamTikTok.Close()

	lim := ratelimit.NewLimiter(nil).WithClock(func() time.Time { return now })
	repo := store.NewRepository(db)

	handler := NewHandler(repo).
		WithTikTokClient(tiktok.NewClient(upstreamTikTok.URL)).
		WithRateLimiter(lim).
		WithTikTokMinInterval(0).
		WithTikTokCacheTTL(5 * time.Minute).
		WithClock(func() time.Time { return now })
	srv := httptest.NewServer(NewRouter(handler, RouterOptions{}))
	defer srv.Close()

	type fetchResp struct {
		Hashtag   string                `json:"hashtag"`
		Summary   domain.HashtagSummary `json:"summary"`
		RateLimit ratelimit.Status      `json:"rateLimit"`
		Cached    bool                  `json:"cached"`
	}

	postFetch := func(payload string) (int, fetchResp) {
		resp, err := http.Post(srv.URL+"/api/tiktok/fetch", "application/json", bytes.NewBufferString(payload))
		if err != nil {
			t.Fatalf("POST /api/tiktok/fetch(%s) failed: %v", payload, err)
		}
		defer resp.Body.Close()
		var out fetchResp
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	code, f1 := postFetch(`{"hashtag":"kuliner"}`)
	if code != http.StatusOK || f1.Cached || !f1.RateLimit.Unlimited || upstreamCalls != 1 {
		t.Fatalf("step 1 unexpected: code=%d cached=%v unlimited=%v calls=%d", code, f1.Cached, f1.RateLimit.Unlimited, upstreamCalls)
	}

	now = now.Add(1 * time.Minute)
	code, f2 := postFetch(`{"hashtag":"kuliner"}`)
	if code != http.StatusOK || !f2.Cached || upstreamCalls != 1 || len(f2.Summary.RunHistory) != 1 {
		t.Fatalf("step 2 cache hit failed: code=%d cached=%v calls=%d history=%d", code, f2.Cached, upstreamCalls, len(f2.Summary.RunHistory))
	}

	code, f3 := postFetch(`{"hashtag":"kuliner","force":true}`)
	if code != http.StatusOK || f3.Cached || upstreamCalls != 2 || len(f3.Summary.RunHistory) != 2 {
		t.Fatalf("step 3 force refresh failed: code=%d cached=%v calls=%d history=%d", code, f3.Cached, upstreamCalls, len(f3.Summary.RunHistory))
	}

	now = now.Add(6 * time.Minute)
	code, f4 := postFetch(`{"hashtag":"kuliner"}`)
	if code != http.StatusOK || f4.Cached || upstreamCalls != 3 {
		t.Fatalf("step 4 expired cache failed: code=%d cached=%v calls=%d", code, f4.Cached, upstreamCalls)
	}

	for i := 1; i <= 15; i++ {
		code, fi := postFetch(`{"hashtag":"tag` + strconv.Itoa(i) + `"}`)
		if code != http.StatusOK || fi.Cached {
			t.Fatalf("step 5 tag%d unexpected: code=%d cached=%v", i, code, fi.Cached)
		}
	}

	code, f6 := postFetch(`{"hashtag":"throttle"}`)
	if code != http.StatusTooManyRequests || !f6.RateLimit.UpstreamBlocked || f6.RateLimit.RetryAfterSeconds != 90 {
		t.Fatalf("step 6 upstream 429 failed: code=%d rl=%+v", code, f6.RateLimit)
	}

	code, _ = postFetch(`{"hashtag":"afterthrottle"}`)
	if code != http.StatusTooManyRequests {
		t.Fatalf("step 6 uncached during cooldown expected 429, got %d", code)
	}

	now = now.Add(91 * time.Second)
	code, _ = postFetch(`{"hashtag":"afterthrottle"}`)
	if code != http.StatusOK {
		t.Fatalf("step 6 after cooldown expected 200, got %d", code)
	}
}

func TestAPIFeatureFlagsDisablePlatforms(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "flags-api.db"))
	if err != nil {
		t.Fatalf("OpenSQLite error: %v", err)
	}
	defer db.Close()

	upstreamTikTok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"statusCode":0,"extra":{"now":1795164626000},"challengeInfo":{"challenge":{"title":"kuliner"},"statsV2":{"videoCount":"120","viewCount":"850000"}}}`))
	}))
	defer upstreamTikTok.Close()

	repo := store.NewRepository(db)

	ttOnlyHandler := NewHandler(repo).
		WithTikTokClient(tiktok.NewClient(upstreamTikTok.URL)).
		WithTikTokMinInterval(0).
		WithEnabledPlatforms([]string{"tiktok"})
	ttSrv := httptest.NewServer(NewRouter(ttOnlyHandler, RouterOptions{}))
	defer ttSrv.Close()

	healthResp, err := http.Get(ttSrv.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health failed: %v", err)
	}
	defer healthResp.Body.Close()
	var healthBody struct {
		EnabledPlatforms []domain.Platform                  `json:"enabledPlatforms"`
		RateLimits       map[domain.Platform]ratelimit.Status `json:"rateLimits"`
	}
	if err := json.NewDecoder(healthResp.Body).Decode(&healthBody); err != nil {
		t.Fatalf("decode /api/health: %v", err)
	}
	if len(healthBody.EnabledPlatforms) != 1 || healthBody.EnabledPlatforms[0] != domain.PlatformTikTok {
		t.Fatalf("unexpected health flags: %+v", healthBody)
	}
	if _, ok := healthBody.RateLimits[domain.PlatformInstagram]; ok {
		t.Fatalf("expected instagram omitted from health rateLimits: %+v", healthBody.RateLimits)
	}
	if _, ok := healthBody.RateLimits[domain.PlatformTikTok]; !ok {
		t.Fatalf("expected tiktok present in health rateLimits: %+v", healthBody.RateLimits)
	}

	assertStatus := func(method, urlStr, body string, want int) {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = bytes.NewBufferString(body)
		}
		req, err := http.NewRequest(method, urlStr, reader)
		if err != nil {
			t.Fatalf("NewRequest %s %s: %v", method, urlStr, err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, urlStr, err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s status = %d, want %d", method, urlStr, resp.StatusCode, want)
		}
	}

	assertStatus(http.MethodGet, ttSrv.URL+"/api/hashtags?platform=instagram", "", http.StatusForbidden)
	assertStatus(http.MethodGet, ttSrv.URL+"/api/hashtags/gta/summary?platform=facebook", "", http.StatusForbidden)
	assertStatus(http.MethodGet, ttSrv.URL+"/api/hashtags/gta/videos?platform=instagram", "", http.StatusForbidden)
	assertStatus(http.MethodGet, ttSrv.URL+"/api/hashtags/gta/export?platform=instagram", "", http.StatusForbidden)
	assertStatus(http.MethodPost, ttSrv.URL+"/api/tiktok/fetch", `{"hashtag":"kuliner"}`, http.StatusOK)

	igOnlyHandler := NewHandler(repo).
		WithEnabledPlatforms([]string{"instagram"})
	igSrv := httptest.NewServer(NewRouter(igOnlyHandler, RouterOptions{}))
	defer igSrv.Close()

	assertStatus(http.MethodPost, igSrv.URL+"/api/tiktok/fetch", `{"hashtag":"kuliner"}`, http.StatusForbidden)
}
