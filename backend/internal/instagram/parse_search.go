package instagram

import (
	"encoding/json"

	"meta-hashtag-views/internal/igdomain"
)

type searchPayload struct {
	Data *struct {
		TopSerp *struct {
			Edges []struct {
				Node struct {
					Items []searchItemPayload `json:"items"`
				} `json:"node"`
			} `json:"edges"`
			PageInfo *pageInfoPayload `json:"page_info"`
		} `json:"xdt_fbsearch__top_serp_graphql"`
	} `json:"data"`
}

type searchItemPayload struct {
	PK        idPayload       `json:"pk"`
	Code      string          `json:"code"`
	MediaType *int            `json:"media_type"`
	TakenAt   int64           `json:"taken_at"`
	Caption   *captionPayload `json:"caption"`
	User      *userPayload    `json:"user"`
}

func parseSearchPage(body []byte) (SearchPage, error) {
	if blocked := failureIn(EndpointSearch, body); blocked != nil {
		return SearchPage{}, blocked
	}

	var p searchPayload
	if err := json.Unmarshal(body, &p); err != nil || p.Data == nil || p.Data.TopSerp == nil || p.Data.TopSerp.PageInfo == nil {
		return SearchPage{}, unrecognized(EndpointSearch)
	}

	page := SearchPage{
		HasNextPage: p.Data.TopSerp.PageInfo.HasNextPage,
		EndCursor:   p.Data.TopSerp.PageInfo.EndCursor,
	}
	for _, edge := range p.Data.TopSerp.Edges {
		for _, it := range edge.Node.Items {
			pk, ok := it.PK.uint64()
			owner, hasOwner := it.User.owner()
			if !ok || !igdomain.ValidShortcode(it.Code) || it.MediaType == nil || !hasOwner {
				return SearchPage{}, unrecognized(EndpointSearch)
			}
			page.Items = append(page.Items, SearchItem{
				Code:      it.Code,
				PK:        pk,
				MediaType: *it.MediaType,
				Caption:   it.Caption.text(),
				TakenAt:   it.TakenAt,
				Owner:     owner,
			})
		}
	}
	return page, nil
}
