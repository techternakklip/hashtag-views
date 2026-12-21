package instagram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
)

const testCookie = "csrftoken=csrf-SECRET-123; sessionid=1234%3Asession-SECRET-456; ds_user_id=17841400000000001"

const (
	testFbDtsg = "NAf-dtsg-SECRET-789:17855:17962"
	testLsd    = "lsd-SECRET-012"
	testAv     = "17841400000000001"
)

const testPage = `<!DOCTYPE html><html><head><script type="application/json">` +
	`{"require":[["ScheduledServerJS","handle",null,[{"define":[` +
	`["DTSGInitialData",[],{"token":"NAf-dtsg-SECRET-789:17855:17962"},258],` +
	`["LSD",[],{"token":"lsd-SECRET-012"},323]]}]]]}</script></head><body></body></html>`

const testLoggedOutPage = `<!DOCTYPE html><html><head><script type="application/json">` +
	`{"define":[["DTSGInitialData",[],{"token":""},258],["LSD",[],{"token":"lsd-SECRET-012"},323]]}</script></head></html>`

type memoryLog struct {
	mu      sync.Mutex
	earlier int
	records []RequestRecord
}

func (l *memoryLog) CountSince(context.Context, time.Time) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.earlier + len(l.records), nil
}

func (l *memoryLog) Record(_ context.Context, r RequestRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, r)
	return nil
}

func (l *memoryLog) outcomes() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.records {
		s := fmt.Sprintf("%s %d %s", r.Endpoint, r.Status, r.Outcome)
		if r.Detail != "" {
			s += " " + r.Detail
		}
		out = append(out, s)
	}
	return out
}

type testClient struct {
	*WebClient
	log    *memoryLog
	sleeps []time.Duration
	clock  time.Time
	tokens PageTokens
}

func (tc *testClient) NewRun() *WebProvider {
	p := tc.WebClient.NewRun()
	p.tokens = tc.tokens
	return p
}

func (tc *testClient) NewUnlimitedRun() *WebProvider {
	p := tc.WebClient.NewUnlimitedRun()
	p.tokens = tc.tokens
	return p
}

func testConfig(baseURL string) WebConfig {
	return WebConfig{
		BaseURL:        baseURL,
		GraphQLPath:    "/graphql/query",
		PostDetailPath: "/api/v1/media/{pk}/info/",
		PagePath:       "/",
		LoginPagePath:  "/accounts/login/",
		LoginPath:      "/api/v1/web/accounts/login/ajax/",
		PageHeaders:    map[string]string{"Sec-Fetch-Mode": "navigate"},
		UserAgent:      "Mozilla/5.0 test",
		AppID:          "936619743392459",
		Headers:        map[string]string{"X-ASBD-ID": "359341"},
		Form:           map[string]string{"__a": "1", "fb_api_caller_class": "RelayModern"},
		Search: GraphQLQuery{
			DocID: "111", FriendlyName: "PolarisSearchQuery",
			Variables: json.RawMessage(`{"data":{"query":"#{{tag}}","count":12},"after":"{{cursor}}","big":12345678901234567890}`),
		},
		ProfileReels: GraphQLQuery{
			DocID: "222", FriendlyName: "PolarisProfileReelsQuery",
			Variables: json.RawMessage(`{"data":{"target_user_id":"{{user_id}}","page_size":12},"after":"{{cursor}}"}`),
		},
		RetryAfter: 30 * time.Second, Timeout: 5 * time.Second,
		MaxRequestsPerRun: 200, MaxRequestsPerDay: 400,
	}
}

func newTestClient(t *testing.T, server *httptest.Server, edit func(*WebConfig)) *testClient {
	t.Helper()
	cookie, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(server.URL)
	if edit != nil {
		edit(&cfg)
	}
	tc := &testClient{log: &memoryLog{}, clock: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)}
	tc.tokens, err = NewPageTokens(testFbDtsg, testLsd, testAv)
	if err != nil {
		t.Fatal(err)
	}
	tc.WebClient = NewWebClient(cfg, cookie, tc.log)
	tc.now = func() time.Time { return tc.clock }
	tc.sleep = func(ctx context.Context, d time.Duration) error {
		tc.sleeps = append(tc.sleeps, d)
		tc.clock = tc.clock.Add(d)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return nil
	}
	return tc
}

func serveFile(t *testing.T, name string) http.HandlerFunc {
	body := fixture(t, name)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}
}

func assertNoSecret(t *testing.T, where, s string) {
	t.Helper()
	for _, secret := range []string{"SECRET", "csrf-", "sessionid", "127.0.0.1", "/graphql", "/api/v1"} {
		if strings.Contains(s, secret) {
			t.Errorf("%s leaks %q: %s", where, secret, s)
		}
	}
}

