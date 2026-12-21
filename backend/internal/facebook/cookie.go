package facebook

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// SessionCookie is the whole Cookie header of the dummy Facebook account.
// It never prints, logs or marshals its value.
type SessionCookie struct {
	value *string
}

func NewSessionCookie(raw string) (SessionCookie, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return SessionCookie{}, errors.New("FB_SESSION_COOKIE is empty")
	}
	if id := cookieValue(raw, "c_user"); id == "" || strings.Trim(id, "0123456789") != "" {
		return SessionCookie{}, errors.New("FB_SESSION_COOKIE must carry c_user (copy the whole Cookie header of the dummy account)")
	}
	if cookieValue(raw, "xs") == "" || cookieValue(raw, "datr") == "" {
		return SessionCookie{}, errors.New("FB_SESSION_COOKIE must carry xs and datr (copy the whole Cookie header of the dummy account)")
	}
	return SessionCookie{value: &raw}, nil
}

func (c SessionCookie) String() string               { return "[redacted]" }
func (c SessionCookie) GoString() string             { return "[redacted]" }
func (c SessionCookie) LogValue() slog.Value         { return slog.StringValue("[redacted]") }
func (c SessionCookie) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
func (c SessionCookie) MarshalText() ([]byte, error) { return []byte("[redacted]"), nil }

// Set reports whether the cookie holds a value.
func (c SessionCookie) Set() bool { return c.value != nil }

// UserID is the account's c_user: the av and __user of every request.
func (c SessionCookie) UserID() string { return cookieValue(c.raw(), "c_user") }

func (c SessionCookie) raw() string {
	if c.value == nil {
		return ""
	}
	return *c.value
}

func cookieValue(raw, name string) string {
	cookies, err := http.ParseCookie(raw)
	if err != nil {
		return ""
	}
	return cookieIn(cookies, name)
}

func cookieIn(cookies []*http.Cookie, name string) string {
	for _, c := range cookies {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func cookieHeader(cookies []*http.Cookie) string {
	parts := make([]string, 0, len(cookies))
	for _, c := range cookies {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

// mergeCookies applies Set-Cookie answers to the session: a newer value
// replaces the old one, and a cookie Facebook removes or lets expire is dropped.
func mergeCookies(cookies, set []*http.Cookie, now time.Time) []*http.Cookie {
	out := append([]*http.Cookie(nil), cookies...)
	for _, s := range set {
		out = withoutCookies(out, s.Name)
		gone := s.Value == "" || s.Value == "deleted" || s.MaxAge < 0 || (!s.Expires.IsZero() && s.Expires.Before(now))
		if !gone {
			out = append(out, &http.Cookie{Name: s.Name, Value: s.Value})
		}
	}
	return out
}

func withoutCookies(cookies []*http.Cookie, names ...string) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range cookies {
		drop := false
		for _, name := range names {
			drop = drop || c.Name == name
		}
		if !drop {
			out = append(out, c)
		}
	}
	return out
}

func sameCookies(a, b []*http.Cookie) bool {
	if len(a) != len(b) {
		return false
	}
	for _, c := range a {
		if cookieIn(b, c.Name) != c.Value {
			return false
		}
	}
	return true
}
