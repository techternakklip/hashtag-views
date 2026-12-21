package fbengine_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/fbengine"
	"meta-hashtag-views/internal/igdomain"
)

const (
	tag = "starwars"
	day = int64(24 * 60 * 60)
	now = int64(1_796_000_000)
)

var defaultLimits = fbengine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 40, MaxProfilePages: 10}

var (
	alice = facebook.Owner{ID: "1001", Name: "Alice"}
	bob   = facebook.Owner{ID: "1002", Name: "Bob"}
	cara  = facebook.Owner{ID: "1003", Name: "Cara"}
)

// ---- hand-made Facebook pages ----

type found struct {
	id      string
	owner   facebook.Owner
	created int64
	caption string
}

// tagged is a search result whose caption carries #starwars.
func tagged(id string, owner facebook.Owner, created int64) found {
	return found{id: id, owner: owner, created: created, caption: "Hello there #StarWars #fyp"}
}

type onTab struct {
	id      string
	created int64
	label   string
}

func reel(id string, created int64, label string) onTab { return onTab{id, created, label} }

func searchBody(t *testing.T, endCursor string, items ...found) []byte {
	t.Helper()
	edges := make([]any, len(items))
	for i, it := range items {
		edges[i] = map[string]any{"rendering_strategy": map[string]any{"view_model": map[string]any{"story": map[string]any{
			"post_id":        "p" + it.id,
			"creation_time":  it.created,
			"permalink_url":  "https://www.facebook.com/reel/" + it.id,
			"actors":         []any{map[string]any{"id": it.owner.ID, "name": it.owner.Name}},
			"attachments":    []any{map[string]any{"media": map[string]any{"__typename": "Video", "id": it.id}}},
			"comet_sections": map[string]any{"content": map[string]any{"story": map[string]any{"message": map[string]any{"text": it.caption}}}},
		}}}}
	}
	return marshal(t, map[string]any{"data": map[string]any{"serpResponse": map[string]any{"results": map[string]any{
		"edges": edges, "page_info": pageInfo(endCursor),
	}}}})
}

func shorts(endCursor string, reels []onTab) map[string]any {
	edges := make([]any, len(reels))
	for i, r := range reels {
		media := map[string]any{}
		if r.label != "" {
			media["play_count_reduced"] = r.label
		}
		edges[i] = map[string]any{"profile_reel_node": map[string]any{"node": map[string]any{
			"creation_time": r.created,
			"video":         map[string]any{"id": r.id},
			"attachments":   []any{map[string]any{"media": media}},
		}}}
	}
	return map[string]any{"edges": edges, "page_info": pageInfo(endCursor)}
}

