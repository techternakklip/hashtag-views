package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

const tag = "cars"

var defaultLimits = engine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 40, MaxProfilePages: 10}

var (
	adelheid = instagram.Owner{ID: "1945400178", Username: "adelheid_dagoat"}
	prince   = instagram.Owner{ID: "9785350534", Username: "prince_flackoo"}
	garvin   = instagram.Owner{ID: "1475865376", Username: "garvin_toys"}
)

type searchItem struct {
	code  string
	pk    uint64
	owner instagram.Owner
}

func reel(code string, pk uint64, owner instagram.Owner) searchItem {
	return searchItem{code: code, pk: pk, owner: owner}
}

func handmadeSearchPage(t *testing.T, endCursor string, items ...searchItem) []byte {
	t.Helper()
	payload := make([]map[string]any, len(items))
	for i, it := range items {
		payload[i] = map[string]any{
			"pk":         fmt.Sprint(it.pk),
			"code":       it.code,
			"media_type": 2,
			"taken_at":   1796000000,
			"caption":    map[string]any{"text": "Flyby #" + tag + " #v12"},
			"user": map[string]any{
				"pk": it.owner.ID, "id": it.owner.ID, "username": it.owner.Username, "is_private": it.owner.Private,
			},
		}
	}
	body, err := json.Marshal(map[string]any{
		"data": map[string]any{
			"xdt_fbsearch__top_serp_graphql": map[string]any{
				"edges":     []any{map[string]any{"node": map[string]any{"items": payload}}},
				"page_info": map[string]any{"has_next_page": endCursor != "", "end_cursor": endCursor},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

type world struct {
	t *testing.T
	p *instagram.FixtureProvider
}

func newWorld(t *testing.T) *world {
	return &world{t: t, p: instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))}
}

func (w *world) search(cursor, endCursor string, items ...searchItem) {
	w.p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, cursor), handmadeSearchPage(w.t, endCursor, items...))
}

func (w *world) reelsTab(owner instagram.Owner, cursor, file string) {
	w.t.Helper()
	if err := w.p.Serve(instagram.EndpointProfileReels, instagram.ProfileReelsKey(owner.ID, cursor), file); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) reelsTabBody(owner instagram.Owner, cursor string, body []byte) {
	w.p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(owner.ID, cursor), body)
}

func (w *world) adelheidPages() {
	w.reelsTab(adelheid, "", "profile_clips_pinned_page1.json")
	w.reelsTab(adelheid, endCursorOf(w.t, "profile_clips_pinned_page1.json"), "profile_clips_pinned_page2.json")
}

func (w *world) princePages() {
	w.reelsTab(prince, "", "profile_clips_page1.json")
	w.reelsTab(prince, endCursorOf(w.t, "profile_clips_page1.json"), "profile_clips_page2.json")
}

func (w *world) run(limits engine.Limits) engine.Result {
	w.t.Helper()
	result, err := engine.Run(context.Background(), w.p, tag, limits)
	if err != nil {
		w.t.Fatalf("run: %v", err)
	}
	return result
}

func (w *world) assertCalls(want ...instagram.Call) {
	w.t.Helper()
	if got := w.p.Calls(); !slices.Equal(got, want) {
		w.t.Errorf("requests:\n got  %v\n want %v", got, want)
	}
}