func TestSearchSendsTheConfiguredQueryWithTheSessionAndParsesThePage(t *testing.T) {
	var got *http.Request
	var form url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got, form = r, r.PostForm
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	page, err := c.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	if len(page.Items) != 24 {
		t.Errorf("items = %d, want 24", len(page.Items))
	}
	if got.Method != http.MethodPost || got.URL.Path != "/graphql/query" {
		t.Errorf("request = %s %s", got.Method, got.URL.Path)
	}
	if form.Get("doc_id") != "111" || form.Get("fb_api_req_friendly_name") != "PolarisSearchQuery" {
		t.Errorf("form = %v", form)
	}
	if want := `{"after":null,"big":12345678901234567890,"data":{"count":12,"query":"#starwarsindo"}}`; form.Get("variables") != want {
		t.Errorf("variables = %s, want %s", form.Get("variables"), want)
	}
	for header, want := range map[string]string{
		"Cookie":             testCookie,
		"X-Csrftoken":        "csrf-SECRET-123",
		"X-Ig-App-Id":        "936619743392459",
		"User-Agent":         "Mozilla/5.0 test",
		"X-Asbd-Id":          "359341",
		"X-Fb-Friendly-Name": "PolarisSearchQuery",
	} {
		if got.Header.Get(header) != want {
			t.Errorf("header %s = %q, want %q", header, got.Header.Get(header), want)
		}
	}
	if strings.Contains(got.URL.RawQuery, "SECRET") {
		t.Error("nothing of the session may travel in the URL")
	}
	if strings.Contains(form.Encode(), "csrf-SECRET") || strings.Contains(form.Encode(), "session-SECRET") {
		t.Error("the cookie must travel only in the Cookie and X-CSRFToken headers")
	}
	if out := c.log.outcomes(); len(out) != 1 || out[0] != "search 200 ok" {
		t.Errorf("request log = %v", out)
	}
}

func TestProfileReelsSendsTheUserIDAndCursor(t *testing.T) {
	var variables string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		variables = r.PostForm.Get("variables")
		serveFile(t, "profile_clips_pinned_page2.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	page, err := c.NewRun().ListProfileReels(context.Background(), "1945400178", "AQHT-cursor")
	if err != nil {
		t.Fatalf("profile reels: %v", err)
	}
	if len(page.Reels) != 3 {
		t.Errorf("reels = %d, want 3", len(page.Reels))
	}
	if want := `{"after":"AQHT-cursor","data":{"page_size":12,"target_user_id":"1945400178"}}`; variables != want {
		t.Errorf("variables = %s, want %s", variables, want)
	}
}

func TestPostDetailAsksForThePKComputedFromTheShortcode(t *testing.T) {
	var got *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	detail, err := c.NewRun().GetPostDetail(context.Background(), "DgYIAlyBaZ5")
	if err != nil {
		t.Fatalf("post detail: %v", err)
	}
	if got.Method != http.MethodGet || got.URL.Path != "/api/v1/media/4042015890504787577/info/" {
		t.Errorf("request = %s %s", got.Method, got.URL.Path)
	}
	if detail.PlayCount == nil || *detail.PlayCount != 4576 {
		t.Errorf("play count = %v, want 4576", detail.PlayCount)
	}
}

func TestBlockResponsesStopAtOnceWithoutARetry(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		location string
		body     string
		reason   igdomain.StopReason
	}{
		{"redirect to the login page", http.StatusFound, "https://www.instagram.com/accounts/login/?next=%2F", "", igdomain.StopLoginRequired},
		{"redirect to a challenge", http.StatusFound, "https://www.instagram.com/challenge/?next=%2F", "", igdomain.StopCheckpoint},
		{"429", http.StatusTooManyRequests, "", "", igdomain.StopRateLimited},
		{"checkpoint_required body", http.StatusBadRequest, "", `{"message":"checkpoint_required","checkpoint_url":"/challenge/x","status":"fail"}`, igdomain.StopCheckpoint},
		{"login_required body", http.StatusOK, "", `{"message":"login_required","status":"fail"}`, igdomain.StopLoginRequired},
		{"rate limit message", http.StatusBadRequest, "", `{"message":"Please wait a few minutes before you try again.","status":"fail"}`, igdomain.StopRateLimited},
		{"a login page in HTML", http.StatusOK, "", `<!DOCTYPE html><title>Instagram</title>`, igdomain.StopUnrecognizedResponse},
		{"a 403 with nothing known", http.StatusForbidden, "", `{}`, igdomain.StopUnrecognizedResponse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				if tt.location != "" {
					w.Header().Set("Location", tt.location)
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			c := newTestClient(t, server, nil)

			_, err := c.NewRun().SearchHashtag(context.Background(), "cars", "")

			assertBlocked(t, err, EndpointSearch, tt.reason)
			if hits.Load() != 1 {
				t.Errorf("requests = %d, want 1 (no retry past a block)", hits.Load())
			}
			if out := c.log.outcomes(); len(out) != 1 || !strings.HasPrefix(out[0], fmt.Sprintf("search %d blocked %s", tt.status, tt.reason)) {
				t.Errorf("request log = %v", out)
			}
			assertNoSecret(t, "error", err.Error())
		})
	}
}

