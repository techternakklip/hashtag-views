package service

import (
	"context"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/store"
)

type IGHashtagTotal struct {
	Hashtag    string
	At         int64
	TotalViews int64
	Counted    int
	Stale      int
	LeftOut    map[igdomain.ReelStatus]int
	Reels      []IGTotalReel
}

type IGTotalReel struct {
	Code          string
	OwnerUsername string
	Caption       string
	TakenAt       int64
	Views         *int64
	CountedAt     int64
	Status        igdomain.ReelStatus
	CheckedAt     int64
	New           bool
	SeenThisRun   bool
}

func IGHashtagTotalAt(ctx context.Context, repo *store.Repository, hashtag string, at, upToRun, runID int64) (IGHashtagTotal, error) {
	states, err := repo.IGReelStates(ctx, hashtag, upToRun)
	if err != nil {
		return IGHashtagTotal{}, igInternal("ig reel states", err)
	}
	total := IGHashtagTotal{Hashtag: hashtag, At: at, LeftOut: map[igdomain.ReelStatus]int{}, Reels: make([]IGTotalReel, 0, len(states))}
	for _, st := range states {
		status := igdomain.ReelStatus(st.Latest.Status)
		reel := IGTotalReel{
			Code:          st.Latest.Code,
			OwnerUsername: st.Latest.OwnerUsername,
			Caption:       st.Latest.Caption,
			TakenAt:       st.Latest.TakenAt,
			Views:         st.CountedViews,
			CountedAt:     st.CountedAt,
			Status:        status,
			CheckedAt:     st.Latest.CreatedAt,
			New:           st.FirstRunID == runID,
			SeenThisRun:   st.Latest.RunID == runID,
		}
		switch {
		case reel.Views == nil:
			total.LeftOut[status]++
		default:
			total.TotalViews += *reel.Views
			total.Counted++
			if status != igdomain.ReelCounted {
				total.Stale++
			}
		}
		total.Reels = append(total.Reels, reel)
	}
	return total, nil
}
