package engine_test

import (
	"context"
	"fmt"
	"testing"

	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

var locked = instagram.Owner{ID: "5550001", Username: "locked_account", Private: true}

var unlimited = defaultLimitsWithEmptyStop(5).Unlimited()

func defaultLimitsWithEmptyStop(pages int) engine.Limits {
	l := defaultLimits
	l.StopSearchAfterEmptyPages = pages
	return l
}

func TestAnUnlimitedRunKeepsSearchingPastTheNormalPageLimitUntilSearchEnds(t *testing.T) {
	w := newWorld(t)
	var calls []instagram.Call
	for page := 0; page < 8; page++ {
		cursor, next := fmt.Sprint(page), fmt.Sprint(page+1)
		if page == 0 {
			cursor = ""
		}
		if page == 7 {
			next = ""
		}
		w.search(cursor, next, reel(fmt.Sprintf("Code%02d", page), uint64(4000000000000000000+page), locked))
		calls = append(calls, searchCall(cursor))
	}

	result := w.run(unlimited)

	w.assertCalls(calls...)
	if len(result.Reels) != 8 || result.Stopped() {
		t.Errorf("reels = %d, stop %q; want all 8 pages read and the run not stopped", len(result.Reels), result.StopReason)
	}
}

func TestSearchStopsAfterPagesInARowWithNoNewReelEvenWhenInstagramHasMore(t *testing.T) {
	w := newWorld(t)
	w.search("", "1", reel("DgYIAlyBaZ5", 4042015890504787577, locked))
	w.search("1", "2")
	w.search("2", "3")
	w.search("3", "4")
	w.search("4", "5")

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 3})

	w.assertCalls(searchCall(""), searchCall("1"), searchCall("2"), searchCall("3"))
	if len(result.Reels) != 1 {
		t.Errorf("reels = %d, want 1", len(result.Reels))
	}
}

func TestAPageWithANewReelResetsTheEmptyPageCount(t *testing.T) {
	w := newWorld(t)
	w.search("", "1", reel("DgYIAlyBaZ5", 4042015890504787577, locked))
	w.search("1", "2")
	w.search("2", "3", reel("DgL9b2vtei6", 4038591685913340090, locked))
	w.search("3", "4")
	w.search("4", "5")
	w.search("5", "6")

	w.run(engine.Limits{StopSearchAfterEmptyPages: 2})

	w.assertCalls(searchCall(""), searchCall("1"), searchCall("2"), searchCall("3"), searchCall("4"))
}

func TestAnUnlimitedRunCrawlsAnOwnerPastTheNormalPageLimit(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgK06V9N6zd", 4038272723614936285, prince),
		reel("DgIpPN_yPna", 4037658431665535450, prince),
	)
	w.princePages()

	limited := w.run(engine.Limits{MaxSearchPages: 5, MaxOwnersPerRun: 40, MaxProfilePages: 1, StopSearchAfterEmptyPages: 5})
	assertReels(t, limited, map[string]want{"DgIpPN_yPna": leftOut(igdomain.ReelLimitReached), "DgK06V9N6zd": counted(4029)})

	w = newWorld(t)
	w.search("", "",
		reel("DgK06V9N6zd", 4038272723614936285, prince),
		reel("DgIpPN_yPna", 4037658431665535450, prince),
	)
	w.princePages()
	result := w.run(unlimited)

	if got := result.Reels; len(got) != 2 || got[1].Status == igdomain.ReelLimitReached {
		t.Errorf("reels = %+v, want the second page crawled with no page cap", got)
	}
}

func (w *world) endlessPrinceTab() string {
	w.t.Helper()
	next := endCursorOf(w.t, "profile_clips_page1.json")
	w.reelsTab(prince, "", "profile_clips_page1.json")
	w.reelsTab(prince, next, "profile_clips_page1.json")
	return next
}

func TestAnUnlimitedRunStopsAnOwnersReelsTabAfterPagesInARowWithoutATargetAndTheRestIsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgNEVERxxxx", 1, prince))
	next := w.endlessPrinceTab()

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 3}.Unlimited())

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""), reelsTabCall(prince, next), reelsTabCall(prince, next))
	assertReels(t, result, map[string]want{"DgNEVERxxxx": leftOut(igdomain.ReelLimitReached)})
	if result.Stopped() {
		t.Errorf("one owner's empty pages are not a reason to stop the run, got %q", result.StopReason)
	}
}

func TestAPageWithATargetResetsTheReelsTabEmptyPageCount(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgL9b2vtei6", 4038591685913340090, prince),
		reel("DgNEVERxxxx", 1, prince),
	)
	next := w.endlessPrinceTab()

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 2}.Unlimited())

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""), reelsTabCall(prince, next), reelsTabCall(prince, next))
	assertReels(t, result, map[string]want{"DgL9b2vtei6": counted(43387), "DgNEVERxxxx": leftOut(igdomain.ReelLimitReached)})
}

func TestAnUnlimitedRunHasNoOwnerCap(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
	)
	w.adelheidPages()
	w.princePages()

	result := w.run(engine.Limits{MaxOwnersPerRun: 1, StopSearchAfterEmptyPages: 5}.Unlimited())

	if result.Stopped() || result.OwnersChecked != 2 {
		t.Errorf("owners checked = %d, stop %q; want both owners and no stop", result.OwnersChecked, result.StopReason)
	}
}

func TestAStopRequestedByAPersonEndsTheRunAsCancelledAndKeepsWhatWasRead(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
	)
	w.adelheidPages()
	w.princePages()
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	result, err := engine.RunWith(ctx, w.p, tag, defaultLimits, engine.Options{Progress: func(p engine.Progress) {
		if p.Step == engine.StepOwners && p.OwnersDone == 1 {
			cancel(instagram.ErrStopRequested)
		}
	}})

	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.StopReason != igdomain.StopCancelled {
		t.Errorf("stop reason = %q, want cancelled", result.StopReason)
	}
	assertReels(t, result, map[string]want{"DgYIAlyBaZ5": counted(4576), "DgL9b2vtei6": leftOut(igdomain.ReelCancelled)})
}

func TestLimitsThatCouldSearchForeverAreRefused(t *testing.T) {
	_, err := engine.Run(context.Background(), newWorld(t).p, tag, engine.Limits{})

	if err == nil {
		t.Error("run with no search page limit and no empty-page stop was accepted")
	}
}
