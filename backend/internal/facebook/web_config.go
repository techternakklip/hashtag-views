package facebook

import (
	"encoding/json"
	"time"
)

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

type WebConfig struct {
	BaseURL     string
	GraphQLPath string
	PagePath    string
	UserAgent   string
	Headers     map[string]string
	PageHeaders map[string]string
	Form        map[string]string

	CountLabelLanguage string

	Search        GraphQLQuery
	ReelsSection  GraphQLQuery
	SectionSuffix string
	ReelsNext     GraphQLQuery

	RetryAfter  time.Duration
	Timeout     time.Duration
	Concurrency int

	MaxRequestsPerRun int
	MaxRequestsPerDay int
}
