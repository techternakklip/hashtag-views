package engine_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

var locked = instagram.Owner{ID: "5550001", Username: "locked_account", Private: true}

func TestSearchKeepsGoingWhileEveryPageHasANewReelUntilSearchEnds(t *testing.T) {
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

	result := w.run(defaultLimits)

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

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 3, StopProfileAfterEmptyPages: 25})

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

	w.run(engine.Limits{StopSearchAfterEmptyPages: 2, StopProfileAfterEmptyPages: 25})

	w.assertCalls(searchCall(""), searchCall("1"), searchCall("2"), searchCall("3"), searchCall("4"))
}

func TestAnOwnersReelsTabIsCrawledPastItsFirstPage(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgK06V9N6zd", 4038272723614936285, prince),
		reel("DgIpPN_yPna", 4037658431665535450, prince),
	)
	w.princePages()

	result := w.run(defaultLimits)

	if got := result.Reels; len(got) != 2 || got[1].Status == igdomain.ReelLimitReached {
		t.Errorf("reels = %+v, want the second page crawled with no page cap", got)
	}
}

// endlessPrinceTab serves prince's first page again and again, each time with
// a new cursor, as a tab that never ends. It returns the cursors in order.
func (w *world) endlessPrinceTab() []string {
	w.t.Helper()
	first := endCursorOf(w.t, "profile_clips_page1.json")
	body := string(fixtureBody(w.t, "profile_clips_page1.json"))
	cursors := []string{}
	cursor := ""
	for i := 1; i <= 6; i++ {
		next := fmt.Sprintf("endless-%d", i)
		w.reelsTabBody(prince, cursor, []byte(strings.Replace(body, first, next, 1)))
		cursors = append(cursors, next)
		cursor = next
	}
	return cursors
}

func TestAnOwnersReelsTabStopsAfterPagesInARowWithoutATargetAndTheRestIsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgNEVERxxxx", 1, prince))
	next := w.endlessPrinceTab()

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 3})

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""), reelsTabCall(prince, next[0]), reelsTabCall(prince, next[1]))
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

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 2})

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""), reelsTabCall(prince, next[0]), reelsTabCall(prince, next[1]))
	assertReels(t, result, map[string]want{"DgL9b2vtei6": counted(43387), "DgNEVERxxxx": leftOut(igdomain.ReelLimitReached)})
}

func TestEveryOwnerIsCrawled(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
	)
	w.adelheidPages()
	w.princePages()

	result := w.run(defaultLimits)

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
		t.Error("run with no empty-page stop for search was accepted")
	}
}

func TestAReelsTabThatRepeatsItsCursorStopsAndTheRestIsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgNEVERxxxx", 1, prince))
	next := endCursorOf(t, "profile_clips_page1.json")
	w.reelsTab(prince, "", "profile_clips_page1.json")
	w.reelsTab(prince, next, "profile_clips_page1.json")

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 25})

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""), reelsTabCall(prince, next))
	assertReels(t, result, map[string]want{"DgNEVERxxxx": leftOut(igdomain.ReelLimitReached)})
}

func TestAReelsTabThatGoesBackToAnEarlierCursorStops(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgNEVERxxxx", 1, prince))
	first := endCursorOf(t, "profile_clips_page1.json")
	body := string(fixtureBody(t, "profile_clips_page1.json"))
	w.reelsTabBody(prince, "", []byte(strings.Replace(body, first, "a", 1)))
	w.reelsTabBody(prince, "a", []byte(strings.Replace(body, first, "b", 1)))
	w.reelsTabBody(prince, "b", []byte(strings.Replace(body, first, "a", 1)))

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 25})

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""), reelsTabCall(prince, "a"), reelsTabCall(prince, "b"))
	assertReels(t, result, map[string]want{"DgNEVERxxxx": leftOut(igdomain.ReelLimitReached)})
}

func TestASearchThatRepeatsItsCursorStops(t *testing.T) {
	w := newWorld(t)
	w.search("", "1", reel("DgYIAlyBaZ5", 4042015890504787577, locked))
	w.search("1", "2", reel("DgL9b2vtei6", 4038591685913340090, locked))
	w.search("2", "1", reel("DgK06V9N6zd", 4038272723614936285, locked))

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 25})

	w.assertCalls(searchCall(""), searchCall("1"), searchCall("2"))
	if len(result.Reels) != 3 || result.Stopped() {
		t.Errorf("reels = %d, stop %q; want the 3 Reels and no stop", len(result.Reels), result.StopReason)
	}
}

func TestOneOutOfOrderReelOlderThanTheTargetDoesNotEndTheReelsTab(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgIpPN_yPna", 4037658431665535450, prince))
	outOfOrder := strings.Replace(string(fixtureBody(t, "profile_clips_page1.json")), `"pk": "4038272723614936285"`, `"pk": "1000"`, 1)
	w.reelsTabBody(prince, "", []byte(outOfOrder))
	w.reelsTab(prince, endCursorOf(t, "profile_clips_page1.json"), "profile_clips_page2.json")

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 25})

	w.assertCalls(searchCall(""), reelsTabCall(prince, ""), reelsTabCall(prince, endCursorOf(t, "profile_clips_page1.json")))
	if r := result.Reels[0]; r.Status != igdomain.ReelCounted {
		t.Errorf("target = %s, want it found on the next page and counted", r.Status)
	}
}

func TestOneOutOfOrderReelAtTheEndOfAPageDoesNotEndTheReelsTab(t *testing.T) {
	w := newWorld(t)
	w.search("", "", reel("DgIpPN_yPna", 4037658431665535450, prince))
	lastOutOfOrder := strings.Replace(string(fixtureBody(t, "profile_clips_page1.json")), `"pk": "4037760238529305037"`, `"pk": "1000"`, 1)
	w.reelsTabBody(prince, "", []byte(lastOutOfOrder))
	w.reelsTab(prince, endCursorOf(t, "profile_clips_page1.json"), "profile_clips_page2.json")

	result := w.run(engine.Limits{StopSearchAfterEmptyPages: 5, StopProfileAfterEmptyPages: 25})

	if r := result.Reels[0]; r.Status != igdomain.ReelCounted {
		t.Errorf("target = %s, want it found on the next page and counted", r.Status)
	}
}

func TestLimitsWithoutAReelsTabStopRuleAreRefused(t *testing.T) {
	_, err := engine.Run(context.Background(), newWorld(t).p, tag, engine.Limits{StopSearchAfterEmptyPages: 5})
	if !errors.Is(err, engine.ErrInvalidLimits) {
		t.Fatal("limits with stop_profile_after_empty_pages 0 were accepted, want them refused")
	}
}
