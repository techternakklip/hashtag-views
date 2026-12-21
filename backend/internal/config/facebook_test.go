package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"meta-hashtag-views/internal/facebook"
)

const readyFacebookConfig = `{
  "base_url": "https://www.facebook.com/",
  "graphql_path": "/api/graphql/",
  "page": {"path": "/search/videos/?q=%23reels", "headers": {"Sec-Fetch-Mode": "navigate"}},
  "user_agent": "Mozilla/5.0",
  "headers": {"X-ASBD-ID": "359341"},
  "form": {"__a": "1"},
  "count_label_language": "en",
  "search": {"doc_id": "111", "friendly_name": "SearchInitial", "variables": {"args": {"text": "#{{tag}}", "context": {"bsid": "{{bsid}}"}}, "cursor": null},
    "next_page": {"doc_id": "112", "friendly_name": "SearchNext", "variables": {"args": {"text": "#{{tag}}", "context": {"bsid": "{{bsid}}"}}, "cursor": "{{cursor}}"}}},
  "reels_section": {"doc_id": "221", "friendly_name": "Section", "section_suffix": "168684841768375", "variables": {"userID": "{{owner_id}}", "sectionToken": "{{section_token}}"}},
  "reels_next": {"doc_id": "222", "friendly_name": "ReelsNext", "variables": {"id": "{{collection_id}}", "cursor": "{{cursor}}"}},
  "pacing": {"retry_after_seconds": 30, "timeout_seconds": 60, "concurrency": 2},
  "limits": {"unlimited": true, "max_search_pages": 5, "max_owners_per_run": 40, "max_profile_pages": 10, "max_requests_per_run": 200, "max_requests_per_day": 400, "stop_search_after_empty_pages": 10, "stop_profile_after_empty_pages": 25}
}`

const fbCookie = "datr=aaa; sb=bbb; c_user=61500000000001; xs=12%3Aabc%3A2; fr=ccc"

var fbSession = map[string]string{"FB_SESSION_COOKIE": fbCookie}

func writeFacebookConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "facebook.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFacebookReadsTheFileAndTheCookie(t *testing.T) {
	cfg, err := LoadFacebook(writeFacebookConfig(t, readyFacebookConfig), envOf(fbSession))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	web := cfg.Web
	if web.BaseURL != "https://www.facebook.com" || web.Search.DocID != "111" || web.Search.NextPage == nil || web.Search.NextPage.DocID != "112" ||
		web.ReelsSection.DocID != "221" || web.SectionSuffix != "168684841768375" || web.ReelsNext.DocID != "222" || web.CountLabelLanguage != "en" {
		t.Errorf("web config = %+v", web)
	}
	if web.RetryAfter != 30*time.Second || web.Timeout != 60*time.Second || web.MaxRequestsPerRun != 200 || web.MaxRequestsPerDay != 400 {
		t.Errorf("pacing and caps = %v %v %d %d", web.RetryAfter, web.Timeout, web.MaxRequestsPerRun, web.MaxRequestsPerDay)
	}
	if web.Concurrency != 2 || cfg.Limits.OwnerWorkers != 2 {
		t.Errorf("concurrency = %d, owner workers = %d; want 2 and 2", web.Concurrency, cfg.Limits.OwnerWorkers)
	}
	if cfg.Limits.MaxSearchPages != 5 || cfg.Limits.MaxOwnersPerRun != 40 || cfg.Limits.MaxProfilePages != 10 ||
		cfg.Limits.StopSearchAfterEmptyPages != 10 || cfg.Limits.StopProfileAfterEmptyPages != 25 || !cfg.Unlimited {
		t.Errorf("limits = %+v unlimited %v", cfg.Limits, cfg.Unlimited)
	}
	if !cfg.Cookie.Set() || cfg.Cookie.UserID() != "61500000000001" {
		t.Errorf("cookie user = %q", cfg.Cookie.UserID())
	}
}

func TestTheCheckedInFacebookConfigLoadsAndIsUnlimitedLikeInstagram(t *testing.T) {
	cfg, err := LoadFacebook("../../../config/facebook.json", envOf(fbSession))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Unlimited {
		t.Error("unlimited = false, want true like config/instagram.json")
	}
	if u := cfg.Limits.Unlimited(); u.StopSearchAfterEmptyPages != 10 || u.StopProfileAfterEmptyPages != 25 || u.MaxSearchPages != 0 || u.MaxProfilePages != 0 ||
		u.OwnerWorkers != 3 {
		t.Errorf("unlimited limits = %+v, want only the 10 and 25 empty-page stops, and 3 workers like Instagram", u)
	}
	if cfg.Web.Concurrency != 3 {
		t.Errorf("concurrency = %d, want 3 like config/instagram.json", cfg.Web.Concurrency)
	}
	if cfg.Web.Search.DocID != "40692457227067982" || cfg.Web.Search.NextPage.DocID != "29683516857965664" ||
		cfg.Web.ReelsSection.DocID != "29792400563710054" || cfg.Web.ReelsNext.DocID != "29836772065947384" {
		t.Errorf("doc_ids = %s %s %s %s", cfg.Web.Search.DocID, cfg.Web.Search.NextPage.DocID, cfg.Web.ReelsSection.DocID, cfg.Web.ReelsNext.DocID)
	}
}

