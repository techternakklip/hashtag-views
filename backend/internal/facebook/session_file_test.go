package facebook

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
