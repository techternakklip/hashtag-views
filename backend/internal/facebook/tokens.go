package facebook

import (
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"meta-hashtag-views/internal/igdomain"
)

// PageTokens are the per-session form fields read from a facebook.com page.
// They never print.
type PageTokens struct {
	value *pageTokens
}

type pageTokens struct {
	fbDtsg string
	lsd    string
	user   string
	rev    string
	hsi    string
}

func NewPageTokens(fbDtsg, lsd, user, rev, hsi string) (PageTokens, error) {
	switch {
	case fbDtsg == "" || strings.ContainsAny(fbDtsg, " \t\r\n"):
		return PageTokens{}, errors.New("fb_dtsg is empty or malformed")
	case lsd == "" || strings.ContainsAny(lsd, " \t\r\n"):
		return PageTokens{}, errors.New("lsd is empty or malformed")
	case user == "" || strings.Trim(user, "0123456789") != "":
		return PageTokens{}, errors.New("user id is empty or not a number")
	}
	return PageTokens{value: &pageTokens{fbDtsg: fbDtsg, lsd: lsd, user: user, rev: rev, hsi: hsi}}, nil
}

func (t PageTokens) String() string               { return "[redacted]" }
func (t PageTokens) GoString() string             { return "[redacted]" }
func (t PageTokens) LogValue() slog.Value         { return slog.StringValue("[redacted]") }
func (t PageTokens) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
func (t PageTokens) MarshalText() ([]byte, error) { return []byte("[redacted]"), nil }

func (t PageTokens) tokens() pageTokens {
	if t.value == nil {
		return pageTokens{}
	}
	return *t.value
}

func jazoest(fbDtsg string) string {
	sum := 0
	for _, r := range fbDtsg {
		sum += int(r)
	}
	return "2" + strconv.Itoa(sum)
}

var (
	dtsgPattern    = regexp.MustCompile(`(?:"DTSGInitialData",\[\],\{|"DTSGInitData",\[\],\{|"dtsg":\{)"token":"([^"]+)"`)
	lsdPattern     = regexp.MustCompile(`"LSD",\[\],\{"token":"([^"]+)"`)
	userIDPattern  = regexp.MustCompile(`"USER_ID":"(\d+)"`)
	revisionPatten = regexp.MustCompile(`"client_revision":(\d+)`)
	hsiPattern     = regexp.MustCompile(`"hsi":"(\d+)"`)
)

// parsePageTokens reads the tokens from a page. A page with no signed-in user
// (USER_ID 0, or no fb_dtsg) means the session is gone.
func parsePageTokens(body []byte) (PageTokens, error) {
	user := userIDPattern.FindSubmatch(body)
	dtsg := dtsgPattern.FindSubmatch(body)
	lsd := lsdPattern.FindSubmatch(body)
	switch {
	case user == nil && lsd == nil:
		return PageTokens{}, unrecognized(EndpointPage)
	case user == nil || string(user[1]) == "0" || dtsg == nil:
		return PageTokens{}, &BlockedError{Endpoint: EndpointPage, Reason: igdomain.StopLoginRequired}
	case lsd == nil:
		return PageTokens{}, unrecognized(EndpointPage)
	}
	submatch := func(m [][]byte) string {
		if m == nil {
			return ""
		}
		return string(m[1])
	}
	tokens, err := NewPageTokens(string(dtsg[1]), string(lsd[1]), string(user[1]), submatch(revisionPatten.FindSubmatch(body)), submatch(hsiPattern.FindSubmatch(body)))
	if err != nil {
		return PageTokens{}, unrecognized(EndpointPage)
	}
	return tokens, nil
}
