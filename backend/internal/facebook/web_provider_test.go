package facebook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
)

const tokenPage = `<html><script>{"USER_ID":"61500000000001"} ["DTSGInitialData",[],{"token":"DTSG:abc"}] ["LSD",[],{"token":"lsd123"}] {"client_revision":1031} {"hsi":"7584"}</script></html>`

const emptySearch = `{"data":{"serpResponse":{"results":{"edges":[],"page_info":{"has_next_page":false,"end_cursor":""}}}}}`

type memLog struct {
	mu      sync.Mutex
	records []RequestRecord
	before  int
}

func (l *memLog) CountSince(context.Context, time.Time) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.before + len(l.records), nil
}

func (l *memLog) Record(_ context.Context, r RequestRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, r)
	return nil
}

func (l *memLog) outcomes() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.records {
		out = append(out, fmt.Sprintf("%s:%s", r.Endpoint, r.Outcome))
	}
	return out
}

// fakeFacebook answers the page with tokens and GraphQL by friendly name.
type fakeFacebook struct {
	t      *testing.T
	mu     sync.Mutex
	pages  int
	posts  []url.Values
	cookie []string
	page   func(w http.ResponseWriter, r *http.Request)
	answer map[string][]func(w http.ResponseWriter, r *http.Request)
}

func (f *fakeFacebook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.cookie = append(f.cookie, r.Header.Get("Cookie"))
	f.mu.Unlock()
	if r.Method == http.MethodGet {
		f.mu.Lock()
		f.pages++
		f.mu.Unlock()
		if f.page != nil {
			f.page(w, r)
			return
		}
		fmt.Fprint(w, tokenPage)
		return
	}
	if err := r.ParseForm(); err != nil {
		f.t.Fatal(err)
	}
	name := r.PostForm.Get("fb_api_req_friendly_name")
	if r.Header.Get("X-FB-Friendly-Name") != name || r.Header.Get("X-FB-LSD") != r.PostForm.Get("lsd") {
		f.t.Errorf("headers do not match the form: %v", r.Header)
	}
	f.mu.Lock()
	f.posts = append(f.posts, r.PostForm)
	queue := f.answer[name]
	var next func(w http.ResponseWriter, r *http.Request)
	if len(queue) > 0 {
		next, f.answer[name] = queue[0], queue[1:]
	}
	f.mu.Unlock()
	if next == nil {
		f.t.Errorf("no answer left for %s", name)
		http.Error(w, "no answer", http.StatusTeapot)
		return
	}
	next(w, r)
}

func body(s string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, s) }
}

func status(code int) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func testWebConfig(base string) WebConfig {
	return WebConfig{
		BaseURL:            base,
		GraphQLPath:        "/api/graphql/",
		PagePath:           "/search/videos/?q=%23reels",
		UserAgent:          "test-agent",
		Headers:            map[string]string{"X-ASBD-ID": "359341"},
		Form:               map[string]string{"__a": "1"},
		CountLabelLanguage: "en",
		Search: GraphQLQuery{DocID: "111", FriendlyName: "SearchInitial", Variables: json.RawMessage(`{"args":{"text":"#{{tag}}","context":{"bsid":"{{bsid}}","tsid":"{{tsid}}"}},"cursor":null}`),
			NextPage: &GraphQLQuery{DocID: "112", FriendlyName: "SearchNext", Variables: json.RawMessage(`{"args":{"text":"#{{tag}}","context":{"bsid":"{{bsid}}"}},"cursor":"{{cursor}}"}`)}},
		ReelsSection:      GraphQLQuery{DocID: "221", FriendlyName: "Section", Variables: json.RawMessage(`{"userID":"{{owner_id}}","sectionToken":"{{section_token}}"}`)},
		SectionSuffix:     "168684841768375",
		ReelsNext:         GraphQLQuery{DocID: "222", FriendlyName: "ReelsNext", Variables: json.RawMessage(`{"id":"{{collection_id}}","cursor":"{{cursor}}","count":10}`)},
		RetryAfter:        30 * time.Second,
		Timeout:           5 * time.Second,
		MaxRequestsPerRun: 100,
		MaxRequestsPerDay: 1000,
	}
}

