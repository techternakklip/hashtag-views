package instagram

import (
	"encoding/json"
	"regexp"

	"meta-hashtag-views/internal/igdomain"
)

var (
	dtsgPattern = regexp.MustCompile(`(?:"DTSGInit(?:ial)?Data",\[\],\{|"dtsg":\{)"token":"((?:[^"\\]|\\.)+)"`)
	lsdPattern  = regexp.MustCompile(`"LSD",\[\],\{"token":"((?:[^"\\]|\\.)+)"`)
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
	fbDtsg, okDtsg := jsonString(dtsg[1])
	lsdToken, okLsd := jsonString(lsd[1])
	if !okDtsg || !okLsd {
		return PageTokens{}, unrecognized(EndpointPage)
	}
	tokens, err := NewPageTokens(fbDtsg, lsdToken, av)
	if err != nil {
		return PageTokens{}, unrecognized(EndpointPage)
	}
	return tokens, nil
}

func jsonString(raw []byte) (string, bool) {
	quoted := make([]byte, 0, len(raw)+2)
	quoted = append(append(append(quoted, '"'), raw...), '"')
	var s string
	if err := json.Unmarshal(quoted, &s); err != nil {
		return "", false
	}
	return s, true
}
