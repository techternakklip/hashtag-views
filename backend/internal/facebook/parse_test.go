package facebook

import (
	"errors"
	"os"
	"strings"
	"testing"

	"meta-hashtag-views/internal/igdomain"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestASearchPageOfTheVideosTabIsRead(t *testing.T) {
	page, err := parseSearchPage(fixture(t, "search_videos_p3.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 7 || !page.HasNextPage || !strings.HasPrefix(page.EndCursor, `{"page_number":`) {
		t.Fatalf("page = %d items, next %v, cursor %.20q", len(page.Items), page.HasNextPage, page.EndCursor)
	}
	first := page.Items[0]
	if first.VideoID != "1153198983629713" || first.Owner.ID != "61583068533693" || first.Owner.Name != "Star Wars Slug" ||
		first.CreatedAt != 1780081888 || first.PostID == "" || first.Permalink == "" {
		t.Errorf("first item = %+v", first)
	}
	if !igdomain.HasHashtag(first.Caption, "starwars") {
		t.Errorf("caption %q should carry #starwars", first.Caption)
	}
	if igdomain.HasHashtag(page.Items[1].Caption, "starwars") {
		t.Errorf("caption %q should not carry #starwars", page.Items[1].Caption)
	}
}

func TestASearchBodyWithDeferredChunksIsReadFromItsFirstValue(t *testing.T) {
	body := fixture(t, "search_videos_p0.json")
	if strings.Count(strings.TrimSpace(string(body)), "\n") < 1 {
		t.Fatal("fixture should hold a deferred chunk after the data")
	}
	page, err := parseSearchPage(body)
	if err != nil || len(page.Items) != 7 || page.Items[0].VideoID != "1508166011270611" {
		t.Errorf("page = %+v, err %v", page, err)
	}
}

func TestASearchResultThatIsNotAVideoIsSkipped(t *testing.T) {
	body := `{"data":{"serpResponse":{"results":{"edges":[
		{"rendering_strategy":{"view_model":{"story":{"creation_time":1,"actors":[{"id":"1","name":"a"}],"attachments":[{"media":{"__typename":"Photo","id":"9"}}]}}}},
		{"rendering_strategy":{"view_model":{}}}
	],"page_info":{"has_next_page":false,"end_cursor":""}}}}}`
	page, err := parseSearchPage([]byte(body))
	if err != nil || len(page.Items) != 0 {
		t.Errorf("page = %+v, err %v", page, err)
	}
}

func TestASearchResponseTheParserDoesNotKnowIsUnrecognized(t *testing.T) {
	for name, body := range map[string]string{
		"empty":              ``,
		"other data":         `{"data":{"something":{}}}`,
		"no page info":       `{"data":{"serpResponse":{"results":{"edges":[]}}}}`,
		"video, no owner":    `{"data":{"serpResponse":{"results":{"edges":[{"rendering_strategy":{"view_model":{"story":{"creation_time":1,"actors":[],"attachments":[{"media":{"__typename":"Video","id":"9"}}]}}}}],"page_info":{"has_next_page":false}}}}}`,
		"owner not a number": `{"data":{"serpResponse":{"results":{"edges":[{"rendering_strategy":{"view_model":{"story":{"creation_time":1,"actors":[{"id":"1:x","name":"a"}],"attachments":[{"media":{"__typename":"Video","id":"9"}}]}}}}],"page_info":{"has_next_page":false}}}}}`,
		"no story at all":    `{"data":{"serpResponse":{"results":{"edges":[{"rendering_strategy":{"click_model":{}}}],"page_info":{"has_next_page":false}}}}}`,
		"errors, no data":    `{"errors":[{"message":"x","code":2}],"data":null}`,
	} {
		_, err := parseSearchPage([]byte(body))
		if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
			t.Errorf("%s: err = %v, want unrecognized", name, err)
		}
	}
}

func TestTheFirstReelsPageGivesTheCollectionAndRoundedCounts(t *testing.T) {
	page, err := parseReelsSection(fixture(t, "reels_section.json"), "en")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(page.CollectionID, "YXBwX2NvbGxlY3Rpb24") || page.NoReelsTab || !page.HasNextPage || page.EndCursor == "" || len(page.Reels) != 10 {
		t.Fatalf("page = collection %q, no reels %v, next %v, %d reels", page.CollectionID, page.NoReelsTab, page.HasNextPage, len(page.Reels))
	}
	first, sixth := page.Reels[0], page.Reels[5]
	if first.VideoID != "1506962088235860" || first.CreatedAt != 1797440439 || first.Label != "280K" || first.PlayCount == nil || *first.PlayCount != 280_000 {
		t.Errorf("first reel = %+v", first)
	}
	if sixth.Label != "1.1M" || *sixth.PlayCount != 1_100_000 {
		t.Errorf("sixth reel = %+v", sixth)
	}
	for i := 1; i < len(page.Reels); i++ {
		if page.Reels[i].CreatedAt > page.Reels[i-1].CreatedAt {
			t.Errorf("reels are not newest first at %d", i)
		}
	}
}

func TestALaterReelsPageIsRead(t *testing.T) {
	page, err := parseReelsNext(fixture(t, "reels_next.json"), "en")
	if err != nil {
		t.Fatal(err)
	}
	last := page.Reels[len(page.Reels)-1]
	if len(page.Reels) != 10 || !page.HasNextPage || last.VideoID != "1610232793555486" || last.Label != "1.7M" || *last.PlayCount != 1_700_000 {
		t.Errorf("page = %d reels, next %v, last %+v", len(page.Reels), page.HasNextPage, last)
	}
}

func TestAnOwnerWithNoReelsSectionHasNoReelsTab(t *testing.T) {
	for _, body := range []string{`{"data":{"node":null}}`, `{"data":{"node":{"section_type":"ABOUT"}}}`} {
		page, err := parseReelsSection([]byte(body), "en")
		if err != nil || !page.NoReelsTab {
			t.Errorf("%s: page %+v err %v, want no Reels tab", body, page, err)
		}
	}
}

func TestAReelsResponseTheParserDoesNotKnowIsUnrecognized(t *testing.T) {
	cases := map[string]func([]byte) (ReelsPage, error){
		`{"data":{"node":{"section_type":"REELS"}}}`: func(b []byte) (ReelsPage, error) { return parseReelsSection(b, "en") },
		`{"data":{"node":{"section_type":"REELS","nav_collections":{"nodes":[{"id":"x"}]},"all_collections":{"nodes":[]}}}}`: func(b []byte) (ReelsPage, error) { return parseReelsSection(b, "en") },
		`{"data":{"node":{}}}`: func(b []byte) (ReelsPage, error) { return parseReelsNext(b, "en") },
		`{"data":{"node":{"aggregated_fb_shorts":{"edges":[{"profile_reel_node":{"node":{"creation_time":1}}}],"page_info":{}}}}}`: func(b []byte) (ReelsPage, error) { return parseReelsNext(b, "en") },
	}
	for body, parse := range cases {
		_, err := parse([]byte(body))
		if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
			t.Errorf("%s: err = %v, want unrecognized", body, err)
		}
	}
}

