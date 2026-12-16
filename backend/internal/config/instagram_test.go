package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"meta-hashtag-views/internal/instagram"
)

const readyConfig = `{
  "base_url": "https://www.instagram.com/",
  "graphql_path": "/graphql/query",
  "post_detail_path": "/api/v1/media/{pk}/info/",
  "page": {"path": "/", "headers": {"Sec-Fetch-Mode": "navigate"}},
  "user_agent": "Mozilla/5.0",
  "app_id": "936619743392459",
  "headers": {"X-ASBD-ID": "359341"},
  "search": {"doc_id": "111", "friendly_name": "Search", "variables": {"data": {"query": "#{{tag}}"}, "after": "{{cursor}}"}},
  "profile_reels": {"doc_id": "222", "friendly_name": "Reels", "variables": {"data": {"target_user_id": "{{user_id}}"}, "after": "{{cursor}}"}},
  "pacing": {"concurrency": 3, "retry_after_seconds": 30, "timeout_seconds": 20},
  "limits": {"max_search_pages": 5, "max_owners_per_run": 40, "max_profile_pages": 10, "max_requests_per_run": 200, "max_requests_per_day": 400, "stop_search_after_empty_pages": 5, "stop_profile_after_empty_pages": 25}
}`

const cookie = "csrftoken=abc; sessionid=1%3Axyz; ds_user_id=17841400000000001"

var session = map[string]string{"IG_SESSION_COOKIE": cookie}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "instagram.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadInstagramReadsTheFileAndTheCookie(t *testing.T) {
	cfg, err := LoadInstagram(writeConfig(t, readyConfig), envOf(session))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Web.BaseURL != "https://www.instagram.com" || cfg.Web.Search.DocID != "111" || cfg.Web.ProfileReels.DocID != "222" {
		t.Errorf("web config = %+v", cfg.Web)
	}
	if cfg.Web.RetryAfter != 30*time.Second || cfg.Web.Timeout != 20*time.Second || cfg.Web.Concurrency != 3 {
		t.Errorf("pacing = %v %v concurrency %d", cfg.Web.RetryAfter, cfg.Web.Timeout, cfg.Web.Concurrency)
	}
	if cfg.Limits.MaxSearchPages != 5 || cfg.Limits.MaxOwnersPerRun != 40 || cfg.Limits.MaxProfilePages != 10 ||
		cfg.Limits.StopSearchAfterEmptyPages != 5 || cfg.Limits.StopProfileAfterEmptyPages != 25 || cfg.Limits.OwnerWorkers != 3 {
		t.Errorf("limits = %+v", cfg.Limits)
	}
	if cfg.Web.MaxRequestsPerRun != 200 || cfg.Web.MaxRequestsPerDay != 400 {
		t.Errorf("caps = %d %d", cfg.Web.MaxRequestsPerRun, cfg.Web.MaxRequestsPerDay)
	}
}

func TestTheCheckedInConfigEnablesUnlimitedRuns(t *testing.T) {
	const path = "../../../config/instagram.json"
	cfg, err := LoadInstagram(path, envOf(session))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Unlimited {
		t.Errorf("unlimited=%v, want true", cfg.Unlimited)
	}
	if unlimited := cfg.Limits.Unlimited(); unlimited.StopSearchAfterEmptyPages != 10 || unlimited.StopProfileAfterEmptyPages != 25 ||
		unlimited.OwnerWorkers != 3 {
		t.Errorf("unlimited limits = %+v, want search to stop after 10 empty pages, a Reels tab after 25, and 3 owner workers", unlimited)
	}
	if cfg.Web.Concurrency != 3 {
		t.Errorf("concurrency = %d, want 3", cfg.Web.Concurrency)
	}

	cfg, err = LoadInstagram(path, envOf(map[string]string{
		"IG_SESSION_COOKIE": cookie,
		"IG_UNLIMITED":      "false",
	}))
	if err != nil {
		t.Fatalf("load with overrides: %v", err)
	}
	if cfg.Unlimited {
		t.Errorf("unlimited=%v with the override, want false", cfg.Unlimited)
	}
}

