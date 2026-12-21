package fbengine_test

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/fbengine"
	"meta-hashtag-views/internal/igdomain"
)

// togetherProvider holds every owner's first Reels page until want owners have
// asked for theirs, so a test passes only if the owners are read at once.
type togetherProvider struct {
	facebook.Provider
	want    int32
	started atomic.Int32
	all     chan struct{}
}

func openedTogether(p facebook.Provider, owners int32) *togetherProvider {
	return &togetherProvider{Provider: p, want: owners, all: make(chan struct{})}
}

func (t *togetherProvider) OwnerReels(ctx context.Context, ownerID, collectionID, cursor string) (facebook.ReelsPage, error) {
	if cursor == "" {
		if t.started.Add(1) == t.want {
			close(t.all)
		}
		select {
		case <-t.all:
		case <-time.After(2 * time.Second):
			return facebook.ReelsPage{}, errors.New("the owners' Reels tabs were not opened at the same time")
		}
	}
	return t.Provider.OwnerReels(ctx, ownerID, collectionID, cursor)
}

func withWorkers(n int) fbengine.Limits {
	l := defaultLimits
	l.OwnerWorkers = n
	return l
}

// threeOwners: Alice with two targets (two pages), Bob and Cara with one each.
func (w *world) threeOwners() {
	w.search("", "",
		tagged("a1", alice, now-day), tagged("a2", alice, now-3*day),
		tagged("b1", bob, now-day),
		tagged("c1", cara, now-day),
	)
	w.tab(alice, 1, false, reel("a1", now-day, "1.5K"), reel("x", now-2*day, "9K"))
	w.tab(alice, 2, true, reel("a2", now-3*day, "2K"))
	w.tab(bob, 1, true, reel("b1", now-day, "229K"))
	w.tab(cara, 1, true, reel("c1", now-day, "1M"))
}

func TestFBThreeWorkersReadOwnersAtTheSameTimeAndGiveTheSameResultAsOne(t *testing.T) {
	one := newWorld(t)
	one.threeOwners()
	sequential := one.run(withWorkers(1), fbengine.Options{})

	w := newWorld(t)
	w.threeOwners()
	var seen []fbengine.Progress
	result, err := fbengine.RunWith(context.Background(), openedTogether(w.p, 3), tag, withWorkers(3), fbengine.Options{
		Progress: func(p fbengine.Progress) { seen = append(seen, p) },
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if result.Stopped() || result.OwnersChecked != 3 {
		t.Errorf("owners checked = %d, stop %q; want all 3 and no stop", result.OwnersChecked, result.StopReason)
	}
	if !reflect.DeepEqual(result.Reels, sequential.Reels) {
		t.Errorf("reels with 3 workers:\n got  %+v\n want %+v (as with 1 worker)", result.Reels, sequential.Reels)
	}
	if got, want := fbengine.Summarize(result.Reels), fbengine.Summarize(sequential.Reels); !reflect.DeepEqual(got, want) {
		t.Errorf("summary = %+v, want %+v", got, want)
	}
	most := 0
	for _, p := range seen {
		most = max(most, len(p.ActiveOwners))
	}
	if most != 3 {
		t.Errorf("at most %d owners were listed as being read, want 3", most)
	}
	last := seen[len(seen)-1]
	if last.OwnersDone != 3 || last.ActiveOwners != nil || last.CurrentOwner != "" || last.ReelsRead != 5 {
		t.Errorf("last progress = %+v, want 3 owners done, none being read, 5 Reels read", last)
	}
}

func TestFBNoMoreOwnersAreReadAtOnceThanTheWorkers(t *testing.T) {
	w := newWorld(t)
	w.threeOwners()
	most := 0

	w.run(withWorkers(2), fbengine.Options{Progress: func(p fbengine.Progress) { most = max(most, len(p.ActiveOwners)) }})

	if most != 2 {
		t.Errorf("at most %d owners were read at once, want 2", most)
	}
}

func TestFBABlockOnOneOwnerStopsTheOtherWorkersAndKeepsWhatWasRead(t *testing.T) {
	w := newWorld(t)
	w.search("", "", tagged("a1", alice, now-day), tagged("a2", alice, now-3*day), tagged("b1", bob, now-day))
	w.tab(alice, 1, false, reel("a1", now-day, "1.5K"))
	w.tab(alice, 2, true, reel("a2", now-3*day, "2K"))
	w.failTab(bob, &facebook.BlockedError{Endpoint: facebook.EndpointReelsSection, Reason: igdomain.StopRateLimited, MetaError: 1675004})

	result, err := fbengine.RunWith(context.Background(), openedTogether(w.p, 2), tag, withWorkers(3), fbengine.Options{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if result.StopReason != igdomain.StopRateLimited {
		t.Errorf("stop reason = %q, want rate_limited", result.StopReason)
	}
	for _, r := range result.Reels {
		switch {
		case r.Owner.ID == bob.ID && r.Status != igdomain.ReelBlocked:
			t.Errorf("%s of the blocked owner = %q, want blocked", r.VideoID, r.Status)
		case r.Owner.ID == alice.ID && r.Status != igdomain.ReelCounted && r.Status != igdomain.ReelBlocked:
			t.Errorf("%s = %q, want counted if read before the block, else blocked", r.VideoID, r.Status)
		case r.VideoID == "a1" && r.Status == igdomain.ReelCounted && (r.PlayCount == nil || *r.PlayCount != 1500):
			t.Errorf("a1 counted with %v views, want the 1500 read", r.PlayCount)
		}
	}
}

func TestFBAStopWhileOwnersAreReadEndsEveryWorkerAsCancelled(t *testing.T) {
	w := newWorld(t)
	w.threeOwners()
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	result, err := fbengine.RunWith(ctx, w.p, tag, withWorkers(3), fbengine.Options{Progress: func(p fbengine.Progress) {
		if len(p.ActiveOwners) > 0 {
			cancel(facebook.ErrStopRequested)
		}
	}})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if result.StopReason != igdomain.StopCancelled {
		t.Errorf("stop reason = %q, want cancelled", result.StopReason)
	}
	for _, r := range result.Reels {
		if r.Status == "" {
			t.Errorf("%s has no status after the stop", r.VideoID)
		}
	}
}

func TestFBTheOwnerCapHoldsWithSeveralWorkers(t *testing.T) {
	w := newWorld(t)
	w.threeOwners()
	limits := withWorkers(3)
	limits.MaxOwnersPerRun = 1

	result := w.run(limits, fbengine.Options{})

	for _, call := range w.reelsCalls() {
		if call[:4] != alice.ID {
			t.Errorf("Reels tab of %s was read, want only Alice's (most targets, owner cap 1)", call)
		}
	}
	assertStop(t, result, igdomain.StopLimitReached)
	assertReels(t, result.Reels, map[string]want{
		"a1": counted(1500), "a2": counted(2000),
		"b1": leftOut(igdomain.ReelLimitReached), "c1": leftOut(igdomain.ReelLimitReached),
	})
}
