package service

import (
	"context"
	"slices"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/store"
)

const igHistoryRuns = 50

type IGHashtagHistory struct {
	Hashtag string
	Runs    []IGHistoryRun
}

type IGHistoryRun struct {
	Run        IGRun
	Found      int
	New        int
	Refreshed  int
	Counted    int
	ViewsRead  int64
	TotalAfter *int64
	ReelsAfter int
	Gain       *int64
}

func GetIGHashtagHistory(ctx context.Context, repo *store.Repository, tag string) (IGHashtagHistory, error) {
	hashtag, err := NormalizeIGHashtag(tag)
	if err != nil {
		return IGHashtagHistory{}, err
	}
	rows, err := repo.IGRunsOfHashtag(ctx, hashtag, igHistoryRuns)
	if err != nil {
		return IGHashtagHistory{}, igInternal("ig runs of hashtag", err)
	}
	snapshots, err := repo.IGSnapshotsOfHashtag(ctx, hashtag)
	if err != nil {
		return IGHashtagHistory{}, igInternal("ig snapshots of hashtag", err)
	}
	positions, err := igQueuePositions(ctx, repo)
	if err != nil {
		return IGHashtagHistory{}, err
	}

	history := IGHashtagHistory{Hashtag: hashtag, Runs: make([]IGHistoryRun, len(rows))}
	byID := make(map[int64]*IGHistoryRun, len(rows))
	for i, row := range rows {
		history.Runs[i] = IGHistoryRun{Run: igRunFrom(row, positions)}
		byID[row.ID] = &history.Runs[i]
	}

	firstRun := map[string]int64{}
	for _, s := range snapshots {
		if _, seen := firstRun[s.Code]; !seen {
			firstRun[s.Code] = s.RunID
		}
	}
	for _, s := range snapshots {
		h, ok := byID[s.RunID]
		if !ok {
			continue
		}
		h.Found++
		if firstRun[s.Code] == s.RunID {
			h.New++
		} else {
			h.Refreshed++
		}
		if s.Status == string(igdomain.ReelCounted) && s.PlayCount != nil {
			h.Counted++
			h.ViewsRead += *s.PlayCount
		}
	}

	igAccumulateTotals(history.Runs, snapshots)
	return history, nil
}

func igAccumulateTotals(runs []IGHistoryRun, snapshots []store.IGSnapshotRow) {
	succeeded := make([]*IGHistoryRun, 0, len(runs))
	for i := range runs {
		if runs[i].Run.Status == igdomain.RunSucceeded && runs[i].Run.FinishedAt != 0 {
			succeeded = append(succeeded, &runs[i])
		}
	}
	slices.SortFunc(succeeded, func(a, b *IGHistoryRun) int {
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
			total += *s.PlayCount - views[s.Code]
			views[s.Code] = *s.PlayCount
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
