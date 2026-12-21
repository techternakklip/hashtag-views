package igdomain

import (
	"net/url"
	"regexp"
)

var shortcode = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidShortcode tells a Reel code Instagram could have made (letters, digits,
// - and _) from anything else, which must never reach a link.
func ValidShortcode(code string) bool {
	return shortcode.MatchString(code)
}

// ReelPermalink is the public link of a Reel.
func ReelPermalink(code string) string {
	return "https://www.instagram.com/reel/" + url.PathEscape(code) + "/"
}
