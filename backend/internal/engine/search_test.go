package engine

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"meta-hashtag-views/internal/instagram"
)

func realSearch(t *testing.T, tag string) []Reel {
	t.Helper()
	p := instagram.NewFixtureProvider(os.DirFS("../instagram/testdata"))
	if err := p.Serve(instagram.EndpointSearch, instagram.SearchKey(tag, ""), "search_top_serp.json"); err != nil {
		t.Fatal(err)
	}
	if err := p.Serve(instagram.EndpointSearch, instagram.SearchKey(tag, searchEndCursor(t)), "search_top_serp.json"); err != nil {
		t.Fatal(err)
	}
	reels, err := searchReels(context.Background(), p, tag, Limits{StopSearchAfterEmptyPages: 1}, func(int, int) {})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	return reels
}

func searchEndCursor(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../instagram/testdata/search_top_serp.json")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Data struct {
			Serp struct {
				PageInfo struct {
					EndCursor string `json:"end_cursor"`
				} `json:"page_info"`
			} `json:"xdt_fbsearch__top_serp_graphql"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &page); err != nil || page.Data.Serp.PageInfo.EndCursor == "" {
		t.Fatalf("end cursor of search_top_serp.json: %v", err)
	}
	return page.Data.Serp.PageInfo.EndCursor
}

func codesOf(reels []Reel) []string {
	codes := make([]string, len(reels))
	for i, r := range reels {
		codes[i] = r.Code
	}
	return codes
}

func TestSearchKeepsOnlyReels(t *testing.T) {
	reels := realSearch(t, "starwarsindo")

	if len(reels) != 14 {
		t.Fatalf("reels = %d, want the 14 media_type 2 items of 24", len(reels))
	}
	for _, photoOrCarousel := range []string{"CbMy5PyriLT", "BJK82FTg-Ty", "DY8op3-RZFm", "97iEyfo2CU"} {
		if slices.Contains(codesOf(reels), photoOrCarousel) {
			t.Errorf("%s is not a Reel but was kept", photoOrCarousel)
		}
	}
}

func TestStarwarsindoDoesNotCountForStarwars(t *testing.T) {
	reels := realSearch(t, "starwars")

	if len(reels) != 13 {
		t.Fatalf("reels = %d, want 13", len(reels))
	}
	if slices.Contains(codesOf(reels), "DdLNAyMS9SO") {
		t.Error("DdLNAyMS9SO has #starwarshelmet #starwarsindo #starwarsindonesia but no #starwars, and was kept")
	}
}

func TestSearchGroupsReelsByOwnerInTheOrderFirstSeen(t *testing.T) {
	groups := groupByOwner(realSearch(t, "starwars"), nil)

	if len(groups) != 2 {
		t.Fatalf("owners = %d, want 2", len(groups))
	}
	if groups[0].owner.Username != "catacomb.id" || len(groups[0].targets) != 12 {
		t.Errorf("first owner = %s with %d targets, want catacomb.id with 12", groups[0].owner.Username, len(groups[0].targets))
	}
	if groups[1].owner.Username != "garvin_toys" || len(groups[1].targets) != 1 {
		t.Errorf("second owner = %s with %d targets, want garvin_toys with 1", groups[1].owner.Username, len(groups[1].targets))
	}
}
