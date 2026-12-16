package instagram

import "encoding/json"

type profileReelsPayload struct {
	Data *struct {
		User *struct {
			ClipsConnection *struct {
				Edges []struct {
					Node struct {
						Media *profileReelPayload `json:"media"`
					} `json:"node"`
				} `json:"edges"`
				PageInfo *pageInfoPayload `json:"page_info"`
			} `json:"clips_connection"`
		} `json:"fetch__XDTUserDict"`
	} `json:"data"`
}

type profileReelPayload struct {
	PK                    idPayload   `json:"pk"`
	Code                  string      `json:"code"`
	PlayCount             *int64      `json:"play_count"`
	ClipsTabPinnedUserIDs []idPayload `json:"clips_tab_pinned_user_ids"`
}

func parseProfileReelsPage(body []byte) (ProfileReelsPage, error) {
	if blocked := failureIn(EndpointProfileReels, body); blocked != nil {
		return ProfileReelsPage{}, blocked
	}

	var p profileReelsPayload
	if err := json.Unmarshal(body, &p); err != nil || p.Data == nil || p.Data.User == nil ||
		p.Data.User.ClipsConnection == nil || p.Data.User.ClipsConnection.PageInfo == nil {
		return ProfileReelsPage{}, unrecognized(EndpointProfileReels)
	}

	conn := p.Data.User.ClipsConnection
	page := ProfileReelsPage{
		HasNextPage: conn.PageInfo.HasNextPage,
		EndCursor:   conn.PageInfo.EndCursor,
	}
	for _, edge := range conn.Edges {
		media := edge.Node.Media
		if media == nil {
			return ProfileReelsPage{}, unrecognized(EndpointProfileReels)
		}
		pk, ok := media.PK.uint64()
		if !ok || media.Code == "" {
			return ProfileReelsPage{}, unrecognized(EndpointProfileReels)
		}
		page.Reels = append(page.Reels, ProfileReel{
			Code:      media.Code,
			PK:        pk,
			PlayCount: media.PlayCount,
			Pinned:    len(media.ClipsTabPinnedUserIDs) > 0,
		})
	}
	return page, nil
}
