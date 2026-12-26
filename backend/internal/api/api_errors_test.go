package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"meta-hashtag-views/internal/store"
)

func brokenServer(t *testing.T) (*httptest.Server, *bytes.Buffer) {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("OpenSQLite error: %v", err)
	}
	repo := store.NewRepository(db)
	_ = db.Close()

	var logged bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logged, nil))
	handler := NewHandler(repo).
		WithEnabledPlatforms([]string{"facebook", "instagram", "tiktok"}).
		WithLogger(logger).
		WithInstagram(InstagramRuns{Wake: func() {}}).
		WithFacebook(FacebookRuns{Wake: func() {}})
	srv := httptest.NewServer(NewRouter(handler, RouterOptions{AllowedOrigin: "http://localhost:5173", Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}))
	t.Cleanup(srv.Close)
	return srv, &logged
}

func TestAServerErrorShowsAPlainMessageAndLogsTheCause(t *testing.T) {
	for _, path := range []string{"/api/hashtags", "/api/hashtags/cars/summary", "/api/instagram/runs", "/api/facebook/runs", "/api/facebook/hashtags/cars"} {
		t.Run(path, func(t *testing.T) {
			srv, logged := brokenServer(t)
			resp, err := http.Get(srv.URL + path)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500", resp.StatusCode)
			}
			var body map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			shown, _ := body["error"].(string)
			if shown == "" || strings.Contains(shown, "sql") || strings.Contains(shown, "closed") {
				t.Fatalf("the client was shown %q, want a plain message without the cause", shown)
			}
			if !strings.Contains(logged.String(), "database is closed") {
				t.Fatalf("the cause was not logged through the handler's logger; log:\n%s", logged.String())
			}
		})
	}
}
