package service_test

import (
	"context"
	"os"
	"testing"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
)

func TestAServerShutdownKeepsWhatARunningRunRead(t *testing.T) {
	w := newWorld(t)
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""),
		searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}, searchItem{"DgYIAlyBaZ5", 4042015890504787577, adelheid}))
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(prince.ID, ""), []byte(fixture(t, "profile_clips_page1.json")))
	id := w.start(tag)
	server, shutDown := context.WithCancel(context.Background())
	defer shutDown()
	runner := service.NewIGRunner(w.repo, func() service.IGRunProvider {
		return stopOnReelsTab{FixtureProvider: p, ownerID: adelheid.ID, stop: shutDown}
	}, limits)

	if ran, err := runner.RunNext(server); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	d := w.detail(id)
	if d.Run.Status != igdomain.RunStopped || d.Run.StopReason != igdomain.StopCancelled || d.Run.FinishedAt == 0 {
		t.Fatalf("run = %+v, want stopped as cancelled, not failed", d.Run)
	}
	if d.Gathered.Counted != 1 || d.Gathered.Views != 43387 || d.Gathered.LeftOut[igdomain.ReelCancelled] != 1 {
		t.Errorf("gathered = %+v; want prince's Reel kept, adelheid's cancelled", d.Gathered)
	}
	if o := w.hashtag(tag); o.Total == nil || o.Total.TotalViews != 43387 {
		t.Errorf("hashtag total = %+v, want the Reel read before the shutdown", o.Total)
	}
}