func fixtureBody(t *testing.T, file string) []byte {
	t.Helper()
	body, err := os.ReadFile("../instagram/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func endCursorOf(t *testing.T, file string) string {
	t.Helper()
	var page struct {
		Data struct {
			User struct {
				Clips struct {
					PageInfo struct {
						EndCursor string `json:"end_cursor"`
					} `json:"page_info"`
				} `json:"clips_connection"`
			} `json:"fetch__XDTUserDict"`
		} `json:"data"`
	}
	if err := json.Unmarshal(fixtureBody(t, file), &page); err != nil {
		t.Fatal(err)
	}
	return page.Data.User.Clips.PageInfo.EndCursor
}

func searchCall(cursor string) instagram.Call {
	return instagram.Call{Endpoint: instagram.EndpointSearch, Key: instagram.SearchKey(tag, cursor)}
}

func reelsTabCall(owner instagram.Owner, cursor string) instagram.Call {
	return instagram.Call{Endpoint: instagram.EndpointProfileReels, Key: instagram.ProfileReelsKey(owner.ID, cursor)}
}

type want struct {
	status    igdomain.ReelStatus
	playCount int64
}

func counted(views int64) want { return want{status: igdomain.ReelCounted, playCount: views} }

func leftOut(status igdomain.ReelStatus) want { return want{status: status, playCount: -1} }

func assertReels(t *testing.T, result engine.Result, expected map[string]want) {
	t.Helper()
	if len(result.Reels) != len(expected) {
		t.Errorf("reels = %d, want %d", len(result.Reels), len(expected))
	}
	for _, r := range result.Reels {
		w, ok := expected[r.Code]
		if !ok {
			t.Errorf("unexpected reel %s", r.Code)
			continue
		}
		if r.Status != w.status {
			t.Errorf("%s status = %q, want %q", r.Code, r.Status, w.status)
		}
		switch {
		case w.playCount < 0 && r.PlayCount != nil:
			t.Errorf("%s play count = %d, want null", r.Code, *r.PlayCount)
		case w.playCount >= 0 && (r.PlayCount == nil || *r.PlayCount != w.playCount):
			t.Errorf("%s play count = %v, want %d", r.Code, r.PlayCount, w.playCount)
		}
	}
}

func TestOneTargetIsLookedUpInTheReelsTabNeverInPostDetail(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgYIAlyBaZ5", 4042015890504787577, adelheid))
	w.adelheidPages()

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""), reelsTabCall(adelheid, ""), reelsTabCall(adelheid, endCursorOf(t, "profile_clips_pinned_page1.json")))
	assertReels(t, result, map[string]want{"DgYIAlyBaZ5": counted(4576)})
	if result.Stopped() || result.OwnersChecked != 1 {
		t.Errorf("stopped = %q, owners checked = %d", result.StopReason, result.OwnersChecked)
	}
}

func TestTwoTargetsPageTheReelsTabByCursorWhateverThePageSize(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgJAYtBvFnN", 4037760238529305037, prince),
		reel("DgDz894NjKV", 4036298181036094101, prince),
	)
	w.princePages()

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""), reelsTabCall(prince, endCursorOf(t, "profile_clips_page1.json")))
	assertReels(t, result, map[string]want{"DgJAYtBvFnN": counted(12078), "DgDz894NjKV": counted(97220)})
}

func TestEveryTargetFoundStopsTheCrawl(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("Dgdtb-hRcuM", 4043587875097660300, adelheid),
		reel("DgbhSBWR9I-", 4042971464428147262, adelheid),
	)
	w.adelheidPages()

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""), reelsTabCall(adelheid, ""))
	assertReels(t, result, map[string]want{"Dgdtb-hRcuM": counted(105034), "DgbhSBWR9I-": counted(85200)})
}

func TestAPinnedOldReelDoesNotStopTheCrawl(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("Dgdtb-hRcuM", 4043587875097660300, adelheid),
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
	)
	w.adelheidPages()

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""), reelsTabCall(adelheid, ""), reelsTabCall(adelheid, endCursorOf(t, "profile_clips_pinned_page1.json")))
	assertReels(t, result, map[string]want{"Dgdtb-hRcuM": counted(105034), "DgYIAlyBaZ5": counted(4576)})
}

func TestANonPinnedReelOlderThanTheOldestTargetStopsTheCrawlAndTheRestIsNotFound(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgL9b2vtei6", 4038591685913340090, prince),
		reel("DgDELETEDxx", 4038000000000000000, prince),
	)
	w.princePages()

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""))
	assertReels(t, result, map[string]want{"DgL9b2vtei6": counted(43387), "DgDELETEDxx": leftOut(igdomain.ReelNotFound)})
	if result.Stopped() {
		t.Errorf("a Reel not found is not a reason to stop the run, got %q", result.StopReason)
	}
}

