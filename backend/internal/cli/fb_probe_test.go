package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fbTestCookie = "datr=aaa; sb=bbb; c_user=61500000000001; xs=12%3Asecretxs%3A2; fr=ccc"

// inFakeProject runs the test from the backend folder of a temporary project
// holding a copy of config/facebook.json, so the real .env is never read.
func inFakeProject(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	cfg, err := os.ReadFile("../../../config/facebook.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"backend", "config"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "config", "facebook.json"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env.example"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(root, "backend"))
}

func TestFBProbeCheckShowsTheRequestsWithoutSendingAnyOrTheCookie(t *testing.T) {
	inFakeProject(t)
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "cli.db"))
	t.Setenv("FB_SESSION_COOKIE", fbTestCookie)
	t.Setenv("FB_UNLIMITED", "")
	var stdout, stderr bytes.Buffer

	if err := Run([]string{"fb-probe", "-check", "-tag", "#starwars"}, &stdout, &stderr); err != nil {
		t.Fatalf("fb-probe -check: %v (stderr %s)", err, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{
		"No request was sent.",
		"SearchCometResultsInitialResultsQuery",
		"SearchCometResultsPaginatedResultsQuery",
		"ProfileCometTopAppSectionQuery",
		"ProfileCometAppCollectionReelsRendererPaginationQuery",
		`"text":"#starwars"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, secret := range []string{"secretxs", "61500000000001", "aaa"} {
		if strings.Contains(out, secret) {
			t.Errorf("output shows part of the cookie (%q)", secret)
		}
	}
}

func TestFBProbeRefusesWhatIsNotAHashtagOrAnOwnerID(t *testing.T) {
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "cli.db"))
	t.Setenv("FB_SESSION_COOKIE", fbTestCookie)
	for _, args := range [][]string{
		{"fb-probe"},
		{"fb-probe", "-tag", "star wars"},
		{"fb-probe", "-owner", "zuck"},
	} {
		var stdout, stderr bytes.Buffer
		err := Run(args, &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("%v: err = %v, want a usage error", args, err)
		}
	}
}