func pageInfo(endCursor string) map[string]any {
	return map[string]any{"has_next_page": endCursor != "", "end_cursor": endCursor}
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type world struct {
	t *testing.T
	p *facebook.FixtureProvider
}

func newWorld(t *testing.T) *world {
	return &world{t: t, p: facebook.NewFixtureProvider(os.DirFS("../facebook/testdata"))}
}

func (w *world) search(cursor, endCursor string, items ...found) {
	w.p.ServeBody(facebook.EndpointSearch, facebook.SearchKey(tag, cursor), searchBody(w.t, endCursor, items...))
}

// tab serves page n (from 1) of an owner's Reels tab. Page n is asked for with
// cursor "c<n-1>"; unless last, it points on to "c<n>".
func (w *world) tab(owner facebook.Owner, n int, last bool, reels ...onTab) {
	end := fmt.Sprintf("c%d", n)
	if last {
		end = ""
	}
	if n == 1 {
		body := marshal(w.t, map[string]any{"data": map[string]any{"node": map[string]any{
			"section_type":    "REELS",
			"nav_collections": map[string]any{"nodes": []any{map[string]any{"id": "col-" + owner.ID}}},
			"all_collections": map[string]any{"nodes": []any{map[string]any{"style_renderer": map[string]any{"collection": map[string]any{
				"aggregated_fb_shorts": shorts(end, reels),
			}}}}},
		}}})
		w.p.ServeBody(facebook.EndpointReelsSection, facebook.ReelsKey(owner.ID, ""), body)
		return
	}
	body := marshal(w.t, map[string]any{"data": map[string]any{"node": map[string]any{"aggregated_fb_shorts": shorts(end, reels)}}})
	w.p.ServeBody(facebook.EndpointReelsNext, facebook.ReelsKey(owner.ID, fmt.Sprintf("c%d", n-1)), body)
}

func (w *world) failTab(owner facebook.Owner, err error) {
	w.p.Fail(facebook.EndpointReelsSection, facebook.ReelsKey(owner.ID, ""), err)
}

// reelsCalls lists the owners whose Reels tab was asked for, one entry a page.
func (w *world) reelsCalls() []string {
	var owners []string
	for _, c := range w.p.Calls() {
		if c.Endpoint == facebook.EndpointReelsSection || c.Endpoint == facebook.EndpointReelsNext {
			owners = append(owners, c.Key)
		}
	}
	return owners
}

func (w *world) searchCalls() int {
	n := 0
	for _, c := range w.p.Calls() {
		if c.Endpoint == facebook.EndpointSearch {
			n++
		}
	}
	return n
}

func (w *world) run(limits fbengine.Limits, opts fbengine.Options) fbengine.Result {
	w.t.Helper()
	result, err := fbengine.RunWith(context.Background(), w.p, tag, limits, opts)
	if err != nil {
		w.t.Fatalf("run: %v", err)
	}
	return result
}

// ---- what a Reel should end as ----

type want struct {
	status igdomain.ReelStatus
	views  int64
}

func counted(views int64) want                { return want{igdomain.ReelCounted, views} }
func leftOut(status igdomain.ReelStatus) want { return want{status: status} }

func assertReels(t *testing.T, reels []fbengine.Reel, wants map[string]want) {
	t.Helper()
	got := map[string]want{}
	for _, r := range reels {
		w := want{status: r.Status}
		if r.PlayCount != nil {
			w.views = *r.PlayCount
		}
		got[r.VideoID] = w
	}
	if !reflect.DeepEqual(got, wants) {
		t.Errorf("reels = %v, want %v", got, wants)
	}
}

func assertStop(t *testing.T, result fbengine.Result, reason igdomain.StopReason) {
	t.Helper()
	if result.StopReason != reason {
		t.Errorf("stop reason = %q, want %q", result.StopReason, reason)
	}
}

// ---- UC2: search ----

func TestOnlyAResultWithTheExactHashtagInItsCaptionIsKept(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		tagged("v1", alice, now),
		found{id: "v2", owner: alice, created: now, caption: "fan edit #starwarsfan"},
		found{id: "v3", owner: alice, created: now, caption: "no hashtag, just starwars"},
		found{id: "v4", owner: alice, created: now, caption: "#STARWARS."},
	)
	w.tab(alice, 1, true, reel("v1", now, "1K"), reel("v4", now, "2K"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v4": counted(2000)})
}

func TestAResultSeenTwiceInOneSearchIsKeptOnce(t *testing.T) {
	w := newWorld(t)
	w.search("", "s1", tagged("v1", alice, now))
	w.search("s1", "", tagged("v1", alice, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))

	result := w.run(defaultLimits, fbengine.Options{})

	if len(result.Reels) != 1 {
		t.Errorf("reels = %d, want 1", len(result.Reels))
	}
}

func TestTheTagMayBeGivenWithItsHash(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))

	result, err := fbengine.Run(context.Background(), w.p, "#"+tag, defaultLimits)

	if err != nil || result.Tag != tag {
		t.Fatalf("tag %q, err %v", result.Tag, err)
	}
	assertReels(t, result.Reels, map[string]want{"v1": counted(1000)})
}