func TestNoNextPageStopsTheCrawlAndTheRestIsNotFound(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgK06V9N6zd", 4038272723614936285, prince),
		reel("DgIpPN_yPna", 4037658431665535450, prince),
	)
	lastPage := strings.Replace(string(fixtureBody(t, "profile_clips_page1.json")), `"has_next_page": true`, `"has_next_page": false`, 1)
	w.reelsTabBody(prince, "", []byte(lastPage))

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""))
	assertReels(t, result, map[string]want{"DgK06V9N6zd": counted(4029), "DgIpPN_yPna": leftOut(igdomain.ReelNotFound)})
}

func TestMaxProfilePagesStopsTheCrawlAndTheRestIsLimitReachedWhileTheRunGoesOn(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgK06V9N6zd", 4038272723614936285, prince),
		reel("DgIpPN_yPna", 4037658431665535450, prince),
	)
	w.princePages()

	result := w.run(engine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 40, MaxProfilePages: 1})

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""))
	assertReels(t, result, map[string]want{"DgK06V9N6zd": counted(4029), "DgIpPN_yPna": leftOut(igdomain.ReelLimitReached)})
	if result.Stopped() {
		t.Errorf("one owner's page cap is not a reason to stop the run, got %q", result.StopReason)
	}
}

func TestACollabReelIsCrawledFromItsOwnerAndCountedOnce(t *testing.T) {
	w := newWorld(t)
	w.search("", "next",
		reel("DXH56FKkQaw", 3875320684302370480, adelheid),
		reel("Dgdtb-hRcuM", 4043587875097660300, adelheid),
	)
	w.search("next", "", reel("DXH56FKkQaw", 3875320684302370480, adelheid))
	w.adelheidPages()

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""), searchCall("next"), reelsTabCall(adelheid, ""))
	assertReels(t, result, map[string]want{"DXH56FKkQaw": counted(1932702), "Dgdtb-hRcuM": counted(105034)})
	if got := engine.Summarize(result.Reels).TotalViews; got != 1932702+105034 {
		t.Errorf("total = %d, want %d", got, 1932702+105034)
	}
}

func TestANullPlayCountStaysNullAndIsLeftOutOfTheTotal(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgL9b2vtei6", 4038591685913340090, prince),
		reel("DgK06V9N6zd", 4038272723614936285, prince),
	)
	hidden := strings.Replace(string(fixtureBody(t, "profile_clips_page1.json")), `"play_count": 43387`, `"play_count": null`, 1)
	w.reelsTabBody(prince, "", []byte(hidden))

	result := w.run(defaultLimits)

	assertReels(t, result, map[string]want{"DgL9b2vtei6": leftOut(igdomain.ReelViewsHidden), "DgK06V9N6zd": counted(4029)})
	summary := engine.Summarize(result.Reels)
	if summary.TotalViews != 4029 || summary.Counted != 1 || summary.LeftOut[igdomain.ReelViewsHidden] != 1 {
		t.Errorf("summary = %+v, want 4029 from 1 Reel and 1 left out as views_hidden", summary)
	}
}

func TestSearchStopsAtMaxSearchPages(t *testing.T) {
	w := newWorld(t)
	w.search("", "next", reel("DgYIAlyBaZ5", 4042015890504787577, adelheid))
	w.search("next", "", reel("DgJAYtBvFnN", 4037760238529305037, prince))
	w.adelheidPages()

	result := w.run(engine.Limits{MaxSearchPages: 1, MaxOwnersPerRun: 40, MaxProfilePages: 10})

	w.assertCalls(searchCall(""), reelsTabCall(adelheid, ""), reelsTabCall(adelheid, endCursorOf(t, "profile_clips_pinned_page1.json")))
	if result.Stopped() {
		t.Errorf("search depth is a setting, not a stop; got %q", result.StopReason)
	}
}

