package provider

import (
	"context"
	"errors"
	"testing"

	"meta-hashtag-views/internal/domain"
)

type fakeRunner struct {
	handler func(actorID string, input any) ([]map[string]any, error)
}

func (f *fakeRunner) RunActorAndFetchDataset(_ context.Context, actorID string, input any) ([]map[string]any, error) {
	return f.handler(actorID, input)
}

func TestFacebookProviderWithOptionalEnrich(t *testing.T) {
	runner := &fakeRunner{
		handler: func(actorID string, input any) ([]map[string]any, error) {
			if actorID == "apify/facebook-hashtag-scraper" {
				return []map[string]any{
					{
						"postId":     "fb_post_text",
						"postFormat": "text",
						"postText":   "Diskusi #gta",
						"postUrl":    "https://www.facebook.com/user/posts/1",
					},
					{
						"postId":     "fb_vid_direct",
						"postFormat": "video",
						"postUrl":    "https://www.facebook.com/reel/111111/",
						"engagement": map[string]any{"plays": "45.5K", "reactions": 900},
					},
					{
						"postId":     "fb_vid_missing",
						"postFormat": "video",
						"postUrl":    "https://www.facebook.com/reel/222222/",
						"postText":   "Need enrich #gta",
					},
				}, nil
			}
			if actorID == "apify/facebook-reels-scraper" {
				return []map[string]any{
					{
						"reelId":    "222222",
						"url":       "https://www.facebook.com/reel/222222/",
						"playCount": 88400,
					},
				}, nil
			}
			return nil, errors.New("unexpected actor")
		},
	}

	fb := NewFacebookProvider(runner, "apify/facebook-hashtag-scraper", "apify/facebook-reels-scraper")

	noEnrich, err := fb.FetchVideos(context.Background(), domain.RunOptions{
		Hashtag:  "gta",
		Limit:    20,
		EnrichFB: false,
	})
	if err != nil {
		t.Fatalf("FetchVideos without enrich failed: %v", err)
	}
	if noEnrich.SkippedNonVideo != 1 || len(noEnrich.Videos) != 2 {
		t.Fatalf("unexpected counts without enrich: %+v", noEnrich)
	}
	if noEnrich.Videos[0].ViewsCount == nil || *noEnrich.Videos[0].ViewsCount != 45500 {
		t.Fatalf("expected 45500 views on fb_vid_direct, got %+v", noEnrich.Videos[0].ViewsCount)
	}
	if noEnrich.Videos[1].ViewsCount != nil {
		t.Fatalf("expected nil views on fb_vid_missing before enrich, got %d", *noEnrich.Videos[1].ViewsCount)
	}

	enriched, err := fb.FetchVideos(context.Background(), domain.RunOptions{
		Hashtag:  "gta",
		Limit:    20,
		EnrichFB: true,
	})
	if err != nil {
		t.Fatalf("FetchVideos with enrich failed: %v", err)
	}
	if enriched.Videos[1].ViewsCount == nil || *enriched.Videos[1].ViewsCount != 88400 || enriched.Videos[1].ViewsSource != "fb_reels_enrich" {
		t.Fatalf("expected enriched views 88400, got %+v", enriched.Videos[1])
	}
}