func TestPostDetailThatIsGoneIsNotFoundAndThePrivateOneIsPrivate(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"404", http.StatusNotFound, `{"message":"","status":"fail"}`, ErrNotFound},
		{"media not found message", http.StatusBadRequest, `{"message":"Media not found or unavailable","status":"fail"}`, ErrNotFound},
		{"not authorized message", http.StatusBadRequest, `{"message":"Not authorized to view user","status":"fail"}`, ErrPrivate},
		{"404 with Instagram's HTML error page is not a missing Reel", http.StatusNotFound, `<!DOCTYPE html><html><head><title>Instagram</title></head></html>`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			c := newTestClient(t, server, nil)

			_, err := c.NewRun().GetPostDetail(context.Background(), "DgYIAlyBaZ5")

			if tt.want == nil {
				if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
					t.Errorf("error = %v, want unrecognized_response", err)
				}
				return
			}
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestAServerErrorIsRetriedOnceAfterThirtySeconds(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	_, err := c.NewRun().GetPostDetail(context.Background(), "DgYIAlyBaZ5")

	if err != nil {
		t.Fatalf("post detail: %v", err)
	}
	if hits.Load() != 2 {
		t.Errorf("requests = %d, want 2", hits.Load())
	}
	if len(c.sleeps) == 0 || c.sleeps[0] != 30*time.Second {
		t.Errorf("sleeps = %v, want 30s before the retry", c.sleeps)
	}
	if out := c.log.outcomes(); strings.Join(out, ", ") != "post_detail 502 server_error, post_detail 200 ok" {
		t.Errorf("request log = %v", out)
	}
}

func TestTwoServerErrorsInARowStopTheRunAsServerError(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	_, err := c.NewRun().SearchHashtag(context.Background(), "cars", "")

	if !errors.Is(err, ErrServerError) || errors.Is(err, ErrUnreachable) {
		t.Errorf("error = %v, want ErrServerError (Instagram answered), not ErrUnreachable", err)
	}
	if hits.Load() != 2 {
		t.Errorf("requests = %d, want 2", hits.Load())
	}
}

func TestANetworkFailureIsUnreachableAndItsErrorCarriesNoURL(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	c := newTestClient(t, server, nil)
	server.Close()

	_, err := c.NewRun().SearchHashtag(context.Background(), "cars", "")

	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("error = %v, want ErrUnreachable", err)
	}
	assertNoSecret(t, "error", err.Error())
	if out := c.log.outcomes(); strings.Join(out, ", ") != "search 0 network_error, search 0 network_error" {
		t.Errorf("request log = %v", out)
	}
}

func TestTheRunCapIsCheckedBeforeTheRequestIsSent(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.MaxRequestsPerRun = 2 })
	run := c.NewRun()

	for range 2 {
		if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
			t.Fatal(err)
		}
	}
	_, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5")

	if !errors.Is(err, ErrLimitReached) {
		t.Errorf("error = %v, want ErrLimitReached", err)
	}
	if hits.Load() != 2 || run.RequestsSent() != 2 {
		t.Errorf("requests = %d (counted %d), want 2", hits.Load(), run.RequestsSent())
	}
	if _, err := c.NewRun().GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
		t.Errorf("a new run has its own count, got %v", err)
	}
}

func TestTheDailyCapCountsEveryRequestInTheLog(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) }))
	defer server.Close()
	c := newTestClient(t, server, nil)
	c.log.earlier = 400

	_, err := c.NewRun().SearchHashtag(context.Background(), "cars", "")

	if !errors.Is(err, ErrLimitReached) {
		t.Errorf("error = %v, want ErrLimitReached", err)
	}
	if hits.Load() != 0 {
		t.Errorf("requests = %d, want none sent", hits.Load())
	}
}

func TestAnUnlimitedRunHasNoRunCapAndNoDailyCap(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.MaxRequestsPerRun = 2 })
	c.log.earlier = 400
	run := c.NewUnlimitedRun()

	for range 3 {
		if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
			t.Fatalf("unlimited run refused: %v", err)
		}
	}

	if hits.Load() != 3 || run.RequestsSent() != 3 {
		t.Errorf("requests = %d (counted %d), want 3", hits.Load(), run.RequestsSent())
	}
	if _, err := c.NewRun().GetPostDetail(context.Background(), "DgYIAlyBaZ5"); !errors.Is(err, ErrLimitReached) {
		t.Errorf("a normal run after it = %v, want the daily cap to still hold", err)
	}
}

