package instagram

import (
	"bytes"
	"encoding/json"
	"strings"

	"meta-hashtag-views/internal/igdomain"
)

type failurePayload struct {
	Status        string            `json:"status"`
	Message       string            `json:"message"`
	RequireLogin  bool              `json:"require_login"`
	CheckpointURL string            `json:"checkpoint_url"`
	Errors        []json.RawMessage `json:"errors"`
}

func failureMessage(body []byte) string {
	var p failurePayload
	if err := json.Unmarshal(body, &p); err != nil {
		return ""
	}
	return p.Message
}

func failureIn(endpoint Endpoint, body []byte) *BlockedError {
	var p failurePayload
	if err := json.Unmarshal(body, &p); err != nil {
		return unrecognized(endpoint)
	}
	switch {
	case strings.EqualFold(p.Message, "checkpoint_required") || strings.EqualFold(p.Message, "challenge_required") || p.CheckpointURL != "":
		return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopCheckpoint}
	case strings.EqualFold(p.Message, "login_required") || p.RequireLogin:
		return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopLoginRequired}
	case strings.Contains(strings.ToLower(p.Message), "please wait a few minutes"):
		return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopRateLimited}
	case p.Status == "fail" || len(p.Errors) > 0:
		return unrecognized(endpoint)
	default:
		return nil
	}
}

const metaErrorPrefix = "for (;;);"

type metaErrorPayload struct {
	Error int `json:"error"`
}

const metaErrorPageTokens = 1357004

func metaFailureIn(endpoint Endpoint, body []byte) *BlockedError {
	rest, ok := bytes.CutPrefix(bytes.TrimSpace(body), []byte(metaErrorPrefix))
	if !ok {
		return nil
	}
	var p metaErrorPayload
	if err := json.Unmarshal(rest, &p); err != nil || p.Error == 0 {
		return unrecognized(endpoint)
	}
	if p.Error == metaErrorPageTokens {
		return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopLoginRequired, MetaError: p.Error}
	}
	return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopUnrecognizedResponse, MetaError: p.Error}
}
