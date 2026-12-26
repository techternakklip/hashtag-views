package fbengine_test

import (
	"context"
	"errors"
	"testing"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/fbengine"
	"meta-hashtag-views/internal/igdomain"
)

func (w *world) tabPage(owner facebook.Owner, cursor, endCursor string, reels ...onTab) {
	if cursor == "" {
		body := marshal(w.t, map[string]any{"data": map[string]any{"node": map[string]any{
			"section_type":    "REELS",
			"nav_collections": map[string]any{"nodes": []any{map[string]any{"id": "col-" + owner.ID}}},
			"all_collections": map[string]any{"nodes": []any{map[string]any{"style_renderer": map[string]any{"collection": map[string]any{
				"aggregated_fb_shorts": shorts(endCursor, reels),
			}}}}},
		}}})
		w.p.ServeBody(facebook.EndpointReelsSection, facebook.ReelsKey(owner.ID, ""), body)
		return
	}
	body := marshal(w.t, map[string]any{"data": map[string]any{"node": map[string]any{"aggregated_fb_shorts": shorts(endCursor, reels)}}})
	w.p.ServeBody(facebook.EndpointReelsNext, facebook.ReelsKey(owner.ID, cursor), body)
}

func TestFBLimitsWithoutAReelsTabStopRuleAreRefused(t *testing.T) {
	_, err := fbengine.Run(context.Background(), newWorld(t).p, tag, fbengine.Limits{StopSearchAfterEmptyPages: 10})

	if !errors.Is(err, fbengine.ErrInvalidLimits) {
		t.Errorf("err = %v, want the limits refused", err)
	}
}

func TestFBAReelsTabThatRepeatsItsCursorStopsAndTheRestIsLimitReached(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-100*day))
	w.tabPage(alice, "", "a", reel("x1", now-day, "1K"))
	w.tabPage(alice, "a", "a", reel("x2", now-2*day, "1K"))

	result := w.run(defaultLimits, fbengine.Options{})

	if got := w.reelsCalls(); len(got) != 2 {
		t.Errorf("reels pages = %v, want 2", got)
	}
	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelLimitReached)})
}

func TestFBAReelsTabThatGoesBackToAnEarlierCursorStops(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("v1", alice, now-100*day))
	w.tabPage(alice, "", "a", reel("x1", now-day, "1K"))
	w.tabPage(alice, "a", "b", reel("x2", now-2*day, "1K"))
	w.tabPage(alice, "b", "a", reel("x3", now-3*day, "1K"))

	result := w.run(defaultLimits, fbengine.Options{})

	if got := w.reelsCalls(); len(got) != 3 {
		t.Errorf("reels pages = %v, want 3", got)
	}
	assertReels(t, result.Reels, map[string]want{"v1": leftOut(igdomain.ReelLimitReached)})
}

func TestFBASearchThatRepeatsItsCursorStops(t *testing.T) {
	w := newWorld(t)
	w.search("", "1", tagged("v1", alice, now))
	w.search("1", "2", tagged("v2", alice, now))
	w.search("2", "1", tagged("v3", alice, now))
	w.tab(alice, 1, true, reel("v1", now, "1K"), reel("v2", now, "1K"), reel("v3", now, "1K"))

	result := w.run(defaultLimits, fbengine.Options{})

	if w.searchCalls() != 3 || len(result.Reels) != 3 || result.Stopped() {
		t.Errorf("search pages %d, reels %d, stop %q; want 3, 3 and no stop", w.searchCalls(), len(result.Reels), result.StopReason)
	}
}