func TestAStopRequestedBeforeARequestEndsItWithThatCauseAndSendsNothing(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)
	run := c.NewRun()
	if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(ErrStopRequested)

	_, err := run.GetPostDetail(ctx, "DgYIAlyBaZ5")

	if !errors.Is(err, ErrStopRequested) || hits.Load() != 1 {
		t.Errorf("error = %v, requests %d; want ErrStopRequested and no second request", err, hits.Load())
	}
}

type inFlightCounter struct {
	now, most atomic.Int32
}

func slowServer(t *testing.T, delay time.Duration) (*httptest.Server, *inFlightCounter, *atomic.Int32) {
	t.Helper()
	counter := &inFlightCounter{}
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		n := counter.now.Add(1)
		for {
			m := counter.most.Load()
			if n <= m || counter.most.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(delay)
		counter.now.Add(-1)
		serveFile(t, "post_detail.json")(w, r)
	}))
	t.Cleanup(server.Close)
	return server, counter, &hits
}

func inParallel(n int, do func()) {
	var wg sync.WaitGroup
	for range n {
		wg.Go(do)
	}
	wg.Wait()
}

func TestNoMoreRequestsAreInFlightThanTheConcurrencyAndTheyDoOverlap(t *testing.T) {
	server, counter, hits := slowServer(t, 30*time.Millisecond)
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 3 })
	run := c.NewRun()

	inParallel(9, func() {
		if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
			t.Error(err)
		}
	})

	if most := counter.most.Load(); most > 3 || most < 2 {
		t.Errorf("at most %d requests were in flight, want more than 1 and no more than 3", most)
	}
	if hits.Load() != 9 || run.RequestsSent() != 9 {
		t.Errorf("requests = %d (counted %d), want 9", hits.Load(), run.RequestsSent())
	}
	if got := len(c.log.outcomes()); got != 9 {
		t.Errorf("logged %d requests, want 9", got)
	}
}

func TestTheRunCapHoldsWhenWorkersRaceForTheLastRequests(t *testing.T) {
	server, _, hits := slowServer(t, 10*time.Millisecond)
	c := newTestClient(t, server, func(cfg *WebConfig) {
		cfg.Concurrency = 3
		cfg.MaxRequestsPerRun = 5
	})
	run := c.NewRun()
	var refused atomic.Int32

	inParallel(10, func() {
		_, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5")
		switch {
		case errors.Is(err, ErrLimitReached):
			refused.Add(1)
		case err != nil:
			t.Error(err)
		}
	})

	if hits.Load() != 5 || run.RequestsSent() != 5 || refused.Load() != 5 {
		t.Errorf("sent %d (counted %d), refused %d; want 5 sent and 5 refused before sending", hits.Load(), run.RequestsSent(), refused.Load())
	}
}

func TestTheDailyCapCountsRequestsStillInFlight(t *testing.T) {
	server, _, hits := slowServer(t, 30*time.Millisecond)
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 3 })
	c.log.earlier = 395

	inParallel(10, func() {
		_, err := c.NewRun().GetPostDetail(context.Background(), "DgYIAlyBaZ5")
		if err != nil && !errors.Is(err, ErrLimitReached) {
			t.Error(err)
		}
	})

	if hits.Load() != 5 {
		t.Errorf("sent %d, want 5: the daily cap of 400 with 395 already logged", hits.Load())
	}
}

