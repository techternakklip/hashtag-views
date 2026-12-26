package engine

import (
	"context"
	"math"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

func crawlReelsTab(ctx context.Context, p instagram.Provider, ownerID string, targets []*Reel, known []Reel, limits Limits, onPage func(page, reels int)) ([]Reel, error) {
	pending := make(map[string]*Reel, len(targets))
	for _, t := range targets {
		pending[t.Code] = t
	}
	unseen := make(map[string]Reel, len(known))
	for _, k := range known {
		unseen[k.Code] = k
	}
	var refreshed []Reel

	cursor := ""
	cursors := map[string]bool{}
	emptyPages := 0
	olderInARow := 0
	for page := 1; ; page++ {
		result, err := p.ListProfileReels(ctx, ownerID, cursor)
		if err != nil {
			return refreshed, err
		}
		onPage(page, len(result.Reels))

		oldest := oldestPK(pending)
		foundTarget := false
		for _, r := range result.Reels {
			if t, ok := pending[r.Code]; ok {
				t.PlayCount = r.PlayCount
				t.Status = viewsStatus(r.PlayCount)
				delete(pending, r.Code)
				foundTarget = true
			}
			if k, ok := unseen[r.Code]; ok {
				k.PlayCount = r.PlayCount
				k.Status = viewsStatus(r.PlayCount)
				refreshed = append(refreshed, k)
				delete(unseen, r.Code)
			}
			// The tab runs newest first, but a collab Reel can sit out of
			// order: only olderInARowToStop Reels in a row older than the
			// oldest target, across pages, mean the targets were passed.
			switch {
			case r.Pinned:
			case r.PK < oldest:
				olderInARow++
			default:
				olderInARow = 0
			}
		}
		passedOldest := olderInARow >= olderInARowToStop

		if foundTarget {
			emptyPages = 0
		} else {
			emptyPages++
		}

		switch {
		case len(pending) == 0:
			return refreshed, nil
		case passedOldest || !result.HasNextPage || result.EndCursor == "":
			markPending(pending, igdomain.ReelNotFound)
			return refreshed, nil
		case emptyPages >= limits.StopProfileAfterEmptyPages:
			markPending(pending, igdomain.ReelLimitReached)
			return refreshed, nil
		case result.EndCursor == cursor || cursors[result.EndCursor]:
			// Instagram sent a cursor it already sent: the next pages would repeat.
			markPending(pending, igdomain.ReelLimitReached)
			return refreshed, nil
		}
		cursors[cursor] = true
		cursor = result.EndCursor
	}
}

const olderInARowToStop = 2

func markPending(pending map[string]*Reel, status igdomain.ReelStatus) {
	for _, t := range pending {
		t.Status = status
	}
}

func oldestPK(pending map[string]*Reel) uint64 {
	oldest := uint64(math.MaxUint64)
	for _, t := range pending {
		oldest = min(oldest, t.PK)
	}
	return oldest
}
