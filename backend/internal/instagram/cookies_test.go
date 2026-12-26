package instagram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const escapedRur = `rur="NHA\05417841400000000001\0541790000000:01f7-SECRET"`

func TestACopiedCookieWithATrailingSemicolonOrAnEscapedRurIsAccepted(t *testing.T) {
	for _, raw := range []string{
		testCookie + ";",
		testCookie + "; ",
		testCookie + "; " + escapedRur,
		testCookie + "; " + escapedRur + ";",
		"; " + testCookie + ";; ",
	} {
		if _, err := NewSessionCookie(raw); err != nil {
			t.Errorf("%q refused: %v", strings.ReplaceAll(raw, "SECRET", "x"), err)
		}
	}
}

func TestAnEscapedRurIsSentBackExactlyAsCopied(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Cookie")
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)
	session, err := NewSessionCookie(testCookie + "; " + escapedRur + ";")
	if err != nil {
		t.Fatal(err)
	}
	c.session = parseCookieHeader(session.raw())

	if _, err := c.NewRun().SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(got, escapedRur) || !strings.Contains(got, "sessionid=") || strings.HasSuffix(got, ";") {
		t.Errorf("cookie sent = %q, want the copied rur as is and no empty pair", got)
	}
}

func TestAnEscapedRurFromAnAnswerIsKeptAndSentNext(t *testing.T) {
	var cookies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookies = append(cookies, r.Header.Get("Cookie"))
		if len(cookies) == 1 {
			w.Header().Add("Set-Cookie", escapedRur+"; Domain=.instagram.com; Path=/; Secure; HttpOnly")
		}
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	run := c.NewRun()
	for range 2 {
		if _, err := run.SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
			t.Fatal(err)
		}
	}

	if !strings.Contains(cookies[1], escapedRur) {
		t.Errorf("second request's cookie = %q, want the rur Instagram sent", cookies[1])
	}
}

func TestSetCookieAttributesThatEndACookieAreRead(t *testing.T) {
	got := parseSetCookies([]string{
		`sessionid=""; Max-Age=0; Path=/`,
		`ds_user_id=1; Max-Age=7776000; Path=/`,
		`csrftoken=old; Expires=Thu, 01-Jan-1970 00:00:00 GMT; Path=/`,
		`=novalue; Path=/`,
		"bad\x01=x",
	})

	if len(got) != 3 {
		t.Fatalf("parsed %d cookies, want 3 (the nameless and the broken ones dropped)", len(got))
	}
	if got[0].Value != "" || got[0].MaxAge != -1 {
		t.Errorf("sessionid = %+v, want empty and deleted", got[0])
	}
	if got[1].MaxAge != 7776000 {
		t.Errorf("ds_user_id max age = %d", got[1].MaxAge)
	}
	if !got[2].Expires.Equal(time.Unix(0, 0)) {
		t.Errorf("csrftoken expires = %v, want the epoch", got[2].Expires)
	}
}
