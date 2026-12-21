package facebook

import (
	"bytes"
	"encoding/json"

	"meta-hashtag-views/internal/igdomain"
)

const metaErrorPrefix = "for (;;);"

// Meta error codes Facebook answers with in place of data.
const (
	metaErrorTokensExpired = 1357004 // fb_dtsg or lsd no longer valid: read the page again
	metaErrorNotLoggedIn   = 1357001 // the session is gone
	metaErrorRateLimited   = 1675004 // "Rate limit exceeded"
	metaErrorBlockedAction = 368     // "You're temporarily blocked"
)

func blockedFor(endpoint Endpoint, code int) *BlockedError {
	switch code {
	case metaErrorTokensExpired, metaErrorNotLoggedIn:
		return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopLoginRequired, MetaError: code}
	case metaErrorRateLimited, metaErrorBlockedAction:
		return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopRateLimited, MetaError: code}
	default:
		return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopUnrecognizedResponse, MetaError: code}
	}
}

// metaFailureIn reads a "for (;;);{"error":…}" answer.
func metaFailureIn(endpoint Endpoint, body []byte) *BlockedError {
	rest, ok := bytes.CutPrefix(bytes.TrimSpace(body), []byte(metaErrorPrefix))
	if !ok {
		return nil
	}
	var p struct {
		Error int `json:"error"`
	}
	if err := json.Unmarshal(firstJSON(rest), &p); err != nil || p.Error == 0 {
		return unrecognized(endpoint)
	}
	return blockedFor(endpoint, p.Error)
}

// graphQLFailureIn reads a GraphQL answer that carries errors and no data.
func graphQLFailureIn(endpoint Endpoint, first []byte) *BlockedError {
	var p struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Code int `json:"code"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(first, &p); err != nil {
		return unrecognized(endpoint)
	}
	hasData := len(p.Data) > 0 && !bytes.Equal(p.Data, []byte("null"))
	if len(p.Errors) == 0 || hasData {
		return nil
	}
	return blockedFor(endpoint, p.Errors[0].Code)
}

// firstJSON returns the first JSON value of a body. Facebook streams a GraphQL
// answer as several JSON values, one per line: the first holds the data.
func firstJSON(body []byte) []byte {
	decoder := json.NewDecoder(bytes.NewReader(body))
	var first json.RawMessage
	if err := decoder.Decode(&first); err != nil {
		return nil
	}
	return first
}