func TestAPrivateOwnerIsNeverRequested(t *testing.T) {
	w := newWorld(t)
	private := instagram.Owner{ID: "555", Username: "private_one", Private: true}
	w.search("", "", reel("DgPRIVATExx", 4040000000000000000, private))

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""))
	assertReels(t, result, map[string]want{"DgPRIVATExx": leftOut(igdomain.ReelPrivate)})
}

func TestABlockStopsTheRunAndKeepsWhatWasGathered(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
		reel("DgK06V9N6zd", 4038272723614936285, prince),
		reel("DRGhhNEkq7d", 3766845555654962909, garvin),
	)
	w.adelheidPages()
	w.reelsTabBody(prince, "", []byte(`{"message":"login_required","status":"fail"}`))

	result := w.run(defaultLimits)

	w.assertCalls(searchCall(""), reelsTabCall(adelheid, ""), reelsTabCall(adelheid, endCursorOf(t, "profile_clips_pinned_page1.json")), reelsTabCall(prince, ""))
	if result.StopReason != igdomain.StopLoginRequired {
		t.Errorf("stop reason = %q, want login_required", result.StopReason)
	}
	assertReels(t, result, map[string]want{
		"DgYIAlyBaZ5": counted(4576),
		"DgL9b2vtei6": leftOut(igdomain.ReelBlocked),
		"DgK06V9N6zd": leftOut(igdomain.ReelBlocked),
		"DRGhhNEkq7d": leftOut(igdomain.ReelBlocked),
	})
	if summary := engine.Summarize(result.Reels); summary.TotalViews != 4576 || summary.LeftOut[igdomain.ReelBlocked] != 3 {
		t.Errorf("summary = %+v, want 4576 kept and 3 left out as blocked", summary)
	}
}

func TestASearchResponseTheParserDoesNotKnowStopsTheRunInsteadOfGivingZero(t *testing.T) {
	w := newWorld(t)
	w.p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""), []byte(`{"data":{"something_new":{}}}`))

	result := w.run(defaultLimits)

	if result.StopReason != igdomain.StopUnrecognizedResponse {
		t.Errorf("stop reason = %q, want unrecognized_response", result.StopReason)
	}
}

func TestTheOwnerCapEndsTheRunAsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
	)
	w.adelheidPages()

	result := w.run(engine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 1, MaxProfilePages: 10})

	w.assertCalls(searchCall(""), reelsTabCall(adelheid, ""), reelsTabCall(adelheid, endCursorOf(t, "profile_clips_pinned_page1.json")))
	if result.StopReason != igdomain.StopLimitReached {
		t.Errorf("stop reason = %q, want limit_reached", result.StopReason)
	}
	assertReels(t, result, map[string]want{"DgYIAlyBaZ5": counted(4576), "DgL9b2vtei6": leftOut(igdomain.ReelLimitReached)})
}

func TestARequestCapFromTheProviderEndsTheRunAsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgYIAlyBaZ5", 4042015890504787577, adelheid))
	w.p.Fail(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, ""), instagram.ErrLimitReached)

	result := w.run(defaultLimits)

	if result.StopReason != igdomain.StopLimitReached {
		t.Errorf("stop reason = %q, want limit_reached", result.StopReason)
	}
	assertReels(t, result, map[string]want{"DgYIAlyBaZ5": leftOut(igdomain.ReelLimitReached)})
}

func TestInstagramUnreachableStopsTheRun(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgYIAlyBaZ5", 4042015890504787577, adelheid))
	w.p.Fail(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, ""), fmt.Errorf("after one retry: %w", instagram.ErrUnreachable))

	result := w.run(defaultLimits)

	if result.StopReason != igdomain.StopUnreachable {
		t.Errorf("stop reason = %q, want unreachable", result.StopReason)
	}
	assertReels(t, result, map[string]want{"DgYIAlyBaZ5": leftOut(igdomain.ReelUnreachable)})
}

