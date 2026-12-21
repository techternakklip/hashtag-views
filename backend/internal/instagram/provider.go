package instagram

import (
	"context"
	"errors"
	"fmt"

	"meta-hashtag-views/internal/igdomain"
)

type Provider interface {
	SearchHashtag(ctx context.Context, tag, cursor string) (SearchPage, error)
	ListProfileReels(ctx context.Context, userID, cursor string) (ProfileReelsPage, error)
	GetPostDetail(ctx context.Context, code string) (PostDetail, error)
}

type Endpoint string

const (
	EndpointSearch       Endpoint = "search"
	EndpointProfileReels Endpoint = "profile_reels"
	EndpointPostDetail   Endpoint = "post_detail"
	EndpointPage         Endpoint = "page"
	EndpointLoginPage    Endpoint = "login_page"
	EndpointLogin        Endpoint = "login"
)

const MediaTypeVideo = 2

type Owner struct {
	ID       string
	Username string
	Private  bool
}

type SearchItem struct {
	Code      string
	PK        uint64
	MediaType int
	Caption   string
	TakenAt   int64
	Owner     Owner
}

type SearchPage struct {
	Items       []SearchItem
	HasNextPage bool
	EndCursor   string
}

type ProfileReel struct {
	Code      string
	PK        uint64
	PlayCount *int64
	Pinned    bool
}

type ProfileReelsPage struct {
	Reels       []ProfileReel
	HasNextPage bool
	EndCursor   string
}

type PostDetail struct {
	Code      string
	PK        uint64
	MediaType int
	Caption   string
	TakenAt   int64
	PlayCount *int64
	Owner     Owner
}

var (
	ErrNotFound      = errors.New("instagram: media not found")
	ErrPrivate       = errors.New("instagram: owner is private")
	ErrLimitReached  = errors.New("instagram: request limit reached")
	ErrUnreachable   = errors.New("instagram: unreachable")
	ErrServerError   = errors.New("instagram: server error (HTTP 5xx)")
	ErrStopRequested = errors.New("instagram: run stopped by a person")
)

type BlockedError struct {
	Endpoint  Endpoint
	Reason    igdomain.StopReason
	MetaError int
	Redirect  string
}

func (e *BlockedError) Error() string {
	if e.MetaError != 0 {
		return fmt.Sprintf("instagram: %s blocked: %s (meta error %d)", e.Endpoint, e.Reason, e.MetaError)
	}
	return fmt.Sprintf("instagram: %s blocked: %s", e.Endpoint, e.Reason)
}

func unrecognized(endpoint Endpoint) *BlockedError {
	return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopUnrecognizedResponse}
}
