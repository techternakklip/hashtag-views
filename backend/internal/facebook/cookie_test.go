package facebook

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testCookie = "datr=aaa; sb=bbb; c_user=61500000000001; xs=12%3Aabc%3A2; fr=ccc"

func TestTheCookieMustCarryCUserXsAndDatr(t *testing.T) {
	if _, err := NewSessionCookie(testCookie); err != nil {
		t.Fatalf("a whole cookie was refused: %v", err)
	}
	for _, raw := range []string{"", "datr=a; xs=b", "datr=a; c_user=1", "c_user=1; xs=b", "datr=a; c_user=me; xs=b"} {
		if _, err := NewSessionCookie(raw); err == nil {
			t.Errorf("%q was accepted", raw)
		}
	}
}

func TestTheCookieIsNeverPrintedOrMarshalled(t *testing.T) {
	c, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(struct{ C SessionCookie }{c})
	var logged strings.Builder
	slog.New(slog.NewTextHandler(&logged, nil)).Info("x", "cookie", c)
	for _, out := range []string{fmt.Sprint(c), fmt.Sprintf("%v %+v %#v %s", c, c, c, c), string(js), logged.String()} {
		if strings.Contains(out, "xs=") || strings.Contains(out, "abc") || strings.Contains(out, "61500000000001") {
			t.Errorf("cookie leaked: %s", out)
		}
	}
	if c.UserID() != "61500000000001" {
		t.Errorf("user id = %q", c.UserID())
	}
}

func TestANewerCookieReplacesTheOldAndARemovedOneIsDropped(t *testing.T) {
	session, _ := http.ParseCookie(testCookie)
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	merged := mergeCookies(session, []*http.Cookie{
		{Name: "fr", Value: "newer"},
		{Name: "sb", Value: "deleted", Expires: now.Add(-time.Hour)},
		{Name: "presence", Value: "p"},
	}, now)
	if cookieIn(merged, "fr") != "newer" || cookieIn(merged, "sb") != "" || cookieIn(merged, "presence") != "p" || cookieIn(merged, "xs") != "12%3Aabc%3A2" {
		t.Errorf("merged = %s", cookieHeader(merged))
	}
	if sameCookies(merged, session) || !sameCookies(session, session) {
		t.Error("sameCookies is wrong")
	}
}