func TestInstagramServerErrorStopsTheRunAsServerErrorNotUnreachable(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgYIAlyBaZ5", 4042015890504787577, adelheid))
	w.p.Fail(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, ""), instagram.ErrServerError)

	result := w.run(defaultLimits)

	if result.StopReason != igdomain.StopServerError {
		t.Errorf("stop reason = %q, want server_error", result.StopReason)
	}
	// The Reel itself was not looked at, as with a network failure.
	assertReels(t, result, map[string]want{"DgYIAlyBaZ5": leftOut(igdomain.ReelUnreachable)})
}

func TestAnErrorOfOurOwnIsReturnedNotTurnedIntoAStop(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgYIAlyBaZ5", 4042015890504787577, adelheid))
	ours := errors.New("bug")
	w.p.Fail(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, ""), ours)

	_, err := engine.Run(context.Background(), w.p, tag, defaultLimits)

	if !errors.Is(err, ours) {
		t.Errorf("error = %v, want it returned", err)
	}
}

func TestTheTagMayBeGivenWithItsHash(t *testing.T) {
	w := newWorld(t)
	w.search("", "")

	result, err := engine.Run(context.Background(), w.p, "#"+tag, defaultLimits)

	if err != nil || result.Tag != tag || len(result.Reels) != 0 || result.Stopped() {
		t.Errorf("result = %+v, err = %v; want an empty finished run for %q", result, err, tag)
	}
}

func (w *world) runWith(limits engine.Limits, opts engine.Options) engine.Result {
	w.t.Helper()
	result, err := engine.RunWith(context.Background(), w.p, tag, limits, opts)
	if err != nil {
		w.t.Fatalf("run: %v", err)
	}
	return result
}

func knownReel(code string, pk uint64, owner instagram.Owner) engine.Reel {
	return engine.Reel{Code: code, PK: pk, Owner: owner, Caption: "earlier #" + tag, TakenAt: 1790000000}
}

func TestAKnownReelOnACrawledPageIsRefreshed(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgL9b2vtei6", 4038591685913340090, prince))
	w.princePages()

	result := w.runWith(defaultLimits, engine.Options{Known: []engine.Reel{knownReel("DgK06V9N6zd", 4038272723614936285, prince)}})

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""))
	assertReels(t, result, map[string]want{"DgL9b2vtei6": counted(43387)})
	if len(result.Refreshed) != 1 || result.Refreshed[0].Code != "DgK06V9N6zd" || *result.Refreshed[0].PlayCount != 4029 ||
		result.Refreshed[0].Status != igdomain.ReelCounted || result.Refreshed[0].Caption != "earlier #"+tag {
		t.Errorf("refreshed = %+v, want DgK06V9N6zd counted at 4029 with its known caption", result.Refreshed)
	}
}

func TestAKnownReelNeverExtendsTheCrawl(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgL9b2vtei6", 4038591685913340090, prince))
	w.princePages()

	result := w.runWith(defaultLimits, engine.Options{Known: []engine.Reel{knownReel("DgDz894NjKV", 4036298181036094101, prince)}})

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""))
	if len(result.Refreshed) != 0 {
		t.Errorf("refreshed = %+v, want none: its page was never needed", result.Refreshed)
	}
}

func TestAnOwnerWithOnlyKnownReelsIsNotCrawled(t *testing.T) {
	w := newWorld(t)
	w.search("", "")

	result := w.runWith(defaultLimits, engine.Options{Known: []engine.Reel{knownReel("DgK06V9N6zd", 4038272723614936285, prince)}})

	w.assertCalls(searchCall(""))
	if len(result.Refreshed) != 0 || result.OwnersChecked != 0 {
		t.Errorf("refreshed = %+v, owners checked = %d; want nothing", result.Refreshed, result.OwnersChecked)
	}
}