func TestAnEmptyConfigSaysWhatToFillIn(t *testing.T) {
	empty := strings.NewReplacer(`"111"`, `""`, `"Mozilla/5.0"`, `""`, `{{user_id}}`, `1945400178`).Replace(readyConfig)

	_, err := LoadInstagram(writeConfig(t, empty), envOf(session))

	if err == nil {
		t.Fatal("an unfilled config was accepted")
	}
	for _, want := range []string{"search.doc_id is empty", "user_agent is empty", "profile_reels.variables must contain {{user_id}}"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not say %q:\n%v", want, err)
		}
	}
}

func TestASessionHeaderInTheConfigIsRefused(t *testing.T) {
	leaky := strings.Replace(readyConfig, `{"X-ASBD-ID": "359341"}`, `{"Cookie": "sessionid=SECRET"}`, 1)

	_, err := LoadInstagram(writeConfig(t, leaky), envOf(session))

	if err == nil || !strings.Contains(err.Error(), "headers must not contain Cookie") {
		t.Fatalf("error = %v, want the Cookie header refused", err)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error repeats the value: %v", err)
	}
}

func TestAPauseSettingIsRefusedAsAnUnknownField(t *testing.T) {
	for _, field := range []string{"no_pause", "pause_min_seconds", "long_pause_every"} {
		paused := strings.Replace(readyConfig, `"pacing": {`, `"pacing": {"`+field+`": 3, `, 1)

		_, err := LoadInstagram(writeConfig(t, paused), envOf(session))

		if err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("%s: error = %v, want the removed pause setting named", field, err)
		}
	}
}

func TestAMissingCookieIsRefused(t *testing.T) {
	_, err := LoadInstagram(writeConfig(t, readyConfig), envOf(map[string]string{}))

	if err == nil || !strings.Contains(err.Error(), "IG_SESSION_COOKIE") {
		t.Errorf("error = %v, want the missing cookie named", err)
	}
}

func TestAnUnknownFieldIsRefused(t *testing.T) {
	typo := strings.Replace(readyConfig, `"max_search_pages"`, `"max_serch_pages"`, 1)

	_, err := LoadInstagram(writeConfig(t, typo), envOf(session))

	if err == nil || !strings.Contains(err.Error(), "max_serch_pages") {
		t.Errorf("error = %v, want the typo named", err)
	}
}

func TestANextPageQueryCarriesTheCursorAndTheFirstPageNeedNot(t *testing.T) {
	withNextPage := strings.Replace(readyConfig,
		`"search": {"doc_id": "111", "friendly_name": "Search", "variables": {"data": {"query": "#{{tag}}"}, "after": "{{cursor}}"}},`,
		`"search": {"doc_id": "111", "friendly_name": "Search", "variables": {"query": "#{{tag}}"},
		  "next_page": {"doc_id": "333", "friendly_name": "SearchNext", "variables": {"after": "{{cursor}}", "query": "#{{tag}}"}}},`, 1)

	cfg, err := LoadInstagram(writeConfig(t, withNextPage), envOf(session))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Web.Search.NextPage == nil || cfg.Web.Search.NextPage.DocID != "333" || cfg.Web.Search.DocID != "111" {
		t.Errorf("search = %+v", cfg.Web.Search)
	}

	noCursor := strings.Replace(withNextPage, `"after": "{{cursor}}", `, ``, 1)
	_, err = LoadInstagram(writeConfig(t, noCursor), envOf(session))
	if err == nil || !strings.Contains(err.Error(), "search.next_page.variables must contain {{cursor}}") {
		t.Errorf("error = %v, want the next page's missing cursor named", err)
	}
}

func TestASessionTokenInTheFormIsRefused(t *testing.T) {
	leaky := strings.Replace(readyConfig, `"headers": {"X-ASBD-ID": "359341"},`, `"headers": {"X-ASBD-ID": "359341"}, "form": {"__a": "1", "fb_dtsg": "SECRET"},`, 1)

	_, err := LoadInstagram(writeConfig(t, leaky), envOf(session))

	if err == nil || !strings.Contains(err.Error(), "form must not contain fb_dtsg") {
		t.Fatalf("error = %v, want fb_dtsg refused", err)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error repeats the value: %v", err)
	}
}

