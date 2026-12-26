package engine

import (
	"context"
	"errors"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

func searchReels(ctx context.Context, p instagram.Provider, tag string, limits Limits, found func(page, reels int)) ([]Reel, error) {
	var reels []Reel
	seen := map[string]bool{}
	cursor := ""
	cursors := map[string]bool{}
	emptyPages := 0
	for page := 0; ; page++ {
		if cause := context.Cause(ctx); cause != nil {
			return reels, cause
		}
		result, err := p.SearchHashtag(ctx, tag, cursor)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil && errors.Is(err, ctx.Err()) {
				return reels, cause
			}
			return reels, err
		}
		if cause := context.Cause(ctx); cause != nil {
			return reels, cause
		}
		before := len(reels)
		for _, it := range result.Items {
			if it.MediaType != instagram.MediaTypeVideo || !igdomain.HasHashtag(it.Caption, tag) || seen[it.Code] {
				continue
			}
			seen[it.Code] = true
			reels = append(reels, Reel{
				Code:    it.Code,
				PK:      it.PK,
				Owner:   it.Owner,
				Caption: it.Caption,
				TakenAt: it.TakenAt,
			})
		}
		found(page+1, len(reels))
		if len(reels) == before {
			emptyPages++
		} else {
			emptyPages = 0
		}
		if !result.HasNextPage || result.EndCursor == "" {
			break
		}
		if emptyPages >= limits.StopSearchAfterEmptyPages {
			break
		}
		if result.EndCursor == cursor || cursors[result.EndCursor] {
			// Instagram sent a cursor it already sent: the next pages would repeat.
			break
		}
		cursors[cursor] = true
		cursor = result.EndCursor
	}
	return reels, nil
}

type ownerTargets struct {
	owner   instagram.Owner
	targets []*Reel
	known   []Reel
}

func groupByOwner(reels []Reel, known []Reel) []ownerTargets {
	var groups []ownerTargets
	index := map[string]int{}
	isTarget := map[string]bool{}
	for i := range reels {
		isTarget[reels[i].Code] = true
		id := reels[i].Owner.ID
		g, ok := index[id]
		if !ok {
			g = len(groups)
			index[id] = g
			groups = append(groups, ownerTargets{owner: reels[i].Owner})
		}
		groups[g].targets = append(groups[g].targets, &reels[i])
	}
	for _, k := range known {
		if g, ok := index[k.Owner.ID]; ok && !isTarget[k.Code] {
			groups[g].known = append(groups[g].known, k)
		}
	}
	return groups
}
