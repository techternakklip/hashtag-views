package facebook

import "encoding/json"

type shortsPayload struct {
	Edges []struct {
		ProfileReelNode *struct {
			Node *reelNodePayload `json:"node"`
		} `json:"profile_reel_node"`
	} `json:"edges"`
	PageInfo *pageInfoPayload `json:"page_info"`
}

type reelNodePayload struct {
	CreationTime int64 `json:"creation_time"`
	Video        *struct {
		ID string `json:"id"`
	} `json:"video"`
	Attachments []struct {
		Media *struct {
			PlayCountReduced *string `json:"play_count_reduced"`
		} `json:"media"`
	} `json:"attachments"`
}

func (n *reelNodePayload) label() string {
	for _, a := range n.Attachments {
		if a.Media != nil && a.Media.PlayCountReduced != nil {
			return *a.Media.PlayCountReduced
		}
	}
	return ""
}

type sectionPayload struct {
	Data *struct {
		Node *struct {
			SectionType    string `json:"section_type"`
			NavCollections *struct {
				Nodes []struct {
					ID string `json:"id"`
				} `json:"nodes"`
			} `json:"nav_collections"`
			AllCollections *struct {
				Nodes []struct {
					StyleRenderer *struct {
						Collection *struct {
							Shorts *shortsPayload `json:"aggregated_fb_shorts"`
						} `json:"collection"`
					} `json:"style_renderer"`
				} `json:"nodes"`
			} `json:"all_collections"`
		} `json:"node"`
	} `json:"data"`
}

type reelsNextPayload struct {
	Data *struct {
		Node *struct {
			Shorts *shortsPayload `json:"aggregated_fb_shorts"`
		} `json:"node"`
	} `json:"data"`
}

// parseReelsSection reads the first page of an owner's Reels tab: the Reels
// collection ID and the first Reels.
func parseReelsSection(body []byte, lang string) (ReelsPage, error) {
	first := firstJSON(body)
	if first == nil {
		return ReelsPage{}, unrecognized(EndpointReelsSection)
	}
	if blocked := graphQLFailureIn(EndpointReelsSection, first); blocked != nil {
		return ReelsPage{}, blocked
	}
	var p sectionPayload
	if err := json.Unmarshal(first, &p); err != nil || p.Data == nil {
		return ReelsPage{}, unrecognized(EndpointReelsSection)
	}
	node := p.Data.Node
	if node == nil || node.SectionType != "REELS" {
		return ReelsPage{NoReelsTab: true}, nil
	}
	if node.NavCollections == nil || len(node.NavCollections.Nodes) == 0 || node.NavCollections.Nodes[0].ID == "" || node.AllCollections == nil {
		return ReelsPage{}, unrecognized(EndpointReelsSection)
	}
	for _, c := range node.AllCollections.Nodes {
		if c.StyleRenderer == nil || c.StyleRenderer.Collection == nil || c.StyleRenderer.Collection.Shorts == nil {
			continue
		}
		page, err := reelsFrom(EndpointReelsSection, c.StyleRenderer.Collection.Shorts, lang)
		if err != nil {
			return ReelsPage{}, err
		}
		page.CollectionID = node.NavCollections.Nodes[0].ID
		return page, nil
	}
	return ReelsPage{}, unrecognized(EndpointReelsSection)
}

// parseReelsNext reads a later page of an owner's Reels tab.
func parseReelsNext(body []byte, lang string) (ReelsPage, error) {
	first := firstJSON(body)
	if first == nil {
		return ReelsPage{}, unrecognized(EndpointReelsNext)
	}
	if blocked := graphQLFailureIn(EndpointReelsNext, first); blocked != nil {
		return ReelsPage{}, blocked
	}
	var p reelsNextPayload
	if err := json.Unmarshal(first, &p); err != nil || p.Data == nil || p.Data.Node == nil || p.Data.Node.Shorts == nil {
		return ReelsPage{}, unrecognized(EndpointReelsNext)
	}
	return reelsFrom(EndpointReelsNext, p.Data.Node.Shorts, lang)
}

func reelsFrom(endpoint Endpoint, s *shortsPayload, lang string) (ReelsPage, error) {
	if s.PageInfo == nil {
		return ReelsPage{}, unrecognized(endpoint)
	}
	page := ReelsPage{HasNextPage: s.PageInfo.HasNextPage, EndCursor: s.PageInfo.EndCursor}
	for _, e := range s.Edges {
		if e.ProfileReelNode == nil || e.ProfileReelNode.Node == nil {
			continue
		}
		n := e.ProfileReelNode.Node
		if n.Video == nil || n.Video.ID == "" || n.CreationTime == 0 {
			return ReelsPage{}, unrecognized(endpoint)
		}
		reel := Reel{VideoID: n.Video.ID, CreatedAt: n.CreationTime, Label: n.label()}
		if views, ok := ParsePlayCountLabel(reel.Label, lang); ok {
			reel.PlayCount = &views
		}
		page.Reels = append(page.Reels, reel)
	}
	return page, nil
}