func TestTheCookieAloneIsEnoughAndThePagePathIsRead(t *testing.T) {
	cfg, err := LoadInstagram(writeConfig(t, readyConfig), envOf(map[string]string{"IG_SESSION_COOKIE": cookie}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Web.PagePath != "/" || cfg.Web.PageHeaders["Sec-Fetch-Mode"] != "navigate" {
		t.Errorf("page = %q %v, want / with its navigation headers", cfg.Web.PagePath, cfg.Web.PageHeaders)
	}
}

func TestAPageWithoutAPathOrWithASessionHeaderIsRefused(t *testing.T) {
	noPath := strings.Replace(readyConfig, `"path": "/"`, `"path": ""`, 1)
	if _, err := LoadInstagram(writeConfig(t, noPath), envOf(session)); err == nil || !strings.Contains(err.Error(), "page.path") {
		t.Errorf("error = %v, want page.path named", err)
	}
	leaky := strings.Replace(readyConfig, `{"Sec-Fetch-Mode": "navigate"}`, `{"Cookie": "sessionid=SECRET"}`, 1)
	_, err := LoadInstagram(writeConfig(t, leaky), envOf(session))
	if err == nil || !strings.Contains(err.Error(), "page.headers must not contain Cookie") || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error = %v, want the cookie header refused", err)
	}
}

func TestEnvOverridesDailyCapAndUnlimitedMode(t *testing.T) {
	env := map[string]string{
		"IG_SESSION_COOKIE":       cookie,
		"IG_MAX_REQUESTS_PER_DAY": "2500",
		"IG_UNLIMITED":            "true",
	}

	cfg, err := LoadInstagram(writeConfig(t, readyConfig), envOf(env))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Web.MaxRequestsPerDay != 2500 || !cfg.Unlimited {
		t.Errorf("got daily=%d unlimited=%v, want 2500, true", cfg.Web.MaxRequestsPerDay, cfg.Unlimited)
	}
}

func TestEnvSetsTheConcurrencyForTheClientAndTheOwnerWorkers(t *testing.T) {
	for _, val := range []string{"1", "5"} {
		cfg, err := LoadInstagram(writeConfig(t, readyConfig), envOf(map[string]string{"IG_SESSION_COOKIE": cookie, "IG_CONCURRENCY": val}))
		if err != nil {
			t.Fatalf("IG_CONCURRENCY=%s: %v", val, err)
		}
		if got := strconv.Itoa(cfg.Web.Concurrency); got != val || cfg.Limits.OwnerWorkers != cfg.Web.Concurrency {
			t.Errorf("IG_CONCURRENCY=%s: client %d, owner workers %d; want both %s", val, cfg.Web.Concurrency, cfg.Limits.OwnerWorkers, val)
		}
	}
}

func TestAConcurrencyOutsideOneToFiveInTheFileIsRefused(t *testing.T) {
	for _, n := range []string{"0", "6"} {
		bad := strings.Replace(readyConfig, `"concurrency": 3`, `"concurrency": `+n, 1)

		_, err := LoadInstagram(writeConfig(t, bad), envOf(session))

		if err == nil || !strings.Contains(err.Error(), "concurrency must be from 1 to 5") {
			t.Errorf("concurrency %s: error = %v, want it refused", n, err)
		}
	}
}

func TestInvalidEnvLimitsAreRefused(t *testing.T) {
	for _, tc := range []struct {
		key, val, want string
	}{
		{"IG_MAX_REQUESTS_PER_DAY", "0", "IG_MAX_REQUESTS_PER_DAY"},
		{"IG_MAX_REQUESTS_PER_DAY", "abc", "IG_MAX_REQUESTS_PER_DAY"},
		{"IG_UNLIMITED", "maybe", "IG_UNLIMITED"},
		{"IG_CONCURRENCY", "0", "IG_CONCURRENCY"},
		{"IG_CONCURRENCY", "6", "IG_CONCURRENCY"},
		{"IG_CONCURRENCY", "abc", "IG_CONCURRENCY"},
	} {
		env := map[string]string{
			"IG_SESSION_COOKIE": cookie,
			tc.key:              tc.val,
		}
		_, err := LoadInstagram(writeConfig(t, readyConfig), envOf(env))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s=%q: error = %v, want %q named", tc.key, tc.val, err, tc.want)
		}
	}
}

