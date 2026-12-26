package igdomain

import (
	"slices"
	"strings"
	"testing"
)

func TestExtractHashtags(t *testing.T) {
	tests := []struct {
		name    string
		caption string
		want    []string
	}{
		{"tags end at spaces, punctuation and emoji", "Raw ambience 😌\n\n#starwars, #starwarshelmet.#starwarsindo😎", []string{"starwars", "starwarshelmet", "starwarsindo"}},
		{"tags written back to back are separate", "#starwars#lego", []string{"starwars", "lego"}},
		{"letters outside ASCII belong to the tag", "#café #東京 #ẞtraße_2", []string{"café", "東京", "ẞtraße_2"}},
		{"a lone # is not a tag", "nomor # satu", []string{}},
		{"no caption, no tags", "", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExtractHashtags(tt.caption); !slices.Equal(got, tt.want) {
				t.Errorf("ExtractHashtags(%q) = %q, want %q", tt.caption, got, tt.want)
			}
		})
	}
}

func TestHasHashtag(t *testing.T) {
	tests := []struct {
		name    string
		caption string
		tag     string
		want    bool
	}{
		{"the exact tag counts", "Raw ambience #starwars #starwarsindo", "starwars", true},
		{"a longer tag that starts with it does not count", "#starwarshelmet #starwarsindo #starwarsindonesia", "starwars", false},
		{"case does not matter", "#StarWars", "starwars", true},
		{"the tag may be given with its #", "#starwars", "#StarWars", true},
		{"the word without # does not count", "starwars is great", "starwars", false},
		{"an empty tag never matches", "#starwars", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HasHashtag(tt.caption, tt.tag); got != tt.want {
				t.Errorf("HasHashtag(%q, %q) = %v, want %v", tt.caption, tt.tag, got, tt.want)
			}
		})
	}
}

func TestValidHashtag(t *testing.T) {
	for tag, want := range map[string]bool{
		"starwarsindo":           true,
		"#starwarsindo":          true,
		"café_2026":              true,
		"":                       false,
		"#":                      false,
		"star wars":              false,
		"starwars;drop":          false,
		strings.Repeat("a", 100): true,
		strings.Repeat("a", 101): false,
		strings.Repeat("東", 100): true,
	} {
		if got := ValidHashtag(tag); got != want {
			t.Errorf("ValidHashtag(%q) = %v, want %v", tag, got, want)
		}
	}
}
