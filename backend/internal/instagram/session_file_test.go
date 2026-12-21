package instagram

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// serve and ig-probe can save at once: each save has its own temp file, and the
// swap is retried while Windows refuses to replace a file being replaced.
func TestSessionsSavedAtOnceLeaveOneWholeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "instagram-session")
	const writers = 16
	sessions := make([]SessionCookie, writers)
	for i := range sessions {
		s, err := NewSessionCookie(fmt.Sprintf("csrftoken=csrf-%d; sessionid=1234%%3Asession-%d; ds_user_id=17841400000000001", i, i))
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
				if err := WriteSessionFile(path, sessions[i], SessionCookie{}); err != nil {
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

	got, ok, err := ReadSessionFile(path, SessionCookie{})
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
