package igdomain

import (
	"regexp"
	"strings"
)

var hashtagPattern = regexp.MustCompile(`#([\p{L}\p{M}\p{N}_]+)`)

func ExtractHashtags(caption string) []string {
	matches := hashtagPattern.FindAllStringSubmatch(caption, -1)
	tags := make([]string, 0, len(matches))
	for _, m := range matches {
		tags = append(tags, m[1])
	}
	return tags
}

func HasHashtag(caption, tag string) bool {
	tag = strings.TrimPrefix(tag, "#")
	if tag == "" {
		return false
	}
	for _, t := range ExtractHashtags(caption) {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

var validHashtag = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_]{1,100}$`)

func ValidHashtag(tag string) bool {
	return validHashtag.MatchString(strings.TrimPrefix(tag, "#"))
}