func TestARetryWaitDoesNotHoldUpOtherRequests(t *testing.T) {
	var failedOnce atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "4042015890504787577") && failedOnce.CompareAndSwap(false, true) {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		serveFile(t, "post_detail.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)
	waiting, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	defer letGo()
	c.sleep = func(ctx context.Context, _ time.Duration) error {
		close(waiting)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	run := c.NewRun()

	retried := make(chan error, 1)
	go func() {
		_, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5")
		retried <- err
	}()
	select {
	case <-waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("the first request never reached its retry wait")
	}

	other := make(chan error, 1)
	go func() {
		_, err := run.GetPostDetail(context.Background(), "DgL9b2vtei6")
		other <- err
	}()
	select {
	case err := <-other:
		if err != nil {
			t.Fatalf("other request: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("another request waited for the 30 s retry to end")
	}

	letGo()
	if err := <-retried; err != nil {
		t.Errorf("the retried request = %v, want it to succeed", err)
	}
}

func TestEachRunHasItsOwnSlotsSoRunsSideBySideKeepTheirSpeed(t *testing.T) {
	server, counter, hits := slowServer(t, 150*time.Millisecond)
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 2 })

	var wg sync.WaitGroup
	for range 2 {
		run := c.NewRun()
		for range 2 {
			wg.Go(func() {
				if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()

	if most := counter.most.Load(); most != 4 {
		t.Errorf("at most %d requests were in flight for 2 runs of 2 slots each, want 4", most)
	}
	if hits.Load() != 4 {
		t.Errorf("requests = %d, want 4", hits.Load())
	}
}

func TestOneRunWithOneSlotSendsOneRequestAtATime(t *testing.T) {
	server, counter, _ := slowServer(t, 20*time.Millisecond)
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 1 })
	var clockMu sync.Mutex
	c.sleep = func(ctx context.Context, d time.Duration) error {
		clockMu.Lock()
		defer clockMu.Unlock()
		c.clock = c.clock.Add(d)
		return nil
	}
	c.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return c.clock
	}

	run := c.NewRun()
	inParallel(4, func() {
		if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
			t.Error(err)
		}
	})

	if most := counter.most.Load(); most != 1 {
		t.Errorf("at most %d requests of one run were in flight, want 1", most)
	}
}

func TestTheSessionCookieNeverPrints(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	c := newTestClient(t, server, nil)
	run := c.NewRun()
	cookie, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}

	var logged bytes.Buffer
	slog.New(slog.NewTextHandler(&logged, nil)).Info("x", "cookie", cookie, "client", c.WebClient)
	asJSON, _ := json.Marshal(map[string]any{"cookie": cookie})

	for where, s := range map[string]string{
		"%v":     fmt.Sprintf("%v", cookie),
		"%+v":    fmt.Sprintf("%+v", cookie),
		"%#v":    fmt.Sprintf("%#v", cookie),
		"%s":     fmt.Sprintf("%s", cookie),
		"client": fmt.Sprintf("%+v %#v", c.WebClient, c.WebClient),
		"run":    fmt.Sprintf("%+v", run),
		"slog":   logged.String(),
		"json":   string(asJSON),
	} {
		if strings.Contains(s, "SECRET") {
			t.Errorf("%s prints the cookie: %s", where, s)
		}
	}
}

func TestABadCookieIsRefusedWithoutRepeatingIt(t *testing.T) {
	for _, raw := range []string{"", "sessionid=only-SECRET", "csrftoken=only-SECRET", "not a cookie SECRET"} {
		_, err := NewSessionCookie(raw)
		if err == nil {
			t.Errorf("cookie %q was accepted", raw)
			continue
		}
		if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("error repeats the cookie: %v", err)
		}
	}
}

func TestPreviewsShowEveryRequestWithItsValuesFilledIn(t *testing.T) {
	previews, err := testConfig("https://www.instagram.com").Previews("starwarsindo", "1945400178", "DgYIAlyBaZ5")
	if err != nil {
		t.Fatal(err)
	}

	want := []RequestPreview{
		{"sign-in page, for csrftoken (only with no session or an expired one)", "GET", "/accounts/login/", "", "", ""},
		{"sign-in as IG_USERNAME (the form is not shown: it carries the password)", "POST", "/api/v1/web/accounts/login/ajax/", "", "", ""},
		{"page, for fb_dtsg and lsd (once per run)", "GET", "/", "", "", ""},
		{"search, first page", "POST", "/graphql/query", "111", `{"after":null,"big":12345678901234567890,"data":{"count":12,"query":"#starwarsindo"}}`, ""},
		{"search, next page", "POST", "/graphql/query", "111", `{"after":"NEXT_PAGE_CURSOR","big":12345678901234567890,"data":{"count":12,"query":"#starwarsindo"}}`, ""},
		{"reels tab, first page", "POST", "/graphql/query", "222", `{"after":null,"data":{"page_size":12,"target_user_id":"1945400178"}}`, ""},
		{"reels tab, next page", "POST", "/graphql/query", "222", `{"after":"NEXT_PAGE_CURSOR","data":{"page_size":12,"target_user_id":"1945400178"}}`, ""},
		{"post detail", "GET", "/api/v1/media/4042015890504787577/info/", "", "", ""},
	}
	if !strings.Contains(previews[3].Form, "__a=1") || !strings.Contains(previews[3].Form, "fb_api_caller_class=RelayModern") {
		t.Errorf("search form = %q, want the fixed fields", previews[3].Form)
	}
	if previews[1].Form != "" {
		t.Errorf("sign-in form = %q, want it left out", previews[1].Form)
	}
	for i := range previews {
		previews[i].Form = ""
	}
	for i := range want[1:5] {
		want[i].Form = ""
	}
	if fmt.Sprint(previews) != fmt.Sprint(want) {
		t.Errorf("previews:\n got  %v\n want %v", previews, want)
	}
}

