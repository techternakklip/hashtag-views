package engine_test

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
)

type togetherProvider struct {
	instagram.Provider
	want    int32
	started atomic.Int32
	all     chan struct{}
}

func openedTogether(p instagram.Provider, owners int32) *togetherProvider {
	return &togetherProvider{Provider: p, want: owners, all: make(chan struct{})}
}

func (t *togetherProvider) ListProfileReels(ctx context.Context, userID, cursor string) (instagram.ProfileReelsPage, error) {
	if cursor == "" {
		if t.started.Add(1) == t.want {
			close(t.all)
		}
		select {
		case <-t.all:
		case <-time.After(2 * time.Second):
			return instagram.ProfileReelsPage{}, errors.New("the owners' Reels tabs were not opened at the same time")
		}
	}
	return t.Provider.ListProfileReels(ctx, userID, cursor)
}

func withWorkers(n int) engine.Limits {
	l := defaultLimits
	l.OwnerWorkers = n
	return l
}

var lockedOwner = instagram.Owner{ID: "555", Username: "private_one", Private: true}

func (w *world) twoOwnersAndAPrivateOne() {
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgPRIVATExx", 4040000000000000000, lockedOwner),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
	)
	w.adelheidPages()
	w.princePages()
}

func TestThreeWorkersCrawlOwnersAtTheSameTimeAndGiveTheSameResultAsOne(t *testing.T) {
	one := newWorld(t)
	one.twoOwnersAndAPrivateOne()
	sequential := one.run(withWorkers(1))

	w := newWorld(t)
	w.twoOwnersAndAPrivateOne()
	var seen []engine.Progress
	result, err := engine.RunWith(context.Background(), openedTogether(w.p, 2), tag, withWorkers(3), engine.Options{
		Progress: func(p engine.Progress) { seen = append(seen, p) },
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if result.Stopped() || result.OwnersChecked != 2 {
		t.Errorf("owners checked = %d, stop %q; want both owners and no stop", result.OwnersChecked, result.StopReason)
	}
	if !reflect.DeepEqual(result.Reels, sequential.Reels) {
		t.Errorf("reels with 3 workers:\n got  %+v\n want %+v (as with 1 worker)", result.Reels, sequential.Reels)
	}
	if got, want := engine.Summarize(result.Reels), engine.Summarize(sequential.Reels); !reflect.DeepEqual(got, want) {
		t.Errorf("summary = %+v, want %+v", got, want)
	}
	both := false
	for _, p := range seen {
		both = both || len(p.ActiveOwners) == 2
	}
	if !both {
		t.Error("no progress report listed both owners being crawled")
	}
	last := seen[len(seen)-1]
	if last.OwnersDone != 2 || last.OwnersSkipped != 1 || last.ActiveOwners != nil || last.CurrentOwner != "" {
		t.Errorf("last progress = %+v, want 2 owners done, 1 private skipped and none being crawled", last)
	}
}

func TestABlockOnOneOwnerStopsTheOtherWorkersAndKeepsWhatWasRead(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
		reel("DgK06V9N6zd", 4038272723614936285, prince),
	)
	w.adelheidPages()
	w.reelsTabBody(prince, "", []byte(`{"message":"login_required","status":"fail"}`))

	result, err := engine.RunWith(context.Background(), openedTogether(w.p, 2), tag, withWorkers(3), engine.Options{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if result.StopReason != igdomain.StopLoginRequired {
		t.Errorf("stop reason = %q, want login_required", result.StopReason)
	}
	for _, r := range result.Reels {
		switch {
		case r.Owner.ID == prince.ID && r.Status != igdomain.ReelBlocked:
			t.Errorf("%s of the blocked owner = %q, want blocked", r.Code, r.Status)
		case r.Owner.ID == adelheid.ID && r.Status != igdomain.ReelCounted && r.Status != igdomain.ReelBlocked:
			t.Errorf("%s = %q, want counted if read before the block, else blocked", r.Code, r.Status)
		case r.Status == igdomain.ReelCounted && (r.PlayCount == nil || *r.PlayCount != 4576):
			t.Errorf("%s counted with %v views, want the 4576 read", r.Code, r.PlayCount)
		}
	}
}

func TestAStopDuringStepTwoEndsEveryWorkerAsCancelled(t *testing.T) {
	w := newWorld(t)
	w.twoOwnersAndAPrivateOne()
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	result, err := engine.RunWith(ctx, w.p, tag, withWorkers(3), engine.Options{Progress: func(p engine.Progress) {
		if len(p.ActiveOwners) > 0 {
			cancel(instagram.ErrStopRequested)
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
			t.Errorf("%s has no status after the stop", r.Code)
		}
	}
}

func TestTheOwnerCapHoldsWithSeveralWorkers(t *testing.T) {
	w := newWorld(t)
	w.search("", "",
		reel("DgYIAlyBaZ5", 4042015890504787577, adelheid),
		reel("DgL9b2vtei6", 4038591685913340090, prince),
	)
	w.adelheidPages()
	w.princePages()
	limits := withWorkers(3)
	limits.MaxOwnersPerRun = 1

	result := w.run(limits)

	w.assertCalls(searchCall(""), reelsTabCall(adelheid, ""), reelsTabCall(adelheid, endCursorOf(t, "profile_clips_pinned_page1.json")))
	if result.StopReason != igdomain.StopLimitReached {
		t.Errorf("stop reason = %q, want limit_reached", result.StopReason)
	}
	assertReels(t, result, map[string]want{"DgYIAlyBaZ5": counted(4576), "DgL9b2vtei6": leftOut(igdomain.ReelLimitReached)})
}
