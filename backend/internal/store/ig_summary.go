package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"meta-hashtag-views/internal/domain"
)

const IGSummaryDisclaimer = "Perkiraan dari Reels \"Top\" yang ditemukan pencarian Instagram. Total menjumlahkan views terakhir yang terbaca tiap Reel di semua run; Reel tanpa views (disembunyikan, privat, tidak ditemukan) dipisahkan, tidak dihitung 0."

func igRFC3339(unix int64) string {
	if unix == 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}

func (r *Repository) igSummary(ctx context.Context, hashtag string) (domain.HashtagSummary, error) {
	summary := domain.HashtagSummary{
		Hashtag: hashtag,
		Platforms: map[domain.Platform]domain.PlatformBreakdown{
			domain.PlatformInstagram: {Platform: domain.PlatformInstagram},
			domain.PlatformFacebook:  {Platform: domain.PlatformFacebook},
			domain.PlatformTikTok:    {Platform: domain.PlatformTikTok},
		},
		RunHistory: []domain.RunRecord{},
		Disclaimer: IGSummaryDisclaimer,
	}
	states, err := r.IGReelStates(ctx, hashtag, time.Now().Unix())
	if err != nil {
		return summary, err
	}
	breakdown := domain.PlatformBreakdown{Platform: domain.PlatformInstagram, TotalVideos: len(states)}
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
	summary.Platforms[domain.PlatformInstagram] = breakdown
	summary.GrandTotalViews = breakdown.TotalViews
	summary.TotalVideos = breakdown.TotalVideos
	summary.VideosWithViews = breakdown.VideosWithViews
	summary.VideosMissingViews = breakdown.VideosMissingViews
	summary.LastUpdatedAt = igRFC3339(lastChecked)
	return summary, nil
}

func (r *Repository) igVideos(ctx context.Context, hashtag string, opts domain.VideoQueryOptions) ([]domain.VideoViewRow, error) {
	states, err := r.IGReelStates(ctx, hashtag, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(opts.Search))
	rows := make([]domain.VideoViewRow, 0, len(states))
	for _, st := range states {
		l := st.Latest
		if q != "" && !strings.Contains(strings.ToLower(l.Caption), q) &&
			!strings.Contains(strings.ToLower(l.OwnerUsername), q) && !strings.Contains(strings.ToLower(l.Code), q) {
			continue
		}
		source, fetchedAt := l.Status, l.CreatedAt
		if st.CountedViews != nil {
			source, fetchedAt = "play_count", st.CountedAt
		}
		rows = append(rows, domain.VideoViewRow{
			Platform:      domain.PlatformInstagram,
			Hashtag:       hashtag,
			VideoID:       l.Code,
			Permalink:     "https://www.instagram.com/reel/" + l.Code + "/",
			AuthorName:    l.OwnerUsername,
			Caption:       l.Caption,
			MediaType:     "reel",
			PublishedAt:   igRFC3339(l.TakenAt),
			ViewsCount:    st.CountedViews,
			ViewsSource:   source,
			FirstSeenAt:   igRFC3339(st.FirstSeenAt),
			LastSeenAt:    igRFC3339(l.CreatedAt),
			LastFetchedAt: igRFC3339(fetchedAt),
		})
	}
	return sortAndLimitVideos(rows, opts), nil
}

// sortAndLimitVideos orders engine video rows the way the Apify list does
// (views first, rows without views last) and cuts them to opts.Limit.
func sortAndLimitVideos(rows []domain.VideoViewRow, opts domain.VideoQueryOptions) []domain.VideoViewRow {
	nullsLast := func(a, b domain.VideoViewRow) (bool, bool) {
		if (a.ViewsCount == nil) != (b.ViewsCount == nil) {
			return a.ViewsCount != nil, true
		}
		return false, false
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch opts.Sort {
		case "published_desc":
			return a.PublishedAt > b.PublishedAt
		case "views_asc":
			if less, decided := nullsLast(a, b); decided {
				return less
			}
			if a.ViewsCount != nil && *a.ViewsCount != *b.ViewsCount {
				return *a.ViewsCount < *b.ViewsCount
			}
		default:
			if less, decided := nullsLast(a, b); decided {
				return less
			}
			if a.ViewsCount != nil && *a.ViewsCount != *b.ViewsCount {
				return *a.ViewsCount > *b.ViewsCount
			}
		}
		return a.LastFetchedAt > b.LastFetchedAt
	})

	limit := opts.Limit
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

func (r *Repository) igTrackedHashtags(ctx context.Context) ([]domain.TrackedHashtag, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH all_tags AS (
			SELECT DISTINCT hashtag FROM ig_run
			UNION
			SELECT DISTINCT hashtag FROM ig_reel_snapshot
		),
		s AS (
			SELECT hashtag, code, id, created_at, play_count,
				(status = 'counted' AND play_count IS NOT NULL) AS is_counted
			FROM ig_reel_snapshot
		),
		per_code AS (
			SELECT hashtag, code,
				FIRST_VALUE(CASE WHEN is_counted THEN play_count END)
					OVER (PARTITION BY hashtag, code ORDER BY is_counted DESC, created_at DESC, id DESC) AS views,
				ROW_NUMBER() OVER (PARTITION BY hashtag, code ORDER BY created_at DESC, id DESC) AS rn
			FROM s
		),
		agg AS (
			SELECT hashtag,
				COALESCE(SUM(views), 0) AS total_views,
				COUNT(*) AS total_reels,
				SUM(CASE WHEN views IS NULL THEN 1 ELSE 0 END) AS missing_views
			FROM per_code
			WHERE rn = 1
			GROUP BY hashtag
		),
		latest_run AS (
			SELECT hashtag, created_at, status,
				ROW_NUMBER() OVER (PARTITION BY hashtag ORDER BY created_at DESC, id DESC) AS rn
			FROM ig_run
		)
		SELECT t.hashtag,
			COALESCE(a.total_views, 0), COALESCE(a.total_reels, 0), COALESCE(a.missing_views, 0),
			COALESCE(r.created_at, 0), COALESCE(r.status, '')
		FROM all_tags t
		LEFT JOIN agg a ON a.hashtag = t.hashtag
		LEFT JOIN latest_run r ON r.hashtag = t.hashtag AND r.rn = 1
		ORDER BY COALESCE(r.created_at, 0) DESC, COALESCE(a.total_views, 0) DESC, t.hashtag ASC`)
	if err != nil {
		return nil, fmt.Errorf("list instagram tracked hashtags: %w", err)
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
		item.InstagramViews = item.GrandTotalViews
		item.LastRunAt = igRFC3339(lastRunAt)
		if item.LastRunStatus != "" {
			item.LastRunMode = string(domain.ModeDirect)
		}
		tags = append(tags, item)
	}
	return tags, rows.Err()
}
