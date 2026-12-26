package igdomain

import (
	"net/url"
	"regexp"
	"strings"
)

var shortcode = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func ValidShortcode(code string) bool {
	return shortcode.MatchString(code)
}

func ReelPermalink(code string) string {
	return "https://www.instagram.com/reel/" + url.PathEscape(code) + "/"
}

var fbVideoID = regexp.MustCompile(`^[0-9]{1,30}$`)

func ValidFBVideoID(id string) bool {
	return fbVideoID.MatchString(id)
}

func ValidFBOwnerID(id string) bool {
	return fbVideoID.MatchString(id)
}

func FBReelPermalink(videoID, stored string) string {
	if u, err := url.Parse(stored); err == nil && u.Scheme == "https" && u.User == nil && u.Port() == "" && facebookHost(u.Hostname()) {
		link := url.URL{Scheme: "https", Host: "www.facebook.com", Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery}
		return link.String()
	}
	return "https://www.facebook.com/reel/" + url.PathEscape(videoID)
}

func facebookHost(host string) bool {
	host = strings.ToLower(host)
	return host == "facebook.com" || strings.HasSuffix(host, ".facebook.com")
}
