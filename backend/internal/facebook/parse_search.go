package facebook

import (
	"encoding/json"

	"meta-hashtag-views/internal/igdomain"
)

type pageInfoPayload struct {
	HasNextPage bool   `json:"has_next_page"`
	EndCursor   string `json:"end_cursor"`
}

type textPayload struct {
	Text string `json:"text"`
}

type searchPayload struct {
	Data *struct {
		SerpResponse *struct {
			Results *struct {
				Edges    []searchEdgePayload `json:"edges"`
				PageInfo *pageInfoPayload    `json:"page_info"`
			} `json:"results"`
		} `json:"serpResponse"`
	} `json:"data"`
}

type searchEdgePayload struct {
	RenderingStrategy struct {
		ViewModel struct {
			Story *storyPayload `json:"story"`
		} `json:"view_model"`
	} `json:"rendering_strategy"`
}

type storyPayload struct {
	PostID       string `json:"post_id"`
	CreationTime int64  `json:"creation_time"`
	PermalinkURL string `json:"permalink_url"`
	Actors       []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"actors"`
	Attachments []struct {
		Media *struct {
			Typename string `json:"__typename"`
			ID       string `json:"id"`
		} `json:"media"`
	} `json:"attachments"`
	Message       *textPayload `json:"message"`
	CometSections struct {
		Content struct {
			Story struct {
				Message *textPayload `json:"message"`
			} `json:"story"`
		} `json:"content"`
	} `json:"comet_sections"`
}

func (s *storyPayload) videoID() string {
	for _, a := range s.Attachments {
		if a.Media != nil && a.Media.Typename == "Video" && a.Media.ID != "" {
			return a.Media.ID
		}
	}
	return ""
}

func (s *storyPayload) caption() string {
	if m := s.CometSections.Content.Story.Message; m != nil {
		return m.Text
	}
	if s.Message != nil {
		return s.Message.Text
	}
	return ""
}

func parseSearchPage(body []byte) (SearchPage, error) {
	first := firstJSON(body)
	if first == nil {
		return SearchPage{}, unrecognized(EndpointSearch)
	}
	if blocked := graphQLFailureIn(EndpointSearch, first); blocked != nil {
		return SearchPage{}, blocked
	}
	var p searchPayload
	if err := json.Unmarshal(first, &p); err != nil || p.Data == nil || p.Data.SerpResponse == nil ||
		p.Data.SerpResponse.Results == nil || p.Data.SerpResponse.Results.PageInfo == nil {
		return SearchPage{}, unrecognized(EndpointSearch)
	}
	results := p.Data.SerpResponse.Results
	page := SearchPage{HasNextPage: results.PageInfo.HasNextPage, EndCursor: results.PageInfo.EndCursor}
	stories := 0
	for _, edge := range results.Edges {
		story := edge.RenderingStrategy.ViewModel.Story
		if story == nil {
			continue
		}
		stories++
		videoID := story.videoID()
		if videoID == "" {
			continue
		}
		if !igdomain.ValidFBVideoID(videoID) {
			return SearchPage{}, unrecognized(EndpointSearch)
		}
		if len(story.Actors) == 0 || !igdomain.ValidFBOwnerID(story.Actors[0].ID) || story.CreationTime == 0 {
			return SearchPage{}, unrecognized(EndpointSearch)
		}
		page.Items = append(page.Items, SearchItem{
			VideoID:   videoID,
			PostID:    story.PostID,
			Owner:     Owner{ID: story.Actors[0].ID, Name: story.Actors[0].Name},
			Caption:   story.caption(),
			CreatedAt: story.CreationTime,
			Permalink: igdomain.FBReelPermalink(videoID, story.PermalinkURL),
		})
	}
	if len(results.Edges) > 0 && stories == 0 {
		return SearchPage{}, unrecognized(EndpointSearch)
	}
	return page, nil
}