func TestSearchStopsAtMaxSearchPages(t *testing.T) {
	w := newWorld(t)
	w.search("", "s1", tagged("v1", alice, now))
	w.search("s1", "s2", tagged("v2", alice, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"), reel("v2", now, "1K"))

	w.run(fbengine.Limits{MaxSearchPages: 2}, fbengine.Options{})

	if w.searchCalls() != 2 {
		t.Errorf("search pages = %d, want 2", w.searchCalls())
	}
}

func TestSearchStopsAfterPagesInARowWithNoNewReelEvenWhenFacebookHasMore(t *testing.T) {
	w := newWorld(t)
	w.search("", "s1", tagged("v1", alice, now))
	w.search("s1", "s2", found{id: "x1", owner: bob, created: now, caption: "untagged"})
	w.search("s2", "s3", found{id: "x2", owner: bob, created: now, caption: "untagged"})
	w.search("s3", "s4")
	w.tab(alice, 1, true, reel("v1", now, "1K"))

	w.run(fbengine.Limits{StopSearchAfterEmptyPages: 3}, fbengine.Options{})

	if w.searchCalls() != 4 {
		t.Errorf("search pages = %d, want 4 (1 with a Reel, then 3 empty)", w.searchCalls())
	}
}

func TestAPageWithANewReelResetsTheEmptyPageCount(t *testing.T) {
	w := newWorld(t)
	w.search("", "s1")
	w.search("s1", "s2", tagged("v1", alice, now))
	w.search("s2", "s3")
	w.search("s3", "", tagged("v2", alice, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"), reel("v2", now, "1K"))

	result := w.run(fbengine.Limits{StopSearchAfterEmptyPages: 2}, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v2": counted(1000)})
}

func TestAnUnlimitedRunKeepsSearchingPastTheNormalPageLimitUntilSearchEnds(t *testing.T) {
	w := newWorld(t)
	items := map[string]want{}
	var reels []onTab
	for i := range 8 {
		cursor, end := fmt.Sprintf("s%d", i), fmt.Sprintf("s%d", i+1)
		if i == 0 {
			cursor = ""
		}
		if i == 7 {
			end = ""
		}
		id := fmt.Sprintf("v%d", i)
		w.search(cursor, end, tagged(id, alice, now))
		reels = append(reels, reel(id, now, "1K"))
		items[id] = counted(1000)
	}
	w.tab(alice, 1, true, reels...)

	result := w.run(fbengine.Limits{MaxSearchPages: 5, StopSearchAfterEmptyPages: 10}.Unlimited(), fbengine.Options{})

	if w.searchCalls() != 8 {
		t.Errorf("search pages = %d, want 8", w.searchCalls())
	}
	assertReels(t, result.Reels, items)
}

func TestASearchResponseTheParserDoesNotKnowStopsTheRunInsteadOfGivingZero(t *testing.T) {
	w := newWorld(t)
	w.p.ServeBody(facebook.EndpointSearch, facebook.SearchKey(tag, ""), []byte(`{"data":{"somethingElse":{}}}`))

	result := w.run(defaultLimits, fbengine.Options{})

	assertStop(t, result, igdomain.StopUnrecognizedResponse)
}

func TestLimitsThatCouldSearchForeverAreRefused(t *testing.T) {
	_, err := fbengine.Run(context.Background(), newWorld(t).p, tag, fbengine.Limits{})

	if err == nil {
		t.Error("a run with no search page limit and no empty-page stop was accepted")
	}
}

// ---- UC3: owners ----

func TestEveryTargetFoundStopsTheCrawl(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-day), tagged("v2", alice, now-2*day))
	w.tab(alice, 1, false, reel("v1", now-day, "1K"), reel("x", now-day-1, "5K"))
	w.tab(alice, 2, false, reel("v2", now-2*day, "2K"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v2": counted(2000)})
	if got := w.reelsCalls(); len(got) != 2 {
		t.Errorf("reels pages = %v, want 2", got)
	}
	if result.OwnersChecked != 1 || result.Stopped() {
		t.Errorf("owners checked %d, stop %q", result.OwnersChecked, result.StopReason)
	}
}

func TestTwoTargetsPageTheReelsTabByCursorWhateverThePageSize(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-day), tagged("v2", alice, now-3*day))
	w.tab(alice, 1, false, reel("v1", now-day, "1K"))
	w.tab(alice, 2, false, reel("a", now-2*day, "1K"), reel("b", now-2*day-1, "1K"), reel("c", now-2*day-2, "1K"))
	w.tab(alice, 3, false, reel("v2", now-3*day, "3K"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v2": counted(3000)})
	want := []string{"1001|", "1001|c1", "1001|c2"}
	if got := w.reelsCalls(); !reflect.DeepEqual(got, want) {
		t.Errorf("reels pages = %v, want %v", got, want)
	}
}

func TestAReelOlderThanTheOldestTargetStopsTheCrawlAndTheRestIsNotFound(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-5*day))
	w.tab(alice, 1, false, reel("a", now-day, "1K"), reel("b", now-2*day, "1K"))
	w.tab(alice, 2, false, reel("c", now-3*day, "1K"), reel("d", now-7*day, "1K"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelNotFound)})
	if got := w.reelsCalls(); len(got) != 2 {
		t.Errorf("reels pages = %v, want 2", got)
	}
}

func TestAReelLessThanADayOlderThanTheTargetDoesNotStopTheCrawl(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-5*day))
	w.tab(alice, 1, false, reel("a", now-5*day-day/2, "1K"))
	w.tab(alice, 2, false, reel("v1", now-5*day-day/2-1, "9K"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": counted(9000)})
}

func TestAPinnedOldReelAtTheTopDoesNotStopTheCrawl(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-2*day))
	w.tab(alice, 1, false, reel("pinned", now-300*day, "9M"), reel("a", now-day, "1K"))
	w.tab(alice, 2, false, reel("v1", now-2*day, "4K"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": counted(4000)})
}

func TestNoNextPageStopsTheCrawlAndTheRestIsNotFound(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-2*day))
	w.tab(alice, 1, true, reel("a", now-day, "1K"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelNotFound)})
	assertStop(t, result, "")
}

