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
  "search": {"doc_id": "111", "friendly_name": "Search", "variables": {"data": {"query": "#{{tag}}", "search_session_id": "{{search_session_id}}"}, "after": "{{cursor}}"}},
  "profile_reels": {"doc_id": "222", "friendly_name": "Reels", "variables": {"data": {"target_user_id": "{{user_id}}"}, "after": "{{cursor}}"}},
  "pacing": {"concurrency": 3, "retry_after_seconds": 30, "timeout_seconds": 20},
  "limits": {"stop_search_after_empty_pages": 5, "stop_profile_after_empty_pages": 25}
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
	if cfg.Limits.StopSearchAfterEmptyPages != 5 || cfg.Limits.StopProfileAfterEmptyPages != 25 || cfg.Limits.OwnerWorkers != 3 {
		t.Errorf("limits = %+v", cfg.Limits)
	}
}

func TestTheCheckedInConfigLoadsWithItsStopRules(t *testing.T) {
	cfg, err := LoadInstagram("../../../config/instagram.json", envOf(session))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if l := cfg.Limits; l.StopSearchAfterEmptyPages != 10 || l.StopProfileAfterEmptyPages != 25 || l.OwnerWorkers != 3 {
		t.Errorf("limits = %+v, want search to stop after 10 empty pages, a Reels tab after 25, and 3 owner workers", l)
	}
	if cfg.Web.Concurrency != 3 {
		t.Errorf("concurrency = %d, want 3", cfg.Web.Concurrency)
	}
}

func TestTheRemovedCapsAreRefusedInTheFile(t *testing.T) {
	for _, field := range []string{"unlimited", "max_search_pages", "max_owners_per_run", "max_profile_pages", "max_requests_per_run", "max_requests_per_day"} {
		capped := strings.Replace(readyConfig, `"limits": {`, `"limits": {"`+field+`": 5, `, 1)

		_, err := LoadInstagram(writeConfig(t, capped), envOf(session))

		if err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("%s: error = %v, want the removed cap named", field, err)
		}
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
	typo := strings.Replace(readyConfig, `"stop_search_after_empty_pages"`, `"stop_serch_after_empty_pages"`, 1)

	_, err := LoadInstagram(writeConfig(t, typo), envOf(session))

	if err == nil || !strings.Contains(err.Error(), "stop_serch_after_empty_pages") {
		t.Errorf("error = %v, want the typo named", err)
	}
}

func TestANextPageQueryCarriesTheCursorAndTheFirstPageNeedNot(t *testing.T) {
	withNextPage := strings.Replace(readyConfig,
		`"search": {"doc_id": "111", "friendly_name": "Search", "variables": {"data": {"query": "#{{tag}}", "search_session_id": "{{search_session_id}}"}, "after": "{{cursor}}"}},`,
		`"search": {"doc_id": "111", "friendly_name": "Search", "variables": {"query": "#{{tag}}", "search_session_id": "{{search_session_id}}"},
		  "next_page": {"doc_id": "333", "friendly_name": "SearchNext", "variables": {"after": "{{cursor}}", "query": "#{{tag}}", "search_session_id": "{{search_session_id}}"}}},`, 1)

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

func TestTheRemovedSignInBlockIsRefused(t *testing.T) {
	withLogin := strings.Replace(readyConfig, `"page": {`, `"login": {"page_path": "/accounts/login/", "path": "/api/v1/web/accounts/login/ajax/"}, "page": {`, 1)

	_, err := LoadInstagram(writeConfig(t, withLogin), envOf(session))

	if err == nil || !strings.Contains(err.Error(), "login") {
		t.Errorf("error = %v, want the removed login block named", err)
	}
}

func TestASavedSessionIsPreferredOverTheCopiedCookie(t *testing.T) {
	cfg, err := LoadInstagram(writeConfig(t, readyConfig), envOf(session))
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

func TestTheSearchMustUseANewSearchSessionPerRun(t *testing.T) {
	fixed := strings.Replace(readyConfig, `"search_session_id": "{{search_session_id}}"`, `"search_session_id": "9ad8cc4f-e587-4273-8768-4389d19adeab"`, 1)

	_, err := LoadInstagram(writeConfig(t, fixed), envOf(session))
	if err == nil || !strings.Contains(err.Error(), "search.variables must contain {{search_session_id}}") {
		t.Errorf("error = %v, want a fixed search session refused", err)
	}
}
