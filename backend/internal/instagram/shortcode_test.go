package instagram

import "testing"

func TestShortcodeToPK(t *testing.T) {
	tests := []struct {
		code string
		want uint64
	}{
		{"DgYIAlyBaZ5", 4042015890504787577},
		{"Df8WBt-Mset", 4034196241321740205},
		{"DgXgqw_Rr3p", 4041842866895896041},
		{"0-LWkAgNEI", 954250100052381960},
	}
	for _, tt := range tests {
		got, err := pkFromShortcode(tt.code)
		if err != nil {
			t.Fatalf("pkFromShortcode(%q): %v", tt.code, err)
		}
		if got != tt.want {
			t.Errorf("pkFromShortcode(%q) = %d, want %d", tt.code, got, tt.want)
		}
	}
}

func TestShortcodeThatIsNotOneIsRefused(t *testing.T) {
	for _, code := range []string{"", "Dg/IAlyBaZ5", "DgYIAlyBaZ5DgYIAlyBaZ5"} {
		if _, err := pkFromShortcode(code); err == nil {
			t.Errorf("pkFromShortcode(%q) gave no error", code)
		}
	}
}
