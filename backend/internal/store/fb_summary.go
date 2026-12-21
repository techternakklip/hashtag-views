package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"meta-hashtag-views/internal/domain"
)

// The Facebook views of the dashboard's shared screens (summary, video list,
// tracked hashtags, export) come from our own engine's fb_* tables. The old
// Apify Facebook rows stay in the original tables, archived: they are still in
// the all-platform report but no longer in the Facebook views.

const FBSummaryDisclaimer = "Perkiraan dari Reels yang ditemukan pencarian Facebook. Views tiap Reel dibulatkan oleh Facebook (mis. 229K), jadi totalnya juga perkiraan. Total menjumlahkan views terakhir yang terbaca tiap Reel di semua run; Reel tanpa views dipisahkan, tidak dihitung 0."

func (r *Repository) fbSummary(ctx context.Context, hashtag string) (domain.HashtagSummary, error) {
	summary := domain.HashtagSummary{
		Hashtag: hashtag,
		Platforms: map[domain.Platform]domain.PlatformBreakdown{
			domain.PlatformInstagram: {Platform: domain.PlatformInstagram},
			domain.PlatformFacebook:  {Platform: domain.PlatformFacebook},
			domain.PlatformTikTok:    {Platform: domain.PlatformTikTok},
		},
		RunHistory: []domain.RunRecord{},
		Disclaimer: FBSummaryDisclaimer,
	}
	states, err := r.FBReelStates(ctx, hashtag, time.Now().Unix())
	if err != nil {
		return summary, err
	}
	breakdown := domain.PlatformBreakdown{Platform: domain.PlatformFacebook, TotalVideos: len(states)}
	var lastChecked int64
	for _, st := range states {
		if st.CountedViews != nil {
			breakdown.TotalViews += *st.CountedViews
			breakdown.VideosWithViews++
		} else {
			breakdown.VideosMissingViews++
		}
		lastChecked = max(lastChecked, st.Latest.CreatedAt)
	}
	summary.Platforms[domain.PlatformFacebook] = breakdown
	summary.GrandTotalViews = breakdown.TotalViews
	summary.TotalVideos = breakdown.TotalVideos
	summary.VideosWithViews = breakdown.VideosWithViews
	summary.VideosMissingViews = breakdown.VideosMissingViews
	summary.LastUpdatedAt = igRFC3339(lastChecked)
	return summary, nil
}

func (r *Repository) fbVideos(ctx context.Context, hashtag string, opts domain.VideoQueryOptions) ([]domain.VideoViewRow, error) {
	states, err := r.FBReelStates(ctx, hashtag, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(opts.Search))
	rows := make([]domain.VideoViewRow, 0, len(states))
	for _, st := range states {
		l := st.Latest
		if q != "" && !strings.Contains(strings.ToLower(l.Caption), q) &&
			!strings.Contains(strings.ToLower(l.OwnerName), q) && !strings.Contains(strings.ToLower(l.VideoID), q) {
			continue
		}
		source, fetchedAt := l.Status, l.CreatedAt
		if st.CountedViews != nil {
			source, fetchedAt = "play_count_reduced", st.CountedAt
		}
		rows = append(rows, domain.VideoViewRow{
			Platform:      domain.PlatformFacebook,
			Hashtag:       hashtag,
			VideoID:       l.VideoID,
			Permalink:     l.Permalink,
			AuthorName:    l.OwnerName,
			Caption:       l.Caption,
			MediaType:     "reel",
			PublishedAt:   igRFC3339(l.PostedAt),
			ViewsCount:    st.CountedViews,
			ViewsSource:   source,
			FirstSeenAt:   igRFC3339(st.FirstSeenAt),
			LastSeenAt:    igRFC3339(l.CreatedAt),
			LastFetchedAt: igRFC3339(fetchedAt),
		})
	}
	return sortAndLimitVideos(rows, opts), nil
}

func (r *Repository) fbTrackedHashtags(ctx context.Context) ([]domain.TrackedHashtag, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH all_tags AS (
			SELECT DISTINCT hashtag FROM fb_run
			UNION
			SELECT DISTINCT hashtag FROM fb_reel_snapshot
		),
		s AS (
			SELECT hashtag, video_id, id, created_at, play_count,
				(status = 'counted' AND play_count IS NOT NULL) AS is_counted
			FROM fb_reel_snapshot
		),
		per_video AS (
			SELECT hashtag, video_id,
				FIRST_VALUE(CASE WHEN is_counted THEN play_count END)
					OVER (PARTITION BY hashtag, video_id ORDER BY is_counted DESC, created_at DESC, id DESC) AS views,
				ROW_NUMBER() OVER (PARTITION BY hashtag, video_id ORDER BY created_at DESC, id DESC) AS rn
			FROM s
		),
		agg AS (
			SELECT hashtag,
				COALESCE(SUM(views), 0) AS total_views,
				COUNT(*) AS total_reels,
				SUM(CASE WHEN views IS NULL THEN 1 ELSE 0 END) AS missing_views
			FROM per_video
			WHERE rn = 1
			GROUP BY hashtag
		),
		latest_run AS (
			SELECT hashtag, created_at, status,
				ROW_NUMBER() OVER (PARTITION BY hashtag ORDER BY created_at DESC, id DESC) AS rn
			FROM fb_run
		)
		SELECT t.hashtag,
			COALESCE(a.total_views, 0), COALESCE(a.total_reels, 0), COALESCE(a.missing_views, 0),
			COALESCE(r.created_at, 0), COALESCE(r.status, '')
		FROM all_tags t
		LEFT JOIN agg a ON a.hashtag = t.hashtag
		LEFT JOIN latest_run r ON r.hashtag = t.hashtag AND r.rn = 1
		ORDER BY COALESCE(r.created_at, 0) DESC, COALESCE(a.total_views, 0) DESC, t.hashtag ASC`)
	if err != nil {
		return nil, fmt.Errorf("list facebook tracked hashtags: %w", err)
	}
	defer rows.Close()

	tags := []domain.TrackedHashtag{}
	for rows.Next() {
		var item domain.TrackedHashtag
		var lastRunAt int64
		if err := rows.Scan(&item.Hashtag, &item.GrandTotalViews, &item.TotalVideos, &item.VideosMissingViews,
			&lastRunAt, &item.LastRunStatus); err != nil {
			return nil, err
		}
		item.FacebookViews = item.GrandTotalViews
		item.LastRunAt = igRFC3339(lastRunAt)
		if item.LastRunStatus != "" {
			item.LastRunMode = string(domain.ModeDirect)
		}
		tags = append(tags, item)
	}
	return tags, rows.Err()
}