func TestAnOwnerWithNoReelsSectionLeavesItsReelsNotFound(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now), tagged("v2", bob, now))
	w.p.ServeBody(facebook.EndpointReelsSection, facebook.ReelsKey(alice.ID, ""), []byte(`{"data":{"node":null}}`))
	w.tab(bob, 1, true, reel("v2", now, "2K"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelNotFound), "v2": counted(2000)})
	assertStop(t, result, "")
}

func TestMaxProfilePagesStopsTheCrawlAndTheRestIsLimitReachedWhileTheRunGoesOn(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-10*day), tagged("v2", bob, now))
	w.tab(alice, 1, false, reel("a", now-day, "1K"))
	w.tab(alice, 2, false, reel("b", now-2*day, "1K"))
	w.tab(bob, 1, true, reel("v2", now, "2K"))

	result := w.run(fbengine.Limits{MaxSearchPages: 5, MaxProfilePages: 2}, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelLimitReached), "v2": counted(2000)})
	assertStop(t, result, "")
}

func TestAnUnlimitedRunStopsAnOwnersReelsTabAfterPagesInARowWithoutATargetAndTheRestIsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-100*day))
	for n := 1; n <= 4; n++ {
		w.tab(alice, n, false, reel(fmt.Sprintf("a%d", n), now-int64(n)*day, "1K"))
	}

	result := w.run(fbengine.Limits{StopSearchAfterEmptyPages: 10, StopProfileAfterEmptyPages: 3}, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelLimitReached)})
	if got := w.reelsCalls(); len(got) != 3 {
		t.Errorf("reels pages = %v, want 3", got)
	}
}

func TestAPageWithATargetResetsTheReelsTabEmptyPageCount(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-2*day), tagged("v2", alice, now-10*day))
	w.tab(alice, 1, false, reel("a", now-day, "1K"))
	w.tab(alice, 2, false, reel("v1", now-2*day, "1K"))
	w.tab(alice, 3, false, reel("b", now-3*day, "1K"))
	w.tab(alice, 4, false, reel("v2", now-10*day, "2K"))

	result := w.run(fbengine.Limits{StopSearchAfterEmptyPages: 10, StopProfileAfterEmptyPages: 2}, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v2": counted(2000)})
}

func TestOwnersWithMoreTargetsAreCrawledFirst(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now), tagged("v2", bob, now), tagged("v3", bob, now), tagged("v4", cara, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))
	w.tab(bob, 1, true, reel("v2", now, "1K"), reel("v3", now, "1K"))
	w.tab(cara, 1, true, reel("v4", now, "1K"))

	w.run(defaultLimits, fbengine.Options{})

	want := []string{"1002|", "1001|", "1003|"}
	if got := w.reelsCalls(); !reflect.DeepEqual(got, want) {
		t.Errorf("owner order = %v, want %v", got, want)
	}
}

func TestTheOwnerCapEndsTheRunAsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now), tagged("v2", bob, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))
	w.tab(bob, 1, true, reel("v2", now, "2K"))

	result := w.run(fbengine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 1}, fbengine.Options{})

	assertStop(t, result, igdomain.StopLimitReached)
	assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v2": leftOut(igdomain.ReelLimitReached)})
}

func TestAnUnlimitedRunHasNoOwnerCap(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now), tagged("v2", bob, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))
	w.tab(bob, 1, true, reel("v2", now, "2K"))

	result := w.run(fbengine.Limits{MaxOwnersPerRun: 1, StopSearchAfterEmptyPages: 10}.Unlimited(), fbengine.Options{})

	assertStop(t, result, "")
	assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v2": counted(2000)})
}

// ---- UC3: known Reels from earlier runs ----

func knownReel(id string, owner facebook.Owner) fbengine.Reel {
	old := int64(1)
	return fbengine.Reel{VideoID: id, Owner: owner, PlayCount: &old, Status: igdomain.ReelCounted}
}

func TestAKnownReelOnACrawledPageIsRefreshed(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-2*day))
	w.tab(alice, 1, false, reel("k1", now-day, "7.5K"), reel("v1", now-2*day, "1K"))

	result := w.run(defaultLimits, fbengine.Options{Known: []fbengine.Reel{knownReel("k1", alice)}})

	assertReels(t, result.Refreshed, map[string]want{"k1": counted(7500)})
	if result.Refreshed[0].Label != "7.5K" {
		t.Errorf("label = %q", result.Refreshed[0].Label)
	}
}

func TestAKnownReelNeverExtendsTheCrawl(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-day))
	w.tab(alice, 1, false, reel("v1", now-day, "1K"))
	w.tab(alice, 2, false, reel("k1", now-2*day, "2K"))

	result := w.run(defaultLimits, fbengine.Options{Known: []fbengine.Reel{knownReel("k1", alice)}})

	if len(result.Refreshed) != 0 || len(w.reelsCalls()) != 1 {
		t.Errorf("refreshed %v after %v", result.Refreshed, w.reelsCalls())
	}
}

func TestAnOwnerWithOnlyKnownReelsIsNotCrawled(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))

	w.run(defaultLimits, fbengine.Options{Known: []fbengine.Reel{knownReel("k1", cara)}})

	if got := w.reelsCalls(); !reflect.DeepEqual(got, []string{"1001|"}) {
		t.Errorf("reels pages = %v, want only Alice", got)
	}
}

func TestAKnownReelFoundAgainBySearchIsATargetNotARefresh(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now))
	w.tab(alice, 1, true, reel("v1", now, "3K"))

	result := w.run(defaultLimits, fbengine.Options{Known: []fbengine.Reel{knownReel("v1", alice)}})

	assertReels(t, result.Reels, map[string]want{"v1": counted(3000)})
	if len(result.Refreshed) != 0 {
		t.Errorf("refreshed = %v, want none", result.Refreshed)
	}
}

// ---- UC4: counts ----

func TestARoundedLabelIsKeptBesideItsNumberAndAMissingOneIsViewsHiddenNeverZero(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now), tagged("v2", alice, now), tagged("v3", alice, now))
	w.tab(alice, 1, true, reel("v1", now, "1.2M"), reel("v2", now, ""), reel("v3", now, "lots"))

	result := w.run(defaultLimits, fbengine.Options{})

	assertReels(t, result.Reels, map[string]want{
		"v1": counted(1_200_000), "v2": leftOut(igdomain.ReelViewsHidden), "v3": leftOut(igdomain.ReelViewsHidden),
	})
	labels := map[string]string{}
	for _, r := range result.Reels {
		labels[r.VideoID] = r.Label
	}
	if !reflect.DeepEqual(labels, map[string]string{"v1": "1.2M", "v2": "", "v3": "lots"}) {
		t.Errorf("labels = %v", labels)
	}
	s := fbengine.Summarize(result.Reels)
	if s.TotalViews != 1_200_000 || s.Counted != 1 || s.LeftOut[igdomain.ReelViewsHidden] != 2 {
		t.Errorf("summary = %+v", s)
	}
}

// ---- UC5 and UC7: stops ----

