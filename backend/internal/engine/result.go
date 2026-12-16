package engine

import (
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

type Limits struct {
	MaxSearchPages             int
	MaxOwnersPerRun            int
	MaxProfilePages            int
	StopSearchAfterEmptyPages  int
	StopProfileAfterEmptyPages int
	OwnerWorkers               int
}

func (l Limits) Unlimited() Limits {
	return Limits{
		StopSearchAfterEmptyPages:  l.StopSearchAfterEmptyPages,
		StopProfileAfterEmptyPages: l.StopProfileAfterEmptyPages,
		OwnerWorkers:               l.OwnerWorkers,
	}
}

func (l Limits) valid() bool {
	return l.MaxSearchPages >= 0 && l.MaxOwnersPerRun >= 0 && l.MaxProfilePages >= 0 && l.StopSearchAfterEmptyPages >= 0 &&
		l.StopProfileAfterEmptyPages >= 0 && l.OwnerWorkers >= 0 && (l.MaxSearchPages > 0 || l.StopSearchAfterEmptyPages > 0)
}

func within(n, max int) bool {
	return max == 0 || n < max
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
