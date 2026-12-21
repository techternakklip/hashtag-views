package fbengine

import (
	"context"
	"math"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/igdomain"
)

// olderMargin is how much older than the oldest target the last Reel of a page
// must be before the crawl gives up on the owner. It allows for the search
// time and the Reels tab time of one video not being the same.
const olderMargin = 24 * 60 * 60

// crawlReelsTab pages an owner's Reels tab, newest first, until every target
// is found or a stop rule ends it. Known Reels on the pages read are refreshed,
// but never make the crawl go further.
func crawlReelsTab(ctx context.Context, p facebook.Provider, g ownerTargets, limits Limits, onPage func(page, reels int)) ([]Reel, error) {
	pending := make(map[string]*Reel, len(g.targets))
	for _, t := range g.targets {
		pending[t.VideoID] = t
	}
	unseen := make(map[string]Reel, len(g.known))
	for _, k := range g.known {
		unseen[k.VideoID] = k
	}
	var refreshed []Reel

	collectionID, cursor := "", ""
	emptyPages := 0
	for page := 1; ; page++ {
		result, err := p.OwnerReels(ctx, g.owner.ID, collectionID, cursor)
		if err != nil {
			return refreshed, err
		}
		if page == 1 {
			if result.NoReelsTab {
				markPending(pending, igdomain.ReelNotFound)
				return refreshed, nil
			}
			collectionID = result.CollectionID
		}
		onPage(page, len(result.Reels))

		oldest := oldestCreatedAt(pending)
		foundTarget := false
		for _, r := range result.Reels {
			if t, ok := pending[r.VideoID]; ok {
				t.PlayCount, t.Label, t.Status = r.PlayCount, r.Label, viewsStatus(r.PlayCount)
				delete(pending, r.VideoID)
				foundTarget = true
			}
			if k, ok := unseen[r.VideoID]; ok {
				k.PlayCount, k.Label, k.Status = r.PlayCount, r.Label, viewsStatus(r.PlayCount)
				refreshed = append(refreshed, k)
				delete(unseen, r.VideoID)
			}
		}
		// The last Reel of a page is its oldest. Looking only at it keeps a
		// pinned old Reel at the top of the tab from ending the crawl early.
		passedOldest := len(result.Reels) > 0 && result.Reels[len(result.Reels)-1].CreatedAt < oldest-olderMargin

		if foundTarget {
			emptyPages = 0
		} else {
			emptyPages++
		}

		switch {
		case len(pending) == 0:
			return refreshed, nil
		case passedOldest || !result.HasNextPage || result.EndCursor == "" || collectionID == "":
			markPending(pending, igdomain.ReelNotFound)
			return refreshed, nil
		case !within(page, limits.MaxProfilePages):
			markPending(pending, igdomain.ReelLimitReached)
			return refreshed, nil
		case limits.StopProfileAfterEmptyPages > 0 && emptyPages >= limits.StopProfileAfterEmptyPages:
			markPending(pending, igdomain.ReelLimitReached)
			return refreshed, nil
		}
		cursor = result.EndCursor
	}
}

func markPending(pending map[string]*Reel, status igdomain.ReelStatus) {
	for _, t := range pending {
		t.Status = status
	}
}

func oldestCreatedAt(pending map[string]*Reel) int64 {
	oldest := int64(math.MaxInt64)
	for _, t := range pending {
		oldest = min(oldest, t.CreatedAt)
	}
	return oldest
}
