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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"meta-hashtag-views/internal/igdomain"
)

const (
	testUsername = "dummy_account"
	testPassword = "hunter2-SECRET-pw"
	freshSession = "fresh-SECRET-session"
	freshCSRF    = "csrf-SECRET-fresh"
)

type fakeInstagram struct {
	t           *testing.T
	loginAnswer func(w http.ResponseWriter)
	staleSearch int

	mu         sync.Mutex
	paths      []string
	signIns    int
	loginForms []string
}

func signedIn(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: freshSession, Path: "/"})
	http.SetCookie(w, &http.Cookie{Name: "ds_user_id", Value: "17841400000000002", Path: "/"})
	http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: freshCSRF, Path: "/"})
	_, _ = w.Write([]byte(`{"user":true,"userId":"17841400000000002","authenticated":true,"oneTapPrompt":false,"status":"ok"}`))
}

func answering(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func (f *fakeInstagram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.Method+" "+r.URL.Path)
	fresh := strings.Contains(r.Header.Get("Cookie"), "sessionid="+freshSession)
	switch {
	case r.URL.Path == "/accounts/login/":
		if strings.Contains(r.Header.Get("Cookie"), "sessionid=") {
			f.t.Errorf("the sign-in page was opened with a session cookie: %s", r.Header.Get("Cookie"))
		}
		http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: "csrf-SECRET-anon", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "mid", Value: "device-1", Path: "/"})
		_, _ = w.Write([]byte(`<html>login</html>`))
	case r.URL.Path == "/api/v1/web/accounts/login/ajax/":
		f.signIns++
		_ = r.ParseForm()
		f.loginForms = append(f.loginForms, r.PostForm.Encode())
		if r.Header.Get("X-CSRFToken") != "csrf-SECRET-anon" || !strings.Contains(r.Header.Get("Cookie"), "mid=device-1") {
			f.t.Errorf("sign-in sent csrf %q and cookie %q, want what the sign-in page set", r.Header.Get("X-CSRFToken"), r.Header.Get("Cookie"))
		}
		if !strings.HasSuffix(r.Header.Get("Referer"), "/accounts/login/") {
			f.t.Errorf("sign-in Referer = %q, want the sign-in page", r.Header.Get("Referer"))
		}
		f.loginAnswer(w)
	case r.URL.Path == "/" && fresh:
		_, _ = w.Write([]byte(testPage))
	case r.URL.Path == "/":
		_, _ = w.Write([]byte(testLoggedOutPage))
	case f.staleSearch > 0:
		f.staleSearch--
		http.Redirect(w, r, "/accounts/login/?next=%2F", http.StatusFound)
	case fresh:
		serveFile(f.t, "search_top_serp.json")(w, r)
	default:
		http.Redirect(w, r, "/accounts/login/?next=%2F", http.StatusFound)
	}
}

func (f *fakeInstagram) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

