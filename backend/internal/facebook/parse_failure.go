package facebook

import (
	"bytes"
	"encoding/json"

	"meta-hashtag-views/internal/igdomain"
)

const metaErrorPrefix = "for (;;);"

const (
	metaErrorTokensExpired = 1357004
	metaErrorNotLoggedIn   = 1357001
	metaErrorRateLimited   = 1675004
	metaErrorBlockedAction = 368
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

func firstJSON(body []byte) []byte {
	decoder := json.NewDecoder(bytes.NewReader(body))
	var first json.RawMessage
	if err := decoder.Decode(&first); err != nil {
		return nil
	}
	return first
}
