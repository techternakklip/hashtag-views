package instagram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func pageWithTokens(dtsg, lsd string) string {
	return `<html><script type="application/json">{"define":[["DTSGInitialData",[],{"token":"` + dtsg +
		`"},258],["LSD",[],{"token":"` + lsd + `"},323]]}</script></html>`
}

func TestPageTokensAreReadAsJSONStringsAndAPlusStaysAPlus(t *testing.T) {
	for _, tc := range []struct {
		name, dtsg, lsd, wantDtsg, wantLsd string
	}{
		{"plain", "NAf-dtsg-SECRET:17855:17962", "lsd-SECRET", "NAf-dtsg-SECRET:17855:17962", "lsd-SECRET"},
		{"a plus", "NAf+dtsg+SECRET:17855:17962", "lsd+SECRET", "NAf+dtsg+SECRET:17855:17962", "lsd+SECRET"},
		{"an escaped slash", `NAf\/dtsg-SECRET:17855`, `lsd\/SECRET`, "NAf/dtsg-SECRET:17855", "lsd/SECRET"},
		{"a unicode escape", `NAf-dtsg-SECRET\u003A17855\u003A17962`, `lsd\u002DSECRET`, "NAf-dtsg-SECRET:17855:17962", "lsd-SECRET"},
		{"an escaped quote", `NAf\"dtsg-SECRET`, "lsd-SECRET", `NAf"dtsg-SECRET`, "lsd-SECRET"},
		{"URL-encoded", "NAf-dtsg-SECRET%3A17855%3A17962", "lsd-SECRET", "NAf-dtsg-SECRET:17855:17962", "lsd-SECRET"},
	} {
		tokens, err := parsePageTokens([]byte(pageWithTokens(tc.dtsg, tc.lsd)), testAv)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if tokens.value.fbDtsg != tc.wantDtsg || tokens.value.lsd != tc.wantLsd {
			t.Errorf("%s: read %q and %q, want %q and %q", tc.name, tokens.value.fbDtsg, tokens.value.lsd, tc.wantDtsg, tc.wantLsd)
		}
	}
}

func TestABrokenJSONEscapeInATokenIsAnUnrecognizedPage(t *testing.T) {
	_, err := parsePageTokens([]byte(pageWithTokens(`NAf\x-SECRET`, "lsd-SECRET")), testAv)

	if blocked, ok := err.(*BlockedError); !ok || blocked.Reason != "unrecognized_response" {
		t.Errorf("error = %v, want unrecognized_response", err)
	}
}

func TestATokenWithAPlusIsSentToInstagramWithItsPlus(t *testing.T) {
	var sentDtsg, sentLsd string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			_, _ = w.Write([]byte(pageWithTokens(`NAf+dtsg\/SECRET:17855`, "lsd+SECRET")))
			return
		}
		_ = r.ParseForm()
		sentDtsg, sentLsd = r.PostForm.Get("fb_dtsg"), r.PostForm.Get("lsd")
		serveFile(t, "search_top_serp.json")(w, r)
	}))
	defer server.Close()
	c := newTestClient(t, server, nil)

	if _, err := c.WebClient.NewRun().SearchHashtag(context.Background(), "starwarsindo", ""); err != nil {
		t.Fatal(err)
	}

	if sentDtsg != "NAf+dtsg/SECRET:17855" || sentLsd != "lsd+SECRET" {
		t.Errorf("sent fb_dtsg %q and lsd %q, want the tokens with their plus and slash", sentDtsg, sentLsd)
	}
}