func newSigningInClient(t *testing.T, fake *fakeInstagram, withCookie bool) (*testClient, *[]SessionCookie) {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	tc := newTestClient(t, server, nil)
	if !withCookie {
		tc.session = nil
	}
	creds, err := NewCredentials(testUsername, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	var saved []SessionCookie
	tc.SignInWith(creds, func(s SessionCookie) { saved = append(saved, s) })
	return tc, &saved
}

func TestARunWithNoSessionSignsInFirstAndKeepsTheNewSession(t *testing.T) {
	fake := &fakeInstagram{t: t, loginAnswer: signedIn}
	c, saved := newSigningInClient(t, fake, false)

	page, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	if len(page.Items) != 24 {
		t.Errorf("items = %d, want the search page", len(page.Items))
	}
	want := "[GET /accounts/login/ POST /api/v1/web/accounts/login/ajax/ GET / POST /graphql/query]"
	if got := fmt.Sprint(fake.requests()); got != want {
		t.Errorf("requests = %s, want %s", got, want)
	}
	if len(*saved) != 1 {
		t.Fatalf("sessions handed over = %d, want 1", len(*saved))
	}
	raw := (*saved)[0].raw()
	for _, part := range []string{"sessionid=" + freshSession, "ds_user_id=17841400000000002", "csrftoken=" + freshCSRF, "mid=device-1"} {
		if !strings.Contains(raw, part) {
			t.Errorf("saved session lacks %s", part)
		}
	}
	form := fake.loginForms[0]
	if !strings.Contains(form, "username="+testUsername) || !strings.Contains(form, "enc_password=%23PWD_INSTAGRAM_BROWSER%3A0%3A") ||
		!strings.HasSuffix(strings.Split(strings.Split(form, "enc_password=")[1], "&")[0], "%3A"+testPassword) {
		t.Errorf("sign-in form does not carry the username and the browser's password format")
	}
	if got := fmt.Sprint(c.log.outcomes()); got != "[login_page 200 ok login 200 ok page 200 ok search 200 ok]" {
		t.Errorf("log = %s", got)
	}
	if len(c.sleeps) != 0 {
		t.Errorf("sleeps = %v, want the sign-in sent without a pause like any request", c.sleeps)
	}
}

func TestAnExpiredSessionSignsInOnceWithoutStartingACooldown(t *testing.T) {
	fake := &fakeInstagram{t: t, loginAnswer: signedIn}
	c, saved := newSigningInClient(t, fake, true)

	_, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	if len(*saved) != 1 {
		t.Errorf("sessions handed over = %d, want 1", len(*saved))
	}
	got := fmt.Sprint(c.log.outcomes())
	if got != "[page 200 session_expired login_required login_page 200 ok login 200 ok page 200 ok search 200 ok]" {
		t.Errorf("log = %s", got)
	}
	if strings.Contains(got, "blocked") {
		t.Error("an expired session the app signed in again is not a block")
	}
}

func TestASessionThatExpiresMidRunSignsInAndRetriesTheRequest(t *testing.T) {
	fake := &fakeInstagram{t: t, loginAnswer: signedIn, staleSearch: 1}
	c, _ := newSigningInClient(t, fake, true)
	c.session = mergeCookies(c.session, []*http.Cookie{{Name: "sessionid", Value: freshSession}}, c.now())

	page, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	if len(page.Items) != 24 {
		t.Errorf("items = %d", len(page.Items))
	}
	if got := fmt.Sprint(c.log.outcomes()); got != "[page 200 ok search 302 session_expired login_required login_page 200 ok login 200 ok page 200 ok search 200 ok]" {
		t.Errorf("log = %s", got)
	}
}

func TestARunSignsInAtMostOnce(t *testing.T) {
	fake := &fakeInstagram{t: t, loginAnswer: signedIn, staleSearch: 2}
	c, _ := newSigningInClient(t, fake, true)
	c.session = mergeCookies(c.session, []*http.Cookie{{Name: "sessionid", Value: freshSession}}, c.now())

	_, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired {
		t.Fatalf("error = %v, want login_required after the one sign-in", err)
	}
	if fake.signIns != 1 {
		t.Errorf("sign-ins = %d, want 1", fake.signIns)
	}
	if out := c.log.outcomes(); out[len(out)-1] != "search 302 blocked login_required" {
		t.Errorf("log = %v, want the second expiry logged as a block", out)
	}
}

func TestTwoRequestsThatFindTheSessionExpiredAtOnceSignInOnceAndBothSucceed(t *testing.T) {
	fake := &fakeInstagram{t: t, loginAnswer: signedIn}
	var arrived sync.WaitGroup
	arrived.Add(2)
	var searches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql/query" && searches.Add(1) <= 2 {
			arrived.Done()
			arrived.Wait()
			http.Redirect(w, r, "/accounts/login/?next=%2F", http.StatusFound)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 2 })
	creds, err := NewCredentials(testUsername, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	c.SignInWith(creds, nil)
	run := c.NewRun()

	inParallel(2, func() {
		page, err := run.SearchHashtag(context.Background(), "starwarsindo", "")
		if err != nil {
			t.Errorf("search: %v", err)
			return
		}
		if len(page.Items) != 24 {
			t.Errorf("items = %d, want the search page", len(page.Items))
		}
	})

	fake.mu.Lock()
	signIns := fake.signIns
	fake.mu.Unlock()
	if signIns != 1 {
		t.Errorf("sign-ins = %d, want 1 for both expired answers", signIns)
	}
}

