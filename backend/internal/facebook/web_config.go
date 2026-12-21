package facebook

import (
	"encoding/json"
	"time"
)

// GraphQLQuery is one persisted Facebook query: its doc_id, friendly name,
// and a variables template with {{placeholders}}.
type GraphQLQuery struct {
	DocID        string
	FriendlyName string
	Variables    json.RawMessage
	NextPage     *GraphQLQuery
}

func (q GraphQLQuery) forCursor(cursor string) GraphQLQuery {
	if cursor != "" && q.NextPage != nil {
		return *q.NextPage
	}
	return q
}

// WebConfig is config/facebook.json, read by config.LoadFacebook.
type WebConfig struct {
	BaseURL     string
	GraphQLPath string
	PagePath    string
	UserAgent   string
	Headers     map[string]string
	PageHeaders map[string]string
	Form        map[string]string

	// CountLabelLanguage is the language of the dummy account, which decides
	// how play_count_reduced is written ("en": 1.7M, "id": 1,7 jt).
	CountLabelLanguage string

	Search        GraphQLQuery
	ReelsSection  GraphQLQuery
	SectionSuffix string
	ReelsNext     GraphQLQuery

	RetryAfter time.Duration
	Timeout    time.Duration
	// Concurrency caps the requests in flight of each run; runs do not share it.
	Concurrency int

	MaxRequestsPerRun int
	MaxRequestsPerDay int
}