func TestPagesAfterTheFirstUseTheNextPageQueryWhenThereIsOne(t *testing.T) {
	var forms []url.Values
	var friendlyHeaders []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		forms = append(forms, r.PostForm)
		friendlyHeaders = append(friendlyHeaders, r.Header.Get("X-FB-Friendly-Name"))
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) {
		cfg.Search = GraphQLQuery{
			DocID: "111", FriendlyName: "FirstPageQuery",
			Variables: json.RawMessage(`{"query":"#{{tag}}"}`),
			NextPage: &GraphQLQuery{
				DocID: "333", FriendlyName: "NextPageQuery",
				Variables: json.RawMessage(`{"after":"{{cursor}}","first":24,"query":"#{{tag}}"}`),
			},
		}
	})
	run := c.NewRun()

	for _, cursor := range []string{"", "eJw-cursor"} {
		if _, err := run.SearchHashtag(context.Background(), "starwarsindo", cursor); err != nil {
			t.Fatal(err)
		}
	}

	got := fmt.Sprintf("%s %s %s | %s %s %s",
		forms[0].Get("doc_id"), forms[0].Get("fb_api_req_friendly_name"), forms[0].Get("variables"),
		forms[1].Get("doc_id"), forms[1].Get("fb_api_req_friendly_name"), forms[1].Get("variables"))
	want := `111 FirstPageQuery {"query":"#starwarsindo"} | 333 NextPageQuery {"after":"eJw-cursor","first":24,"query":"#starwarsindo"}`
	if got != want {
		t.Errorf("requests:\n got  %s\n want %s", got, want)
	}
	if strings.Join(friendlyHeaders, ",") != "FirstPageQuery,NextPageQuery" {
		t.Errorf("X-FB-Friendly-Name = %v", friendlyHeaders)
	}
}

