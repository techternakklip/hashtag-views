package facebook

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The session file keeps the newest cookie Facebook sent, next to the database.
// Its first line holds a fingerprint of the cookie in .env it grew from, so a
// different cookie pasted in .env replaces it.
const sessionOriginPrefix = "from:"

func ReadSessionFile(path string, copied SessionCookie) (SessionCookie, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return SessionCookie{}, false, nil
	}
	if err != nil {
		return SessionCookie{}, false, fmt.Errorf("read the saved facebook session: %w", err)
	}
	origin, cookie := "", string(raw)
	if first, rest, ok := strings.Cut(cookie, "\n"); ok && strings.HasPrefix(first, sessionOriginPrefix) {
		origin, cookie = strings.TrimPrefix(first, sessionOriginPrefix), rest
	}
	if origin != fingerprint(copied) {
		return SessionCookie{}, false, nil
	}
	session, err := NewSessionCookie(cookie)
	if err != nil {
		return SessionCookie{}, false, nil
	}
	return session, true, nil
}

func WriteSessionFile(path string, session, copied SessionCookie) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("save the facebook session: %w", err)
	}
	content := sessionOriginPrefix + fingerprint(copied) + "\n" + session.raw()
	temp := path + ".tmp"
	if err := os.WriteFile(temp, []byte(content), 0o600); err != nil {
		return fmt.Errorf("save the facebook session: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		os.Remove(temp)
		return fmt.Errorf("save the facebook session: %w", err)
	}
	return nil
}

func fingerprint(c SessionCookie) string {
	if c.value == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(*c.value))
	return hex.EncodeToString(sum[:])
}
