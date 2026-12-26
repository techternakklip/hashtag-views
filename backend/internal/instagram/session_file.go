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
	"time"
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
	// A temp file of its own (CreateTemp makes it 0600) in the same folder, so
	// serve and ig-probe saving at once never write into the same file, and the
	// rename swaps in a whole file.
	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("save the session: %w", err)
	}
	defer os.Remove(temp.Name())
	_, err = temp.WriteString(content)
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = renameOver(temp.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("save the session: %w", err)
	}
	return nil
}

// renameOver retries for a while when Windows refuses to replace a file that
// another rename is replacing at the same moment ("Access is denied").
func renameOver(from, to string) error {
	var err error
	for try := range 20 {
		if err = os.Rename(from, to); err == nil || !errors.Is(err, fs.ErrPermission) {
			return err
		}
		time.Sleep(time.Duration(try+1) * 5 * time.Millisecond)
	}
	return err
}

func fingerprint(c SessionCookie) string {
	if c.value == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(*c.value))
	return hex.EncodeToString(sum[:])
}
