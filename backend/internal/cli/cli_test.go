package cli

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meta-hashtag-views/internal/domain"
	"meta-hashtag-views/internal/store"
)

func seedArchivedFacebook(t *testing.T, dbPath string) {
	t.Helper()
	db, err := store.OpenSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := store.NewRepository(db)
	ctx := context.Background()
	run, err := repo.CreateRun(ctx, domain.RunOptions{
		Hashtag: "gta", Platforms: []domain.Platform{domain.PlatformFacebook}, Limit: 10, Mode: domain.ModeMock,
	})
	if err != nil {
		t.Fatal(err)
	}
	views := int64(1400)
	if err := repo.SaveVideosAndSnapshots(ctx, run.ID, "gta", []domain.NormalizedVideo{{
		Platform: domain.PlatformFacebook, VideoID: "fb_1", Hashtag: "gta",
		Permalink: "https://www.facebook.com/reel/fb_1/", AuthorName: "gamer", Caption: "#gta",
		MediaType: "reel", PublishedAt: "2026-11-18T10:00:00Z", ViewsCount: &views, ViewsSource: "videoPlayCount",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinalizeRun(ctx, run.ID, store.RunCompletionUpdate{
		Status: domain.StatusCompleted, RawItemsCount: 1, VideoItemsCount: 1, TotalViewsSnapshot: views,
	}); err != nil {
		t.Fatal(err)
	}
}

// The Apify fetch command is removed; report and export still read the
// archived Apify rows.
func TestCLIFetchIsGoneAndReportAndExportReadArchivedData(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "cli.db")
	exportDir := filepath.Join(tmp, "exports")
	t.Setenv("DB_PATH", dbPath)
	seedArchivedFacebook(t, dbPath)

	var stdout, stderr bytes.Buffer

	err := Run([]string{"fetch", "--hashtag", "#GTA", "--platforms", "fb", "--limit", "10", "--mock"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "subcommand tidak dikenal") {
		t.Fatalf("fetch error = %v, want an unknown subcommand", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("fetch printed %q, want nothing", stdout.String())
	}
	stderr.Reset()

	stdout.Reset()
	if err := Run([]string{"report", "--hashtag", "gta"}, &stdout, &stderr); err != nil {
		t.Fatalf("report failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "Top 10 Video berdasarkan Views:") {
		t.Fatalf("expected top 10 table in report, got: %s", stdout.String())
	}

	stdout.Reset()
	if err := Run([]string{"export", "--hashtag", "gta", "--format", "csv", "--out", exportDir}, &stdout, &stderr); err != nil {
		t.Fatalf("export csv failed: %v", err)
	}
	csvFile := filepath.Join(exportDir, "hashtag-gta-views.csv")
	info, err := os.Stat(csvFile)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty CSV file at %s, err=%v", csvFile, err)
	}

	if err := Run([]string{"export", "--hashtag", "gta", "--format", "xlsx", "--out", exportDir}, &stdout, &stderr); err != nil {
		t.Fatalf("export xlsx failed: %v", err)
	}
	xlsx, err := os.ReadFile(filepath.Join(exportDir, "hashtag-gta-views.xlsx"))
	if err != nil || !bytes.HasPrefix(xlsx, []byte("PK")) {
		t.Fatalf("expected an xlsx (zip) file, err=%v", err)
	}
	if err := Run([]string{"export", "--hashtag", "gta", "--format", "pdf", "--out", exportDir}, &stdout, &stderr); err == nil {
		t.Fatal("export pdf succeeded, want an invalid format error")
	}
}

func TestFormatDots(t *testing.T) {
	if got := FormatDots(1327350); got != "1.327.350" {
		t.Fatalf("FormatDots(1327350) = %q, want 1.327.350", got)
	}
	if got := FormatDots(-5000); got != "-5.000" {
		t.Fatalf("FormatDots(-5000) = %q, want -5.000", got)
	}
	if got := FormatDots(42); got != "42" {
		t.Fatalf("FormatDots(42) = %q, want 42", got)
	}
}

func TestFormatListenAddrAndLoopbackBind(t *testing.T) {
	cases := []struct {
		host     string
		port     string
		wantAddr string
		wantURL  string
	}{
		{host: "127.0.0.1", port: "8095", wantAddr: "127.0.0.1:8095", wantURL: "http://127.0.0.1:8095"},
		{host: "0.0.0.0", port: "8080", wantAddr: "0.0.0.0:8080", wantURL: "http://0.0.0.0:8080"},
		{host: "::1", port: "8080", wantAddr: "[::1]:8080", wantURL: "http://[::1]:8080"},
		{host: "[::1]", port: "8080", wantAddr: "[::1]:8080", wantURL: "http://[::1]:8080"},
		{host: "", port: "8080", wantAddr: ":8080", wantURL: "http://localhost:8080"},
	}

	for _, tc := range cases {
		gotAddr := formatListenAddr(tc.host, tc.port)
		if gotAddr != tc.wantAddr {
			t.Fatalf("formatListenAddr(%q, %q) = %q, want %q", tc.host, tc.port, gotAddr, tc.wantAddr)
		}
		if gotURL := formatLogURL(gotAddr); gotURL != tc.wantURL {
			t.Fatalf("formatLogURL(%q) = %q, want %q", gotAddr, gotURL, tc.wantURL)
		}
	}

	ln, err := net.Listen("tcp", formatListenAddr("127.0.0.1", "0"))
	if err != nil {
		t.Fatalf("net.Listen failed: %v", err)
	}
	defer ln.Close()

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener addr type = %T, want *net.TCPAddr", ln.Addr())
	}
	if got := tcpAddr.IP.String(); got != "127.0.0.1" {
		t.Fatalf("bound IP = %q, want 127.0.0.1", got)
	}
}
