package igdomain

import "testing"

func TestOnlyAShortcodeIsAReelCode(t *testing.T) {
	for code, want := range map[string]bool{
		"DgYIAlyBaZ5": true, "Dgdtb-hRcuM": true, "DgIpPN_yPna": true,
		"": false, "a/b": false, "x\"><img>": false, "javascript:alert(1)": false, "a b": false,
	} {
		if got := ValidShortcode(code); got != want {
			t.Errorf("ValidShortcode(%q) = %v, want %v", code, got, want)
		}
	}
}

func TestAReelPermalinkEscapesItsCode(t *testing.T) {
	if got := ReelPermalink("DgYIAlyBaZ5"); got != "https://www.instagram.com/reel/DgYIAlyBaZ5/" {
		t.Errorf("permalink = %q", got)
	}
	if got := ReelPermalink("a/../b?c"); got != "https://www.instagram.com/reel/a%2F..%2Fb%3Fc/" {
		t.Errorf("permalink of an odd code = %q, want it escaped inside the path", got)
	}
}