func TestTwoRunsThatFindTheSessionExpiredAtOnceSignInOnceAndBothSucceed(t *testing.T) {
	fake := &fakeInstagram{t: t, loginAnswer: signedIn}
	var arrived sync.WaitGroup
	arrived.Add(2)
	var searches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql/query" && searches.Add(1) <= 2 {
			arrived.Done()
			arrived.Wait()
			http.Redirect(w, r, "/accounts/login/?next=%2F", http.StatusFound)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) { cfg.Concurrency = 2 })
	creds, err := NewCredentials(testUsername, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	c.SignInWith(creds, nil)
	runs := []*WebProvider{c.NewRun(), c.NewUnlimitedRun()}
	var next atomic.Int32

	inParallel(2, func() {
		run := runs[next.Add(1)-1]
		page, err := run.SearchHashtag(context.Background(), "starwarsindo", "")
		if err != nil {
			t.Errorf("search: %v", err)
			return
		}
		if len(page.Items) != 24 {
			t.Errorf("items = %d, want the search page", len(page.Items))
		}
	})

	fake.mu.Lock()
	signIns := fake.signIns
	fake.mu.Unlock()
	if signIns != 1 {
		t.Errorf("sign-ins = %d, want 1 shared by both runs", signIns)
	}
}

func TestEveryFailedSignInStopsTheRunAsABlock(t *testing.T) {
	cases := map[string]struct {
		answer func(http.ResponseWriter)
		want   igdomain.StopReason
	}{
		"wrong password, 200":      {answering(200, `{"user":true,"authenticated":false,"status":"ok"}`), igdomain.StopLoginFailed},
		"wrong password, 400":      {answering(400, `{"message":"Sorry, your password was incorrect.","status":"fail","error_type":"bad_password"}`), igdomain.StopLoginFailed},
		"unknown user":             {answering(200, `{"user":false,"authenticated":false,"status":"ok"}`), igdomain.StopLoginFailed},
		"two-factor":               {answering(400, `{"message":"","two_factor_required":true,"two_factor_info":{"username":"x"},"status":"fail"}`), igdomain.StopTwoFactorRequired},
		"checkpoint":               {answering(400, `{"message":"checkpoint_required","checkpoint_url":"/challenge/x/","lock":false,"status":"fail"}`), igdomain.StopCheckpoint},
		"slow down":                {answering(400, `{"message":"Please wait a few minutes before you try again.","status":"fail"}`), igdomain.StopRateLimited},
		"rate limited":             {answering(429, ``), igdomain.StopRateLimited},
		"something new":            {answering(400, `{"status":"fail","what":"new"}`), igdomain.StopUnrecognizedResponse},
		"authenticated, no cookie": {answering(200, `{"user":true,"authenticated":true,"status":"ok"}`), igdomain.StopUnrecognizedResponse},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &fakeInstagram{t: t, loginAnswer: tc.answer}
			c, saved := newSigningInClient(t, fake, false)

			_, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

			blocked, ok := errors.AsType[*BlockedError](err)
			if !ok || blocked.Reason != tc.want || blocked.Endpoint != EndpointLogin {
				t.Fatalf("error = %v, want %s on the sign-in", err, tc.want)
			}
			if !tc.want.IsBlock() {
				t.Errorf("%s must start a cooldown", tc.want)
			}
			if len(*saved) != 0 {
				t.Error("a failed sign-in handed over a session")
			}
			out := c.log.outcomes()
			if last := out[len(out)-1]; !strings.HasPrefix(last, "login ") || !strings.Contains(last, "blocked "+string(tc.want)) {
				t.Errorf("log = %v", out)
			}
			if fake.signIns != 1 {
				t.Errorf("sign-ins = %d, want 1", fake.signIns)
			}
			assertNoSecret(t, "error", err.Error())
		})
	}
}

