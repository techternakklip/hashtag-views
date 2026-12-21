package facebook

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	enLabel = regexp.MustCompile(`^(\d{1,3}(?:,\d{3})+|\d+)(?:\.(\d+))?\s*([KMB])?$`)
	idLabel = regexp.MustCompile(`^(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d+))?\s*(rb|jt|M)?$`)
)

var multipliers = map[string]map[string]int64{
	"en": {"": 1, "K": 1_000, "M": 1_000_000, "B": 1_000_000_000},
	"id": {"": 1, "rb": 1_000, "jt": 1_000_000, "M": 1_000_000_000},
}

// ParsePlayCountLabel reads Facebook's rounded play count label, written in the
// account's language: "229K", "1.7M" in English; "229 rb", "1,7 jt" in
// Indonesian, where M means a billion. It never guesses: a label it cannot
// read gives false.
func ParsePlayCountLabel(label, lang string) (int64, bool) {
	label = strings.TrimSpace(strings.ReplaceAll(label, "\u00a0", " "))
	var pattern *regexp.Regexp
	var thousands string
	switch lang {
	case "en":
		pattern, thousands = enLabel, ","
		label = strings.ToUpper(label)
	case "id":
		pattern, thousands = idLabel, "."
	default:
		return 0, false
	}
	m := pattern.FindStringSubmatch(label)
	if m == nil {
		return 0, false
	}
	whole, fraction, unit := strings.ReplaceAll(m[1], thousands, ""), m[2], m[3]
	if fraction != "" && unit == "" {
		return 0, false
	}
	mult := multipliers[lang][unit]
	n, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, false
	}
	value := n * mult
	if fraction != "" {
		f, err := strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, false
		}
		scale := int64(1)
		for range fraction {
			scale *= 10
		}
		if scale > mult {
			return 0, false
		}
		value += f * mult / scale
	}
	return value, true
}