func TestABlockStopsTheRunAndKeepsWhatWasGathered(t *testing.T) {
	for _, reason := range []igdomain.StopReason{
		igdomain.StopLoginRequired, igdomain.StopCheckpoint, igdomain.StopRateLimited, igdomain.StopUnrecognizedResponse,
	} {
		t.Run(string(reason), func(t *testing.T) {
			w := newWorld(t)
			w.search("", "", tagged("v1", alice, now), tagged("v2", bob, now))
			w.tab(alice, 1, true, reel("v1", now, "1K"))
			w.failTab(bob, &facebook.BlockedError{Endpoint: facebook.EndpointReelsSection, Reason: reason})

			result := w.run(defaultLimits, fbengine.Options{})

			assertStop(t, result, reason)
			assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v2": leftOut(igdomain.ReelBlocked)})
		})
	}
}

func TestARequestCapFromTheProviderEndsTheRunAsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now))
	w.failTab(alice, fmt.Errorf("reels: %w", facebook.ErrLimitReached))

	result := w.run(defaultLimits, fbengine.Options{})

	assertStop(t, result, igdomain.StopLimitReached)
	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelLimitReached)})
}

func TestFacebookUnreachableStopsTheRun(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now))
	w.failTab(alice, facebook.ErrUnreachable)

	result := w.run(defaultLimits, fbengine.Options{})

	assertStop(t, result, igdomain.StopUnreachable)
	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelUnreachable)})
}

func TestFacebookServerErrorStopsTheRunAsServerErrorNotUnreachable(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now))
	w.failTab(alice, facebook.ErrServerError)

	result := w.run(defaultLimits, fbengine.Options{})

	assertStop(t, result, igdomain.StopServerError)
	// The Reel itself was not looked at, as with a network failure.
	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelUnreachable)})
}

func TestAnErrorOfOurOwnIsReturnedNotTurnedIntoAStop(t *testing.T) {
	w := newWorld(t)
	ours := errors.New("disk full")
	w.p.Fail(facebook.EndpointSearch, facebook.SearchKey(tag, ""), ours)

	_, err := fbengine.Run(context.Background(), w.p, tag, defaultLimits)

	if !errors.Is(err, ours) {
		t.Errorf("err = %v, want %v", err, ours)
	}
}

func TestAStopRequestedByAPersonEndsTheRunAsCancelledAndKeepsWhatWasRead(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now), tagged("v2", bob, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))
	w.tab(bob, 1, true, reel("v2", now, "2K"))
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	result, err := fbengine.RunWith(ctx, w.p, tag, defaultLimits, fbengine.Options{Progress: func(p fbengine.Progress) {
		if p.Step == fbengine.StepOwners && p.OwnersDone == 1 {
			cancel(facebook.ErrStopRequested)
		}
	}})

	if err != nil {
		t.Fatal(err)
	}
	assertStop(t, result, igdomain.StopCancelled)
	assertReels(t, result.Reels, map[string]want{"v1": counted(1000), "v2": leftOut(igdomain.ReelCancelled)})
	if got := w.reelsCalls(); !reflect.DeepEqual(got, []string{"1001|"}) {
		t.Errorf("reels pages = %v, want no request after the stop", got)
	}
}

func TestAStopDuringSearchEndsTheRunAsCancelled(t *testing.T) {
	w := newWorld(t)
	w.search("", "s1", tagged("v1", alice, now))
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	result, err := fbengine.RunWith(ctx, w.p, tag, defaultLimits, fbengine.Options{Progress: func(p fbengine.Progress) {
		if p.SearchPages == 1 {
			cancel(facebook.ErrStopRequested)
		}
	}})

	if err != nil {
		t.Fatal(err)
	}
	assertStop(t, result, igdomain.StopCancelled)
	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelCancelled)})
	if w.searchCalls() != 1 || len(w.reelsCalls()) != 0 {
		t.Errorf("calls = %v", w.p.Calls())
	}
}

// ---- UC6: finish search early ----

func finishAfterFirstPage() fbengine.Options {
	var finish context.CancelCauseFunc
	return fbengine.Options{
		BeginSearch: func(ctx context.Context) (context.Context, func()) {
			searchCtx, cancel := context.WithCancelCause(ctx)
			finish = cancel
			return searchCtx, func() { cancel(nil) }
		},
		Progress: func(p fbengine.Progress) {
			if p.Step == fbengine.StepSearch && p.SearchPages == 1 {
				finish(fbengine.ErrSearchFinished)
			}
		},
	}
}

