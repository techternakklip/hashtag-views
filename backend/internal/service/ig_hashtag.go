package service

import (
	"context"
	"time"

	"meta-hashtag-views/internal/store"
)

type IGHashtagOverview struct {
	Hashtag   string
	Total     *IGHashtagTotal
	LastRun   *IGRun
	ActiveRun *IGRun
}

func GetIGHashtag(ctx context.Context, repo *store.Repository, tag string, now time.Time) (IGHashtagOverview, error) {
	hashtag, err := NormalizeIGHashtag(tag)
	if err != nil {
		return IGHashtagOverview{}, err
	}
	overview := IGHashtagOverview{Hashtag: hashtag}
	positions, err := igQueuePositions(ctx, repo)
	if err != nil {
		return IGHashtagOverview{}, err
	}

	var lastRunID int64
	last, found, err := repo.IGLatestFinishedRun(ctx, hashtag)
	if err != nil {
		return IGHashtagOverview{}, igInternal("latest finished ig run", err)
	}
	if found {
		run := igRunFrom(last, positions)
		overview.LastRun, lastRunID = &run, last.ID
	}

	if id, busy, err := repo.IGActiveRunFor(ctx, hashtag); err != nil {
		return IGHashtagOverview{}, igInternal("active ig run", err)
	} else if busy {
		row, _, err := repo.IGGetRun(ctx, id)
		if err != nil {
			return IGHashtagOverview{}, igInternal("active ig run", err)
		}
		run := igRunFrom(row, positions)
		overview.ActiveRun = &run
	}

	total, err := IGHashtagTotalAt(ctx, repo, hashtag, now.Unix(), store.IGAllRuns, lastRunID)
	if err != nil {
		return IGHashtagOverview{}, err
	}
	if len(total.Reels) > 0 {
		overview.Total = &total
	}
	return overview, nil
}
