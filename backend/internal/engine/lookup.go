package engine

import (
	"context"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

func skipPrivateOwner(g ownerTargets) {
	for _, t := range g.targets {
		t.Status = igdomain.ReelPrivate
	}
}

func lookupOwner(ctx context.Context, p instagram.Provider, g ownerTargets, limits Limits, onPage func(page, reels int)) ([]Reel, error) {
	return crawlReelsTab(ctx, p, g.owner.ID, g.targets, g.known, limits, onPage)
}