func TestAnUnrecognizedAnswerIsHandedOverBodyOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"missing lsd"}]}`))
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)
	var kept []string
	c.KeepUnrecognized(func(endpoint Endpoint, status int, body []byte) {
		kept = append(kept, fmt.Sprintf("%s %d %s", endpoint, status, body))
	})

	_, err := c.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
		t.Fatalf("error = %v, want unrecognized_response", err)
	}
	if len(kept) != 1 || kept[0] != `search 200 {"errors":[{"message":"missing lsd"}]}` {
		t.Errorf("kept = %q", kept)
	}
}

func TestGraphQLCallsCarryThePageTokensInTheBodyAndLsdHeader(t *testing.T) {
	var form url.Values
	var lsdHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form, lsdHeader = r.PostForm, r.Header.Get("X-FB-LSD")
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()

	if _, err := newTestClient(t, server, nil).NewRun().SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
		t.Fatal(err)
	}

	if form.Get("fb_dtsg") != testFbDtsg || form.Get("lsd") != testLsd || lsdHeader != testLsd || form.Get("av") != testAv {
		t.Errorf("fb_dtsg %q, lsd %q, X-FB-LSD %q", form.Get("fb_dtsg"), form.Get("lsd"), lsdHeader)
	}
	if form.Get("jazoest") != jazoest(testFbDtsg) || !strings.HasPrefix(form.Get("jazoest"), "2") {
		t.Errorf("jazoest = %q", form.Get("jazoest"))
	}
}

func TestJazoestIsTwoFollowedByTheSumOfTheCharacterCodes(t *testing.T) {
	if got := jazoest("AB:1"); got != "2"+strconv.Itoa('A'+'B'+':'+'1') {
		t.Errorf("jazoest = %q", got)
	}
}

func TestPageTokensAreReadDecodedOrURLEncodedAndNeverPrinted(t *testing.T) {
	encoded, err := NewPageTokens("NAf-dtsg-SECRET-789%3A17855%3A17962", testLsd, testAv)
	if err != nil {
		t.Fatal(err)
	}
	if encoded.tokens().fbDtsg != testFbDtsg {
		t.Errorf("fb_dtsg = %q, want it decoded", encoded.tokens().fbDtsg)
	}

	holder := struct{ tokens PageTokens }{encoded}
	marshalled, _ := json.Marshal(encoded)
	for _, shown := range []string{fmt.Sprint(encoded), fmt.Sprintf("%+v", holder), fmt.Sprintf("%#v", encoded), string(marshalled)} {
		if strings.Contains(shown, "SECRET") {
			t.Errorf("a token was printed: %s", shown)
		}
	}

	if _, err := NewPageTokens("", testLsd, testAv); err == nil || !strings.Contains(err.Error(), "fb_dtsg") {
		t.Errorf("error = %v, want fb_dtsg named", err)
	}
	if _, err := NewPageTokens(testFbDtsg, "bad lsd-SECRET", testAv); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error = %v, want lsd refused without its value", err)
	}
}

func TestMissingPageTokensStopTheRunAsAnExpiredSession(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`for (;;);{"__ar":1,"error":1357004,"errorSummary":"Sorry, something went wrong","payload":null}`))
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	_, err := c.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired {
		t.Errorf("error = %v, want login_required", err)
	}
}

func TestAnotherMetaErrorIsAnUnrecognizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`for (;;);{"__ar":1,"error":1675030,"payload":null}`))
	}))
	defer server.Close()

	_, err := newTestClient(t, server, nil).NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse || blocked.MetaError != 1675030 {
		t.Errorf("error = %v, want unrecognized_response with meta error 1675030", err)
	}
}

func TestEveryAnswerCanBeKeptBodyOnly(t *testing.T) {
	server := httptest.NewServer(serveFile(t, "search_top_serp.json"))
	defer server.Close()
	c := newTestClient(t, server, nil)
	var kept []string
	c.KeepEveryAnswer(func(endpoint Endpoint, status int, body []byte) {
		kept = append(kept, fmt.Sprintf("%s %d %t", endpoint, status, bytes.Contains(body, []byte("xdt_fbsearch__top_serp_graphql"))))
	})

	if _, err := c.NewRun().SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
		t.Fatal(err)
	}

	if len(kept) != 1 || kept[0] != "search 200 true" {
		t.Errorf("kept = %q", kept)
	}
}

func TestOriginGoesWithGraphQLPostsButNotWithThePostDetailGet(t *testing.T) {
	origins := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origins[r.Method] = r.Header.Get("Origin")
		if r.Method == http.MethodGet {
			serveFile(t, "post_detail.json")(w, r)
			return
		}
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) {
		cfg.Headers = map[string]string{"Origin": "https://www.instagram.com"}
	})
	run := c.NewRun()

	if _, err := run.SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
		t.Fatal(err)
	}

	if origins[http.MethodPost] != "https://www.instagram.com" || origins[http.MethodGet] != "" {
		t.Errorf("Origin per method = %v", origins)
	}
}

func TestRequestsAreSentWithoutAnyPause(t *testing.T) {
	server := httptest.NewServer(serveFile(t, "post_detail.json"))
	defer server.Close()
	c := newTestClient(t, server, nil)
	run := c.NewRun()

	for range 30 {
		if _, err := run.GetPostDetail(context.Background(), "DgYIAlyBaZ5"); err != nil {
			t.Fatal(err)
		}
	}

	if len(c.sleeps) != 0 {
		t.Errorf("sleeps = %v, want no pause between requests, not even after a burst", c.sleeps)
	}
}

func TestARunReadsTheTokensFromThePageOnceAndAvFromTheCookie(t *testing.T) {
	var pageHits atomic.Int32
	var pageRequest *http.Request
	var forms []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			pageHits.Add(1)
			pageRequest = r.Clone(context.Background())
			_, _ = w.Write([]byte(testPage))
			return
		}
		_ = r.ParseForm()
		forms = append(forms, r.PostForm)
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)
	run := c.WebClient.NewRun()

	for range 2 {
		if _, err := run.SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
			t.Fatal(err)
		}
	}

	if pageHits.Load() != 1 || len(forms) != 2 {
		t.Fatalf("page opened %d times, %d searches, want the page once for the whole run", pageHits.Load(), len(forms))
	}
	for _, form := range forms {
		if form.Get("fb_dtsg") != testFbDtsg || form.Get("lsd") != testLsd || form.Get("av") != testAv {
			t.Errorf("fb_dtsg %q, lsd %q, av %q, want the page's tokens and ds_user_id", form.Get("fb_dtsg"), form.Get("lsd"), form.Get("av"))
		}
	}
	if pageRequest.Header.Get("Cookie") != testCookie || pageRequest.Header.Get("Sec-Fetch-Mode") != "navigate" ||
		pageRequest.Header.Get("X-CSRFToken") != "" || pageRequest.Header.Get("X-IG-App-ID") != "" || pageRequest.Header.Get("X-ASBD-ID") != "" {
		t.Errorf("page headers = %v, want the cookie and the navigation headers only", pageRequest.Header)
	}
	if got := c.log.outcomes(); len(got) != 3 || got[0] != "page 200 ok" {
		t.Errorf("log = %v, want the page logged first like any request", got)
	}
}

func TestEachRunReadsItsOwnTokens(t *testing.T) {
	var pageHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			pageHits.Add(1)
			_, _ = w.Write([]byte(testPage))
			return
		}
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	for range 2 {
		if _, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
			t.Fatal(err)
		}
	}

	if pageHits.Load() != 2 {
		t.Errorf("page opened %d times, want once per run", pageHits.Load())
	}
}

func TestAPageWithoutFbDtsgIsAnExpiredSessionAndNoSearchIsSent(t *testing.T) {
	var searches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(testLoggedOutPage))
			return
		}
		searches.Add(1)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	_, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired || blocked.Endpoint != EndpointPage {
		t.Errorf("error = %v, want login_required on the page", err)
	}
	if searches.Load() != 0 {
		t.Errorf("%d searches sent after the session failed, want none", searches.Load())
	}
	if got := c.log.outcomes(); fmt.Sprint(got) != "[page 200 blocked login_required]" {
		t.Errorf("log = %v", got)
	}
}

func TestThePageSendingToLoginIsAnExpiredSession(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/accounts/login/?next=%2F", http.StatusFound)
	}))
	defer server.Close()

	err := newTestClient(t, server, nil).WebClient.NewRun().CheckSession(context.Background())

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired {
		t.Errorf("error = %v, want login_required", err)
	}
}

func TestAPageWithNoTokenAtAllIsAnUnrecognizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>Something else</body></html>`))
	}))
	defer server.Close()

	err := newTestClient(t, server, nil).WebClient.NewRun().CheckSession(context.Background())

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
		t.Errorf("error = %v, want unrecognized_response", err)
	}
}

