package instagram

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"meta-hashtag-views/internal/igdomain"
)

func TestAnExpiredSessionStopsTheRunAsABlockWithoutSigningIn(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(testLoggedOutPage))
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	_, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", "")

	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopLoginRequired {
		t.Errorf("error = %v, want login_required", err)
	}
	if hits.Load() != 1 {
		t.Errorf("requests = %d, want only the page", hits.Load())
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
		t.Errorf("a broken file: found %v, err %v, want it ignored so the copied cookie is used", found, err)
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

func TestASavedSessionWithWindowsLineEndingsIsStillReadBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instagram-session")
	copied, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteSessionFile(path, copied, copied); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	crlf := strings.ReplaceAll(string(raw), "\n", "\r\n") + "\r\n"
	if err := os.WriteFile(path, []byte(crlf), 0o600); err != nil {
		t.Fatal(err)
	}

	back, found, err := ReadSessionFile(path, copied)
	if err != nil || !found || back.raw() != copied.raw() {
		t.Errorf("found %v, err %v, same cookie %v: want the saved session read back", found, err, found && back.raw() == copied.raw())
	}
}
