package facebook

import (
	"context"
	"errors"
	"fmt"

	"meta-hashtag-views/internal/igdomain"
)

// Provider reads Facebook for the engine: search results, then each owner's Reels tab.
type Provider interface {
	SearchVideos(ctx context.Context, tag, cursor string) (SearchPage, error)
	// OwnerReels reads an owner's Reels tab. With no cursor it reads the first
	// page and finds the owner's Reels collection; later pages need that
	// collection ID and the previous page's cursor.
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

// SearchItem is one video in the search results.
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

// Reel is one Reel on an owner's Reels tab. PlayCount is nil when Facebook
// gave no readable label; Label keeps what Facebook showed ("229K").
type Reel struct {
	VideoID   string
	CreatedAt int64
	PlayCount *int64
	Label     string
}

type ReelsPage struct {
	// CollectionID is set on the first page: later pages need it.
	CollectionID string
	// NoReelsTab is set on the first page when the owner has no Reels section.
	NoReelsTab  bool
	Reels       []Reel
	HasNextPage bool
	EndCursor   string
}

var (
	ErrLimitReached  = errors.New("facebook: request limit reached")
	ErrUnreachable   = errors.New("facebook: unreachable")
	ErrServerError   = errors.New("facebook: server error (HTTP 5xx)")
	ErrStopRequested = errors.New("facebook: run stopped by a person")
)

// BlockedError is a stop Facebook caused: a login wall, a checkpoint, a rate
// limit, or an answer we cannot read.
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
