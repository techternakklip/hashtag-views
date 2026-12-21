package fbengine

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/igdomain"
)

// searchReels pages the Videos tab of the search for #tag and keeps the
// videos whose caption carries the exact hashtag.
func searchReels(ctx context.Context, p facebook.Provider, tag string, limits Limits, found func(page, reels int)) ([]Reel, error) {
	var reels []Reel
	seen := map[string]bool{}
	cursor := ""
	emptyPages := 0
	for page := 0; within(page, limits.MaxSearchPages); page++ {
		if cause := context.Cause(ctx); cause != nil {
			return reels, cause
		}
		result, err := p.SearchVideos(ctx, tag, cursor)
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
			if seen[it.VideoID] || !igdomain.HasHashtag(it.Caption, tag) {
				continue
			}
			seen[it.VideoID] = true
			reels = append(reels, Reel{
				VideoID:   it.VideoID,
				PostID:    it.PostID,
				Owner:     it.Owner,
				Caption:   it.Caption,
				CreatedAt: it.CreatedAt,
				Permalink: it.Permalink,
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
		if limits.StopSearchAfterEmptyPages > 0 && emptyPages >= limits.StopSearchAfterEmptyPages {
			break
		}
		cursor = result.EndCursor
	}
	return reels, nil
}

type ownerTargets struct {
	owner   facebook.Owner
	targets []*Reel
	known   []Reel
}

// groupByOwner groups the tagged Reels by owner, most targets first (ties keep
// search order), and adds each owner's known Reels from earlier runs so they
// get refreshed. An owner with only known Reels gets no group: it is not crawled.
func groupByOwner(reels []Reel, known []Reel) []ownerTargets {
	var groups []ownerTargets
	index := map[string]int{}
	isTarget := map[string]bool{}
	for i := range reels {
		isTarget[reels[i].VideoID] = true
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
		if g, ok := index[k.Owner.ID]; ok && !isTarget[k.VideoID] {
			groups[g].known = append(groups[g].known, k)
		}
	}
	slices.SortStableFunc(groups, func(a, b ownerTargets) int { return cmp.Compare(len(b.targets), len(a.targets)) })
	return groups
}