type harness struct {
	fb     *fakeFacebook
	server *httptest.Server
	client *WebClient
	log    *memLog
	slept  []time.Duration
}

func newHarness(t *testing.T, answers map[string][]func(w http.ResponseWriter, r *http.Request)) *harness {
	t.Helper()
	fb := &fakeFacebook{t: t, answer: answers}
	server := httptest.NewServer(fb)
	t.Cleanup(server.Close)
	cookie, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{fb: fb, server: server, log: &memLog{}}
	h.client = NewWebClient(testWebConfig(server.URL), cookie, h.log)
	h.client.sleep = func(_ context.Context, d time.Duration) error { h.slept = append(h.slept, d); return nil }
	h.client.followHost = func(string) bool { return true }
	return h
}

func variablesOf(t *testing.T, form url.Values) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(form.Get("variables")), &v); err != nil {
		t.Fatalf("variables %q: %v", form.Get("variables"), err)
	}
	return v
}

func TestPageTokensAreReadOnceAndReused(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {body(emptySearch), body(emptySearch)}})
	p := h.client.NewRun()
	for range 2 {
		if _, err := p.SearchVideos(context.Background(), "starwars", ""); err != nil {
			t.Fatal(err)
		}
	}
	if h.fb.pages != 1 {
		t.Errorf("pages read = %d, want 1", h.fb.pages)
	}
	form := h.fb.posts[0]
	for name, want := range map[string]string{"av": "61500000000001", "__user": "61500000000001", "fb_dtsg": "DTSG:abc", "lsd": "lsd123",
		"jazoest": jazoest("DTSG:abc"), "__rev": "1031", "__hsi": "7584", "doc_id": "111", "fb_api_req_friendly_name": "SearchInitial", "__a": "1"} {
		if got := form.Get(name); got != want {
			t.Errorf("form %s = %q, want %q", name, got, want)
		}
	}
	v := variablesOf(t, form)
	args := v["args"].(map[string]any)
	ctx := args["context"].(map[string]any)
	if args["text"] != "#starwars" || v["cursor"] != nil || ctx["bsid"] == "{{bsid}}" || len(ctx["bsid"].(string)) != 36 || !strings.HasPrefix(ctx["tsid"].(string), "0.") {
		t.Errorf("variables = %v", v)
	}
	if !strings.Contains(h.fb.cookie[1], "xs=12%3Aabc%3A2") {
		t.Errorf("graphql request cookie = %q", h.fb.cookie[1])
	}
	if p.RequestsSent() != 3 {
		t.Errorf("requests sent = %d, want 3", p.RequestsSent())
	}
}

func TestSearchNextPageUsesTheNextQueryTheCursorAndTheSameSearchSession(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {body(emptySearch)}, "SearchNext": {body(emptySearch)}})
	p := h.client.NewRun()
	if _, err := p.SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SearchVideos(context.Background(), "gta", `{"page_number":1}`); err != nil {
		t.Fatal(err)
	}
	first, next := variablesOf(t, h.fb.posts[0]), variablesOf(t, h.fb.posts[1])
	if h.fb.posts[1].Get("doc_id") != "112" || next["cursor"] != `{"page_number":1}` {
		t.Errorf("next page doc %s variables %v", h.fb.posts[1].Get("doc_id"), next)
	}
	bsid := func(v map[string]any) any { return v["args"].(map[string]any)["context"].(map[string]any)["bsid"] }
	if bsid(first) != bsid(next) {
		t.Errorf("bsid changed within one run: %v then %v", bsid(first), bsid(next))
	}
	if other := h.client.NewRun(); other.bsid == p.bsid {
		t.Error("two runs share a search session")
	}
}

