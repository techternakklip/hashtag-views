package facebook

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

const escapedFr = `fr="0abc\0541790000000\054SECRET"`

func TestFBACopiedCookieWithATrailingSemicolonOrAnEscapedValueIsAccepted(t *testing.T) {
	for _, raw := range []string{
		testCookie + ";",
		testCookie + "; ",
		"datr=aaa; c_user=61500000000001; xs=12%3Aabc%3A2; " + escapedFr,
		"datr=aaa; c_user=61500000000001; xs=12%3Aabc%3A2; " + escapedFr + ";",
		"; " + testCookie + ";; ",
	} {
		if _, err := NewSessionCookie(raw); err != nil {
			t.Errorf("%q refused: %v", strings.ReplaceAll(raw, "SECRET", "x"), err)
		}
	}
}

func TestFBAnEscapedValueIsSentBackExactlyAsCopied(t *testing.T) {
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {body(emptySearch)}})
	session, err := NewSessionCookie("datr=aaa; c_user=61500000000001; xs=12%3Aabc%3A2; " + escapedFr + ";")
	if err != nil {
		t.Fatal(err)
	}
	h.client.session = parseCookieHeader(session.raw())

	if _, err := h.client.NewRun().SearchVideos(context.Background(), "gta", ""); err != nil {
		t.Fatal(err)
	}

	got := h.fb.cookie[len(h.fb.cookie)-1]
	if !strings.Contains(got, escapedFr) || !strings.Contains(got, "c_user=") || strings.HasSuffix(got, ";") {
		t.Errorf("cookie sent = %q, want the copied fr as is and no empty pair", got)
	}
}

func TestFBAnEscapedCookieFromAnAnswerIsKeptAndSentNext(t *testing.T) {
	first := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", escapedFr+"; Domain=.facebook.com; Path=/; Secure; HttpOnly")
		body(emptySearch)(w, r)
	}
	h := newHarness(t, map[string][]func(http.ResponseWriter, *http.Request){"SearchInitial": {first, body(emptySearch)}})

	run := h.client.NewRun()
	for range 2 {
		if _, err := run.SearchVideos(context.Background(), "gta", ""); err != nil {
			t.Fatal(err)
		}
	}

	if last := h.fb.cookie[len(h.fb.cookie)-1]; !strings.Contains(last, escapedFr) {
		t.Errorf("last request's cookie = %q, want the fr Facebook sent", last)
	}
}

func TestFBSetCookieAttributesThatEndACookieAreRead(t *testing.T) {
	got := parseSetCookies([]string{
		`xs=""; Max-Age=0; Path=/`,
		`c_user=1; Max-Age=7776000; Path=/`,
		`fr=old; Expires=Thu, 01-Jan-1970 00:00:00 GMT; Path=/`,
		`=novalue; Path=/`,
		"bad\x01=x",
	})

	if len(got) != 3 {
		t.Fatalf("parsed %d cookies, want 3 (the nameless and the broken ones dropped)", len(got))
	}
	if got[0].Value != "" || got[0].MaxAge != -1 {
		t.Errorf("xs = %+v, want empty and deleted", got[0])
	}
	if got[1].MaxAge != 7776000 {
		t.Errorf("c_user max age = %d", got[1].MaxAge)
	}
	if !got[2].Expires.Equal(time.Unix(0, 0)) {
		t.Errorf("fr expires = %v, want the epoch", got[2].Expires)
	}
}
