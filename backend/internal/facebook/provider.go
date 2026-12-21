package facebook

import (
	"context"
	"errors"
	"fmt"

	"meta-hashtag-views/internal/igdomain"
)

type Provider interface {
	SearchVideos(ctx context.Context, tag, cursor string) (SearchPage, error)
	OwnerReels(ctx context.Context, ownerID, collectionID, cursor string) (ReelsPage, error)
}

type Endpoint string

const (
	EndpointPage         Endpoint = "page"
	EndpointSearch       Endpoint = "search"
	EndpointReelsSection Endpoint = "reels_section"
	EndpointReelsNext    Endpoint = "reels_next"
)

type Owner struct {
	ID   string
	Name string
}

type SearchItem struct {
	VideoID   string
	PostID    string
	Owner     Owner
	Caption   string
	CreatedAt int64
	Permalink string
}

type SearchPage struct {
	Items       []SearchItem
	HasNextPage bool
	EndCursor   string
}

type Reel struct {
	VideoID   string
	CreatedAt int64
	PlayCount *int64
	Label     string
}

type ReelsPage struct {
	CollectionID string
	NoReelsTab   bool
	Reels        []Reel
	HasNextPage  bool
	EndCursor    string
}

var (
	ErrLimitReached  = errors.New("facebook: request limit reached")
	ErrUnreachable   = errors.New("facebook: unreachable")
	ErrServerError   = errors.New("facebook: server error (HTTP 5xx)")
	ErrStopRequested = errors.New("facebook: run stopped by a person")
)

type BlockedError struct {
	Endpoint  Endpoint
	Reason    igdomain.StopReason
	MetaError int
	Redirect  string
}

func (e *BlockedError) Error() string {
	if e.MetaError != 0 {
		return fmt.Sprintf("facebook: %s blocked: %s (meta error %d)", e.Endpoint, e.Reason, e.MetaError)
	}
	return fmt.Sprintf("facebook: %s blocked: %s", e.Endpoint, e.Reason)
}

func unrecognized(endpoint Endpoint) *BlockedError {
	return &BlockedError{Endpoint: endpoint, Reason: igdomain.StopUnrecognizedResponse}
}