func TestACookieWithoutDsUserIDIsRefusedWithoutRepeatingIt(t *testing.T) {
	_, err := NewSessionCookie("csrftoken=csrf-SECRET-123; sessionid=1234%3Asession-SECRET-456")

	if err == nil || !strings.Contains(err.Error(), "ds_user_id") || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error = %v, want ds_user_id named and nothing repeated", err)
	}
}

func TestANewerCookieFromAnAnswerIsSentNextAndSavedOnce(t *testing.T) {
	var cookies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookies = append(cookies, r.Header.Get("Cookie"))
		switch len(cookies) {
		case 1:
			http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "1234%3Afresher-SECRET", Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "rur", Value: "NHA", Path: "/"})
		case 2:
			http.SetCookie(w, &http.Cookie{Name: "rur", Value: "NHA", Path: "/"})
		}
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)
	var saved []SessionCookie
	c.KeepSessionWith(func(s SessionCookie) { saved = append(saved, s) })

	run := c.NewRun()
	for range 3 {
		if _, err := run.SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
			t.Fatalf("search: %v", err)
		}
	}

	for _, want := range []string{"sessionid=1234%3Afresher-SECRET", "rur=NHA", "csrftoken=csrf-SECRET-123", "ds_user_id=17841400000000001"} {
		if !strings.Contains(cookies[1], want) {
			t.Errorf("second request's cookie lacks %s", want)
		}
	}
	if strings.Contains(cookies[1], "session-SECRET-456") {
		t.Error("the older sessionid was still sent")
	}
	if cookies[2] != cookies[1] {
		t.Error("an answer repeating the same cookie changed the session")
	}
	if len(saved) != 1 || saved[0].raw() != cookies[1] {
		t.Errorf("saved %d times, want once with the session sent next", len(saved))
	}
}

func TestCookiesOnABlockedAnswerOrOneThatDropsTheSessionAreNotKept(t *testing.T) {
	var cookies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookies = append(cookies, r.Header.Get("Cookie"))
		switch len(cookies) {
		case 1:
			http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "1234%3Ablocked-SECRET", Path: "/"})
			w.WriteHeader(http.StatusTooManyRequests)
			return
		case 2:
			http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "", Path: "/", MaxAge: -1})
		}
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)
	var saved []SessionCookie
	c.KeepSessionWith(func(s SessionCookie) { saved = append(saved, s) })

	if _, err := c.NewRun().SearchHashtag(context.Background(), "starwarsindo", ""); err == nil {
		t.Fatal("a 429 must stop the run")
	}
	run := c.NewRun()
	for range 2 {
		if _, err := run.SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
			t.Fatalf("search: %v", err)
		}
	}

	if cookies[2] != testCookie {
		t.Error("the session changed after a blocked answer or one that dropped sessionid")
	}
	if len(saved) != 0 {
		t.Errorf("saved %d times, want never", len(saved))
	}
}

func TestARedirectIsLabelledByItsPathWithoutQueryOrTokens(t *testing.T) {
	for _, tt := range []struct{ location, want string }{
		{"https://www.instagram.com/accounts/suspended/?next=%2F&token=SECRET1", "/accounts/suspended"},
		{"/auth_platform/codeentry/?apc=SECRET2", "/auth_platform/codeentry"},
		{"https://www.instagram.com/accounts/AbSECRET3x9/confirm/", "/accounts/*/…"},
		{"https://www.instagram.com/", "/"},
		{"https://www.facebook.com/help/2579891418969617", "www.facebook.com/help/*"},
		{"", "without a target"},
	} {
		got := redirectLabel(tt.location)
		if got != tt.want {
			t.Errorf("redirectLabel(%q) = %q, want %q", tt.location, got, tt.want)
		}
		if strings.Contains(got, "SECRET") || strings.Contains(got, "?") {
			t.Errorf("label %q carries part of a token or query", got)
		}
	}
}

func TestARedirectNobodyKnowsIsLoggedWithWhereItWent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/accounts/suspended/?next=%2F&s=SECRET", http.StatusFound)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	_, err := c.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
		t.Fatalf("error = %v, want unrecognized_response", err)
	}
	if got := c.log.outcomes(); len(got) != 1 || got[0] != "search 302 blocked unrecognized_response; redirect /accounts/suspended" {
		t.Errorf("request log = %q", got)
	}
}