func TestAMissingOrUnknownLabelLeavesThePlayCountNilNeverZero(t *testing.T) {
	body := `{"data":{"node":{"aggregated_fb_shorts":{"edges":[
		{"profile_reel_node":{"node":{"creation_time":2,"video":{"id":"1"},"attachments":[{"media":{}}]}}},
		{"profile_reel_node":{"node":{"creation_time":1,"video":{"id":"2"},"attachments":[{"media":{"play_count_reduced":"lots"}}]}}}
	],"page_info":{"has_next_page":false}}}}}`
	page, err := parseReelsNext([]byte(body), "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range page.Reels {
		if r.PlayCount != nil {
			t.Errorf("reel %s play count = %d, want nil", r.VideoID, *r.PlayCount)
		}
	}
	if page.Reels[1].Label != "lots" {
		t.Errorf("label = %q, want the raw label kept", page.Reels[1].Label)
	}
}

func TestARoundedLabelIsParsedInTheAccountsLanguage(t *testing.T) {
	cases := []struct {
		label, lang string
		want        int64
		ok          bool
	}{
		{"950", "en", 950, true},
		{"229K", "en", 229_000, true},
		{"1.7M", "en", 1_700_000, true},
		{"19M", "en", 19_000_000, true},
		{"2B", "en", 2_000_000_000, true},
		{"1,234", "en", 1234, true},
		{"1.25K", "en", 1250, true},
		{"229k", "en", 229_000, true},
		{"229 rb", "id", 229_000, true},
		{"229\u00a0rb", "id", 229_000, true},
		{"1,7 jt", "id", 1_700_000, true},
		{"1,7 M", "id", 1_700_000_000, true},
		{"1.234", "id", 1234, true},
		{"1.7", "en", 0, false},
		{"229 rb", "en", 0, false},
		{"1.7M", "id", 0, false},
		{"", "en", 0, false},
		{"lots", "en", 0, false},
		{"229K", "fr", 0, false},
		{"1.2345K", "en", 0, false},
	}
	for _, c := range cases {
		got, ok := ParsePlayCountLabel(c.label, c.lang)
		if ok != c.ok || got != c.want {
			t.Errorf("ParsePlayCountLabel(%q, %s) = %d, %v; want %d, %v", c.label, c.lang, got, ok, c.want, c.ok)
		}
	}
}
