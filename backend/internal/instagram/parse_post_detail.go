package instagram

import (
	"encoding/json"

	"meta-hashtag-views/internal/igdomain"
)

type postDetailPayload struct {
	Items  []postDetailItemPayload `json:"items"`
	Status string                  `json:"status"`
}

type postDetailItemPayload struct {
	PK        idPayload       `json:"pk"`
	Code      string          `json:"code"`
	MediaType *int            `json:"media_type"`
	TakenAt   int64           `json:"taken_at"`
	Caption   *captionPayload `json:"caption"`
	PlayCount *int64          `json:"play_count"`
	User      *userPayload    `json:"user"`
}

func parsePostDetail(body []byte) (PostDetail, error) {
	if blocked := failureIn(EndpointPostDetail, body); blocked != nil {
		return PostDetail{}, blocked
	}

	var p postDetailPayload
	if err := json.Unmarshal(body, &p); err != nil || p.Status != "ok" || p.Items == nil {
		return PostDetail{}, unrecognized(EndpointPostDetail)
	}
	if len(p.Items) == 0 {
		return PostDetail{}, ErrNotFound
	}

	it := p.Items[0]
	pk, ok := it.PK.uint64()
	owner, hasOwner := it.User.owner()
	if !ok || !igdomain.ValidShortcode(it.Code) || it.MediaType == nil || !hasOwner {
		return PostDetail{}, unrecognized(EndpointPostDetail)
	}
	return PostDetail{
		Code:      it.Code,
		PK:        pk,
		MediaType: *it.MediaType,
		Caption:   it.Caption.text(),
		TakenAt:   it.TakenAt,
		PlayCount: it.PlayCount,
		Owner:     owner,
	}, nil
}