func TestLoadFacebookNeedsTheCookie(t *testing.T) {
	path := writeFacebookConfig(t, readyFacebookConfig)
	for name, env := range map[string]map[string]string{
		"missing":       {},
		"no c_user":     {"FB_SESSION_COOKIE": "datr=a; xs=b"},
		"no xs":         {"FB_SESSION_COOKIE": "datr=a; c_user=1"},
		"no datr":       {"FB_SESSION_COOKIE": "c_user=1; xs=b"},
		"c_user letter": {"FB_SESSION_COOKIE": "datr=a; c_user=abc; xs=b"},
	} {
		if _, err := LoadFacebook(path, envOf(env)); err == nil {
			t.Errorf("%s: loaded, want an error", name)
		}
	}
}

func TestLoadFacebookEnvOverridesTheFile(t *testing.T) {
	path := writeFacebookConfig(t, readyFacebookConfig)
	cfg, err := LoadFacebook(path, envOf(map[string]string{"FB_SESSION_COOKIE": fbCookie, "FB_UNLIMITED": "false", "FB_MAX_REQUESTS_PER_DAY": "50", "FB_CONCURRENCY": "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Unlimited || cfg.Web.MaxRequestsPerDay != 50 || cfg.Web.Concurrency != 1 || cfg.Limits.OwnerWorkers != 1 {
		t.Errorf("unlimited %v, per day %d, concurrency %d/%d; want false, 50, 1/1", cfg.Unlimited, cfg.Web.MaxRequestsPerDay, cfg.Web.Concurrency, cfg.Limits.OwnerWorkers)
	}
	for name, env := range map[string]string{"FB_UNLIMITED": "maybe", "FB_MAX_REQUESTS_PER_DAY": "0", "FB_CONCURRENCY": "6"} {
		if _, err := LoadFacebook(path, envOf(map[string]string{"FB_SESSION_COOKIE": fbCookie, name: env})); err == nil {
			t.Errorf("%s=%s: loaded, want an error", name, env)
		}
	}
}

func TestLoadFacebookListsEveryProblemOfTheFile(t *testing.T) {
	broken := strings.NewReplacer(
		`"https://www.facebook.com/"`, `"http://www.facebook.com"`,
		`"count_label_language": "en"`, `"count_label_language": "fr"`,
		`"#{{tag}}", "context": {"bsid": "{{bsid}}"}}, "cursor": null}`, `"#gta", "context": {"bsid": "{{bsid}}"}}, "cursor": null}`,
		`"cursor": "{{cursor}}"}}}`, `"cursor": "x"}}}`,
		`"section_suffix": "168684841768375"`, `"section_suffix": ""`,
		`"id": "{{collection_id}}"`, `"id": "1"`,
		`"form": {"__a": "1"}`, `"form": {"__a": "1", "fb_dtsg": "x", "doc_id": "1"}`,
		`"headers": {"X-ASBD-ID": "359341"}`, `"headers": {"Cookie": "x"}`,
		`"max_owners_per_run": 40`, `"max_owners_per_run": 0`,
		`"concurrency": 2`, `"concurrency": 9`,
	).Replace(readyFacebookConfig)
	_, err := LoadFacebook(writeFacebookConfig(t, broken), envOf(fbSession))
	if err == nil {
		t.Fatal("loaded, want the problems listed")
	}
	for _, want := range []string{"base_url", "count_label_language", "search.variables must contain {{tag}}", "search.next_page.variables must contain {{cursor}}",
		"section_suffix", "reels_next.variables must contain {{collection_id}}", "form must not contain fb_dtsg", "form must not contain doc_id",
		"headers must not contain Cookie", "every limit must be at least 1", "concurrency must be from 1 to 5"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q:\n%v", want, err)
		}
	}
}

func TestLoadFacebookRefusesUnknownFields(t *testing.T) {
	body := strings.Replace(readyFacebookConfig, `"graphql_path"`, `"grapql_path": "/x", "graphql_path"`, 1)
	if _, err := LoadFacebook(writeFacebookConfig(t, body), envOf(fbSession)); err == nil {
		t.Error("loaded a file with an unknown field")
	}
}

func TestTheFacebookCookieNeverPrints(t *testing.T) {
	cfg, err := LoadFacebook(writeFacebookConfig(t, readyFacebookConfig), envOf(fbSession))
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{fmt.Sprintf("%v %+v %#v %s", cfg, cfg, cfg, cfg.Cookie)} {
		if strings.Contains(out, "xs=") || strings.Contains(out, "12%3Aabc") || strings.Contains(out, "c_user=") {
			t.Errorf("printed config shows the cookie: %s", out)
		}
	}
}

func TestTheSavedFacebookSessionIsUsedOnlyWhileEnvHasTheSameCookie(t *testing.T) {
	cfg, err := LoadFacebook(writeFacebookConfig(t, readyFacebookConfig), envOf(fbSession))
	if err != nil {
		t.Fatal(err)
	}
	path := FacebookSessionPath(filepath.Join(t.TempDir(), "data", "hashtag-views.db"))
	newer, err := facebook.NewSessionCookie(strings.Replace(fbCookie, "fr=ccc", "fr=ddd", 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveSession(path, newer); err != nil {
		t.Fatal(err)
	}
	if used, err := cfg.UseSavedSession(path); err != nil || !used {
		t.Fatalf("use saved session: used %v err %v, want it used", used, err)
	}

	other, err := LoadFacebook(writeFacebookConfig(t, readyFacebookConfig), envOf(map[string]string{"FB_SESSION_COOKIE": "datr=zzz; c_user=61500000000002; xs=99"}))
	if err != nil {
		t.Fatal(err)
	}
	if used, err := other.UseSavedSession(path); err != nil || used {
		t.Errorf("another cookie in .env: used %v err %v, want the saved session ignored", used, err)
	}
	if filepath.Base(path) != "facebook-session" {
		t.Errorf("session path = %s", path)
	}
}
