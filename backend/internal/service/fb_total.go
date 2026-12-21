package service

import (
	"context"
	"slices"
	"time"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/store"
)

// FBHashtagTotal is a hashtag's Facebook total at a time: the sum, over every
// video, of its latest counted rounded count. Each count is Facebook's rounded
// label ("229K"), so the total is shown with "≈".
type FBHashtagTotal struct {
	Hashtag    string
	At         int64
	TotalViews int64
	Counted    int
	Stale      int
	LeftOut    map[igdomain.ReelStatus]int
	Reels      []FBTotalReel
}

type FBTotalReel struct {
	VideoID     string
	OwnerID     string
	OwnerName   string
	Caption     string
	PostedAt    int64
	Permalink   string
	Views       *int64
	Label       string
	CountedAt   int64
	Status      igdomain.ReelStatus
	CheckedAt   int64
	New         bool
	SeenThisRun bool
}

func FBHashtagTotalAt(ctx context.Context, repo *store.Repository, hashtag string, at, runID int64) (FBHashtagTotal, error) {
	states, err := repo.FBReelStates(ctx, hashtag, at)
	if err != nil {
		return FBHashtagTotal{}, igInternal("fb reel states", err)
	}
	total := FBHashtagTotal{Hashtag: hashtag, At: at, LeftOut: map[igdomain.ReelStatus]int{}, Reels: make([]FBTotalReel, 0, len(states))}
	for _, st := range states {
		status := igdomain.ReelStatus(st.Latest.Status)
		reel := FBTotalReel{
			VideoID:     st.Latest.VideoID,
			OwnerID:     st.Latest.OwnerID,
			OwnerName:   st.Latest.OwnerName,
			Caption:     st.Latest.Caption,
			PostedAt:    st.Latest.PostedAt,
			Permalink:   st.Latest.Permalink,
			Views:       st.CountedViews,
			Label:       st.CountedLabel,
			CountedAt:   st.CountedAt,
			Status:      status,
			CheckedAt:   st.Latest.CreatedAt,
			New:         st.FirstRunID == runID,
			SeenThisRun: st.Latest.RunID == runID,
		}
		if reel.Views == nil {
			reel.Label = st.Latest.PlayCountLabel
			total.LeftOut[status]++
		} else {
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

type FBHashtagOverview struct {
	Hashtag   string
	Total     *FBHashtagTotal
	LastRun   *FBRun
	ActiveRun *FBRun
}

// GetFBHashtag shows a hashtag's stored Facebook total, its last finished run
// and the run queued or running for it, without sending a request.
func GetFBHashtag(ctx context.Context, repo *store.Repository, tag string, now time.Time) (FBHashtagOverview, error) {
	hashtag, err := NormalizeIGHashtag(tag)
	if err != nil {
		return FBHashtagOverview{}, err
	}
	overview := FBHashtagOverview{Hashtag: hashtag}
	positions, err := fbQueuePositions(ctx, repo)
	if err != nil {
		return FBHashtagOverview{}, err
	}

	var lastRunID int64
	last, found, err := repo.FBLatestFinishedRun(ctx, hashtag)
	if err != nil {
		return FBHashtagOverview{}, igInternal("latest finished fb run", err)
	}
	if found {
		run := fbRunFrom(last, positions)
		overview.LastRun, lastRunID = &run, last.ID
	}

	if id, busy, err := repo.FBActiveRunFor(ctx, hashtag); err != nil {
		return FBHashtagOverview{}, igInternal("active fb run", err)
	} else if busy {
		row, _, err := repo.FBGetRun(ctx, id)
		if err != nil {
			return FBHashtagOverview{}, igInternal("active fb run", err)
		}
		run := fbRunFrom(row, positions)
		overview.ActiveRun = &run
	}

	total, err := FBHashtagTotalAt(ctx, repo, hashtag, now.Unix(), lastRunID)
	if err != nil {
		return FBHashtagOverview{}, err
	}
	if len(total.Reels) > 0 {
		overview.Total = &total
	}
	return overview, nil
}

const fbHistoryRuns = 50

type FBHashtagHistory struct {
	Hashtag string
	Runs    []FBHistoryRun
}

type FBHistoryRun struct {
	Run        FBRun
	Found      int
	New        int
	Refreshed  int
	Counted    int
	ViewsRead  int64
	TotalAfter *int64
	ReelsAfter int
	Gain       *int64
}

// GetFBHashtagHistory lists a hashtag's runs, newest first, with what each
// read and the hashtag's total after each succeeded run.
func GetFBHashtagHistory(ctx context.Context, repo *store.Repository, tag string) (FBHashtagHistory, error) {
	hashtag, err := NormalizeIGHashtag(tag)
	if err != nil {
		return FBHashtagHistory{}, err
	}
	rows, err := repo.FBRunsOfHashtag(ctx, hashtag, fbHistoryRuns)
	if err != nil {
		return FBHashtagHistory{}, igInternal("fb runs of hashtag", err)
	}
	snapshots, err := repo.FBSnapshotsOfHashtag(ctx, hashtag)
	if err != nil {
		return FBHashtagHistory{}, igInternal("fb snapshots of hashtag", err)
	}
	positions, err := fbQueuePositions(ctx, repo)
	if err != nil {
		return FBHashtagHistory{}, err
	}

	history := FBHashtagHistory{Hashtag: hashtag, Runs: make([]FBHistoryRun, len(rows))}
	byID := make(map[int64]*FBHistoryRun, len(rows))
	for i, row := range rows {
		history.Runs[i] = FBHistoryRun{Run: fbRunFrom(row, positions)}
		byID[row.ID] = &history.Runs[i]
	}

	firstRun := map[string]int64{}
	for _, s := range snapshots {
		if _, seen := firstRun[s.VideoID]; !seen {
			firstRun[s.VideoID] = s.RunID
		}
	}
	for _, s := range snapshots {
		h, ok := byID[s.RunID]
		if !ok {
			continue
		}
		h.Found++
		if firstRun[s.VideoID] == s.RunID {
			h.New++
		} else {
			h.Refreshed++
		}
		if s.Status == string(igdomain.ReelCounted) && s.PlayCount != nil {
			h.Counted++
			h.ViewsRead += *s.PlayCount
		}
	}

	fbAccumulateTotals(history.Runs, snapshots)
	return history, nil
}

func fbAccumulateTotals(runs []FBHistoryRun, snapshots []store.FBSnapshotRow) {
	succeeded := make([]*FBHistoryRun, 0, len(runs))
	for i := range runs {
		if runs[i].Run.Status == igdomain.RunSucceeded && runs[i].Run.FinishedAt != 0 {
			succeeded = append(succeeded, &runs[i])
		}
	}
	slices.SortFunc(succeeded, func(a, b *FBHistoryRun) int {
		if a.Run.FinishedAt != b.Run.FinishedAt {
			return int(a.Run.FinishedAt - b.Run.FinishedAt)
		}
		return int(a.Run.ID - b.Run.ID)
	})

	views := map[string]int64{}
	var total int64
	next := 0
	var previous *int64
	for _, h := range succeeded {
		for ; next < len(snapshots) && snapshots[next].CreatedAt <= h.Run.FinishedAt; next++ {
			s := snapshots[next]
			if s.Status != string(igdomain.ReelCounted) || s.PlayCount == nil {
				continue
			}
			total += *s.PlayCount - views[s.VideoID]
			views[s.VideoID] = *s.PlayCount
		}
		after := total
		h.TotalAfter, h.ReelsAfter = &after, len(views)
		if previous != nil {
			gain := after - *previous
			h.Gain = &gain
		}
		previous = &after
	}
}
