package facebook

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"meta-hashtag-views/internal/igdomain"
)

func TestPageTokensAreReadFromThePage(t *testing.T) {
	tokens, err := parsePageTokens([]byte(tokenPage))
	if err != nil {
		t.Fatal(err)
	}
	got := tokens.tokens()
	if got.fbDtsg != "DTSG:abc" || got.lsd != "lsd123" || got.user != "61500000000001" || got.rev != "1031" || got.hsi != "7584" {
		t.Errorf("tokens = %+v", got)
	}
	if out := fmt.Sprintf("%v %+v %#v", tokens, tokens, tokens); strings.Contains(out, "abc") || strings.Contains(out, "lsd123") {
		t.Errorf("tokens printed: %s", out)
	}
}

func TestAPageWithoutTokensIsUnrecognized(t *testing.T) {
	_, err := parsePageTokens([]byte("<html>maintenance</html>"))
	if blocked, ok := errors.AsType[*BlockedError](err); !ok || blocked.Reason != igdomain.StopUnrecognizedResponse {
		t.Errorf("err = %v, want unrecognized", err)
	}
}

func fbPageWithTokens(dtsg, lsd string) string {
	return `<html><script>{"USER_ID":"61500000000001"} ["DTSGInitialData",[],{"token":"` + dtsg + `"}] ["LSD",[],{"token":"` + lsd + `"}]</script></html>`
}

func TestFBPageTokensAreReadAsJSONStringsAndAPlusStaysAPlus(t *testing.T) {
	for _, tc := range []struct {
		name, dtsg, lsd, wantDtsg, wantLsd string
	}{
		{"plain", "NAf-dtsg-SECRET:17855:17962", "lsd-SECRET", "NAf-dtsg-SECRET:17855:17962", "lsd-SECRET"},
		{"a plus", "NAf+dtsg+SECRET:17855:17962", "lsd+SECRET", "NAf+dtsg+SECRET:17855:17962", "lsd+SECRET"},
		{"an escaped slash", `NAf\/dtsg-SECRET:17855`, `lsd\/SECRET`, "NAf/dtsg-SECRET:17855", "lsd/SECRET"},
		{"a unicode escape", `NAf-dtsg-SECRET\u003A17855`, `lsd\u002DSECRET`, "NAf-dtsg-SECRET:17855", "lsd-SECRET"},
		{"an escaped quote", `NAf\"dtsg-SECRET`, "lsd-SECRET", `NAf"dtsg-SECRET`, "lsd-SECRET"},
	} {
		tokens, err := parsePageTokens([]byte(fbPageWithTokens(tc.dtsg, tc.lsd)))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if tokens.value.fbDtsg != tc.wantDtsg || tokens.value.lsd != tc.wantLsd {
			t.Errorf("%s: read %q and %q, want %q and %q", tc.name, tokens.value.fbDtsg, tokens.value.lsd, tc.wantDtsg, tc.wantLsd)
		}
	}
}

func TestFBABrokenJSONEscapeInATokenIsAnUnrecognizedPage(t *testing.T) {
	_, err := parsePageTokens([]byte(fbPageWithTokens(`NAf\x-SECRET`, "lsd-SECRET")))

	if blocked, ok := err.(*BlockedError); !ok || blocked.Reason != "unrecognized_response" {
		t.Errorf("error = %v, want unrecognized_response", err)
	}
}
