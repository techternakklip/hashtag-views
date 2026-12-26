package instagram

import (
	"bytes"
	"encoding/json"
	"strconv"
)

type idPayload string

func (id *idPayload) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		*id = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*id = idPayload(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*id = idPayload(n.String())
	return nil
}

func (id idPayload) uint64() (uint64, bool) {
	n, err := strconv.ParseUint(string(id), 10, 64)
	return n, err == nil && n > 0
}

type userPayload struct {
	PK        idPayload `json:"pk"`
	Username  string    `json:"username"`
	IsPrivate bool      `json:"is_private"`
}

func (u *userPayload) owner() (Owner, bool) {
	if u == nil || u.PK == "" || u.Username == "" {
		return Owner{}, false
	}
	return Owner{ID: string(u.PK), Username: u.Username, Private: u.IsPrivate}, true
}

type captionPayload struct {
	Text string `json:"text"`
}

func (c *captionPayload) text() string {
	if c == nil {
		return ""
	}
	return c.Text
}

type pageInfoPayload struct {
	HasNextPage bool   `json:"has_next_page"`
	EndCursor   string `json:"end_cursor"`
}
