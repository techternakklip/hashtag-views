package service_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

type peekOnReelsTab struct {
	*instagram.FixtureProvider
	peek func(userID, cursor string)
}

func (p peekOnReelsTab) ListProfileReels(ctx context.Context, userID, cursor string) (instagram.ProfileReelsPage, error) {
	p.peek(userID, cursor)
	return p.FixtureProvider.ListProfileReels(ctx, userID, cursor)
}

func endCursor(t *testing.T, file string) string {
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
	if err := json.Unmarshal([]byte(fixture(t, file)), &page); err != nil {
		t.Fatal(err)
	}
	return page.Data.User.Clips.PageInfo.EndCursor
}

func TestARunningRunShowsTheOwnerAndPageBeingCrawledAndItsRequestsAsItGoes(t *testing.T) {
	w := newWorld(t)
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""),
		searchPage(t, searchItem{"DgYIAlyBaZ5", 4042015890504787577, adelheid}))
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, ""), []byte(fixture(t, "profile_clips_pinned_page1.json")))
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, endCursor(t, "profile_clips_pinned_page1.json")),
		[]byte(fixture(t, "profile_clips_pinned_page2.json")))
	id := w.start(tag)
	var seen []store.IGRunRow
	runner := service.NewIGRunner(w.repo, func(bool) service.IGRunProvider {
		return peekOnReelsTab{FixtureProvider: p, peek: func(string, string) {
			row, _, err := w.repo.IGGetRun(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			seen = append(seen, row)
		}}
	}, limits)

	if ran, err := runner.RunNext(context.Background()); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	if len(seen) != 2 {
		t.Fatalf("Reels-tab requests = %d, want 2", len(seen))
	}
	second := seen[1]
	if second.Step != "owners" || second.CurrentOwner != adelheid.Username || second.Page != 1 || second.RequestsSent != 2 {
		t.Errorf("progress before the second Reels-tab page = step %q owner %q page %d requests %d; want owners, %s, page 1, 2 requests",
			second.Step, second.CurrentOwner, second.Page, second.RequestsSent, adelheid.Username)
	}
	if second.ProgressAt == 0 {
		t.Error("progress_at is not set while the run goes")
	}
}

func TestARunningRunShowsItsSearchPagesReelsReadAndRecentOwnersThenForgetsThem(t *testing.T) {
	w := newWorld(t)
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""),
		searchPage(t, searchItem{"DgYIAlyBaZ5", 4042015890504787577, adelheid}))
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, ""), []byte(fixture(t, "profile_clips_pinned_page1.json")))
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, endCursor(t, "profile_clips_pinned_page1.json")),
		[]byte(fixture(t, "profile_clips_pinned_page2.json")))
	id := w.start(tag)
	var row store.IGRunRow
	var events []service.IGRunEvent
	var runner *service.IGRunner
	runner = service.NewIGRunner(w.repo, func(bool) service.IGRunProvider {
		return peekOnReelsTab{FixtureProvider: p, peek: func(_, cursor string) {
			if cursor == "" {
				return
			}
			var err error
			if row, _, err = w.repo.IGGetRun(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			events = runner.Events(id)
		}}
	}, limits)

	if ran, err := runner.RunNext(context.Background()); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	if row.SearchPages != 1 || row.SearchedAt == 0 || row.ReelsRead != 12 {
		t.Errorf("mid-run = search pages %d, searched at %d, reels read %d; want 1 page, a time and the 12 Reels of the first tab page",
			row.SearchPages, row.SearchedAt, row.ReelsRead)
	}
	if len(events) != 1 || events[0].Kind != "checking" || events[0].Owner != adelheid.Username || events[0].At == 0 {
		t.Errorf("events mid-run = %+v, want %s being checked", events, adelheid.Username)
	}
	if after := runner.Events(id); len(after) != 0 {
		t.Errorf("events after the run = %+v, want none: they live only while it runs", after)
	}
}

func TestARunningRunListsTheOwnersBeingCrawledWithTheirPageThenForgetsThem(t *testing.T) {
	w := newWorld(t)
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	p.ServeBody(instagram.EndpointSearch, instagram.SearchKey(tag, ""),
		searchPage(t, searchItem{"DgYIAlyBaZ5", 4042015890504787577, adelheid}))
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, ""), []byte(fixture(t, "profile_clips_pinned_page1.json")))
	p.ServeBody(instagram.EndpointProfileReels, instagram.ProfileReelsKey(adelheid.ID, endCursor(t, "profile_clips_pinned_page1.json")),
		[]byte(fixture(t, "profile_clips_pinned_page2.json")))
	id := w.start(tag)
	var midRun []service.IGActiveOwner
	var runner *service.IGRunner
	withWorkers := limits
	withWorkers.OwnerWorkers = 3
	runner = service.NewIGRunner(w.repo, func(bool) service.IGRunProvider {
		return peekOnReelsTab{FixtureProvider: p, peek: func(_, cursor string) {
			if cursor != "" {
				midRun = runner.ActiveOwners(id)
			}
		}}
	}, withWorkers)

	if ran, err := runner.RunNext(context.Background()); !ran || err != nil {
		t.Fatalf("run next: ran %v, err %v", ran, err)
	}

	if len(midRun) != 1 || midRun[0] != (service.IGActiveOwner{Owner: adelheid.Username, Page: 1}) {
		t.Errorf("owners being crawled before the second page = %+v, want %s on page 1", midRun, adelheid.Username)
	}
	if after := runner.ActiveOwners(id); len(after) != 0 {
		t.Errorf("owners being crawled after the run = %+v, want none", after)
	}
}
