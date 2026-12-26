package instagram

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

func parseCookieHeader(raw string) []*http.Cookie {
	var out []*http.Cookie
	for part := range strings.SplitSeq(raw, ";") {
		if c, ok := parseCookiePair(part); ok {
			out = append(out, c)
		}
	}
	return out
}

func parseSetCookies(lines []string) []*http.Cookie {
	var out []*http.Cookie
	for _, line := range lines {
		pair, attrs, _ := strings.Cut(line, ";")
		c, ok := parseCookiePair(pair)
		if !ok {
			continue
		}
		for attr := range strings.SplitSeq(attrs, ";") {
			key, val, _ := strings.Cut(attr, "=")
			key, val = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(val)
			switch key {
			case "max-age":
				if n, err := strconv.Atoi(val); err == nil {
					c.MaxAge = n
					if n <= 0 {
						c.MaxAge = -1
					}
				}
			case "expires":
				c.Expires = parseCookieTime(val)
			}
		}
		out = append(out, c)
	}
	return out
}

func parseCookiePair(part string) (*http.Cookie, bool) {
	name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
	name, value = strings.TrimSpace(name), strings.TrimSpace(value)
	if !ok || name == "" || strings.ContainsAny(name, " \t\"(),/:<=>?@[\\]{}") || !printable(name) || !printable(value) {
		return nil, false
	}
	if value == `""` {
		value = ""
	}
	return &http.Cookie{Name: name, Value: value}, true
}

func printable(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return false
		}
	}
	return true
}

func parseCookieTime(val string) time.Time {
	for _, layout := range []string{time.RFC1123, "Mon, 02-Jan-2006 15:04:05 MST", time.RFC850, time.ANSIC} {
		if t, err := time.Parse(layout, val); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
