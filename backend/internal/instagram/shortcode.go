package instagram

import (
	"fmt"
	"math"
	"strings"
)

const shortcodeAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

func pkFromShortcode(code string) (uint64, error) {
	if code == "" {
		return 0, fmt.Errorf("empty shortcode")
	}
	var pk uint64
	for _, r := range code {
		digit := strings.IndexRune(shortcodeAlphabet, r)
		if digit < 0 {
			return 0, fmt.Errorf("shortcode %q has an invalid character %q", code, r)
		}
		if pk > (math.MaxUint64-uint64(digit))/64 {
			return 0, fmt.Errorf("shortcode %q is too long", code)
		}
		pk = pk*64 + uint64(digit)
	}
	return pk, nil
}
