package instagram

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meta-hashtag-views/internal/igdomain"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return body
}

func assertBlocked(t *testing.T, err error, endpoint Endpoint, reason igdomain.StopReason) {
	t.Helper()
	blocked, ok := errors.AsType[*BlockedError](err)
	if !ok {
		t.Fatalf("error = %v, want a BlockedError", err)
	}
	if blocked.Endpoint != endpoint || blocked.Reason != reason {
		t.Errorf("blocked = %s/%s, want %s/%s", blocked.Endpoint, blocked.Reason, endpoint, reason)
	}
}

func TestSearchPageReadsEveryItemWithItsOwnerAndCaption(t *testing.T) {
	page, err := parseSearchPage(fixture(t, "search_top_serp.json"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(page.Items) != 24 {
		t.Fatalf("items = %d, want 24", len(page.Items))
	}
	if !page.HasNextPage || page.EndCursor == "" {
		t.Errorf("page info = %v %q, want a next page with a cursor", page.HasNextPage, page.EndCursor)
	}

	first := page.Items[0]
	if first.Code != "BotTd8HHUyf" || first.PK != 1886249439230512287 || first.MediaType != 2 || first.TakenAt != 1539078976 {
		t.Errorf("first item = %+v", first)
	}
	if first.Owner != (Owner{ID: "1531928231", Username: "catacomb.id"}) {
		t.Errorf("owner = %+v", first.Owner)
	}
	if !strings.Contains(first.Caption, "#starwarsindo") {
		t.Errorf("caption = %q, want the hashtags", first.Caption)
	}

	reels := 0
	for _, it := range page.Items {
		if it.MediaType == MediaTypeVideo {
			reels++
		}
	}
	if reels != 14 {
		t.Errorf("media_type 2 items = %d, want 14 (the rest are photos and carousels)", reels)
	}
}

func TestProfileReelsPageReadsViewsAndPinnedReels(t *testing.T) {
	page, err := parseProfileReelsPage(fixture(t, "profile_clips_pinned_page1.json"), adelheidID)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(page.Reels) != 12 {
		t.Fatalf("reels = %d, want 12", len(page.Reels))
	}
	if !page.HasNextPage || page.EndCursor == "" {
		t.Errorf("page info = %v %q, want a next page with a cursor", page.HasNextPage, page.EndCursor)
	}
	for i, r := range page.Reels {
		if wantPinned := i < 3; r.Pinned != wantPinned {
			t.Errorf("reel %d (%s) pinned = %v, want %v", i, r.Code, r.Pinned, wantPinned)
		}
	}
	collab := page.Reels[2]
	if collab.Code != "DXH56FKkQaw" || collab.PK != 3875320684302370480 || collab.PlayCount == nil || *collab.PlayCount != 1932702 {
		t.Errorf("pinned collab = %+v", collab)
	}
}

const adelheidID = "1945400178"

func TestAReelPinnedOnlyByACollaboratorIsNotPinnedOnTheOwnersTab(t *testing.T) {
	page, err := parseProfileReelsPage(fixture(t, "profile_clips_pinned_page1.json"), "7000000001")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for i, r := range page.Reels {
		if r.Pinned {
			t.Errorf("reel %d (%s) pinned on the tab of 7000000001, want only the owner's own pins to count", i, r.Code)
		}
	}
}

func TestProfileReelsPageOfThreeStillHasANextPage(t *testing.T) {
	page, err := parseProfileReelsPage(fixture(t, "profile_clips_pinned_page2.json"), adelheidID)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(page.Reels) != 3 || !page.HasNextPage {
		t.Errorf("reels = %d, has next = %v; want 3 and true", len(page.Reels), page.HasNextPage)
	}
}

func TestProfileReelsNullPlayCountStaysNull(t *testing.T) {
	body := strings.Replace(string(fixture(t, "profile_clips_page1.json")), `"play_count": 43387`, `"play_count": null`, 1)

	page, err := parseProfileReelsPage([]byte(body), adelheidID)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if page.Reels[0].PlayCount != nil {
		t.Errorf("play count = %d, want nil", *page.Reels[0].PlayCount)
	}
	if page.Reels[1].PlayCount == nil || *page.Reels[1].PlayCount != 4029 {
		t.Errorf("second reel play count = %v, want 4029", page.Reels[1].PlayCount)
	}
}

func TestPostDetailReadsPlayCountCaptionAndOwner(t *testing.T) {
	detail, err := parsePostDetail(fixture(t, "post_detail.json"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if detail.Code != "DgYIAlyBaZ5" || detail.PK != 4042015890504787577 || detail.MediaType != 2 || detail.TakenAt != 1796065901 {
		t.Errorf("detail = %+v", detail)
	}
	if detail.PlayCount == nil || *detail.PlayCount != 4576 {
		t.Errorf("play count = %v, want 4576", detail.PlayCount)
	}
	if !igdomain.HasHashtag(detail.Caption, "ferrari") {
		t.Errorf("caption = %q, want #ferrari", detail.Caption)
	}
	if detail.Owner.Username != "adelheid_dagoat" || detail.Owner.ID != "1945400178" {
		t.Errorf("owner = %+v", detail.Owner)
	}
}

func TestPostDetailWithNoItemsIsNotFound(t *testing.T) {
	_, err := parsePostDetail([]byte(`{"num_results":0,"items":[],"status":"ok"}`))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestFailureResponsesAreBlocks(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		reason igdomain.StopReason
	}{
		{"login required", `{"message":"login_required","status":"fail"}`, igdomain.StopLoginRequired},
		{"require_login flag", `{"message":"Please wait a few minutes before you try again.","require_login":true,"status":"fail"}`, igdomain.StopLoginRequired},
		{"checkpoint", `{"message":"checkpoint_required","checkpoint_url":"/challenge/","status":"fail"}`, igdomain.StopCheckpoint},
		{"rate limited", `{"message":"Please wait a few minutes before you try again.","status":"fail"}`, igdomain.StopRateLimited},
		{"another failure", `{"message":"something new","status":"fail"}`, igdomain.StopUnrecognizedResponse},
		{"graphql errors", `{"errors":[{"message":"execution error"}],"data":null}`, igdomain.StopUnrecognizedResponse},
		{"a login page instead of JSON", `<!DOCTYPE html><html><title>Login • Instagram</title></html>`, igdomain.StopUnrecognizedResponse},
		{"empty body", ``, igdomain.StopUnrecognizedResponse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseSearchPage([]byte(tt.body))
			assertBlocked(t, err, EndpointSearch, tt.reason)
			_, err = parseProfileReelsPage([]byte(tt.body), adelheidID)
			assertBlocked(t, err, EndpointProfileReels, tt.reason)
			_, err = parsePostDetail([]byte(tt.body))
			assertBlocked(t, err, EndpointPostDetail, tt.reason)
		})
	}
}

func TestAShapeTheParserDoesNotKnowIsABlockNeverAnEmptyPage(t *testing.T) {
	tests := []struct {
		name  string
		parse func([]byte) error
		body  string
	}{
		{"search under another field name", func(b []byte) error { _, err := parseSearchPage(b); return err },
			`{"data":{"xdt_fbsearch__top_serp_graphql_v2":{"edges":[],"page_info":{"has_next_page":false}}}}`},
		{"search item without a code", func(b []byte) error { _, err := parseSearchPage(b); return err },
			`{"data":{"xdt_fbsearch__top_serp_graphql":{"edges":[{"node":{"items":[{"pk":"1","media_type":2,"user":{"pk":"9","username":"a"}}]}}],"page_info":{"has_next_page":false}}}}`},
		{"profile reels without page info", func(b []byte) error { _, err := parseProfileReelsPage(b, adelheidID); return err },
			`{"data":{"fetch__XDTUserDict":{"clips_connection":{"edges":[]}}}}`},
		{"search item whose code is not a shortcode", func(b []byte) error { _, err := parseSearchPage(b); return err },
			`{"data":{"xdt_fbsearch__top_serp_graphql":{"edges":[{"node":{"items":[{"pk":"1","code":"x\"><img src=x>","media_type":2,"user":{"pk":"9","username":"a"}}]}}],"page_info":{"has_next_page":false}}}}`},
		{"profile reel whose code is a URL", func(b []byte) error { _, err := parseProfileReelsPage(b, adelheidID); return err },
			`{"data":{"fetch__XDTUserDict":{"clips_connection":{"edges":[{"node":{"media":{"pk":"1","code":"javascript:alert(1)"}}}],"page_info":{"has_next_page":false}}}}}`},
		{"post detail with no items field", func(b []byte) error { _, err := parsePostDetail(b); return err },
			`{"status":"ok"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.parse([]byte(tt.body))
			if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
				t.Errorf("error = %v, want an unrecognized_response block", err)
			}
		})
	}
}

func TestThePageTokensAreReadFromTheRealPageShape(t *testing.T) {
	tokens, err := parsePageTokens(fixture(t, "page_tokens.html"), "17841400000000001")
	if err != nil {
		t.Fatal(err)
	}

	got := tokens.tokens()
	if got.fbDtsg != "NAf-dtsg-FIXTURE-0123456789abcdef:11111:22222" || got.lsd != "lsd-FIXTURE-0123456" || got.av != "17841400000000001" {
		t.Errorf("tokens = %+v, want the page's fb_dtsg and lsd and the given av", got)
	}
}
