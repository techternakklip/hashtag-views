package facebook

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestTheFixtureProviderAnswersFromRecordedBodies(t *testing.T) {
	p := NewFixtureProvider(os.DirFS("testdata"))
	if err := p.Serve(EndpointSearch, SearchKey("starwars", ""), "search_videos_p3.json"); err != nil {
		t.Fatal(err)
	}
	if err := p.Serve(EndpointReelsSection, ReelsKey("100044523785847", ""), "reels_section.json"); err != nil {
		t.Fatal(err)
	}
	p.Fail(EndpointReelsNext, ReelsKey("100044523785847", "C1"), ErrUnreachable)

	ctx := context.Background()
	search, err := p.SearchVideos(ctx, "starwars", "")
	if err != nil || len(search.Items) != 7 {
		t.Fatalf("search: %d items, err %v", len(search.Items), err)
	}
	first, err := p.OwnerReels(ctx, "100044523785847", "", "")
	if err != nil || first.CollectionID == "" {
		t.Fatalf("reels: %+v err %v", first, err)
	}
	if _, err := p.OwnerReels(ctx, "100044523785847", first.CollectionID, "C1"); !errors.Is(err, ErrUnreachable) {
		t.Errorf("err = %v, want the failure served", err)
	}
	if _, err := p.SearchVideos(ctx, "gta", ""); err == nil {
		t.Error("an unserved call answered")
	}
	if p.RequestsSent() != 4 || p.Calls()[1] != (Call{EndpointReelsSection, "100044523785847|"}) {
		t.Errorf("calls = %v", p.Calls())
	}
}