const signingInConfig = `{
  "base_url": "https://www.instagram.com",
  "graphql_path": "/graphql/query",
  "post_detail_path": "/api/v1/media/{pk}/info/",
  "page": {"path": "/", "headers": {}},
  "login": {"page_path": "/accounts/login/", "path": "/api/v1/web/accounts/login/ajax/"},
  "user_agent": "Mozilla/5.0",
  "app_id": "936619743392459",
  "headers": {},
  "search": {"doc_id": "111", "friendly_name": "Search", "variables": {"query": "#{{tag}}", "after": "{{cursor}}"}},
  "profile_reels": {"doc_id": "222", "friendly_name": "Reels", "variables": {"id": "{{user_id}}", "after": "{{cursor}}"}},
  "pacing": {"concurrency": 3, "retry_after_seconds": 30, "timeout_seconds": 20},
  "limits": {"max_search_pages": 5, "max_owners_per_run": 40, "max_profile_pages": 10, "max_requests_per_run": 200, "max_requests_per_day": 400, "stop_search_after_empty_pages": 5, "stop_profile_after_empty_pages": 25}
}`

var credentials = map[string]string{"IG_USERNAME": "dummy_account", "IG_PASSWORD": "hunter2-SECRET"}

func TestCredentialsAloneAreEnoughAndTheSignInPathsAreRead(t *testing.T) {
	cfg, err := LoadInstagram(writeConfig(t, signingInConfig), envOf(credentials))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Credentials.Set() || cfg.Web.LoginPagePath != "/accounts/login/" || cfg.Web.LoginPath != "/api/v1/web/accounts/login/ajax/" {
		t.Errorf("credentials set %v, login paths %q %q", cfg.Credentials.Set(), cfg.Web.LoginPagePath, cfg.Web.LoginPath)
	}
}

func TestCredentialsWithoutTheSignInPathsAreRefused(t *testing.T) {
	_, err := LoadInstagram(writeConfig(t, readyConfig), envOf(credentials))

	if err == nil || !strings.Contains(err.Error(), "login.page_path and login.path") {
		t.Errorf("error = %v, want the missing paths named", err)
	}
}

func TestOneCredentialWithoutTheOtherIsRefusedWithoutRepeatingIt(t *testing.T) {
	_, err := LoadInstagram(writeConfig(t, signingInConfig), envOf(map[string]string{"IG_PASSWORD": "hunter2-SECRET", "IG_SESSION_COOKIE": cookie}))

	if err == nil || !strings.Contains(err.Error(), "IG_USERNAME and IG_PASSWORD go together") {
		t.Errorf("error = %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error repeats the password: %v", err)
	}
}

func TestASavedSessionIsPreferredOverTheCopiedCookie(t *testing.T) {
	cfg, err := LoadInstagram(writeConfig(t, signingInConfig), envOf(map[string]string{"IG_SESSION_COOKIE": cookie, "IG_USERNAME": "dummy_account", "IG_PASSWORD": "hunter2-SECRET"}))
	if err != nil {
		t.Fatal(err)
	}
	path := SessionPath(filepath.Join(t.TempDir(), "hashtag.db"))
	if used, err := cfg.UseSavedSession(path); used || err != nil {
		t.Fatalf("no saved session: used %v, err %v", used, err)
	}
	saved, err := instagram.NewSessionCookie("csrftoken=new; sessionid=2%3Anew; ds_user_id=17841400000000002")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveSession(path, saved); err != nil {
		t.Fatal(err)
	}

	used, err := cfg.UseSavedSession(path)

	if !used || err != nil {
		t.Errorf("saved session: used %v, err %v, want it used", used, err)
	}
}

func TestANewlyCopiedCookieWinsOverTheSessionSavedFromTheOldOne(t *testing.T) {
	path := SessionPath(filepath.Join(t.TempDir(), "hashtag.db"))
	before, err := LoadInstagram(writeConfig(t, readyConfig), envOf(session))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := instagram.NewSessionCookie("csrftoken=abc; sessionid=1%3Arefreshed; ds_user_id=17841400000000001")
	if err != nil {
		t.Fatal(err)
	}
	if err := before.SaveSession(path, saved); err != nil {
		t.Fatal(err)
	}
	after, err := LoadInstagram(writeConfig(t, readyConfig), envOf(map[string]string{"IG_SESSION_COOKIE": "csrftoken=def; sessionid=1%3Apasted; ds_user_id=17841400000000001"}))
	if err != nil {
		t.Fatal(err)
	}

	used, err := after.UseSavedSession(path)

	if used || err != nil {
		t.Errorf("used %v, err %v, want the newly copied cookie", used, err)
	}
}

func envOf(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}