func TestReelsFirstPageSendsTheSectionTokenAndLaterPagesTheCollection(t *testing.T) {
	section := `{"data":{"node":{"section_type":"REELS","nav_collections":{"nodes":[{"id":"Y29sbA=="}]},"all_collections":{"nodes":[{"style_renderer":{"collection":{"aggregated_fb_shorts":{"edges":[],"page_info":{"has_next_page":true,"end_cursor":"C1"}}}}}]}}}}`
	next := `{"data":{"node":{"aggregated_fb_shorts":{"edges":[],"page_info":{"has_next_page":false,"end_cursor":""}}}}}`
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"Section": {body(section)}, "ReelsNext": {body(next)}})
	p := h.client.NewRun()
	first, err := p.OwnerReels(context.Background(), "100064495370051", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if first.CollectionID != "Y29sbA==" || first.EndCursor != "C1" || !first.HasNextPage {
		t.Errorf("first page = %+v", first)
	}
	if _, err := p.OwnerReels(context.Background(), "100064495370051", first.CollectionID, first.EndCursor); err != nil {
		t.Fatal(err)
	}
	sv, nv := variablesOf(t, h.fb.posts[0]), variablesOf(t, h.fb.posts[1])
	if sv["userID"] != "100064495370051" || sv["sectionToken"] != "YXBwX3NlY3Rpb246MTAwMDY0NDk1MzcwMDUxOjE2ODY4NDg0MTc2ODM3NQ==" {
		t.Errorf("section variables = %v", sv)
	}
	if nv["id"] != "Y29sbA==" || nv["cursor"] != "C1" || h.fb.posts[1].Get("doc_id") != "222" {
		t.Errorf("next variables = %v", nv)
	}
	if _, err := p.OwnerReels(context.Background(), "1", "", "C1"); err == nil {
		t.Error("a next page without the collection ID was sent")
	}
}

func TestAPageWithNoSignedInUserIsLoginRequired(t *testing.T) {
	for name, page := range map[string]string{
		"user 0":  `{"USER_ID":"0"} ["LSD",[],{"token":"l"}]`,
		"no dtsg": `{"USER_ID":"61500000000001"} ["LSD",[],{"token":"l"}]`,
	} {
		h := newHarness(t, nil)
		h.fb.page = func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, page) }
		_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
		if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired {
			t.Errorf("%s: err = %v, want login_required", name, err)
		}
	}
}

func TestALoginOrCheckpointRedirectStopsTheRun(t *testing.T) {
	for location, want := range map[string]igdomain.StopReason{
		"/login/?next=x":            igdomain.StopLoginRequired,
		"/checkpoint/1501092823525": igdomain.StopCheckpoint,
	} {
		h := newHarness(t, nil)
		h.fb.page = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, location, http.StatusFound) }
		_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
		if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != want {
			t.Errorf("%s: err = %v, want %s", location, err, want)
		}
		if h.fb.pages != 1 {
			t.Errorf("%s: followed the redirect (%d pages)", location, h.fb.pages)
		}
	}
}

func TestARedirectWithinFacebookIsFollowedWithTheCookieAndItsHostIsKept(t *testing.T) {
	target := &fakeFacebook{t: t, answer: map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {body(emptySearch)}}}
	web := httptest.NewServer(target)
	defer web.Close()
	h := newHarness(t, nil)
	h.fb.page = func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "wd", Value: "1280x720"})
		http.Redirect(w, r, web.URL+r.URL.RequestURI(), http.StatusFound)
	}
	if _, err := h.client.NewRun().SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Fatal(err)
	}
	if target.pages != 1 || len(target.posts) != 1 {
		t.Errorf("redirect target got %d pages and %d posts, want 1 and 1", target.pages, len(target.posts))
	}
	if !strings.Contains(target.cookie[0], "xs=") || !strings.Contains(target.cookie[0], "wd=1280x720") {
		t.Errorf("cookie after the redirect = %q", target.cookie[0])
	}
	if h.client.BaseURL() != web.URL {
		t.Errorf("base url = %s, want %s", h.client.BaseURL(), web.URL)
	}
}

