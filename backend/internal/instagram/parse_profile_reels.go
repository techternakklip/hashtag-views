package instagram

import (
	"encoding/json"

	"meta-hashtag-views/internal/igdomain"
)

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

// parseProfileReelsPage reads one page of userID's Reels tab. A Reel is pinned
// only when userID itself pinned it: a collaborator's pin does not count.
func parseProfileReelsPage(body []byte, userID string) (ProfileReelsPage, error) {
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
		if !ok || !igdomain.ValidShortcode(media.Code) {
			return ProfileReelsPage{}, unrecognized(EndpointProfileReels)
		}
		page.Reels = append(page.Reels, ProfileReel{
			Code:      media.Code,
			PK:        pk,
			PlayCount: media.PlayCount,
			Pinned:    pinnedBy(media.ClipsTabPinnedUserIDs, userID),
		})
	}
	return page, nil
}

func pinnedBy(ids []idPayload, userID string) bool {
	for _, id := range ids {
		if string(id) == userID {
			return true
		}
	}
	return false
}
