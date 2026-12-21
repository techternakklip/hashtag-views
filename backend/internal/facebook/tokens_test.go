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