func TestARedirectAwayFromFacebookIsNotFollowed(t *testing.T) {
	h := newHarness(t, nil)
	h.client.followHost = facebookHost
	h.fb.page = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/x", http.StatusFound)
	}
	_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse || blocked.Redirect != "example.com/x" {
		t.Errorf("err = %v, want unrecognized with the redirect named", err)
	}
	if !facebookHost("web.facebook.com") || !facebookHost("www.facebook.com") || facebookHost("facebook.com.evil.test") {
		t.Error("facebookHost is wrong")
	}
}

func TestRateLimitsStopTheRun(t *testing.T) {
	for name, answer := range map[string]func(http.ResponseWriter, *http.Request){
		"429":            status(http.StatusTooManyRequests),
		"meta 1675004":   body(`for (;;);{"error":1675004,"errorSummary":"Rate limit exceeded"}`),
		"meta 368":       body(`for (;;);{"error":368}`),
		"graphql errors": body(`{"errors":[{"message":"Rate limit exceeded","code":1675004}],"data":null}`),
	} {
		h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {answer}})
		_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
		if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopRateLimited {
			t.Errorf("%s: err = %v, want rate_limited", name, err)
		}
	}
}

func TestExpiredTokensAreFetchedAgainOnce(t *testing.T) {
	expired := body(`for (;;);{"error":1357004,"errorSummary":"Sorry, something went wrong"}`)
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {expired, body(emptySearch)}})
	if _, err := h.client.NewRun().SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Fatalf("err = %v, want the request sent again with new tokens", err)
	}
	if h.fb.pages != 2 {
		t.Errorf("pages = %d, want 2", h.fb.pages)
	}
	if got := strings.Join(h.log.outcomes(), " "); got != "page:ok search:tokens_expired page:ok search:ok" {
		t.Errorf("log = %s", got)
	}

	h = newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {expired, expired}})
	_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired {
		t.Errorf("expired twice: err = %v, want login_required", err)
	}
	if h.fb.pages != 2 {
		t.Errorf("expired twice: pages = %d, want 2 (one renewal only)", h.fb.pages)
	}
}

func TestALoggedOutAnswerIsLoginRequiredWithoutRenewal(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {body(`for (;;);{"error":1357001}`)}})
	_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired || h.fb.pages != 1 {
		t.Errorf("err = %v pages %d, want login_required with no renewal", err, h.fb.pages)
	}
}

func TestFacebookServerErrorIsRetriedOnceThenStopsAsServerError(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {status(502), body(emptySearch)}})
	if _, err := h.client.NewRun().SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Fatalf("err = %v, want success after one retry", err)
	}
	if len(h.slept) != 1 || h.slept[0] != 30*time.Second {
		t.Errorf("slept = %v, want one 30s wait", h.slept)
	}

	h = newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {status(500), status(503)}})
	_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
	if !errors.Is(err, ErrServerError) || errors.Is(err, ErrUnreachable) {
		t.Errorf("err = %v, want server error (Facebook answered), not unreachable", err)
	}
	if got := strings.Join(h.log.outcomes(), " "); got != "page:ok search:server_error search:server_error" {
		t.Errorf("log = %s", got)
	}
}

func TestFacebookNetworkFailureIsRetriedOnceThenStopsAsUnreachable(t *testing.T) {
	h := newHarness(t, nil)
	h.server.Close()

	_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
	if !errors.Is(err, ErrUnreachable) || errors.Is(err, ErrServerError) {
		t.Errorf("err = %v, want unreachable (no answer), not server error", err)
	}
	if len(h.slept) != 1 {
		t.Errorf("slept = %v, want one wait before the retry", h.slept)
	}
	if got := strings.Join(h.log.outcomes(), " "); got != "page:network_error page:network_error" {
		t.Errorf("log = %s", got)
	}
}

