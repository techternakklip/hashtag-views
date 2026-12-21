package engine

import (
	"errors"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

type Limits struct {
	StopSearchAfterEmptyPages  int
	StopProfileAfterEmptyPages int
	OwnerWorkers               int
}

// ErrInvalidLimits means a stop rule is missing: both the search and every
// Reels tab need an empty-page stop, or a run could page forever.
var ErrInvalidLimits = errors.New("engine: stop_search_after_empty_pages and stop_profile_after_empty_pages must be at least 1, and workers must not be negative")

func (l Limits) valid() bool {
	return l.StopSearchAfterEmptyPages > 0 && l.StopProfileAfterEmptyPages > 0 && l.OwnerWorkers >= 0
}

type Reel struct {
	Code      string
	PK        uint64
	Owner     instagram.Owner
	Caption   string
	TakenAt   int64
	PlayCount *int64
	Status    igdomain.ReelStatus
}

type Result struct {
	Tag           string
	Reels         []Reel
	Refreshed     []Reel
	OwnersChecked int
	StopReason    igdomain.StopReason
}

func (r Result) Stopped() bool { return r.StopReason != "" }

type Summary struct {
	TotalViews int64
	Counted    int
	LeftOut    map[igdomain.ReelStatus]int
}

func Summarize(reels []Reel) Summary {
	s := Summary{LeftOut: map[igdomain.ReelStatus]int{}}
	for _, r := range reels {
		if r.Status == igdomain.ReelCounted && r.PlayCount != nil {
			s.TotalViews += *r.PlayCount
			s.Counted++
			continue
		}
		s.LeftOut[r.Status]++
	}
	return s
}

func viewsStatus(playCount *int64) igdomain.ReelStatus {
	if playCount == nil {
		return igdomain.ReelViewsHidden
	}
	return igdomain.ReelCounted
}
