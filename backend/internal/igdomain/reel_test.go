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

func TestOnlyDigitsAreAFacebookVideoID(t *testing.T) {
	for id, want := range map[string]bool{
		"2582095298970365": true, "1": true,
		"": false, "12a": false, "1/2": false, "javascript:alert(1)": false, "1 2": false,
	} {
		if got := ValidFBVideoID(id); got != want {
			t.Errorf("ValidFBVideoID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestOnlyDigitsAreAFacebookOwnerID(t *testing.T) {
	for id, want := range map[string]bool{
		"100063824954753": true, "4": true,
		"": false, "pfbid02abc": false, "1:2": false, "1/2": false, "1 2": false, "-1": false,
	} {
		if got := ValidFBOwnerID(id); got != want {
			t.Errorf("ValidFBOwnerID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestAFacebookPermalinkIsAlwaysAnHTTPSLinkOnWwwFacebook(t *testing.T) {
	for _, tc := range []struct{ id, stored, want string }{
		{"2582095298970365", "https://web.facebook.com/reel/2582095298970365/", "https://www.facebook.com/reel/2582095298970365/"},
		{"77", "https://m.facebook.com/watch/?v=77", "https://www.facebook.com/watch/?v=77"},
		{"77", "https://www.facebook.com/reel/77#x", "https://www.facebook.com/reel/77"},
		{"77", "", "https://www.facebook.com/reel/77"},
		{"77", "javascript:alert(1)", "https://www.facebook.com/reel/77"},
		{"77", "http://www.facebook.com/reel/77", "https://www.facebook.com/reel/77"},
		{"77", "https://evil.example/www.facebook.com/reel/77", "https://www.facebook.com/reel/77"},
		{"77", "https://facebook.com.evil.example/reel/77", "https://www.facebook.com/reel/77"},
		{"77", "https://user@www.facebook.com/reel/77", "https://www.facebook.com/reel/77"},
		{"a/../b?c", "", "https://www.facebook.com/reel/a%2F..%2Fb%3Fc"},
	} {
		if got := FBReelPermalink(tc.id, tc.stored); got != tc.want {
			t.Errorf("FBReelPermalink(%q, %q) = %q, want %q", tc.id, tc.stored, got, tc.want)
		}
	}
}