func TestANewerCookieFromFacebookIsKeptAndSaved(t *testing.T) {
	var saved []SessionCookie
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {
		func(w http.ResponseWriter, _ *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "fr", Value: "newer"})
			fmt.Fprint(w, emptySearch)
		},
		func(w http.ResponseWriter, _ *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "xs", Value: "deleted", MaxAge: -1})
			fmt.Fprint(w, emptySearch)
		},
		body(emptySearch),
	}})
	h.client.KeepSessionWith(func(s SessionCookie) { saved = append(saved, s) })
	p := h.client.NewRun()
	for range 3 {
		if _, err := p.SearchVideos(context.Background(), "gta", ""); err != nil {
			t.Fatal(err)
		}
	}
	if len(saved) != 1 || !strings.Contains(saved[0].raw(), "fr=newer") {
		t.Fatalf("saved sessions = %d, want one with the newer fr", len(saved))
	}
	last := h.fb.cookie[len(h.fb.cookie)-1]
	if !strings.Contains(last, "fr=newer") || !strings.Contains(last, "xs=12%3Aabc%3A2") {
		t.Errorf("last request cookie = %q, want the newer fr and the old xs kept", last)
	}
}

func TestARequestCapFromTheProviderEndsTheRunAsLimitReached(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {body(emptySearch), body(emptySearch)}})
	h.client.cfg.MaxRequestsPerRun = 2
	p := h.client.NewRun()
	if _, err := p.SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SearchVideos(context.Background(), "gta", ""); !errors.Is(err, ErrLimitReached) {
		t.Errorf("err = %v, want the per-run cap", err)
	}

	h = newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {body(emptySearch)}})
	h.log.before = 1000
	if _, err := h.client.NewRun().SearchVideos(context.Background(), "gta", ""); !errors.Is(err, ErrLimitReached) {
		t.Errorf("err = %v, want the daily cap", err)
	}
	if _, err := h.client.NewUnlimitedRun().SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Errorf("unlimited run: err = %v, want no cap", err)
	}
}

func TestAnUnreadableAnswerIsUnrecognizedAndKept(t *testing.T) {
	var kept []Endpoint
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {body(`{"data":{"something_else":{}}}`)}})
	h.client.KeepUnrecognized(func(e Endpoint, _ int, _ []byte) { kept = append(kept, e) })
	_, err := h.client.NewRun().SearchVideos(context.Background(), "gta", "")
	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
		t.Errorf("err = %v, want unrecognized", err)
	}
	if len(kept) != 1 || kept[0] != EndpointSearch {
		t.Errorf("kept = %v", kept)
	}
}

func TestACancelledRunSendsNothingMore(t *testing.T) {
	h := newHarness(t, nil)
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(ErrStopRequested)
	if _, err := h.client.NewRun().SearchVideos(ctx, "gta", ""); !errors.Is(err, ErrStopRequested) {
		t.Errorf("err = %v, want the stop cause", err)
	}
	if h.fb.pages != 0 {
		t.Errorf("pages = %d, want none", h.fb.pages)
	}
}

func TestPreviewsShowEveryRequestWithoutSendingIt(t *testing.T) {
	previews, err := testWebConfig("https://www.facebook.com").Previews("gta", "100064495370051")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range previews {
		names = append(names, p.Name)
	}
	if len(previews) != 5 || !strings.Contains(previews[1].Variables, `"#gta"`) || !strings.Contains(previews[2].Variables, "NEXT_PAGE_CURSOR") ||
		!strings.Contains(previews[3].Variables, "YXBwX3NlY3Rpb24") || previews[4].DocID != "222" {
		t.Errorf("previews = %v", names)
	}
	if strings.Contains(fmt.Sprint(previews), "DTSG") {
		t.Error("previews show a token")
	}
}

func TestRedirectLabelsKeepNoIDs(t *testing.T) {
	for in, want := range map[string]string{
		"https://web.facebook.com/checkpoint/1501092823525/?next=x": "web.facebook.com/checkpoint/*",
		"/login/?next=https%3A%2F%2Fwww.facebook.com":               "/login",
		"": "without a target",
	} {
		if got := redirectLabel(in); got != want {
			t.Errorf("redirectLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
