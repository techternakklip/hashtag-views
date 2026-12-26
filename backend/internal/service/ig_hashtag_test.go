package service_test

import (
	"context"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
)

func (w *world) hashtag(tag string) service.IGHashtagOverview {
	w.t.Helper()
	o, err := service.GetIGHashtag(context.Background(), w.repo, tag, time.Now())
	if err != nil {
		w.t.Fatal(err)
	}
	return o
}

func TestAHashtagNeverCountedHasNoTotalAndNoRun(t *testing.T) {
	w := newWorld(t)

	o := w.hashtag("#Cars")

	if o.Hashtag != "cars" || o.Total != nil || o.LastRun != nil || o.ActiveRun != nil {
		t.Errorf("overview = %+v, want cars with nothing", o)
	}
}

func TestAHashtagShowsItsStoredTotalAndLastRunWithoutSendingARequest(t *testing.T) {
	w := newWorld(t)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}, searchItem{"DgK06V9N6zd", 4038272723614936285, prince}),
		fixture(t, "profile_clips_page1.json"))
	id := w.start(tag)
	w.runNext()
	sent := w.p.RequestsSent()

	o := w.hashtag(tag)

	if o.Total == nil || o.Total.TotalViews != 43387+4029 || o.LastRun == nil || o.LastRun.ID != id || o.ActiveRun != nil {
		t.Fatalf("overview = %+v, want the total of run %d", o, id)
	}
	if r := reelsByCode(o.Total)["DgL9b2vtei6"]; !r.SeenThisRun {
		t.Errorf("DgL9b2vtei6 = %+v, want marked as seen by the last run", r)
	}
	if w.p.RequestsSent() != sent {
		t.Error("reading a hashtag sent a request")
	}
}

func TestAHashtagShowsTheRunThatIsQueuedForIt(t *testing.T) {
	w := newWorld(t)
	id := w.start(tag)

	o := w.hashtag(tag)

	if o.ActiveRun == nil || o.ActiveRun.ID != id || o.ActiveRun.Status != igdomain.RunQueued || o.ActiveRun.QueuePosition != 1 {
		t.Errorf("active run = %+v, want run %d queued first", o.ActiveRun, id)
	}
}
