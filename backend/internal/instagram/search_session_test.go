package instagram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"
)

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestEachRunSearchesWithItsOwnSearchSessionAndKeepsItAcrossPages(t *testing.T) {
	var mu sync.Mutex
	var sessions []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		var v struct {
			Search string `json:"search_session_id"`
			Serp   string `json:"serp_session_id"`
		}
		_ = json.Unmarshal([]byte(r.PostForm.Get("variables")), &v)
		mu.Lock()
		sessions = append(sessions, v.Search+"|"+v.Serp)
		mu.Unlock()
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, func(cfg *WebConfig) {
		cfg.Search = GraphQLQuery{
			DocID:     "111",
			Variables: json.RawMessage(`{"query":"#{{tag}}","search_session_id":"{{search_session_id}}","serp_session_id":"{{search_session_id}}","after":"{{cursor}}"}`),
		}
	})

	first, second := c.NewRun(), c.NewRun()
	for _, step := range []struct {
		run    *WebProvider
		cursor string
	}{{first, ""}, {first, "next"}, {second, ""}} {
		if _, err := step.run.SearchHashtag(context.Background(), "starwarsindo", step.cursor); err != nil {
			t.Fatal(err)
		}
	}

	if len(sessions) != 3 {
		t.Fatalf("requests = %d, want 3", len(sessions))
	}
	a, b := regexp.MustCompile(`\|`).Split(sessions[0], 2), regexp.MustCompile(`\|`).Split(sessions[2], 2)
	if !uuidV4.MatchString(a[0]) || a[0] != a[1] {
		t.Errorf("first run's search/serp session = %q, want one random UUID v4 in both", sessions[0])
	}
	if sessions[1] != sessions[0] {
		t.Errorf("first run's next page used %q, want the same session %q", sessions[1], sessions[0])
	}
	if b[0] == a[0] || !uuidV4.MatchString(b[0]) {
		t.Errorf("second run used %q, want its own UUID, not the first run's %q", b[0], a[0])
	}
}
