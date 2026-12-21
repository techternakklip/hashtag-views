package instagram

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

const sessionOriginPrefix = "from:"

func ReadSessionFile(path string, copied SessionCookie) (SessionCookie, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return SessionCookie{}, false, nil
	}
	if err != nil {
		return SessionCookie{}, false, fmt.Errorf("read the saved session: %w", err)
	}
	origin, cookie := "", string(raw)
	if first, rest, ok := strings.Cut(cookie, "\n"); ok && strings.HasPrefix(first, sessionOriginPrefix) {
		// A file edited on Windows can end its lines with \r\n.
		origin, cookie = strings.TrimSpace(strings.TrimPrefix(first, sessionOriginPrefix)), rest
	}
	if copied.value != nil && origin != fingerprint(copied) {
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
		return fmt.Errorf("save the session: %w", err)
	}
	content := sessionOriginPrefix + fingerprint(copied) + "\n" + session.raw()
	temp := path + ".tmp"
	if err := os.WriteFile(temp, []byte(content), 0o600); err != nil {
		return fmt.Errorf("save the session: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		os.Remove(temp)
		return fmt.Errorf("save the session: %w", err)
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