func TestAKnownReelFoundAgainBySearchIsATargetNotARefresh(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgL9b2vtei6", 4038591685913340090, prince))
	w.princePages()

	result := w.runWith(defaultLimits, engine.Options{Known: []engine.Reel{knownReel("DgL9b2vtei6", 4038591685913340090, prince)}})

	assertReels(t, result, map[string]want{"DgL9b2vtei6": counted(43387)})
	if len(result.Refreshed) != 0 {
		t.Errorf("refreshed = %+v, want none", result.Refreshed)
	}
}

func TestProgressReportsEverySearchPageAndEveryReelsTabPageOfTheOwnerBeingCrawled(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
	)
	w.adelheidPages()
	w.princePages()
	var seen []engine.Progress

	w.runWith(defaultLimits, engine.Options{Progress: func(p engine.Progress) { seen = append(seen, p) }})

	want := []engine.Progress{
		{Step: engine.StepSearch},
		{Step: engine.StepSearch, ReelsFound: 2, Page: 1, SearchPages: 1},
		{Step: engine.StepOwners, ReelsFound: 2, SearchPages: 1, OwnersTotal: 2},
		{Step: engine.StepOwners, ReelsFound: 2, SearchPages: 1, OwnersTotal: 2, CurrentOwner: "adelheid_dagoat", Page: 1, ReelsRead: 12,
			ActiveOwners: []engine.ActiveOwner{{Owner: "adelheid_dagoat", Page: 1}}},
		{Step: engine.StepOwners, ReelsFound: 2, SearchPages: 1, OwnersTotal: 2, CurrentOwner: "adelheid_dagoat", Page: 2, ReelsRead: 15,
			ActiveOwners: []engine.ActiveOwner{{Owner: "adelheid_dagoat", Page: 2}}},
		{Step: engine.StepOwners, ReelsFound: 2, SearchPages: 1, OwnersTotal: 2, OwnersDone: 1, ReelsRead: 15},
		{Step: engine.StepOwners, ReelsFound: 2, SearchPages: 1, OwnersTotal: 2, OwnersDone: 1, CurrentOwner: "prince_flackoo", Page: 1, ReelsRead: 19,
			ActiveOwners: []engine.ActiveOwner{{Owner: "prince_flackoo", Page: 1}}},
		{Step: engine.StepOwners, ReelsFound: 2, SearchPages: 1, OwnersTotal: 2, OwnersDone: 2, ReelsRead: 19},
	}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("progress:\n got  %+v\n want %+v", seen, want)
	}
}

func TestEachOwnerIsAnnouncedWhenCheckedAndWhenDoneWithTheReelsRead(t *testing.T) {
	w := newWorld(t)
	private := instagram.Owner{ID: "555", Username: "private_one", Private: true}
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgPRIVATExx", 4040000000000000000, private),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
	)
	w.adelheidPages()
	w.princePages()
	var events []engine.OwnerEvent
	var last engine.Progress

	w.runWith(defaultLimits, engine.Options{
		Owner:    func(e engine.OwnerEvent) { events = append(events, e) },
		Progress: func(p engine.Progress) { last = p },
	})

	want := []engine.OwnerEvent{
		{Kind: engine.OwnerChecking, Owner: "adelheid_dagoat"},
		{Kind: engine.OwnerDone, Owner: "adelheid_dagoat", Reels: 1},
		{Kind: engine.OwnerSkipped, Owner: "private_one"},
		{Kind: engine.OwnerChecking, Owner: "prince_flackoo"},
		{Kind: engine.OwnerDone, Owner: "prince_flackoo", Reels: 1},
	}
	if !slices.Equal(events, want) {
		t.Errorf("events:\n got  %+v\n want %+v", events, want)
	}
	if last.OwnersSkipped != 1 || last.OwnersDone != 2 || last.OwnersTotal != 2 {
		t.Errorf("last progress = %+v, want 2 of 2 owners done and 1 private skipped", last)
	}
}
