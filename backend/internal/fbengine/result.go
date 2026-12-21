package fbengine

import (
	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/igdomain"
)

// Reel is one tagged Facebook Reel (or video) and what the run learnt of it.
// PlayCount is the rounded count Facebook shows, parsed from Label; it is nil
// when there was no readable label, never zero.
type Reel struct {
	VideoID   string
	PostID    string
	Owner     facebook.Owner
	Caption   string
	CreatedAt int64
	Permalink string
	PlayCount *int64
	Label     string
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