func TestWithoutCredentialsAnExpiredSessionStaysABlock(t *testing.T) {
	fake := &fakeInstagram{t: t}
	server := httptest.NewServer(fake)
	defer server.Close()
	c := newTestClient(t, server, nil)

	_, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired {
		t.Errorf("error = %v, want login_required", err)
	}
	if got := fmt.Sprint(fake.requests()); got != "[GET /]" {
		t.Errorf("requests = %s, want no sign-in", got)
	}
}

func TestCredentialsNeverPrint(t *testing.T) {
	creds, err := NewCredentials(testUsername, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeInstagram{t: t, loginAnswer: signedIn}
	c, _ := newSigningInClient(t, fake, false)

	var logged bytes.Buffer
	slog.New(slog.NewTextHandler(&logged, nil)).Info("x", "creds", creds, "client", c.WebClient)
	asJSON, _ := json.Marshal(map[string]any{"creds": creds})
	for where, s := range map[string]string{
		"%+v":    fmt.Sprintf("%+v", creds),
		"%#v":    fmt.Sprintf("%#v", creds),
		"client": fmt.Sprintf("%+v %#v", c.WebClient, c.WebClient),
		"slog":   logged.String(),
		"json":   string(asJSON),
	} {
		if strings.Contains(s, "SECRET") || strings.Contains(s, testUsername) {
			t.Errorf("%s prints the credentials: %s", where, s)
		}
	}
}

func TestOnlyBothCredentialsOrNeitherAreAccepted(t *testing.T) {
	if creds, err := NewCredentials("", ""); err != nil || creds.Set() {
		t.Errorf("neither: %v %v, want no credentials and no error", creds.Set(), err)
	}
	for _, pair := range [][2]string{{testUsername, ""}, {"", testPassword}} {
		_, err := NewCredentials(pair[0], pair[1])
		if err == nil {
			t.Errorf("%q accepted alone", pair)
			continue
		}
		if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), testUsername) {
			t.Errorf("error repeats a credential: %v", err)
		}
	}
}

func TestASavedSessionIsReadBackAndOnlyItsOwnerCanReadIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "instagram-session")
	if _, found, err := ReadSessionFile(path, SessionCookie{}); err != nil || found {
		t.Fatalf("no file: found %v, err %v", found, err)
	}
	session, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}

	if err := WriteSessionFile(path, session, SessionCookie{}); err != nil {
		t.Fatal(err)
	}
	back, found, err := ReadSessionFile(path, SessionCookie{})

	if err != nil || !found || back.raw() != testCookie {
		t.Errorf("read back: found %v, err %v", found, err)
	}
	if err := os.WriteFile(path, []byte("garbage-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, found, err := ReadSessionFile(path, SessionCookie{}); found || err != nil {
		t.Errorf("a broken file: found %v, err %v, want it ignored so the app signs in again", found, err)
	}
}

func TestASavedSessionIsUsedOnlyUntilTheCopiedCookieChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instagram-session")
	copied, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}
	fresher, err := NewSessionCookie("csrftoken=csrf-SECRET-123; sessionid=1234%3Afresher-SECRET; ds_user_id=17841400000000001; rur=\"NHA\"")
	if err != nil {
		t.Fatal(err)
	}
	pastedLater, err := NewSessionCookie("csrftoken=csrf-SECRET-999; sessionid=1234%3Apasted-SECRET; ds_user_id=17841400000000001")
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteSessionFile(path, fresher, copied); err != nil {
		t.Fatal(err)
	}

	sameCopy, sameFound, err := ReadSessionFile(path, copied)
	if err != nil || !sameFound || sameCopy.raw() != fresher.raw() {
		t.Errorf("same copied cookie: found %v, err %v, want the fresher saved session", sameFound, err)
	}
	if _, found, err := ReadSessionFile(path, pastedLater); found || err != nil {
		t.Errorf("a cookie pasted later: found %v, err %v, want the saved session ignored", found, err)
	}
	if _, found, err := ReadSessionFile(path, SessionCookie{}); !found || err != nil {
		t.Errorf("no copied cookie: found %v, err %v, want the saved session", found, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.SplitN(string(raw), "\n", 2)[0], "SECRET") {
		t.Error("the first line names the copied cookie by its fingerprint only, never by its value")
	}
}