func TestFinishingSearchGoesOnToTheOwnersWithTheReelsFoundSoFar(t *testing.T) {
	w := newWorld(t)
	w.search("", "s1", tagged("v1", alice, now))
	w.search("s1", "", tagged("v2", bob, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))

	result := w.run(defaultLimits, finishAfterFirstPage())

	assertStop(t, result, "")
	assertReels(t, result.Reels, map[string]want{"v1": counted(1000)})
	if w.searchCalls() != 1 {
		t.Errorf("search pages = %d, want 1", w.searchCalls())
	}
}

func TestFinishingSearchLeavesKnownReelsOut(t *testing.T) {
	w := newWorld(t)
	w.search("", "s1", tagged("v1", alice, now-2*day))
	w.tab(alice, 1, true, reel("k1", now-day, "5K"), reel("v1", now-2*day, "1K"))
	opts := finishAfterFirstPage()
	opts.Known = []fbengine.Reel{knownReel("k1", alice)}

	result := w.run(defaultLimits, opts)

	if len(result.Refreshed) != 0 {
		t.Errorf("refreshed = %v, want none after finish-search", result.Refreshed)
	}
}

// ---- progress ----

func TestProgressReportsEverySearchPageAndEveryReelsTabPageOfTheOwnerBeingCrawled(t *testing.T) {
	w := newWorld(t)
	w.search("", "s1", tagged("v1", alice, now-day))
	w.search("s1", "", tagged("v2", alice, now-2*day))
	w.tab(alice, 1, false, reel("v1", now-day, "1K"), reel("a", now-day-1, "1K"))
	w.tab(alice, 2, false, reel("v2", now-2*day, "1K"))
	var got []fbengine.Progress

	w.run(defaultLimits, fbengine.Options{Progress: func(p fbengine.Progress) { got = append(got, p) }})

	want := []fbengine.Progress{
		{Step: fbengine.StepSearch},
		{Step: fbengine.StepSearch, ReelsFound: 1, SearchPages: 1},
		{Step: fbengine.StepSearch, ReelsFound: 2, SearchPages: 2},
		{Step: fbengine.StepOwners, ReelsFound: 2, SearchPages: 2, OwnersTotal: 1},
		{Step: fbengine.StepOwners, ReelsFound: 2, SearchPages: 2, OwnersTotal: 1, CurrentOwner: "Alice", ActiveOwners: activeAlice(0)},
		{Step: fbengine.StepOwners, ReelsFound: 2, SearchPages: 2, OwnersTotal: 1, CurrentOwner: "Alice", Page: 1, ReelsRead: 2, ActiveOwners: activeAlice(1)},
		{Step: fbengine.StepOwners, ReelsFound: 2, SearchPages: 2, OwnersTotal: 1, CurrentOwner: "Alice", Page: 2, ReelsRead: 3, ActiveOwners: activeAlice(2)},
		{Step: fbengine.StepOwners, ReelsFound: 2, SearchPages: 2, OwnersTotal: 1, OwnersDone: 1, ReelsRead: 3},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("progress =\n%+v\nwant\n%+v", got, want)
	}
}

func activeAlice(page int) []fbengine.ActiveOwner {
	return []fbengine.ActiveOwner{{OwnerID: "1001", Owner: "Alice", Page: page}}
}

func TestEachOwnerIsAnnouncedWhenCheckedAndWhenDoneWithTheReelsRead(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now), tagged("v2", alice, now), tagged("v3", bob, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"))
	w.tab(bob, 1, true, reel("v3", now, "1K"))
	var got []fbengine.OwnerEvent

	w.run(defaultLimits, fbengine.Options{Owner: func(e fbengine.OwnerEvent) { got = append(got, e) }})

	want := []fbengine.OwnerEvent{
		{Kind: fbengine.OwnerChecking, OwnerID: "1001", Owner: "Alice"},
		{Kind: fbengine.OwnerDone, OwnerID: "1001", Owner: "Alice", Reels: 1},
		{Kind: fbengine.OwnerChecking, OwnerID: "1002", Owner: "Bob"},
		{Kind: fbengine.OwnerDone, OwnerID: "1002", Owner: "Bob", Reels: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}
