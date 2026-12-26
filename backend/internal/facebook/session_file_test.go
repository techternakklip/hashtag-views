package facebook

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestTheSavedSessionIsUsedWhileEnvHasTheSameCookie(t *testing.T) {
	copied, _ := NewSessionCookie(testCookie)
	newer, _ := NewSessionCookie(strings.Replace(testCookie, "fr=ccc", "fr=ddd", 1))
	path := filepath.Join(t.TempDir(), "facebook-session")

	if _, found, err := ReadSessionFile(path, copied); found || err != nil {
		t.Fatalf("no file yet: found %v err %v", found, err)
	}
	if err := WriteSessionFile(path, newer, copied); err != nil {
		t.Fatal(err)
	}
	got, found, err := ReadSessionFile(path, copied)
	if err != nil || !found || got.raw() != newer.raw() {
		t.Fatalf("read back: found %v err %v", found, err)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", info.Mode().Perm())
		}
	}
}

func TestAnotherCookieInEnvReplacesTheSavedSession(t *testing.T) {
	copied, _ := NewSessionCookie(testCookie)
	pasted, _ := NewSessionCookie("datr=zzz; c_user=61500000000002; xs=99")
	path := filepath.Join(t.TempDir(), "facebook-session")
	if err := WriteSessionFile(path, copied, copied); err != nil {
		t.Fatal(err)
	}
	if _, found, err := ReadSessionFile(path, pasted); found || err != nil {
		t.Errorf("a different cookie in .env: found %v err %v, want the saved one ignored", found, err)
	}
}

func TestASessionFileThatIsNotACookieIsIgnored(t *testing.T) {
	copied, _ := NewSessionCookie(testCookie)
	path := filepath.Join(t.TempDir(), "facebook-session")
	if err := os.WriteFile(path, []byte(sessionOriginPrefix+fingerprint(copied)+"\nnot a cookie"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, found, err := ReadSessionFile(path, copied); found || err != nil {
		t.Errorf("found %v err %v, want it ignored", found, err)
	}
}

func TestFBASavedSessionWithWindowsLineEndingsIsStillReadBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "facebook-session")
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

func TestFBSessionsSavedAtOnceLeaveOneWholeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "facebook-session")
	copied, err := NewSessionCookie(testCookie)
	if err != nil {
		t.Fatal(err)
	}
	const writers = 16
	sessions := make([]SessionCookie, writers)
	for i := range sessions {
		s, err := NewSessionCookie(fmt.Sprintf("datr=d-%d; c_user=61500000000001; xs=12%%3Ax-%d", i, i))
		if err != nil {
			t.Fatal(err)
		}
		sessions[i] = s
	}

	var wg sync.WaitGroup
	errs := make(chan error, writers*5)
	for i := range writers {
		wg.Go(func() {
			for range 5 {
				if err := WriteSessionFile(path, sessions[i], copied); err != nil {
					errs <- err
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("a save at the same time failed: %v", err)
	}

	got, ok, err := ReadSessionFile(path, copied)
	if err != nil || !ok {
		t.Fatalf("read back: ok %v, err %v", ok, err)
	}
	whole := false
	for _, s := range sessions {
		whole = whole || got.raw() == s.raw()
	}
	if !whole {
		t.Error("the saved session is none of the ones written: two saves were mixed")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("files left in the folder = %v, want only the session (no temp files)", names)
	}
}
