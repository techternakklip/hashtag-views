package instagram

import (
	"regexp"

	"meta-hashtag-views/internal/igdomain"
)

var (
	dtsgPattern = regexp.MustCompile(`(?:"DTSGInit(?:ial)?Data",\[\],\{|"dtsg":\{)"token":"([^"]+)"`)
	lsdPattern  = regexp.MustCompile(`"LSD",\[\],\{"token":"([^"]+)"`)
)

func parsePageTokens(body []byte, av string) (PageTokens, error) {
	dtsg := dtsgPattern.FindSubmatch(body)
	lsd := lsdPattern.FindSubmatch(body)
	switch {
	case lsd == nil:
		return PageTokens{}, unrecognized(EndpointPage)
	case dtsg == nil:
		return PageTokens{}, &BlockedError{Endpoint: EndpointPage, Reason: igdomain.StopLoginRequired}
	}
	tokens, err := NewPageTokens(string(dtsg[1]), string(lsd[1]), av)
	if err != nil {
		return PageTokens{}, unrecognized(EndpointPage)
	}
	return tokens, nil
}
